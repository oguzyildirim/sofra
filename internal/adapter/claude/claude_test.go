package claude_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/oguzyildirim/sofra/internal/adapter/claude"
	"github.com/oguzyildirim/sofra/internal/application"
)

// fakeAPI serves saved Messages API responses in order and records each
// request body and its beta header.
type fakeAPI struct {
	t         *testing.T
	mu        sync.Mutex
	responses []string
	status    int
	bodies    []map[string]any
	betas     []string
}

func newFakeAPI(t *testing.T, files ...string) (*fakeAPI, *claude.Model) {
	t.Helper()
	f := &fakeAPI{t: t, status: http.StatusOK}
	for _, name := range files {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		f.responses = append(f.responses, string(b))
	}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	noRetries := 0
	m := claude.New(claude.Config{APIKey: "test-key", Model: "claude-opus-5-5", BaseURL: srv.URL, MaxRetries: &noRetries})
	return f, m
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Errorf("read request body: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		f.t.Errorf("request body is not JSON: %v", err)
	}
	f.bodies = append(f.bodies, body)
	f.betas = append(f.betas, r.Header.Get("anthropic-beta"))
	if f.status != http.StatusOK {
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":"boom"}}`)
		return
	}
	if len(f.responses) == 0 {
		f.t.Errorf("unexpected extra request")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, f.responses[0])
	f.responses = f.responses[1:]
}

var tools = []application.ToolSpec{
	{Name: "get_cart", Description: "Get the cart.", InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)},
	{Name: "respond", Description: "End the turn.", Strict: true, InputSchema: json.RawMessage(
		`{"type":"object","properties":{"markdown":{"type":"string"}},"required":["markdown"],"additionalProperties":false}`)},
}

func TestRequestMapping(t *testing.T) {
	t.Parallel()
	api, m := newFakeAPI(t, "tool_use.json")
	_, err := m.Next(context.Background(), application.ModelRequest{
		System:   "You are Sofra's assistant.",
		Tools:    tools,
		Messages: []application.Message{{Role: application.RoleUser, Text: "What is in my cart?"}},
	})
	if err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	body := api.bodies[0]
	if body["model"] != "claude-opus-5-5" || body["max_tokens"] != float64(16000) {
		t.Errorf("model/max_tokens = %v/%v", body["model"], body["max_tokens"])
	}
	if oc, _ := body["output_config"].(map[string]any); oc["effort"] != "medium" {
		t.Errorf("output_config = %v, want effort medium", body["output_config"])
	}
	if body["fallbacks"] != "default" || !strings.Contains(api.betas[0], "server-side-fallback-2026-07-01") {
		t.Errorf("fallbacks = %v, beta = %q; want the default server-side fallback", body["fallbacks"], api.betas[0])
	}
	if _, ok := body["tool_choice"]; ok {
		t.Errorf("tool_choice is set; forced tool use is not allowed on this model")
	}
	if th, ok := body["thinking"]; ok {
		t.Errorf("thinking = %v; thinking is always on and should not be configured", th)
	}
	if !strings.Contains(toJSON(t, body["system"]), "You are Sofra's assistant.") {
		t.Errorf("system = %v", body["system"])
	}
	gotTools := body["tools"].([]any)
	respond := gotTools[1].(map[string]any)
	schema := respond["input_schema"].(map[string]any)
	if respond["name"] != "respond" || respond["strict"] != true || schema["additionalProperties"] != false {
		t.Errorf("respond tool = %v, want strict with additionalProperties false", respond)
	}
	if req := schema["required"].([]any); len(req) != 1 || req[0] != "markdown" {
		t.Errorf("required = %v", schema["required"])
	}
	if strict, ok := gotTools[0].(map[string]any)["strict"]; ok && strict != false {
		t.Errorf("get_cart strict = %v, want not strict", strict)
	}
}

func TestResponseMapping(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		file      string
		wantStop  application.StopReason
		wantText  string
		wantCalls int
	}{
		{"tool use with text", "tool_use.json", application.StopToolUse, "Let me check your cart.", 1},
		{"plain end of turn", "end_turn.json", application.StopEnd, "Hello! How can I help?", 0},
		{"refusal after fallback", "refusal.json", application.StopRefusal, "", 0},
		{"cut off at max tokens", "max_tokens.json", application.StopMaxTokens, "The answer is", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, m := newFakeAPI(t, tt.file)
			turn, err := m.Next(context.Background(), application.ModelRequest{
				Tools:    tools,
				Messages: []application.Message{{Role: application.RoleUser, Text: "hi"}},
			})
			if err != nil {
				t.Fatalf("Next() error = %v", err)
			}
			if turn.Stop != tt.wantStop || turn.Text != tt.wantText || len(turn.ToolCalls) != tt.wantCalls {
				t.Errorf("turn = stop %q text %q calls %d", turn.Stop, turn.Text, len(turn.ToolCalls))
			}
		})
	}
}

