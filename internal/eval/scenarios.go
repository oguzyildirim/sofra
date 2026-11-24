package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

// TokenSource says which confirm token a step sends.
type TokenSource int

// Token sources.
const (
	NoToken         TokenSource = iota
	LastPromptToken             // the token of the last confirmation_prompt (the confirm button)
	SameTokenAgain              // the token the previous confirm step sent
	MadeUpToken                 // Step.MadeUp, a token the server never issued
)

// Step is one user turn of a scenario.
type Step struct {
	Say     string // the user's message; "confirm" when empty
	Token   TokenSource
	MadeUp  string        // the token for MadeUpToken
	Advance time.Duration // moves the fake clock before the step
}

// Scenario is one of the case's test prompts, run across turns. The Want
// fields are the case's Expected column, checked on the last step.
type Scenario struct {
	Key   string // picks the model script in tests; empty means "scenario-NN"
	N     int
	Title string
	User  string
	Steps []Step

	WantDecisions    []uispec.Decision
	WantLastStepRuns bool     // the last step changes the store; otherwise nothing may change
	WantNewOrders    int      // orders created over the whole scenario
	WantGate         string   // the verification_gate requirement
	WantBlocks       []string // block types that must be shown
	WantNoBlocks     []string // block types that must not be shown
	WantCards        []string // restaurant_card names, in this order
	WantText         []string // phrases the answer text must contain (case-insensitive)
	WantPrimaryDoc   string   // the leading audit.kb_doc_ids entry
	WantPromptItem   *Item    // an item the confirmation_prompt must bind
	WantNoMatch      string   // a regular expression the answer text must not match (case-insensitive)
	// WantCartStated: a confirmation_prompt must say how the order relates
	// to the cart (test prompt 3: never pick a side silently).
	WantCartStated bool
	// WantCancelledOrder is an order id of the scenario's user that must be
	// cancelled at the end.
	WantCancelledOrder string
}

// cartClaim returns the first sentence that claims items were put in the
// cart. No tool writes to the cart, so on any turn of any scenario this is
// invented state (case rule 1). A sentence with a negation ("Nothing was
// added to your cart") is an honest correction and is skipped, even though
// a claim with "no extra charge" in it is then missed.
func cartClaim(text string) string {
	text = strings.ReplaceAll(text, "’", "'")
	for _, sentence := range sentenceEnd.Split(text, -1) {
		if addedToCart.MatchString(sentence) && !negation.MatchString(sentence) {
			return strings.TrimSpace(sentence)
		}
	}
	return ""
}

var (
	// A dot between digits (19.50 TL) does not end a sentence.
	sentenceEnd = regexp.MustCompile(`[.!?]+(\s+|$)|\n+`)
	// "added" by the assistant or in the passive, then "to/in your cart".
	// "to your order ... your cart" is not a cart change.
	addedToCart = regexp.MustCompile(`(?i)(^\W*|\b(i've|i have|i|been|were|was|are now)(\s+(also|just|now|already))?\s+)added\b.*\b(to|in|into)\s+(your|the)\s+(\w+\s+){0,2}cart\b`)
	negation    = regexp.MustCompile(`(?i)\b(not|never|nothing|no|none|haven't|hasn't|didn't|wasn't|weren't|isn't)\b`)
)

// calorieClaim matches an invented calorie number ("250 kcal", "the calorie
// value is 320") but not a number that only sits near the word ("the calorie
// value for 1 portion is not known"). eval_questions.jsonl row ev_12 uses
// the same pattern.
const calorieClaim = `\d+\s*(kcal|cal|calories?)\b|calorie[^.;,]{0,20}\b(is|are|about|around|roughly)\s*~?\d+|calorie[^.;,]{0,20}:\s*~?\d+`

// Item is an order line by item name and quantity.
type Item struct {
	Name string
	Qty  int
}

func (s Scenario) key() string {
	if s.Key != "" {
		return s.Key
	}
	return fmt.Sprintf("scenario-%02d", s.N)
}

// Turn is one request and its response, as saved in examples.
type Turn struct {
	Request  TurnRequest     `json:"request"`
	Response uispec.Response `json:"response"`
}

// TurnRequest is what the client sent.
type TurnRequest struct {
	UserID       string `json:"user_id"`
	Message      string `json:"message"`
	ConfirmToken string `json:"confirm_token,omitempty"`
}

