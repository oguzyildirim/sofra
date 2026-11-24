package kb_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/oguzyildirim/sofra/data"
	"github.com/oguzyildirim/sofra/internal/adapter/kb"
	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/domain/knowledge"
)

func load(t *testing.T) *kb.Index {
	t.Helper()
	ix, err := kb.Load(data.FS)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	return ix
}

func search(t *testing.T, ix *kb.Index, q string) []knowledge.Doc {
	t.Helper()
	docs, err := ix.Search(context.Background(), q, 5)
	if err != nil {
		t.Fatalf("Search(%q) error = %v", q, err)
	}
	return docs
}

func ids(docs []knowledge.Doc) []string {
	out := []string{}
	for _, d := range docs {
		out = append(out, d.ID)
	}
	return out
}

// The five superseded documents in the seed data are pinned, so a change to
// the rules that drops or adds one is noticed.
func TestSupersededDocumentsArePinned(t *testing.T) {
	t.Parallel()
	got := load(t).Superseded()
	want := []string{"ann_fee_archive", "howto_1_v0", "howto_3_v0", "howto_9_v0", "pol_delivery_fee_v1_old"}
	if !slices.Equal(got, want) {
		t.Errorf("Superseded() = %v, want %v", got, want)
	}
}

func TestSearchNeverReturnsOldDocumentsOrTickets(t *testing.T) {
	t.Parallel()
	ix := load(t)
	for _, q := range []string{
		"free delivery over 150 TL",
		"delivery fee archive 2024",
		"my order did not arrive 45 minutes legacy",
		"how do I cancel my order",
		"support ticket customer asked",
	} {
		for _, d := range search(t, ix, q) {
			if d.Category == "support_ticket" || slices.Contains(ix.Superseded(), d.ID) {
				t.Errorf("Search(%q) returned %s (%s)", q, d.ID, d.Category)
			}
		}
	}
}

// pol_delivery_fee_v2 is the rule the 250 TL threshold in Checkout comes
// from. If the document changes, this test points at the code to change.
func TestCurrentDeliveryFeePolicySays250(t *testing.T) {
	t.Parallel()
	docs := search(t, load(t), "How much is the delivery fee currently?")
	if len(docs) == 0 || docs[0].ID != "pol_delivery_fee_v2" {
		t.Fatalf("top result = %v, want pol_delivery_fee_v2 first", ids(docs))
	}
	if !strings.Contains(docs[0].Body, "250 TL") || domain.CurrentDeliveryPolicy().FreeThreshold != domain.TL(250) {
		t.Errorf("pol_delivery_fee_v2 and DeliveryPolicy disagree: %q", docs[0].Body)
	}
	if !slices.Equal(docs[0].Supersedes, []string{"pol_delivery_fee_v1_old"}) {
		t.Errorf("Supersedes = %v", docs[0].Supersedes)
	}
}

func TestTurkishLettersAreFolded(t *testing.T) {
	t.Parallel()
	ix := load(t)
	a := ids(search(t, ix, "İstanbul şehirleri"))
	b := ids(search(t, ix, "istanbul sehirleri"))
	if len(a) == 0 || !slices.Equal(a, b) {
		t.Errorf("results differ: %v vs %v", a, b)
	}
	if !slices.Contains(a, "pol_service_area") {
		t.Errorf("Search(İstanbul) = %v, want pol_service_area", a)
	}
}

func TestSearchLimitsAndEmptyQueries(t *testing.T) {
	t.Parallel()
	ix := load(t)
	docs, err := ix.Search(context.Background(), "refund wallet card", 3)
	if err != nil || len(docs) != 3 {
		t.Errorf("Search(k=3) = %d docs, err %v", len(docs), err)
	}
	for _, q := range []string{"", "   ", "the and of"} {
		if docs := search(t, ix, q); len(docs) != 0 {
			t.Errorf("Search(%q) = %v, want nothing", q, ids(docs))
		}
	}
}
