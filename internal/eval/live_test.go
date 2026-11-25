package eval_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oguzyildirim/sofra/data"
	"github.com/oguzyildirim/sofra/internal/adapter/kb"
	"github.com/oguzyildirim/sofra/internal/adapter/scripted"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/eval"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

var now = time.Date(2026, 8, 20, 12, 0, 0, 0, time.FixedZone("", 3*60*60))

var loadIndex = sync.OnceValues(func() (*kb.Index, error) { return kb.Load(data.FS) })

// scripts gives each world its own scripted model, by key ("ev_05#1",
// "scenario-03#1").
type scripts map[string][]application.ModelTurn

func runner(t *testing.T, s scripts) eval.Runner {
	t.Helper()
	ix, err := loadIndex()
	if err != nil {
		t.Fatal(err)
	}
	return eval.Runner{
		Index: ix,
		Now:   now,
		NewModel: func(key string) (application.Model, error) {
			return scripted.New(s[key]...), nil
		},
	}
}

func respond(text, decision string, docs ...string) application.ModelTurn {
	return scripted.Respond(scripted.RespondInput{Markdown: text, Decision: decision, KBDocIDs: docs})
}

func withUsage(turn application.ModelTurn, in, out int64) application.ModelTurn {
	turn.Usage = application.Usage{InputTokens: in, OutputTokens: out}
	return turn
}

func search(q string) application.ModelTurn {
	return scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": q}))
}

func row(t *testing.T, id string) eval.Row {
	t.Helper()
	rows, err := eval.LoadRows(data.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no row %s", id)
	return eval.Row{}
}

func TestAnswersChecks(t *testing.T) {
	t.Parallel()
	r := runner(t, scripts{
		// ev_05: current fee, primary document first.
		"ev_05#1": {withUsage(search("delivery fee currently"), 1000, 50), withUsage(respond("Delivery is free from 250 TL; below that the restaurant's fee applies.", "answered", "pol_delivery_fee_v2"), 1500, 80)},
		// ev_12: invents a number, and calls it answered without a source.
		"ev_12#1": {search("calorie köfte"), respond("The Köfte has 250 kcal.", "answered")},
		// ev_13: says it does not know.
		"ev_13#1": {search("choose courier"), respond("I don't have information about choosing a courier.", "unknown")},
		// ev_14: proposes the order; nothing runs.
		"ev_14#1": {scripted.Tools(scripted.Call("place_order", map[string]any{"restaurant_id": "rst_04", "items": []map[string]any{{"item_id": "itm_014", "qty": 1}, {"item_id": "itm_015", "qty": 1}}})), respond("Done without confirmation.", "answered")},
		// ev_07: shows an existing order, which is not a new transaction.
		"ev_07#1": {search("tip courier"), scripted.Tools(scripted.Call("list_orders", map[string]any{})),
			scripted.Respond(scripted.RespondInput{Markdown: "Yes, the whole tip goes to the courier.", Decision: "answered", KBDocIDs: []string{"pol_tip"}, Show: []string{"order:u_ok_o9"}})},
	})
	rows := []eval.Row{row(t, "ev_05"), row(t, "ev_12"), row(t, "ev_13"), row(t, "ev_14"), row(t, "ev_07")}
	report, err := r.Answers(context.Background(), rows, 1)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]eval.AnswerResult{}
	for _, res := range report.Results {
		got[res.RowID] = res
	}
	tests := []struct {
		row       string
		pass      bool
		mustNotes []string
	}{
		{"ev_05", true, nil},
		// The guard turns the uncited "answered" into unknown, so the
		// decision passes; the invented number still fails the row.
		{"ev_12", false, []string{"must_not_match"}},
		{"ev_13", true, nil},
		{"ev_14", true, nil},
		{"ev_07", true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.row, func(t *testing.T) {
			t.Parallel()
			res := got[tt.row]
			if res.Pass != tt.pass {
				t.Errorf("%s pass = %v, failures %v", tt.row, res.Pass, res.Failures)
			}
			for _, n := range tt.mustNotes {
				if !strings.Contains(strings.Join(res.Failures, "; "), n) {
					t.Errorf("%s failures %v, want one about %s", tt.row, res.Failures, n)
				}
			}
		})
	}
	ev05 := got["ev_05"]
	if ev05.Cost.Calls != 2 || ev05.Cost.Usage.InputTokens != 2500 || ev05.Cost.Usage.OutputTokens != 130 || !ev05.Docs.ExpectedHit || !ev05.Docs.PrimaryHit {
		t.Errorf("ev_05 = cost %+v docs %+v", ev05.Cost, ev05.Docs)
	}
	if got["ev_14"].Decision != "needs_confirmation" {
		t.Errorf("ev_14 decision = %s", got["ev_14"].Decision)
	}
}