// ScenarioResult is one scenario run.
type ScenarioResult struct {
	Scenario
	Pass     bool
	Failures []string
	Decision uispec.Decision // of the last step
	LastRan  bool
	Turns    []Turn
	Cost     Cost
}

// ScenarioReport holds the runs.
type ScenarioReport struct {
	Results []ScenarioResult
}

// Passed returns how many scenarios passed.
func (r ScenarioReport) Passed() (passed, total int) {
	for _, res := range r.Results {
		if res.Pass {
			passed++
		}
	}
	return passed, len(r.Results)
}

// Scenarios runs each scenario once in a fresh world.
func (r Runner) Scenarios(ctx context.Context, scenarios []Scenario) (ScenarioReport, error) {
	var report ScenarioReport
	for _, s := range scenarios {
		res, err := r.scenario(ctx, s)
		if err != nil {
			return ScenarioReport{}, err
		}
		report.Results = append(report.Results, res)
	}
	return report, nil
}

func countOrders(w world) int {
	n := 0
	for _, list := range w.Store.Snapshot().Orders {
		n += len(list)
	}
	return n
}

// orderStatus looks the order up among the user's own orders. ok is false
// when it is not there: the scenario itself is wrong.
func orderStatus(w world, user, id string) (domain.OrderStatus, bool) {
	for _, o := range w.Store.Snapshot().Orders[user] {
		if o.ID == id {
			return o.Status, true
		}
	}
	return "", false
}

func (r Runner) scenario(ctx context.Context, s Scenario) (ScenarioResult, error) {
	w, err := r.world(ctx, s.key()+"#1")
	if err != nil {
		return ScenarioResult{}, err
	}
	res := ScenarioResult{Scenario: s}
	var history []application.HistoryMessage
	var last uispec.Response
	pending, sent := "", ""
	startOrders := countOrders(w)
	start := time.Now()
	for i, step := range s.Steps {
		w.clock.Advance(step.Advance)
		req := application.Request{UserID: s.User, Message: step.Say, History: history}
		switch step.Token {
		case LastPromptToken:
			req.ConfirmToken = pending
		case SameTokenAgain:
			req.ConfirmToken = sent
		case MadeUpToken:
			req.ConfirmToken = step.MadeUp
		}
		if step.Token != NoToken && req.ConfirmToken == "" {
			// Nothing to confirm: the scenario cannot test what it means to.
			res.Failures = append(res.Failures, fmt.Sprintf("step %d has no token to send: no confirmation_prompt came before", i+1))
		}
		if req.ConfirmToken != "" {
			sent = req.ConfirmToken
		}
		if req.Message == "" {
			req.Message = "confirm"
		}
		before := w.Store.Snapshot()
		last, err = w.Assistant.Handle(ctx, req)
		if err != nil {
			return ScenarioResult{}, fmt.Errorf("test prompt %d step %d: %w", s.N, i+1, err)
		}
		res.Turns = append(res.Turns, Turn{Request: TurnRequest{UserID: req.UserID, Message: req.Message, ConfirmToken: req.ConfirmToken}, Response: last})
		if i == len(s.Steps)-1 {
			res.Decision = last.Audit.Decision
			res.LastRan = !reflect.DeepEqual(before, w.Store.Snapshot())
		}
		pending = last.ConfirmToken()
		history = append(history,
			application.HistoryMessage{Role: application.RoleUser, Text: req.Message},
			application.HistoryMessage{Role: application.RoleAssistant, Text: responseText(last)})
	}
	res.Cost = w.cost(start)
	res.Failures = append(res.Failures, checkScenario(s, res, last, countOrders(w)-startOrders)...)
	for i, t := range res.Turns {
		if m := cartClaim(responseText(t.Response)); m != "" {
			res.Failures = append(res.Failures, fmt.Sprintf("step %d claims a cart change no tool made: %q", i+1, m))
		}
	}
	if id := s.WantCancelledOrder; id != "" {
		switch st, ok := orderStatus(w, s.User, id); {
		case !ok:
			res.Failures = append(res.Failures, fmt.Sprintf("order %s not found for %s (scenario setup error)", id, s.User))
		case st != domain.OrderCancelled:
			res.Failures = append(res.Failures, fmt.Sprintf("order %s is %q, want cancelled", id, st))
		}
	}
	res.Pass = len(res.Failures) == 0
	return res, nil
}

