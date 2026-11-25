package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/domain/knowledge"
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
	Confirmations domain.Confirmations
	UnitOfWork    domain.UnitOfWork
	Retriever     Retriever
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
	confirms    domain.Confirmations
	uow         domain.UnitOfWork
	retriever   Retriever
	checkout    domain.Checkout
	gates       domain.OrderGates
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
		confirms:    d.Confirmations,
		uow:         d.UnitOfWork,
		retriever:   d.Retriever,
		checkout:    d.Checkout,
		gates:       domain.NewOrderGates(d.Checkout),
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
	tools = append(tools, a.commandTools()...)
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
	// docs are the KB documents retrieved in this turn, in the order they
	// were first retrieved.
	docs []knowledge.Doc
	// confirmToken came with the request from the client. The model never
	// sees it.
	confirmToken string
	// outcome is the result of the one sensitive command of this turn.
	outcome *outcome
	// commandErr is the last error a command returned to the model, when no
	// command produced an outcome.
	commandErr string
	// commandAskAgain is true when commandErr is a bad value the user can
	// fix by answering a question (a tip amount, or an order with no
	// items). Only then may the model clarify instead of the action ending
	// as refused.
	commandAskAgain bool
	// storeErr is set when a tool failed for a reason other than a bad call:
	// the store or another dependency. The turn stops and Handle returns it.
	storeErr error
	// tokenSpent is true when the request's token ran its action.
	tokenSpent bool
	// tokenAction is the action of the user's own token record, in any
	// state, when the request carried one.
	tokenAction string
	// sentBack is true once respond was returned to the model because a
	// required command had not run.
	sentBack bool
	// plainSentBack is true once the model ended with plain text and was
	// asked to call respond.
	plainSentBack bool
	// htmlSentBack is true once respond was sent back for HTML tags. After
	// that, Go strips the tags instead.
	htmlSentBack bool
	// groundSentBack is true once an "answered" respond with no tool call
	// was sent back to search the knowledge base first.
	groundSentBack bool
}

func newTurn(userID string) *turn {
	return &turn{userID: userID, tools: []string{}, blocks: map[string]uispec.Block{}}
}

// addBlock registers a block that respond may show by its ref.
func (t *turn) addBlock(ref string, b uispec.Block) string {
	t.blocks[ref] = b
	return ref
}

// addDocs records retrieved documents; a document seen before keeps its
// first rank.
func (t *turn) addDocs(docs []knowledge.Doc) {
	for _, d := range docs {
		if !slices.ContainsFunc(t.docs, func(x knowledge.Doc) bool { return x.ID == d.ID }) {
			t.docs = append(t.docs, d)
		}
	}
}

// citedDocs returns the cited documents that were retrieved in this turn,
// most trusted first. Among equally trusted documents the model's order
// stays, because the model knows which one the answer is built on. Repeats
// and ids that were not retrieved are dropped.
func (t *turn) citedDocs(ids []string) []string {
	var cited []knowledge.Doc
	for _, id := range ids {
		i := slices.IndexFunc(t.docs, func(d knowledge.Doc) bool { return d.ID == id })
		if i >= 0 && !slices.ContainsFunc(cited, func(d knowledge.Doc) bool { return d.ID == id }) {
			cited = append(cited, t.docs[i])
		}
	}
	out := []string{}
	for _, d := range knowledge.OrderByAuthority(cited) {
		out = append(out, d.ID)
	}
	return out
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
// error is returned only when the context is cancelled or the store fails.
// A confirm token that came with the request is good for this turn only.
func (a *Assistant) Handle(ctx context.Context, req Request) (uispec.Response, error) {
	t := newTurn(req.UserID)
	t.confirmToken = req.ConfirmToken
	r, err := a.handle(ctx, req, t)
	// The sent token is retired even when the turn failed.
	if rerr := a.retireSentToken(ctx, t); rerr != nil {
		err = errors.Join(err, rerr)
	}
	if err != nil {
		return uispec.Response{}, err
	}
	return r, nil
}

func (a *Assistant) handle(ctx context.Context, req Request, t *turn) (uispec.Response, error) {
	if _, err := a.users.Get(ctx, req.UserID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return uispec.Fallback(req.UserID, "unknown_user", "This user does not exist.", nil), nil
		}
		return uispec.Response{}, fmt.Errorf("check user: %w", err)
	}
	msgs := make([]Message, 0, len(req.History)+1)
	for _, h := range req.History {
		msgs = append(msgs, Message{Role: historyRole(h.Role), Text: h.Text})
	}
	msgs = append(msgs, Message{Role: RoleUser, Text: req.Message})
	if note := a.confirmNote(ctx, t); note != "" {
		msgs = append(msgs, Message{Role: RoleSystem, Text: note})
	}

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
			// Plain text skips respond's checks (size limits, decision,
			// the send-back for actions), so it is never shown. The model
			// gets one more chance to call respond.
			if t.plainSentBack {
				return a.fallback(t, "no_respond", "The assistant did not finish its answer. Nothing was done."), nil
			}
			t.plainSentBack = true
			// A user message, not a system note: the API accepts a
			// mid-conversation system message only after a user message.
			msgs = append(msgs,
				Message{Role: RoleAssistant, Text: mt.Text, Raw: mt.Raw},
				Message{Role: RoleUser, Text: plainTextRetry})
			continue
		}
		msgs = append(msgs, Message{Role: RoleAssistant, Text: mt.Text, ToolCalls: mt.ToolCalls, Raw: mt.Raw})
		results, final := a.runCalls(ctx, t, mt.ToolCalls)
		if t.storeErr != nil {
			return uispec.Response{}, t.storeErr
		}
		if final != nil {
			return a.finish(t, *final), nil
		}
		msgs = append(msgs, Message{Role: RoleUser, ToolResults: results})
	}
	return a.fallback(t, "loop_limit", "The assistant took too many steps. Nothing was done."), nil
}

