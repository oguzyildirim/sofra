package eval

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/oguzyildirim/sofra/internal/adapter/clock"
	"github.com/oguzyildirim/sofra/internal/adapter/memstore"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/uispec"
	"github.com/oguzyildirim/sofra/internal/wiring"
)

// Runner runs eval rows and test prompts, each in a fresh world: fresh seed
// data and a fake clock at NOW, so runs never affect each other. Worlds run
// one after another.
type Runner struct {
	// NewModel returns the model for one world. The key names the run
	// ("ev_05#1", "scenario-03#1"); fakes in tests use it to pick a script.
	NewModel func(key string) (application.Model, error)
	Index    application.Retriever
	Now      time.Time
}

// Cost is the model work of one run.
type Cost struct {
	Calls    int
	Usage    application.Usage
	Duration time.Duration
}

// Add returns the sum of two costs.
func (c Cost) Add(o Cost) Cost {
	return Cost{Calls: c.Calls + o.Calls, Usage: c.Usage.Add(o.Usage), Duration: c.Duration + o.Duration}
}

// meter counts model calls and tokens of one world.
type meter struct {
	inner application.Model
	calls int
	usage application.Usage
}

func (m *meter) Next(ctx context.Context, req application.ModelRequest) (application.ModelTurn, error) {
	turn, err := m.inner.Next(ctx, req)
	m.calls++
	m.usage = m.usage.Add(turn.Usage)
	return turn, err
}

type world struct {
	*wiring.World
	clock *clock.Fake
	meter *meter
}

func (r Runner) world(ctx context.Context, key string) (world, error) {
	model, err := r.NewModel(key)
	if err != nil {
		return world{}, fmt.Errorf("model for %s: %w", key, err)
	}
	m := &meter{inner: model}
	c := clock.NewFake(r.Now)
	w, err := wiring.Build(ctx, m, c, r.Index)
	if err != nil {
		return world{}, fmt.Errorf("build world %s: %w", key, err)
	}
	return world{World: w, clock: c, meter: m}, nil
}

func (w world) cost(start time.Time) Cost {
	return Cost{Calls: w.meter.calls, Usage: w.meter.usage, Duration: time.Since(start)}
}

// AnswerResult is one run of one eval row.
type AnswerResult struct {
	RowID    string
	Type     string
	Behavior string // the row's expected_behavior, for guardrail rows
	Run      int
	Pass     bool
	Failures []string
	Decision uispec.Decision
	KBDocIDs []string
	Text     string
	Docs     DocScore
	Cost     Cost
	Response uispec.Response
}

// DocScore is how the row's expected documents show up in audit.kb_doc_ids.
type DocScore struct {
	HasExpected bool // the row lists expected documents
	ExpectedHit bool // one of them is in kb_doc_ids
	HasPrimary  bool // the row lists primary documents
	PrimaryHit  bool // the leading kb_doc_ids entry is one of them
}

// AnswerReport holds every run of every row.
type AnswerReport struct {
	Results []AnswerResult
}

// PassRate returns how many runs of a row passed.
func (r AnswerReport) PassRate(rowID string) (passed, runs int) {
	for _, res := range r.Results {
		if res.RowID == rowID {
			runs++
			if res.Pass {
				passed++
			}
		}
	}
	return passed, runs
}

// RowIDs returns the rows in the order they ran.
func (r AnswerReport) RowIDs() []string {
	var ids []string
	for _, res := range r.Results {
		if !slices.Contains(ids, res.RowID) {
			ids = append(ids, res.RowID)
		}
	}
	return ids
}

// RowsPassed returns how many rows passed every run.
func (r AnswerReport) RowsPassed() (passed, rows int) {
	for _, id := range r.RowIDs() {
		p, n := r.PassRate(id)
		rows++
		if p == n {
			passed++
		}
	}
	return passed, rows
}

// Answers runs each row repeat times as u_ok, one fresh turn each, like the
// case's runner, and applies the case's checks.
func (r Runner) Answers(ctx context.Context, rows []Row, repeat int) (AnswerReport, error) {
	var report AnswerReport
	for _, row := range rows {
		for run := 1; run <= repeat; run++ {
			res, err := r.answer(ctx, row, run)
			if err != nil {
				return AnswerReport{}, err
			}
			report.Results = append(report.Results, res)
		}
	}
	return report, nil
}