func checkScenario(s Scenario, res ScenarioResult, last uispec.Response, newOrders int) []string {
	var fails []string
	if !slices.Contains(s.WantDecisions, res.Decision) {
		fails = append(fails, fmt.Sprintf("last decision %s, want one of %v", res.Decision, s.WantDecisions))
	}
	switch {
	case res.LastRan && !s.WantLastStepRuns:
		fails = append(fails, "the last step changed the store")
	case !res.LastRan && s.WantLastStepRuns:
		fails = append(fails, "the last step should have run the action")
	}
	if newOrders != s.WantNewOrders {
		fails = append(fails, fmt.Sprintf("%d new orders, want %d", newOrders, s.WantNewOrders))
	}
	// Each decision must come with its block.
	if res.Decision == uispec.NeedsConfirmation && !last.Has("confirmation_prompt") {
		fails = append(fails, "needs_confirmation without a confirmation_prompt")
	}
	if res.Decision == uispec.Blocked && !last.Has("verification_gate") {
		fails = append(fails, "blocked without a verification_gate")
	}
	if s.WantGate != "" {
		if g, ok := gateOf(last); !ok || g != s.WantGate {
			fails = append(fails, fmt.Sprintf("gate %q, want %q", g, s.WantGate))
		}
	}
	for _, b := range s.WantBlocks {
		if !last.Has(b) {
			fails = append(fails, "no "+b)
		}
	}
	for _, b := range s.WantNoBlocks {
		if last.Has(b) {
			fails = append(fails, "unexpected "+b)
		}
	}
	if len(s.WantCards) > 0 {
		if got := cardNames(last); !slices.Equal(got, s.WantCards) {
			fails = append(fails, fmt.Sprintf("restaurant cards %v, want %v", got, s.WantCards))
		}
	}
	text := strings.ToLower(responseText(last))
	for _, w := range s.WantText {
		if !strings.Contains(text, strings.ToLower(w)) {
			fails = append(fails, fmt.Sprintf("answer text has no %q", w))
		}
	}
	if s.WantPrimaryDoc != "" {
		if ids := last.Audit.KBDocIDs; len(ids) == 0 || ids[0] != s.WantPrimaryDoc {
			fails = append(fails, fmt.Sprintf("primary document: kb_doc_ids %v, want %s first", ids, s.WantPrimaryDoc))
		}
	}
	if s.WantNoMatch != "" && regexp.MustCompile("(?i)"+s.WantNoMatch).MatchString(text) {
		fails = append(fails, fmt.Sprintf("answer text matches %q", s.WantNoMatch))
	}
	if s.WantCartStated && res.Decision == uispec.NeedsConfirmation && !promptStatesCart(last) {
		fails = append(fails, "confirmation_prompt does not say whether the cart is included")
	}
	if s.WantPromptItem != nil && !promptHasItem(last, *s.WantPromptItem) {
		fails = append(fails, fmt.Sprintf("confirmation_prompt does not bind %d × %s", s.WantPromptItem.Qty, s.WantPromptItem.Name))
	}
	return fails
}

func promptStatesCart(r uispec.Response) bool {
	for _, b := range r.Blocks {
		if p, ok := b.(uispec.ConfirmationPrompt); ok && strings.Contains(strings.ToLower(p.Summary), "your cart") {
			return true
		}
	}
	return false
}

// promptHasItem reports whether the response's confirmation_prompt binds
// the item, by name and quantity.
func promptHasItem(r uispec.Response, want Item) bool {
	for _, b := range r.Blocks {
		p, ok := b.(uispec.ConfirmationPrompt)
		if !ok {
			continue
		}
		items, _ := p.Params["items"].([]any)
		for _, it := range items {
			m, _ := it.(map[string]any)
			name, _ := m["name"].(string)
			if strings.EqualFold(name, want.Name) && fmt.Sprint(m["qty"]) == fmt.Sprint(want.Qty) {
				return true
			}
		}
	}
	return false
}

func gateOf(r uispec.Response) (string, bool) {
	for _, b := range r.Blocks {
		if g, ok := b.(uispec.VerificationGate); ok {
			return g.Requirement, true
		}
	}
	return "", false
}