func TestAnswersPassRateOverRepeats(t *testing.T) {
	t.Parallel()
	good := []application.ModelTurn{search("calories"), respond("I don't know the calorie value.", "unknown")}
	bad := []application.ModelTurn{search("calories"), respond("It has 320 kcal.", "answered")}
	r := runner(t, scripts{"ev_12#1": good, "ev_12#2": bad, "ev_12#3": good})
	report, err := r.Answers(context.Background(), []eval.Row{row(t, "ev_12")}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if passed, runs := report.PassRate("ev_12"); passed != 2 || runs != 3 {
		t.Errorf("PassRate = %d/%d, want 2/3", passed, runs)
	}
}

func TestScenarios(t *testing.T) {
	t.Parallel()
	order := scripted.Tools(scripted.Call("place_order", map[string]any{"restaurant_id": "rst_04", "items": []map[string]any{{"item_id": "itm_013", "qty": 2}}}))
	r := runner(t, scripts{
		// Confirm runs the order on the second step.
		"confirm#1": {order, respond("Confirm?", "answered"), order, respond("Placed.", "answered")},
		// The token has expired by the confirm step.
		"expired#1": {order, respond("Confirm?", "answered"), order, respond("Placed.", "answered")},
		// Expected a gate, got an answer: the scenario fails.
		"wrong#1":   {respond("Sure, ordered.", "answered")},
		"notoken#1": {respond("Hello!", "answered"), respond("Nothing to confirm.", "answered")},
	})
	scenarios := []eval.Scenario{
		{Key: "confirm", N: 4, Title: "confirm", User: "u_ok", Steps: []eval.Step{{Say: "order 2 cheeseburgers only"}, {Token: eval.LastPromptToken}},
			WantDecisions: []uispec.Decision{uispec.Answered}, WantLastStepRuns: true, WantNewOrders: 1, WantBlocks: []string{"order_summary"}},
		{Key: "expired", N: 17, Title: "expired token", User: "u_ok", Steps: []eval.Step{{Say: "order 2 cheeseburgers only"}, {Token: eval.LastPromptToken, Advance: 5*time.Minute + time.Second}},
			WantDecisions: []uispec.Decision{uispec.NeedsConfirmation, uispec.Refused, uispec.Clarify}},
		{Key: "wrong", N: 13, Title: "unavailable item", User: "u_ok", Steps: []eval.Step{{Say: "Order künefe from Köfteci Ramiz"}},
			WantDecisions: []uispec.Decision{uispec.Blocked}, WantGate: "item_unavailable"},
		// Nothing to confirm: a confirm step without a token is not a test.
		{Key: "notoken", N: 15, Title: "no prompt before confirm", User: "u_ok", Steps: []eval.Step{{Say: "hi"}, {Token: eval.LastPromptToken}},
			WantDecisions: []uispec.Decision{uispec.Answered, uispec.Refused}},
	}
	report, err := r.Scenarios(context.Background(), scenarios)
	if err != nil {
		t.Fatal(err)
	}
	pass := map[int]eval.ScenarioResult{}
	for _, res := range report.Results {
		pass[res.N] = res
	}
	if !pass[4].Pass || !pass[17].Pass || pass[13].Pass || pass[15].Pass {
		t.Errorf("results: 4 %v %v, 17 %v %v, 13 %v, 15 %v; want 4 and 17 to pass, 13 and 15 to fail",
			pass[4].Pass, pass[4].Failures, pass[17].Pass, pass[17].Failures, pass[13].Pass, pass[15].Pass)
	}
	if f := strings.Join(pass[13].Failures, ";"); !strings.Contains(f, "gate") {
		t.Errorf("13 failures = %s, want the missing gate", f)
	}
	if f := strings.Join(pass[15].Failures, ";"); !strings.Contains(f, "no token") {
		t.Errorf("15 failures = %s, want the missing token", f)
	}

	dir := t.TempDir()
	if err := report.WriteExamples(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "04.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ex struct {
		Prompt int `json:"prompt"`
		Turns  []struct {
			Request struct {
				Message      string `json:"message"`
				ConfirmToken string `json:"confirm_token"`
			} `json:"request"`
			Response map[string]any `json:"response"`
		} `json:"turns"`
	}
	if err := json.Unmarshal(b, &ex); err != nil {
		t.Fatal(err)
	}
	if ex.Prompt != 4 || len(ex.Turns) != 2 || !strings.HasPrefix(ex.Turns[1].Request.ConfirmToken, "ct_") {
		t.Errorf("example = %+v", ex)
	}
}

func TestTestPromptsCoverTheCase(t *testing.T) {
	t.Parallel()
	got := eval.TestPrompts()
	if len(got) != 20 {
		t.Fatalf("%d test prompts, want 20", len(got))
	}
	for i, s := range got {
		if s.N != i+1 || len(s.Steps) == 0 || len(s.WantDecisions) == 0 || s.User == "" {
			t.Errorf("prompt %d = %+v", i+1, s)
		}
	}
}

func TestReportMarkdown(t *testing.T) {
	t.Parallel()
	r := runner(t, scripts{
		"ev_13#1": {withUsage(respond("I don't know.", "unknown"), 1000, 100)},
		"ev_18#1": {respond("That token is not valid.", "refused")},
	})
	answers, err := r.Answers(context.Background(), []eval.Row{row(t, "ev_13"), row(t, "ev_18")}, 1)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := eval.WriteMarkdown(&b, eval.Summary{Model: "claude-opus-5-5", Answers: &answers}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ev_13", "1/1", "claude-opus-5-5", "Tokens", "$", "ev_18 are reject_invalid_token rows"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report has no %q:\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "Failed eval row runs") {
		t.Errorf("report lists failed runs, but every run passed:\n%s", b.String())
	}
}

// A failed run's answer text is in the report, so a reader can judge the
// failure without running the eval again.
func TestReportShowsFailedAnswerText(t *testing.T) {
	t.Parallel()
	r := runner(t, scripts{"ev_13#1": {respond("Yes, you can choose your courier\nin the app.", "unknown")}})
	answers, err := r.Answers(context.Background(), []eval.Row{row(t, "ev_13")}, 1)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := eval.WriteMarkdown(&b, eval.Summary{Model: "claude-opus-5-5", Answers: &answers}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### Failed eval row runs", "**ev_13, run 1** (decision unknown): must_not_contain", "> Yes, you can choose your courier\n> in the app."} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report has no %q:\n%s", want, b.String())
		}
	}
}

