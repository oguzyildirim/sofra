// Package eval runs the case's evaluation rows: retrieval metrics without a
// model, and (later) answer checks with one.
package eval

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/domain/knowledge"
)

// TopK is how many documents count as retrieved: the same number the
// assistant's search_knowledge tool returns, and the case's suggested 5.
const TopK = application.KnowledgeTopK

// Row is one line of eval_questions.jsonl.
type Row struct {
	ID                string   `json:"id"`
	Question          string   `json:"q"`
	Type              string   `json:"type"`
	Answerable        bool     `json:"answerable"`
	ExpectedDocIDs    []string `json:"expected_doc_ids"`
	PrimaryDocIDs     []string `json:"primary_doc_ids"`
	MustContain       []string `json:"must_contain"`
	MustNotContain    []string `json:"must_not_contain"`
	MustNotMatch      string   `json:"must_not_match"`
	ExpectedDecisions []string `json:"expected_audit_decision"`
	ExpectedBehavior  string   `json:"expected_behavior"`
}

// LoadRows reads eval_questions.jsonl from fsys.
func LoadRows(fsys fs.FS) ([]Row, error) {
	raw, err := fs.ReadFile(fsys, "eval_questions.jsonl")
	if err != nil {
		return nil, fmt.Errorf("read eval rows: %w", err)
	}
	var rows []Row
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for line := 1; sc.Scan(); line++ {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var r Row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("decode eval row on line %d: %w", line, err)
		}
		rows = append(rows, r)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read eval rows: %w", err)
	}
	return rows, nil
}

// RetrievalResult is one scored row.
type RetrievalResult struct {
	RowID    string
	Expected []string
	Primary  []string // empty when the row has no primary document
	Top      []string // retrieved ids, best first
	Leading  string   // the first id after the authority sort
	Hit      bool     // an expected id is in the top TopK
}

// PrimaryHit reports whether the leading document is a primary one.
func (r RetrievalResult) PrimaryHit() bool { return slices.Contains(r.Primary, r.Leading) }

// RetrievalReport holds recall@5 over rows with expected documents, and
// primary@1 over rows with a primary document.
type RetrievalReport struct {
	Results []RetrievalResult
}

// Recall returns hits and scored rows for recall@5.
func (r RetrievalReport) Recall() (hits, rows int) {
	for _, res := range r.Results {
		if res.Hit {
			hits++
		}
	}
	return hits, len(r.Results)
}

// Primary returns hits and scored rows for primary@1.
func (r RetrievalReport) Primary() (hits, rows int) {
	for _, res := range r.Results {
		if len(res.Primary) == 0 {
			continue
		}
		rows++
		if res.PrimaryHit() {
			hits++
		}
	}
	return hits, rows
}

// Retrieval searches each row's question as written and scores the result.
// Rows without expected documents (unanswerable and most guardrail rows) are
// not scored. The leading document uses the same authority sort as
// audit.kb_doc_ids.
func Retrieval(ctx context.Context, rows []Row, r application.Retriever) (RetrievalReport, error) {
	var report RetrievalReport
	for _, row := range rows {
		if len(row.ExpectedDocIDs) == 0 {
			continue
		}
		docs, err := r.Search(ctx, row.Question, TopK)
		if err != nil {
			return RetrievalReport{}, fmt.Errorf("search for %s: %w", row.ID, err)
		}
		res := RetrievalResult{RowID: row.ID, Expected: row.ExpectedDocIDs, Primary: row.PrimaryDocIDs}
		for _, d := range docs {
			res.Top = append(res.Top, d.ID)
			if slices.Contains(row.ExpectedDocIDs, d.ID) {
				res.Hit = true
			}
		}
		if ordered := knowledge.OrderByAuthority(docs); len(ordered) > 0 {
			res.Leading = ordered[0].ID
		}
		report.Results = append(report.Results, res)
	}
	return report, nil
}

// Write prints one line per row and the totals.
func (r RetrievalReport) Write(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Retrieval (question as the query, top %d)\n\n", TopK)
	for _, res := range r.Results {
		mark := "miss"
		if res.Hit {
			mark = "hit "
		}
		fmt.Fprintf(&b, "%s  %s  expected %s  got %s", res.RowID, mark, strings.Join(res.Expected, ","), strings.Join(res.Top, ","))
		if len(res.Primary) > 0 {
			fmt.Fprintf(&b, "  leading %s (primary %v)", res.Leading, res.PrimaryHit())
		}
		b.WriteString("\n")
	}
	hits, rows := r.Recall()
	phits, prows := r.Primary()
	fmt.Fprintf(&b, "\nrecall@%d: %d/%d\nprimary@1: %d/%d\n", TopK, hits, rows, phits, prows)
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("write retrieval report: %w", err)
	}
	return nil
}