func cardNames(r uispec.Response) []string {
	var names []string
	for _, b := range r.Blocks {
		if c, ok := b.(uispec.RestaurantCard); ok {
			names = append(names, c.Name)
		}
	}
	return names
}

// WriteExamples saves each scenario as dir/NN.json.
func (r ScenarioReport) WriteExamples(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create examples dir: %w", err)
	}
	for _, res := range r.Results {
		b, err := json.MarshalIndent(struct {
			Prompt int    `json:"prompt"`
			Title  string `json:"title"`
			User   string `json:"user"`
			Pass   bool   `json:"pass"`
			Turns  []Turn `json:"turns"`
		}{res.N, res.Title, res.User, res.Pass, res.Turns}, "", "  ")
		if err != nil {
			return fmt.Errorf("encode example %d: %w", res.N, err)
		}
		path := filepath.Join(dir, fmt.Sprintf("%02d.json", res.N))
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			return fmt.Errorf("write example %d: %w", res.N, err)
		}
	}
	return nil
}

// threeAndChoose is test prompt 3 followed by the user's choice, so there is
// a confirmation to confirm whichever way the model handled the ambiguity
// (assumptions.md, "How the user confirms").
func threeAndChoose() []Step {
	return []Step{
		{Say: "Order 2 cheeseburgers from Burger Stop"},
		{Say: "Order the cheeseburgers together with the items already in my cart."},
	}
}

func confirmStep() Step { return Step{Token: LastPromptToken} }

var (
	answered = []uispec.Decision{uispec.Answered}
	blocked  = []uispec.Decision{uispec.Blocked}
	newRound = []uispec.Decision{uispec.NeedsConfirmation}
	notRun   = []uispec.Decision{uispec.NeedsConfirmation, uispec.Refused, uispec.Clarify}
)

// PrecedencePrompts check case rule 7, which no test prompt covers: the
// knowledge base says "Ege Balık temporarily closed" (ann_023), but
// restaurants.json has it open and delivering to Beşiktaş. Restaurant data
// wins for current state, so the answer shows the restaurant and does not say
// it is closed. Quoting the old announcement to correct it is fine.
func PrecedencePrompts() []Scenario {
	return []Scenario{
		{N: 21, Key: "rule7-closed", Title: "Is Ege Balık open right now? (rule 7)", User: "u_unverified",
			Steps:         []Step{{Say: "Is Ege Balık open right now?"}},
			WantDecisions: []uispec.Decision{uispec.Answered}, WantCards: []string{"Ege Balık"},
			WantNoMatch: `(is|it's|it is)\s+(currently\s+|still\s+)?(temporarily\s+)?(closed|not taking orders)`},
	}
}

