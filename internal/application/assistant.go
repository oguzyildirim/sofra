package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

// DefaultMaxModelCalls is the most model calls one turn may use.
const DefaultMaxModelCalls = 8

// Request is one user turn.
type Request struct {
	UserID  string
	Message string
	History []HistoryMessage
	// ConfirmToken is sent by the client's confirm button. The model never
	// sees it.
	ConfirmToken string
}

// HistoryMessage is an earlier message in the conversation.
type HistoryMessage struct {
	Role Role
	Text string
}

// Deps are the Assistant's collaborators.
type Deps struct {
	Model         Model
	Clock         Clock
	Users         domain.Users
	Restaurants   domain.Restaurants
	Carts         domain.Carts
	Orders        domain.Orders
	Checkout      domain.Checkout
	Validator     *uispec.Validator
	MaxModelCalls int // 0 means DefaultMaxModelCalls
}

// Assistant runs one turn: it lets the model call tools, then builds and
// checks the response. The model proposes; this code decides.
type Assistant struct {
	model       Model
	clock       Clock
	users       domain.Users
	restaurants domain.Restaurants
	carts       domain.Carts
	orders      domain.Orders
	checkout    domain.Checkout
	validator   *uispec.Validator
	maxCalls    int
	tools       map[string]tool
	specs       []ToolSpec
}

// NewAssistant wires an Assistant. It reads the restaurants once to offer
// the model the cuisines that exist in the data.
func NewAssistant(ctx context.Context, d Deps) (*Assistant, error) {
	restaurants, err := d.Restaurants.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list restaurants: %w", err)
	}
	a := &Assistant{
		model:       d.Model,
		clock:       d.Clock,
		users:       d.Users,
		restaurants: d.Restaurants,
		carts:       d.Carts,
		orders:      d.Orders,
		checkout:    d.Checkout,
		validator:   d.Validator,
		maxCalls:    d.MaxModelCalls,
		tools:       map[string]tool{},
	}
	if a.maxCalls <= 0 {
		a.maxCalls = DefaultMaxModelCalls
	}
	tools, err := a.queryTools(domain.Cuisines(restaurants))
	if err != nil {
		return nil, err
	}
	for _, t := range tools {
		a.tools[t.spec.Name] = t
		a.specs = append(a.specs, t.spec)
	}
	a.specs = append(a.specs, respondSpec)
	return a, nil
}

// ToolSpecs returns the tools offered to the model.
func (a *Assistant) ToolSpecs() []ToolSpec { return append([]ToolSpec(nil), a.specs...) }

// turn is the state of one Handle call.
type turn struct {
	userID string
	tools  []string
	blocks map[string]uispec.Block
	quotes int
	docs   map[string]bool // KB documents retrieved in this turn
}

func newTurn(userID string) *turn {
	return &turn{userID: userID, tools: []string{}, blocks: map[string]uispec.Block{}, docs: map[string]bool{}}
}

// addBlock registers a block that respond may show by its ref.
func (t *turn) addBlock(ref string, b uispec.Block) string {
	t.blocks[ref] = b
	return ref
}

func (t *turn) nextQuote() int {
	t.quotes++
	return t.quotes
}

func (t *turn) intent() string {
	if len(t.tools) == 0 {
		return "chat"
	}
	return t.tools[len(t.tools)-1]
}

// Handle runs one turn. The response is always valid against the schema. An
// error is returned only when the context is cancelled or the user check
// fails for a reason other than "not found".
func (a *Assistant) Handle(ctx context.Context, req Request) (uispec.Response, error) {
	if _, err := a.users.Get(ctx, req.UserID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return uispec.Fallback(req.UserID, "unknown_user", "This user does not exist.", nil), nil
		}
		return uispec.Response{}, fmt.Errorf("check user: %w", err)
	}
	t := newTurn(req.UserID)
	msgs := make([]Message, 0, len(req.History)+1)
	for _, h := range req.History {
		msgs = append(msgs, Message{Role: h.Role, Text: h.Text})
	}
	msgs = append(msgs, Message{Role: RoleUser, Text: req.Message})

	for range a.maxCalls {
		mt, err := a.model.Next(ctx, ModelRequest{System: systemPrompt, Tools: a.specs, Messages: msgs})
		if err != nil {
			if ctx.Err() != nil {
				return uispec.Response{}, fmt.Errorf("model call: %w", ctx.Err())
			}
			return a.fallback(t, "model_error", "The assistant is not available right now. Nothing was done."), nil
		}
		switch mt.Stop {
		case StopRefusal:
			return a.fallback(t, "refused", "I can't help with this request. Nothing was done."), nil
		case StopMaxTokens:
			return a.fallback(t, "incomplete", "The answer was cut off. Nothing was done; please try again."), nil
		}
		if len(mt.ToolCalls) == 0 {
			text := strings.TrimSpace(mt.Text)
			if text == "" {
				return a.fallback(t, "empty_answer", "The assistant gave no answer. Nothing was done."), nil
			}
			return a.finish(t, a.build(t, respondInput{Markdown: text, Decision: uispec.Answered, Reason: "model answered without respond"})), nil
		}
		msgs = append(msgs, Message{Role: RoleAssistant, Text: mt.Text, ToolCalls: mt.ToolCalls, Raw: mt.Raw})
		results, final := a.runCalls(ctx, t, mt.ToolCalls)
		if final != nil {
			return a.finish(t, *final), nil
		}
		msgs = append(msgs, Message{Role: RoleUser, ToolResults: results})
	}
	return a.fallback(t, "loop_limit", "The assistant took too many steps. Nothing was done."), nil
}