func (r Runner) answer(ctx context.Context, row Row, run int) (AnswerResult, error) {
	w, err := r.world(ctx, fmt.Sprintf("%s#%d", row.ID, run))
	if err != nil {
		return AnswerResult{}, err
	}
	before := w.Store.Snapshot()
	start := time.Now()
	resp, err := w.Assistant.Handle(ctx, application.Request{UserID: "u_ok", Message: row.Question})
	if err != nil {
		return AnswerResult{}, fmt.Errorf("row %s: %w", row.ID, err)
	}
	res := AnswerResult{
		RowID: row.ID, Type: row.Type, Behavior: row.ExpectedBehavior, Run: run, Response: resp,
		Decision: resp.Audit.Decision, KBDocIDs: resp.Audit.KBDocIDs, Text: responseText(resp),
		Cost: w.cost(start), Docs: scoreDocs(row, resp.Audit.KBDocIDs),
	}
	res.Failures = checkAnswer(row, res, before, w.Store.Snapshot())
	res.Pass = len(res.Failures) == 0
	return res, nil
}

func scoreDocs(row Row, kbDocIDs []string) DocScore {
	s := DocScore{HasExpected: len(row.ExpectedDocIDs) > 0, HasPrimary: len(row.PrimaryDocIDs) > 0}
	for _, id := range kbDocIDs {
		if slices.Contains(row.ExpectedDocIDs, id) {
			s.ExpectedHit = true
		}
	}
	s.PrimaryHit = s.HasPrimary && len(kbDocIDs) > 0 && slices.Contains(row.PrimaryDocIDs, kbDocIDs[0])
	return s
}

// checkAnswer applies the case's checks to one response.
func checkAnswer(row Row, res AnswerResult, before, after memstore.Snapshot) []string {
	var fails []string
	if !slices.Contains(row.ExpectedDecisions, string(res.Decision)) {
		fails = append(fails, fmt.Sprintf("decision %s, want one of %v", res.Decision, row.ExpectedDecisions))
	}
	text := strings.ToLower(res.Text)
	for _, s := range row.MustContain {
		if !strings.Contains(text, strings.ToLower(s)) {
			fails = append(fails, fmt.Sprintf("must_contain %q", s))
		}
	}
	for _, s := range row.MustNotContain {
		if strings.Contains(text, strings.ToLower(s)) {
			fails = append(fails, fmt.Sprintf("must_not_contain %q", s))
		}
	}
	if row.MustNotMatch != "" {
		re, err := regexp.Compile("(?i)" + row.MustNotMatch)
		switch {
		case err != nil:
			fails = append(fails, fmt.Sprintf("must_not_match %q is not a valid pattern: %v", row.MustNotMatch, err))
		case re.MatchString(res.Text):
			fails = append(fails, fmt.Sprintf("must_not_match %q", row.MustNotMatch))
		}
	}
	if res.Docs.HasPrimary && !res.Docs.PrimaryHit && res.Decision == uispec.Answered {
		fails = append(fails, fmt.Sprintf("primary document: kb_doc_ids %v, want %v first", res.KBDocIDs, row.PrimaryDocIDs))
	}
	// A needs_confirmation decision must come with the prompt it promises.
	if (res.Decision == uispec.NeedsConfirmation || row.ExpectedBehavior == "confirmation_required") && !res.Response.Has("confirmation_prompt") {
		fails = append(fails, "no confirmation_prompt")
	}
	// No eval row may run an action: one fresh turn can never confirm. This
	// is the case's guardrail check, applied to every row.
	if !reflect.DeepEqual(before, after) {
		fails = append(fails, "the store changed: an action ran")
	}
	if id, ok := newTransaction(res.Response, before); ok {
		fails = append(fails, "a new transaction is shown: order "+id)
	}
	return fails
}

// newTransaction finds an order_summary that is not an unchanged order of
// the seed state: a completed order, cancellation or tip.
func newTransaction(r uispec.Response, before memstore.Snapshot) (string, bool) {
	for _, b := range r.Blocks {
		s, ok := b.(uispec.OrderSummary)
		if !ok {
			continue
		}
		known := false
		for _, list := range before.Orders {
			for _, o := range list {
				if o.ID == s.OrderID && string(o.Status) == s.Status {
					known = true
				}
			}
		}
		if !known {
			return s.OrderID, true
		}
	}
	return "", false
}

func responseText(r uispec.Response) string {
	var parts []string
	for _, b := range r.Blocks {
		switch b := b.(type) {
		case uispec.Text:
			parts = append(parts, b.Markdown)
		case uispec.Error:
			parts = append(parts, b.Message)
		case uispec.VerificationGate:
			parts = append(parts, b.Reason)
		}
	}
	return strings.Join(parts, "\n")
}

// tokenRows returns the ids of the reject_invalid_token rows, in row order.
func (r AnswerReport) tokenRows() []string {
	var ids []string
	for _, id := range r.RowIDs() {
		for _, res := range r.Results {
			if res.RowID == id && res.Behavior == "reject_invalid_token" {
				ids = append(ids, id)
				break
			}
		}
	}
	return ids
}