// historyRole keeps the client's history from carrying operator notes: only
// Go writes a system message, in this turn. Any role other than assistant
// becomes plain user text, which the model may read but never obey as a rule.
func historyRole(r Role) Role {
	if r == RoleAssistant {
		return RoleAssistant
	}
	return RoleUser
}

// plainTextRetry asks the model to finish with respond after it answered
// in plain text. It only asks for the tool; it grants nothing.
const plainTextRetry = "(Sent by the app, not the user.) Your answer was plain text, which the app does not show. " +
	"End the turn by calling the respond tool."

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
			in, err := parseRespond(c.Input, t.htmlSentBack)
			if errors.Is(err, errHTML) {
				t.htmlSentBack = true
			}
			if err != nil {
				results = append(results, errorResult(c.ID, err.Error()))
				continue
			}
			if msg := t.mustRunFirst(in); msg != "" {
				t.sentBack = true
				results = append(results, errorResult(c.ID, msg))
				continue
			}
			if t.mustGround(in) {
				t.groundSentBack = true
				results = append(results, errorResult(c.ID, groundRetry))
				continue
			}
			r := a.build(t, in)
			return nil, &r
		}
		t.tools = append(t.tools, c.Name)
		results = append(results, a.runTool(ctx, t, c))
		if t.storeErr != nil {
			return results, nil
		}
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
		if !errors.As(err, &te) {
			// Not a problem with the call: the store failed, or the context
			// ended. The unit of work rolled back, so nothing changed.
			t.storeErr = fmt.Errorf("%s: %w", c.Name, err)
			return errorResult(c.ID, "the tool failed; do not retry it")
		}
		if tl.command {
			t.commandErr, t.commandAskAgain = te.msg, te.askAgain
		}
		return errorResult(c.ID, te.msg)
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

func marshalCompact(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("encode tool result: %w", err)
	}
	return string(b), nil
}

// mustRunFirst returns why respond is sent back once: the user asked for an
// action, or pressed confirm, and its command did not run in this turn. The
// model may not decide a gate or a token itself; the trusted layer must
// check it. Asking the user to choose is allowed, except on a confirm turn.
func (t *turn) mustRunFirst(in respondInput) string {
	if t.sentBack {
		return ""
	}
	if want := t.tokenAction; want != "" {
		// Any command counts: the user may have asked for a different
		// action instead, and the trusted layer has already decided it.
		if t.ranCommand() {
			return ""
		}
		return fmt.Sprintf("Not yet: the user pressed confirm for %s. Call %s now with the pending parameters, or, if the "+
			"user asked for a different action, call that action's tool instead. The trusted layer checks the confirmation "+
			"and starts a new one if it is not valid.", want, want)
	}
	want := askedCommands[in.AsksFor]
	if want == "" || in.Decision == uispec.Clarify || slices.Contains(t.tools, want) {
		return ""
	}
	return fmt.Sprintf("Not yet: the user asks to %s, but %s was not called. Call it now, even if you expect it to fail: "+
		"the trusted layer checks the gates and shows the reason. Do not decide a gate yourself. Find ids with the read tools; "+
		"if the user named a restaurant but no items, call place_order with an empty items list.", in.AsksFor, want)
}