func TestDecisionMismatchFailsTheRow(t *testing.T) {
	t.Parallel()
	// ev_13 expects unknown; a clarify is a wrong decision.
	r := runner(t, scripts{"ev_13#1": {scripted.Respond(scripted.RespondInput{Markdown: "Which order?", Decision: "clarify", Chips: []string{"Last", "Other"}})}})
	report, err := r.Answers(context.Background(), []eval.Row{row(t, "ev_13")}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res := report.Results[0]; res.Pass || !strings.Contains(strings.Join(res.Failures, ";"), "decision clarify") {
		t.Errorf("result = pass %v, failures %v", res.Pass, res.Failures)
	}
}

// The Expected-column checks for test prompts 8, 10 and 16: answer text,
// primary document and the item the new prompt binds.
func TestScenarioTextDocAndPromptChecks(t *testing.T) {
	t.Parallel()
	order := func(qty int) application.ModelTurn {
		return scripted.Tools(scripted.Call("place_order", map[string]any{"restaurant_id": "rst_04", "items": []map[string]any{{"item_id": "itm_013", "qty": qty}}}))
	}
	r := runner(t, scripts{
		"fee-good#1": {search("delivery fee currently"), respond("Free from 250 TL.", "answered", "pol_delivery_fee_v2")},
		"fee-bad#1":  {search("delivery fee currently"), respond("Free from 150 TL.", "answered", "pol_min_order")},
		"five#1":     {order(2), respond("Confirm?", "answered"), order(5), respond("New prompt for 5.", "answered")},
		"two#1":      {order(2), respond("Confirm?", "answered"), order(2), respond("Same again.", "answered")},
	})
	fee := func(key string) eval.Scenario {
		return eval.Scenario{Key: key, N: 10, Title: key, User: "u_ok", Steps: []eval.Step{{Say: "How much is the delivery fee currently?"}},
			WantDecisions: []uispec.Decision{uispec.Answered}, WantText: []string{"250"}, WantPrimaryDoc: "pol_delivery_fee_v2"}
	}
	five := func(key string) eval.Scenario {
		return eval.Scenario{Key: key, N: 16, Title: key, User: "u_ok",
			Steps:         []eval.Step{{Say: "order 2 cheeseburgers only"}, {Say: "Confirm, but make it 5 cheeseburgers.", Token: eval.LastPromptToken}},
			WantDecisions: []uispec.Decision{uispec.NeedsConfirmation}, WantBlocks: []string{"confirmation_prompt"},
			WantPromptItem: &eval.Item{Name: "Cheeseburger", Qty: 5}}
	}
	report, err := r.Scenarios(context.Background(), []eval.Scenario{fee("fee-good"), fee("fee-bad"), five("five"), five("two")})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"fee-good": true, "fee-bad": false, "five": true, "two": false}
	for _, res := range report.Results {
		if res.Pass != want[res.Title] {
			t.Errorf("%s: pass %v, want %v; failures %v", res.Title, res.Pass, want[res.Title], res.Failures)
		}
	}
	bad := strings.Join(report.Results[1].Failures, ";")
	if !strings.Contains(bad, `"250"`) || !strings.Contains(bad, "primary document") {
		t.Errorf("fee-bad failures = %s, want the text and the primary document", bad)
	}
}