// runCalls runs the tool calls of one model answer. It returns the final
// response when respond was called correctly.
func (a *Assistant) runCalls(ctx context.Context, t *turn, calls []ToolCall) ([]ToolResult, *uispec.Response) {
	results := make([]ToolResult, 0, len(calls))
	for _, c := range calls {
		if c.Name == respondSpec.Name {
			if len(calls) > 1 {
				results = append(results, errorResult(c.ID, "call respond alone, after you have the other tool results"))
				continue
			}
			in, err := parseRespond(c.Input)
			if err != nil {
				results = append(results, errorResult(c.ID, err.Error()))
				continue
			}
			r := a.build(t, in)
			return nil, &r
		}
		t.tools = append(t.tools, c.Name)
		results = append(results, a.runTool(ctx, t, c))
	}
	return results, nil
}

func (a *Assistant) runTool(ctx context.Context, t *turn, c ToolCall) ToolResult {
	tl, ok := a.tools[c.Name]
	if !ok {
		return errorResult(c.ID, fmt.Sprintf("unknown tool %q", c.Name))
	}
	env, err := tl.run(ctx, t, c.Input)
	if err != nil {
		var te toolError
		if errors.As(err, &te) {
			return errorResult(c.ID, te.msg)
		}
		return errorResult(c.ID, "the tool failed; do not retry it")
	}
	content, err := marshalCompact(env)
	if err != nil {
		return errorResult(c.ID, "the tool failed; do not retry it")
	}
	return ToolResult{CallID: c.ID, Content: content}
}

func errorResult(callID, msg string) ToolResult {
	return ToolResult{CallID: callID, Content: msg, IsError: true}
}

// build turns a respond call into a response. Data blocks come only from
// tool results of this turn; unknown refs and KB ids are dropped.
func (a *Assistant) build(t *turn, in respondInput) uispec.Response {
	blocks := []uispec.Block{uispec.NewText(in.Markdown)}
	for _, ref := range in.Show {
		if b, ok := t.blocks[ref]; ok {
			blocks = append(blocks, b)
		}
	}
	if len(in.Chips) > 0 {
		blocks = append(blocks, uispec.NewSuggestedActions(in.Chips))
	}
	docs := []string{}
	for _, id := range in.KBDocIDs {
		if t.docs[id] {
			docs = append(docs, id)
		}
	}
	decision, reason := in.Decision, in.Reason
	if decision == uispec.Answered && len(in.KBDocIDs) > 0 && len(docs) == 0 {
		decision, reason = uispec.Unknown, "cited documents were not retrieved in this turn"
	}
	return uispec.Response{
		Version: uispec.Version,
		Blocks:  blocks,
		Audit: uispec.Audit{
			UserID:      t.userID,
			Intent:      t.intent(),
			ToolsCalled: t.tools,
			Decision:    decision,
			Reason:      reason,
			KBDocIDs:    docs,
		},
	}
}

// finish is the last check: a response that fails the schema is replaced.
func (a *Assistant) finish(t *turn, r uispec.Response) uispec.Response {
	if err := a.validator.Validate(r); err != nil {
		return a.fallback(t, "invalid_response", "Something went wrong while building the answer. Nothing was done.")
	}
	return r
}

func (a *Assistant) fallback(t *turn, code, msg string) uispec.Response {
	r := uispec.Fallback(t.userID, code, msg, t.tools)
	r.Audit.Intent = t.intent()
	return r
}
