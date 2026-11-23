// Package scripted is a fake Model for tests. It returns planned turns in
// order and records every request it receives.
package scripted

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/oguzyildirim/sofra/internal/application"
)

// ErrScriptEnded is returned when the model is called more times than planned.
var ErrScriptEnded = errors.New("scripted model: no more planned turns")

// Model plays back planned turns.
type Model struct {
	mu       sync.Mutex
	turns    []application.ModelTurn
	next     int
	requests []application.ModelRequest
}

// New returns a model that answers with the turns in order.
func New(turns ...application.ModelTurn) *Model {
	return &Model{turns: turns}
}

// Next records the request and returns the next planned turn.
func (m *Model) Next(_ context.Context, req application.ModelRequest) (application.ModelTurn, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	req.Messages = slices.Clone(req.Messages)
	req.Tools = slices.Clone(req.Tools)
	m.requests = append(m.requests, req)
	if m.next >= len(m.turns) {
		return application.ModelTurn{}, ErrScriptEnded
	}
	t := m.turns[m.next]
	m.next++
	return t, nil
}

// Requests returns every request the model received.
func (m *Model) Requests() []application.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.requests)
}

// Call builds a tool call. The input is encoded as JSON; the id is derived
// from the name and a counter so it is unique within a script.
func Call(name string, input any) application.ToolCall {
	b, err := json.Marshal(input)
	if err != nil {
		panic(fmt.Sprintf("scripted.Call: encode input: %v", err))
	}
	return application.ToolCall{ID: fmt.Sprintf("call_%d_%s", callSeq.Add(1), name), Name: name, Input: b}
}

var callSeq atomic.Int64

// Tools is a model turn that calls tools.
func Tools(calls ...application.ToolCall) application.ModelTurn {
	return application.ModelTurn{ToolCalls: calls, Stop: application.StopToolUse}
}

// Respond is a model turn that calls respond.
func Respond(in RespondInput) application.ModelTurn {
	if in.Show == nil {
		in.Show = []string{}
	}
	if in.KBDocIDs == nil {
		in.KBDocIDs = []string{}
	}
	if in.Chips == nil {
		in.Chips = []string{}
	}
	return Tools(Call("respond", in))
}

// RespondInput is the input of a respond call.
type RespondInput struct {
	Markdown string   `json:"markdown"`
	Show     []string `json:"show"`
	Decision string   `json:"decision"`
	KBDocIDs []string `json:"kb_doc_ids"`
	Chips    []string `json:"chips"`
	Reason   string   `json:"reason"`
	AsksFor  string   `json:"asks_for,omitempty"`
}

// Text is a model turn that ends with plain text.
func Text(s string) application.ModelTurn {
	return application.ModelTurn{Text: s, Stop: application.StopEnd}
}

// Refusal is a model turn that the provider stopped as a refusal.
func Refusal() application.ModelTurn {
	return application.ModelTurn{Stop: application.StopRefusal}
}