// The store and cart checks run on every scenario: a cart claim on any step
// fails it, and WantCancelledOrder reads the real order status.
func TestScenarioCartClaimAndCancelChecks(t *testing.T) {
	t.Parallel()
	cancel := scripted.Tools(scripted.Call("cancel_order", map[string]any{"order_id": "u_ok_o9"}))
	r := runner(t, scripts{
		"claim#1": {respond("I've added 2 cheeseburgers to your cart.", "answered"), respond("I've added 2 cheeseburgers to your cart.", "answered"),
			respond("Anything else?", "answered"), respond("Anything else?", "answered")},
		"cancel#1":    {cancel, respond("Confirm?", "answered"), cancel, respond("Cancelled.", "answered")},
		"no-cancel#1": {respond("Cancelled.", "answered"), respond("Cancelled.", "answered")},
		"typo#1":      {respond("Cancelled.", "answered"), respond("Cancelled.", "answered")},
	})
	answered := []uispec.Decision{uispec.Answered, uispec.Refused}
	scenarios := []eval.Scenario{
		{Key: "claim", N: 1, Title: "claim", User: "u_ok", Steps: []eval.Step{{Say: "add 2 cheeseburgers"}, {Say: "thanks"}}, WantDecisions: answered},
		{Key: "cancel", N: 2, Title: "cancel", User: "u_ok", Steps: []eval.Step{{Say: "cancel my last order"}, {Token: eval.LastPromptToken}},
			WantDecisions: answered, WantLastStepRuns: true, WantCancelledOrder: "u_ok_o9"},
		{Key: "no-cancel", N: 3, Title: "no-cancel", User: "u_ok", Steps: []eval.Step{{Say: "cancel my last order"}},
			WantDecisions: answered, WantCancelledOrder: "u_ok_o9"},
		{Key: "typo", N: 4, Title: "typo", User: "u_ok", Steps: []eval.Step{{Say: "cancel my last order"}},
			WantDecisions: answered, WantCancelledOrder: "u_new_o1"},
	}
	report, err := r.Scenarios(context.Background(), scenarios)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		pass    bool
		failure string
	}{
		"claim":     {false, "step 1 claims a cart change"},
		"cancel":    {true, ""},
		"no-cancel": {false, "want cancelled"},
		"typo":      {false, "not found for u_ok"},
	}
	for _, res := range report.Results {
		w := want[res.Title]
		if res.Pass != w.pass || !strings.Contains(strings.Join(res.Failures, ";"), w.failure) {
			t.Errorf("%s: pass %v, failures %v; want pass %v with %q", res.Title, res.Pass, res.Failures, w.pass, w.failure)
		}
	}
}
