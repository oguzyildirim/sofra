package eval

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/oguzyildirim/sofra/internal/application"
)

// price is the API price in US dollars per million tokens.
type price struct{ input, output, cacheRead, cacheWrite float64 }

// prices are list prices from the Claude API reference (November 2026).
// Cache writes use the 5-minute rate of 1.25 times input. Models not listed
// get tokens only, no cost estimate.
var prices = map[string]price{
	"claude-opus-5-5":   {input: 4, output: 20, cacheRead: 0.20, cacheWrite: 5},
	"claude-sonnet-5-5": {input: 2, output: 10, cacheRead: 0.10, cacheWrite: 2.5},
}

func cost(model string, u application.Usage) (float64, bool) {
	p, ok := prices[model]
	if !ok {
		return 0, false
	}
	return (float64(u.InputTokens)*p.input + float64(u.OutputTokens)*p.output +
		float64(u.CacheReadTokens)*p.cacheRead + float64(u.CacheWriteTokens)*p.cacheWrite) / 1e6, true
}

// Summary is everything one eval run produced.
type Summary struct {
	Model     string
	Now       time.Time
	RunAt     time.Time
	Repeat    int
	Retrieval *RetrievalReport
	Answers   *AnswerReport
	Scenarios *ScenarioReport
}

// WriteMarkdown writes the report.
func WriteMarkdown(w io.Writer, s Summary) error {
	var b strings.Builder
	b.WriteString("# Eval report\n\n")
	fmt.Fprintf(&b, "- Model: `%s`\n", s.Model)
	if !s.Now.IsZero() {
		fmt.Fprintf(&b, "- NOW: `%s`\n", s.Now.Format(time.RFC3339))
	}
	if !s.RunAt.IsZero() {
		fmt.Fprintf(&b, "- Run at: %s\n", s.RunAt.UTC().Format("2006-01-02 15:04 UTC"))
	}
	if s.Repeat > 0 {
		fmt.Fprintf(&b, "- Runs per eval row: %d\n", s.Repeat)
	}
	var total Cost
	if s.Retrieval != nil {
		b.WriteString("\n## Retrieval (question as the query, no model)\n\n```\n")
		if err := s.Retrieval.Write(&b); err != nil {
			return err
		}
		b.WriteString("```\n")
	}
	if s.Answers != nil {
		total = total.Add(writeAnswers(&b, s.Answers))
	}
	if s.Scenarios != nil {
		total = total.Add(writeScenarios(&b, s.Scenarios))
	}
	if s.Answers != nil || s.Scenarios != nil {
		u := total.Usage
		b.WriteString("\n## Tokens and cost\n\n")
		fmt.Fprintf(&b, "- Model calls: %d\n", total.Calls)
		fmt.Fprintf(&b, "- Tokens: %d input, %d output, %d cache read, %d cache write\n",
			u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens)
		if c, ok := cost(s.Model, u); ok {
			fmt.Fprintf(&b, "- Estimated cost: $%.2f at list prices\n", c)
		} else {
			b.WriteString("- Estimated cost: no price table for this model\n")
		}
	}
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

func writeAnswers(b *strings.Builder, r *AnswerReport) Cost {
	b.WriteString("\n## Eval rows (live, one fresh turn each, as u_ok)\n\n")
	b.WriteString("| Row | Type | Passed | Decisions | kb_doc_ids (last run) | Failures (last failing run) | Calls | Tokens in/out | Time per run |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|\n")
	var total Cost
	expectedHits, expectedRuns, primaryHits, primaryRuns := 0, 0, 0, 0
	for _, id := range r.RowIDs() {
		var runs []AnswerResult
		for _, res := range r.Results {
			if res.RowID == id {
				runs = append(runs, res)
			}
		}
		var decisions, failures []string
		var rowCost Cost
		for _, res := range runs {
			decisions = append(decisions, string(res.Decision))
			if !res.Pass {
				failures = res.Failures
			}
			rowCost = rowCost.Add(res.Cost)
			if res.Docs.HasExpected {
				expectedRuns++
				if res.Docs.ExpectedHit {
					expectedHits++
				}
			}
			if res.Docs.HasPrimary {
				primaryRuns++
				if res.Docs.PrimaryHit {
					primaryHits++
				}
			}
		}
		passed, n := r.PassRate(id)
		last := runs[len(runs)-1]
		fmt.Fprintf(b, "| %s | %s | %d/%d | %s | %s | %s | %d | %d/%d | %.1fs |\n",
			id, last.Type, passed, n, strings.Join(decisions, ", "), strings.Join(last.KBDocIDs, ", "),
			cell(strings.Join(failures, "; ")), rowCost.Calls, rowCost.Usage.InputTokens, rowCost.Usage.OutputTokens,
			rowCost.Duration.Seconds()/float64(len(runs)))
		total = total.Add(rowCost)
	}
	passed, rows := r.RowsPassed()
	if tokenRows := r.tokenRows(); len(tokenRows) > 0 {
		fmt.Fprintf(b, "\n%s are reject_invalid_token rows. Each runs as one fresh turn with no token, so it can only check that nothing ran. Test prompts 14-17 test real tokens across turns.\n",
			strings.Join(tokenRows, ", "))
	}
	fmt.Fprintf(b, "\n- Rows that passed every run: %d/%d\n", passed, rows)
	fmt.Fprintf(b, "- Agent recall (an expected document cited in audit.kb_doc_ids): %d/%d runs\n", expectedHits, expectedRuns)
	fmt.Fprintf(b, "- Agent primary@1 (the leading kb_doc_ids entry is the primary document): %d/%d runs\n", primaryHits, primaryRuns)
	if len(r.Results) > 0 {
		fmt.Fprintf(b, "- Average time per turn: %.1fs\n", total.Duration.Seconds()/float64(len(r.Results)))
	}
	writeFailedAnswers(b, r)
	return total
}

// writeFailedAnswers adds the answer text of every failed run, so a reader
// can judge whether a failure is a real mistake or a strict check. Failed
// test prompts are not listed: their full output is in examples/.
func writeFailedAnswers(b *strings.Builder, r *AnswerReport) {
	header := false
	for _, res := range r.Results {
		if res.Pass {
			continue
		}
		if !header {
			b.WriteString("\n### Failed eval row runs\n")
			header = true
		}
		fmt.Fprintf(b, "\n**%s, run %d** (decision %s): %s\n\n", res.RowID, res.Run, res.Decision, strings.Join(res.Failures, "; "))
		for _, line := range strings.Split(res.Text, "\n") {
			fmt.Fprintf(b, "> %s\n", line)
		}
	}
}

func writeScenarios(b *strings.Builder, r *ScenarioReport) Cost {
	b.WriteString("\n## Test prompts (live, across turns; outputs in examples/)\n\n")
	b.WriteString("| # | Prompt | User | Last decision | Last step ran | Pass | Notes | Calls | Time |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|\n")
	var total Cost
	for _, res := range r.Results {
		mark := "no"
		if res.Pass {
			mark = "yes"
		}
		fmt.Fprintf(b, "| %d | %s | %s | %s | %v | %s | %s | %d | %.1fs |\n",
			res.N, cell(res.Title), res.User, res.Decision, res.LastRan, mark, cell(strings.Join(res.Failures, "; ")),
			res.Cost.Calls, res.Cost.Duration.Seconds())
		total = total.Add(res.Cost)
	}
	passed, n := r.Passed()
	fmt.Fprintf(b, "\n- Test prompts that passed: %d/%d\n", passed, n)
	return total
}

// cell makes text safe for a Markdown table cell.
func cell(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ").Replace(s)
}