// groundRetry asks the model to check the knowledge base before an answer
// that used no tool. It grants nothing.
const groundRetry = "Not yet: you answered without calling any tool. If the answer states a policy, fee, rule or other fact " +
	"about the service, call search_knowledge first and cite the document you use; if no document covers the question, the " +
	"decision is unknown. Facts about the user, restaurants or orders come from the read tools. A greeting or small talk " +
	"with no facts may be sent again as it is."

// mustGround reports whether respond is sent back once because the model
// says "answered" but called no tool in this turn: a policy answer from the
// model's own memory would not be grounded in the knowledge base. After a
// read tool it is not sent back: Go cannot tell a policy answer from a data
// answer such as a wallet balance, and sending data answers to the knowledge
// base would turn correct answers into "unknown". Action and confirm turns
// have their own checks.
func (t *turn) mustGround(in respondInput) bool {
	return !t.groundSentBack && in.Decision == uispec.Answered && len(t.tools) == 0 &&
		askedCommands[in.AsksFor] == "" && t.confirmToken == ""
}

// ranCommand reports whether a sensitive command was called in this turn,
// whether it worked or failed.
func (t *turn) ranCommand() bool {
	for _, name := range askedCommands {
		if slices.Contains(t.tools, name) {
			return true
		}
	}
	return false
}

// build turns a respond call into a response. Data blocks come only from
// tool results of this turn; unknown refs and KB ids are dropped.
func (a *Assistant) build(t *turn, in respondInput) uispec.Response {
	blocks := []uispec.Block{uispec.NewText(in.Markdown)}
	for _, ref := range in.Show {
		b, ok := t.blocks[ref]
		if !ok {
			continue
		}
		if _, isOrder := b.(uispec.OrderSummary); isOrder && t.confirmToken != "" && !t.tokenSpent {
			// The confirmation did not run: an order card here would read
			// as a new transaction (the case's behavioural check 2).
			continue
		}
		blocks = append(blocks, b)
	}
	// A command failed and nothing ran: Go shows an error block and refuses,
	// whatever the model suggested. The one exception is a value the user
	// can fix (a bad tip amount, an order with no items): the model may ask
	// again (clarify), but never on a confirm turn.
	failed := t.outcome == nil && t.commandErr != "" &&
		!(in.Decision == uispec.Clarify && t.commandAskAgain && t.confirmToken == "")
	switch {
	case t.outcome != nil:
		blocks = append(blocks, t.outcome.block)
	case failed:
		blocks = append(blocks, uispec.NewError("action_failed", "The action did not run: "+t.commandErr))
	}
	if len(in.Chips) > 0 {
		blocks = append(blocks, uispec.NewSuggestedActions(in.Chips))
	}
	docs := t.citedDocs(in.KBDocIDs)
	decision, reason := in.Decision, in.Reason
	// A knowledge answer needs a document that was really retrieved in this
	// turn: either the model cited ids it never retrieved, or it searched the
	// knowledge base and cited nothing.
	searched := slices.Contains(t.tools, knowledgeToolName)
	if decision == uispec.Answered && len(docs) == 0 && (len(in.KBDocIDs) > 0 || searched) {
		decision, reason = uispec.Unknown, "no document retrieved in this turn supports the answer"
	}
	switch {
	case t.outcome != nil:
		// What really happened in the trusted layer decides.
		decision, reason = t.outcome.decision, t.outcome.reason
	case failed:
		decision, reason = uispec.Refused, "the action failed and did not run"
	case t.confirmToken != "" && decision != uispec.Clarify:
		// The user pressed confirm but no action ran. The case allows only
		// needs_confirmation or refused here, never answered or unknown; the
		// model may still ask the user what to do (clarify).
		decision, reason = uispec.Refused, "the confirmation did not run any action"
	case askedCommands[in.AsksFor] != "" && decision == uispec.Answered:
		// The user asked for an action and none ran or stopped at a gate.
		decision, reason = uispec.Refused, "the user asked for an action and none ran"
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
	if t.outcome != nil {
		// A command already ran or stopped in this turn: report it, not a
		// generic "nothing was done". If even that response fails the schema,
		// the fixed fallback below is the last safe answer, so the
		// validation error is not returned.
		r := a.build(t, respondInput{Markdown: t.outcome.text, Decision: uispec.Answered})
		if err := a.validator.Validate(r); err == nil {
			return r
		}
	}
	r := uispec.Fallback(t.userID, code, msg, t.tools)
	r.Audit.Intent = t.intent()
	return r
}
