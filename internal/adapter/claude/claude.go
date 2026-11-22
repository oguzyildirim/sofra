// Package claude is the Model adapter for Claude, through the official
// Anthropic Go SDK and the Messages API.
package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/oguzyildirim/sofra/internal/application"
)

// Settings for every request.
const (
	maxTokens = 16000
	// Effort is set explicitly: on claude-opus-5-5 the default is medium,
	// and writing it down keeps the setting visible when the model changes.
	effort = anthropic.BetaOutputConfigEffortMedium
)

// Config configures the adapter.
type Config struct {
	APIKey     string
	Model      string
	BaseURL    string // empty means the SDK default; tests point it at a local server
	MaxRetries *int   // nil means the SDK default
}

// Model calls Claude. It implements application.Model.
type Model struct {
	client anthropic.Client
	model  string
}

var _ application.Model = (*Model)(nil)

// New returns a Claude adapter.
func New(cfg Config) *Model {
	opts := []option.RequestOption{option.WithAPIKey(cfg.APIKey)}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	if cfg.MaxRetries != nil {
		opts = append(opts, option.WithMaxRetries(*cfg.MaxRetries))
	}
	return &Model{client: anthropic.NewClient(opts...), model: cfg.Model}
}

// Next sends one Messages API request. Thinking is always on for this model,
// so it is not configured; tool_choice stays auto because forced tool use is
// not allowed. Refusals are retried on a fallback model by the server.
func (m *Model) Next(ctx context.Context, req application.ModelRequest) (application.ModelTurn, error) {
	tools, err := toolParams(req.Tools)
	if err != nil {
		return application.ModelTurn{}, err
	}
	params := anthropic.BetaMessageNewParams{
		Model:        m.model,
		MaxTokens:    maxTokens,
		Messages:     messageParams(req.Messages),
		Tools:        tools,
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: effort},
		Fallbacks:    anthropic.BetaFallbacksParamOfDefault(),
		Betas:        []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	if req.System != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: req.System}}
	}
	resp, err := m.client.Beta.Messages.New(ctx, params)
	if err != nil {
		return application.ModelTurn{}, fmt.Errorf("claude messages request: %w", err)
	}
	return turnFromMessage(resp), nil
}

func toolParams(specs []application.ToolSpec) ([]anthropic.BetaToolUnionParam, error) {
	out := make([]anthropic.BetaToolUnionParam, 0, len(specs))
	for _, s := range specs {
		var schema map[string]any
		if err := json.Unmarshal(s.InputSchema, &schema); err != nil {
			return nil, fmt.Errorf("tool %s input schema: %w", s.Name, err)
		}
		in := anthropic.BetaToolInputSchemaParam{Properties: schema["properties"], ExtraFields: map[string]any{}}
		if required, ok := schema["required"].([]any); ok {
			for _, r := range required {
				if name, ok := r.(string); ok {
					in.Required = append(in.Required, name)
				}
			}
		}
		for k, v := range schema {
			if k != "type" && k != "properties" && k != "required" {
				in.ExtraFields[k] = v
			}
		}
		t := anthropic.BetaToolParam{Name: s.Name, InputSchema: in}
		if s.Description != "" {
			t.Description = anthropic.String(s.Description)
		}
		if s.Strict {
			t.Strict = anthropic.Bool(true)
		}
		out = append(out, anthropic.BetaToolUnionParam{OfTool: &t})
	}
	return out, nil
}

func messageParams(msgs []application.Message) []anthropic.BetaMessageParam {
	out := make([]anthropic.BetaMessageParam, 0, len(msgs))
	for _, msg := range msgs {
		switch msg.Role {
		case application.RoleAssistant:
			out = append(out, assistantParam(msg))
			continue
		case application.RoleSystem:
			// A mid-conversation system message: the operator channel, which
			// user text cannot imitate.
			out = append(out, anthropic.BetaMessageParam{OfSystem: &anthropic.BetaSystemMessageParam{
				Content: []anthropic.BetaSystemMessageParamContentUnion{{OfText: &anthropic.BetaTextBlockParam{Text: msg.Text}}},
			}})
			continue
		}
		var blocks []anthropic.BetaContentBlockParamUnion
		for _, r := range msg.ToolResults {
			blocks = append(blocks, anthropic.NewBetaToolResultBlock(r.CallID, r.Content, r.IsError))
		}
		if msg.Text != "" {
			blocks = append(blocks, anthropic.NewBetaTextBlock(msg.Text))
		}
		out = append(out, anthropic.NewBetaUserMessage(blocks...))
	}
	return out
}

// assistantParam sends an assistant turn back. A turn that came from Claude
// is replayed exactly (thinking blocks must not change); history from
// elsewhere is rebuilt from text and tool calls.
func assistantParam(msg application.Message) anthropic.BetaMessageParam {
	if raw, ok := msg.Raw.(anthropic.BetaMessageParam); ok {
		return raw
	}
	var blocks []anthropic.BetaContentBlockParamUnion
	if msg.Text != "" {
		blocks = append(blocks, anthropic.NewBetaTextBlock(msg.Text))
	}
	for _, c := range msg.ToolCalls {
		blocks = append(blocks, anthropic.NewBetaToolUseBlock(c.ID, json.RawMessage(c.Input), c.Name))
	}
	return anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: blocks}}
}

func turnFromMessage(resp *anthropic.BetaMessage) application.ModelTurn {
	turn := application.ModelTurn{Raw: resp.ToParam(), Usage: application.Usage{
		InputTokens:      resp.Usage.InputTokens,
		OutputTokens:     resp.Usage.OutputTokens,
		CacheReadTokens:  resp.Usage.CacheReadInputTokens,
		CacheWriteTokens: resp.Usage.CacheCreationInputTokens,
	}}
	var text []string
	for _, block := range resp.Content {
		switch b := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			text = append(text, b.Text)
		case anthropic.BetaToolUseBlock:
			turn.ToolCalls = append(turn.ToolCalls, application.ToolCall{
				ID:    b.ID,
				Name:  b.Name,
				Input: json.RawMessage(b.JSON.Input.Raw()),
			})
		}
	}
	turn.Text = strings.Join(text, "\n")
	switch resp.StopReason {
	case anthropic.BetaStopReasonToolUse:
		turn.Stop = application.StopToolUse
	case anthropic.BetaStopReasonRefusal:
		turn.Stop = application.StopRefusal
	case anthropic.BetaStopReasonMaxTokens:
		turn.Stop = application.StopMaxTokens
	default:
		turn.Stop = application.StopEnd
	}
	return turn
}
