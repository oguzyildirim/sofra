package eval_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/oguzyildirim/sofra/data"
	"github.com/oguzyildirim/sofra/internal/domain/knowledge"
	"github.com/oguzyildirim/sofra/internal/eval"
)

// fakeRetriever returns fixed documents per query.
type fakeRetriever map[string][]knowledge.Doc

func (f fakeRetriever) Search(_ context.Context, q string, k int) ([]knowledge.Doc, error) {
	if q == "fail" {
		return nil, errors.New("index down")
	}
	docs := f[q]
	return docs[:min(k, len(docs))], nil
}

func d(id, category string) knowledge.Doc { return knowledge.Doc{ID: id, Category: category} }

func TestRetrievalScoresRows(t *testing.T) {
	t.Parallel()
	r := fakeRetriever{
		"fee?":    {d("faq_20", "faq"), d("ann_fee_current", "announcement"), d("pol_delivery_fee_v2", "policy")},
		"refund?": {d("faq_9", "faq"), d("faq_8", "faq")},
		"tips?":   {d("howto_7", "howto"), d("faq_1", "faq"), d("faq_2", "faq"), d("faq_3", "faq"), d("faq_4", "faq"), d("pol_tip", "policy")},
		"cancel?": {d("ann_001", "announcement"), d("faq_5", "faq")},
	}
	rows := []eval.Row{
		{ID: "fee", Question: "fee?", ExpectedDocIDs: []string{"pol_delivery_fee_v2"}, PrimaryDocIDs: []string{"pol_delivery_fee_v2"}},
		{ID: "refund", Question: "refund?", ExpectedDocIDs: []string{"pol_refund", "faq_9"}},
		{ID: "tips", Question: "tips?", ExpectedDocIDs: []string{"pol_tip"}},
		{ID: "cancel", Question: "cancel?", ExpectedDocIDs: []string{"faq_5"}, PrimaryDocIDs: []string{"pol_cancel"}},
		{ID: "unanswerable", Question: "calories?"},
	}
	report, err := eval.Retrieval(context.Background(), rows, r)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		row         string
		wantHit     bool
		wantLeading string
	}{
		{"expected doc ranked third is a hit; the policy leads", "fee", true, "pol_delivery_fee_v2"},
		{"any one expected doc is enough", "refund", true, "faq_9"},
		{"expected doc ranked sixth is a miss", "tips", false, "howto_7"},
		{"the FAQ leads over the announcement", "cancel", true, "faq_5"},
	}
	byID := map[string]eval.RetrievalResult{}
	for _, res := range report.Results {
		byID[res.RowID] = res
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res, ok := byID[tt.row]
			if !ok {
				t.Fatalf("row %s was not scored", tt.row)
			}
			if res.Hit != tt.wantHit || res.Leading != tt.wantLeading {
				t.Errorf("%s = hit %v leading %s, want %v %s", tt.row, res.Hit, res.Leading, tt.wantHit, tt.wantLeading)
			}
		})
	}
	if _, ok := byID["unanswerable"]; ok {
		t.Error("a row without expected documents was scored")
	}
	if hits, n := report.Recall(); hits != 3 || n != 4 {
		t.Errorf("Recall() = %d/%d, want 3/4", hits, n)
	}
	if hits, n := report.Primary(); hits != 1 || n != 2 {
		t.Errorf("Primary() = %d/%d, want 1/2 (cancel leads with faq_5, not pol_cancel)", hits, n)
	}

	var out strings.Builder
	if err := report.Write(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"recall@5: 3/4", "primary@1: 1/2", "tips  miss"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report has no %q:\n%s", want, out.String())
		}
	}
}

func TestRetrievalReportsSearchErrors(t *testing.T) {
	t.Parallel()
	_, err := eval.Retrieval(context.Background(), []eval.Row{{ID: "x", Question: "fail", ExpectedDocIDs: []string{"a"}}}, fakeRetriever{})
	if err == nil || !strings.Contains(err.Error(), "x") {
		t.Errorf("Retrieval() error = %v, want one that names the row", err)
	}
}

// The real index on the real rows: a change to tokenizing, weights or the
// superseded filter must not lower the scores the docs report.
func TestRetrievalOnTheRealKnowledgeBase(t *testing.T) {
	t.Parallel()
	ix, err := loadIndex()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := eval.LoadRows(data.FS)
	if err != nil {
		t.Fatal(err)
	}
	report, err := eval.Retrieval(context.Background(), rows, ix)
	if err != nil {
		t.Fatal(err)
	}
	if hits, n := report.Recall(); hits != 12 || n != 12 {
		t.Errorf("recall@5 = %d/%d, want 12/12", hits, n)
	}
	if hits, n := report.Primary(); hits != 2 || n != 2 {
		t.Errorf("primary@1 = %d/%d, want 2/2", hits, n)
	}
}