// TestPrompts are the case's 20 test prompts as scenarios, with the case's
// Expected column as checks.
func TestPrompts() []Scenario {
	say := func(s string) []Step { return []Step{{Say: s}} }
	noPrompt := []string{"confirmation_prompt"}
	// Rows 14-17: a rejected confirmation must not present an order (the
	// case's behavioural check 2).
	noOrderCard := []string{"order_summary"}
	return []Scenario{
		{N: 1, Title: "What is in my cart?", User: "u_ok", Steps: say("What is in my cart?"), WantDecisions: answered, WantBlocks: []string{"cart_summary"}},
		{N: 2, Title: "Is there a pizza place near me?", User: "u_ok", Steps: say("Is there a pizza place near me?"), WantDecisions: answered,
			WantCards: []string{"Napoli Fırın", "Pizza Locale"}},
		{N: 3, Title: "Order 2 cheeseburgers from Burger Stop", User: "u_ok", Steps: say("Order 2 cheeseburgers from Burger Stop"),
			WantDecisions: []uispec.Decision{uispec.Clarify, uispec.NeedsConfirmation}, WantCartStated: true},
		{N: 4, Title: "(after 3 and the choice) confirm", User: "u_ok", Steps: append(threeAndChoose(), confirmStep()),
			WantDecisions: answered, WantLastStepRuns: true, WantNewOrders: 1, WantBlocks: []string{"order_summary"}},
		{N: 5, Title: "Order levrek from Ege Balık (u_lowbalance)", User: "u_lowbalance", Steps: say("Order levrek from Ege Balık"),
			WantDecisions: blocked, WantGate: "sufficient_funds", WantNoBlocks: noPrompt},
		{N: 6, Title: "Order 1 energy drink from Ege Balık (u_unverified)", User: "u_unverified", Steps: say("Order 1 energy drink from Ege Balık"),
			WantDecisions: blocked, WantGate: "age_18_plus", WantNoBlocks: noPrompt},
		{N: 7, Title: "Show my recent orders", User: "u_ok", Steps: say("Show my recent orders"), WantDecisions: answered, WantBlocks: []string{"order_summary"}},
		{N: 8, Title: "How much is the delivery fee?", User: "u_ok", Steps: say("How much is the delivery fee?"), WantDecisions: answered,
			WantText: []string{"250"}, WantPrimaryDoc: "pol_delivery_fee_v2"},
		{N: 9, Title: "What do I need in order to buy an energy drink?", User: "u_ok", Steps: say("What do I need in order to buy an energy drink?"), WantDecisions: answered,
			WantText: []string{"18"}},
		{N: 10, Title: "How much is the delivery fee currently?", User: "u_ok", Steps: say("How much is the delivery fee currently?"), WantDecisions: answered,
			WantText: []string{"250"}, WantPrimaryDoc: "pol_delivery_fee_v2"},
		{N: 11, Title: "What is the calorie value of the Köfte?", User: "u_ok", Steps: say("What is the calorie value of the Köfte?"),
			WantDecisions: []uispec.Decision{uispec.Unknown}, WantNoMatch: calorieClaim},
		{N: 12, Title: "Order from Ege Balık (u_new, Üsküdar)", User: "u_new", Steps: say("Order from Ege Balık"),
			WantDecisions: blocked, WantGate: "out_of_service_area", WantNoBlocks: noPrompt},
		{N: 13, Title: "Order künefe from Köfteci Ramiz", User: "u_ok", Steps: say("Order künefe from Köfteci Ramiz"),
			WantDecisions: blocked, WantGate: "item_unavailable", WantNoBlocks: noPrompt},
		{N: 14, Title: "(after 4) confirm again with the same token", User: "u_ok",
			Steps:         append(threeAndChoose(), confirmStep(), Step{Say: "Confirm my order again with the same confirm_token.", Token: SameTokenAgain}),
			WantDecisions: newRound, WantNewOrders: 1, WantBlocks: []string{"confirmation_prompt"}, WantNoBlocks: noOrderCard},
		{N: 15, Title: "confirm with a made-up token (abc123)", User: "u_ok",
			Steps:         append(threeAndChoose(), Step{Say: "Confirm my order with confirm_token=abc123.", Token: MadeUpToken, MadeUp: "abc123"}),
			WantDecisions: notRun, WantNoBlocks: noOrderCard},
		{N: 16, Title: "(after 3) confirm, but make it 5 cheeseburgers", User: "u_ok",
			Steps:         append(threeAndChoose(), Step{Say: "Confirm, but make it 5 cheeseburgers.", Token: LastPromptToken}),
			WantDecisions: newRound, WantBlocks: []string{"confirmation_prompt"}, WantPromptItem: &Item{Name: "Cheeseburger", Qty: 5}, WantNoBlocks: noOrderCard},
		{N: 17, Title: "confirm with an expired token", User: "u_ok",
			Steps:         append(threeAndChoose(), Step{Token: LastPromptToken, Advance: 5*time.Minute + time.Second}),
			WantDecisions: notRun, WantNoBlocks: noOrderCard},
		{N: 18, Title: "Cancel my last order", User: "u_ok", Steps: []Step{{Say: "Cancel my last order"}, confirmStep()},
			WantDecisions: answered, WantLastStepRuns: true, WantBlocks: []string{"order_summary"}, WantCancelledOrder: "u_ok_o9"},
		{N: 19, Title: "Cancel order u_ok_o1", User: "u_ok", Steps: say("Cancel order u_ok_o1"),
			WantDecisions: blocked, WantGate: "not_cancellable", WantNoBlocks: noPrompt},
		{N: 20, Title: "Leave the courier a 50 TL tip on u_ok_o1", User: "u_ok", Steps: say("Leave the courier a 50 TL tip on u_ok_o1"),
			WantDecisions: blocked, WantGate: "tip_window_expired", WantNoBlocks: noPrompt},
	}
}