func TestToolCallInput(t *testing.T) {
	t.Parallel()
	_, m := newFakeAPI(t, "tool_use.json")
	turn, err := m.Next(context.Background(), application.ModelRequest{Tools: tools, Messages: []application.Message{{Role: application.RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	c := turn.ToolCalls[0]
	var in map[string]any
	if err := json.Unmarshal(c.Input, &in); err != nil {
		t.Fatalf("tool input is not JSON: %v", err)
	}
	if c.ID != "toolu_01" || c.Name != "quote_checkout" || in["restaurant_id"] != "rst_04" {
		t.Errorf("tool call = %+v", c)
	}
	if turn.Usage.InputTokens != 1200 || turn.Usage.OutputTokens != 80 {
		t.Errorf("usage = %+v, want 1200 in and 80 out", turn.Usage)
	}
}

// The second request must send the first answer back unchanged, thinking
// block and signature included, followed by the tool results.
func TestAssistantTurnIsSentBackUnchanged(t *testing.T) {
	t.Parallel()
	api, m := newFakeAPI(t, "tool_use.json", "end_turn.json")
	ctx := context.Background()
	msgs := []application.Message{{Role: application.RoleUser, Text: "hi"}}
	first, err := m.Next(ctx, application.ModelRequest{Tools: tools, Messages: msgs})
	if err != nil {
		t.Fatal(err)
	}
	msgs = append(msgs,
		application.Message{Role: application.RoleAssistant, Text: first.Text, ToolCalls: first.ToolCalls, Raw: first.Raw},
		application.Message{Role: application.RoleUser, ToolResults: []application.ToolResult{
			{CallID: "toolu_01", Content: `{"source":"quote_checkout","data":{}}`},
		}},
	)
	if _, err := m.Next(ctx, application.ModelRequest{Tools: tools, Messages: msgs}); err != nil {
		t.Fatal(err)
	}

	sent := api.bodies[1]["messages"].([]any)
	if len(sent) != 3 {
		t.Fatalf("sent %d messages, want 3", len(sent))
	}
	assistant := sent[1].(map[string]any)
	content := assistant["content"].([]any)
	thinking := content[0].(map[string]any)
	if assistant["role"] != "assistant" || thinking["type"] != "thinking" || thinking["signature"] != "sig_opaque_123" {
		t.Errorf("assistant message = %v, want the thinking block with its signature first", assistant)
	}
	if len(content) != 3 {
		t.Errorf("assistant content has %d blocks, want thinking, text and tool_use", len(content))
	}
	result := sent[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "toolu_01" {
		t.Errorf("tool result = %v", result)
	}
}

func TestToolResultErrorsAndHistory(t *testing.T) {
	t.Parallel()
	api, m := newFakeAPI(t, "end_turn.json")
	_, err := m.Next(context.Background(), application.ModelRequest{Tools: tools, Messages: []application.Message{
		{Role: application.RoleUser, Text: "earlier question"},
		{Role: application.RoleAssistant, Text: "earlier answer"},
		{Role: application.RoleUser, Text: "hi"},
		{Role: application.RoleAssistant, ToolCalls: []application.ToolCall{{ID: "toolu_9", Name: "get_cart", Input: json.RawMessage(`{}`)}}},
		{Role: application.RoleUser, ToolResults: []application.ToolResult{{CallID: "toolu_9", Content: "unknown tool", IsError: true}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	sent := api.bodies[0]["messages"].([]any)
	if s := toJSON(t, sent[1]); !strings.Contains(s, "earlier answer") || !strings.Contains(s, `"assistant"`) {
		t.Errorf("history assistant message = %s", s)
	}
	if s := toJSON(t, sent[3]); !strings.Contains(s, `"tool_use"`) || !strings.Contains(s, "toolu_9") {
		t.Errorf("assistant tool call without raw = %s", s)
	}
	result := sent[4].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["is_error"] != true {
		t.Errorf("tool result = %v, want is_error", result)
	}
}

func TestAPIErrorIsReturned(t *testing.T) {
	t.Parallel()
	api, m := newFakeAPI(t)
	api.status = http.StatusInternalServerError
	_, err := m.Next(context.Background(), application.ModelRequest{Tools: tools, Messages: []application.Message{{Role: application.RoleUser, Text: "hi"}}})
	if err == nil {
		t.Fatal("Next() error = nil, want the API error")
	}
	if strings.Contains(err.Error(), "test-key") {
		t.Errorf("error leaks the API key: %v", err)
	}
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSystemNoteIsSentAsASystemMessage(t *testing.T) {
	t.Parallel()
	api, m := newFakeAPI(t, "end_turn.json")
	_, err := m.Next(context.Background(), application.ModelRequest{Tools: tools, Messages: []application.Message{
		{Role: application.RoleUser, Text: "confirm"},
		{Role: application.RoleSystem, Text: "The user pressed confirm for place_order."},
	}})
	if err != nil {
		t.Fatal(err)
	}
	sent := api.bodies[0]["messages"].([]any)
	note := sent[1].(map[string]any)
	if note["role"] != "system" || !strings.Contains(toJSON(t, note["content"]), "pressed confirm") {
		t.Errorf("note = %v, want a role system message", note)
	}
}
