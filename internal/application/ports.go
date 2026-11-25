// Package application holds the use cases: queries, commands and the
// assistant loop that lets a model call them. It declares the ports that
// adapters implement.
package application

import (
	"context"
	"encoding/json"
	"time"

	"github.com/oguzyildirim/sofra/internal/domain/knowledge"
)

// Model is one LLM call. Adapters: Claude, and a scripted fake for tests.
type Model interface {
	Next(ctx context.Context, req ModelRequest) (ModelTurn, error)
}

// ModelRequest is everything the model sees in one call.
type ModelRequest struct {
	System   string
	Tools    []ToolSpec
	Messages []Message
}

// ToolSpec describes one tool to the model.
type ToolSpec struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	Strict      bool
}

// Role is who wrote a message.
type Role string

// Message roles.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	// RoleSystem is an operator note in the middle of the conversation. Only
	// Go writes it, so a user cannot fake one: a system role in the client's
	// history is turned into user text (historyRole). It always directly
	// follows a user message.
	RoleSystem Role = "system"
)

// Message is one entry in the conversation sent to the model.
type Message struct {
	Role        Role
	Text        string
	ToolCalls   []ToolCall
	ToolResults []ToolResult
	// Raw is the adapter's own copy of an assistant turn. Adapters that must
	// send content back unchanged (thinking blocks) use it instead of the
	// fields above.
	Raw any
}

// ToolCall is a tool the model asked to run.
type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// ToolResult is the answer to one tool call.
type ToolResult struct {
	CallID  string
	Content string
	IsError bool
}

// StopReason says why the model stopped.
type StopReason string

// Stop reasons.
const (
	StopEnd       StopReason = "end"
	StopToolUse   StopReason = "tool_use"
	StopRefusal   StopReason = "refusal"
	StopMaxTokens StopReason = "max_tokens"
)

// ModelTurn is one model answer.
type ModelTurn struct {
	Text      string
	ToolCalls []ToolCall
	Stop      StopReason
	Raw       any
	Usage     Usage
}

// Usage is the token count of one model call, for cost reporting.
type Usage struct {
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
}

// Add returns the sum of two usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{
		InputTokens:      u.InputTokens + o.InputTokens,
		OutputTokens:     u.OutputTokens + o.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + o.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + o.CacheWriteTokens,
	}
}

// Clock gives the current time. Time rules never read the system clock.
type Clock interface {
	Now() time.Time
}

// Retriever finds knowledge base documents for a query, best first. Only
// current documents (not superseded, not support tickets) are returned.
type Retriever interface {
	Search(ctx context.Context, query string, k int) ([]knowledge.Doc, error)
}
