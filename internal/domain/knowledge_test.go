package domain_test

import (
	"slices"
	"testing"

	"github.com/oguzyildirim/sofra/internal/domain"
)

func doc(id, title, category string, tags ...string) domain.Doc {
	return domain.Doc{ID: id, Title: title, Category: category, Tags: tags, Date: "2026-01-01"}
}

func ids(docs []domain.Doc) []string {
	out := []string{}
	for _, d := range docs {
		out = append(out, d.ID)
	}
	return out
}

func TestCurateKnowledgeRemovesSupersededDocuments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		doc  domain.Doc
	}{
		{"id ends in _v0", doc("howto_9_v0", "Change address", "howto")},
		{"id ends in _old", doc("pol_x_v1_old", "Something", "policy")},
		{"id ends in _archive", doc("ann_fee_archive", "Fee news", "announcement")},
		{"title says legacy", doc("faq_77", "Payments (Legacy)", "faq")},
		{"title says archive", doc("faq_78", "Refunds archive copy", "faq")},
		{"archive tag", doc("pol_y", "Y", "policy", "delivery", "archive")},
		{"a newer version of the same base id", doc("pol_tip_v1", "Tips", "policy")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			newer := doc("pol_tip_v2", "Tips (current)", "policy")
			current, superseded := domain.CurateKnowledge([]domain.Doc{tt.doc, newer})
			if slices.Contains(ids(current), tt.doc.ID) || !slices.Contains(superseded, tt.doc.ID) {
				t.Errorf("current = %v, superseded = %v; want %s superseded", ids(current), superseded, tt.doc.ID)
			}
		})
	}
}

func TestCurateKnowledgeKeepsCurrentDocuments(t *testing.T) {
	t.Parallel()
	docs := []domain.Doc{
		doc("howto_1", "My order did not arrive", "howto"),
		doc("howto_10", "Track an order", "howto"),
		doc("pol_tip_v2", "Tips", "policy"),
		doc("faq_20", "Where does Sofra operate?", "faq"),
	}
	current, superseded := domain.CurateKnowledge(docs)
	if !slices.Equal(ids(current), []string{"howto_1", "howto_10", "pol_tip_v2", "faq_20"}) || len(superseded) != 0 {
		t.Errorf("current = %v, superseded = %v; want all kept (howto_10 is not a version of howto_1)", ids(current), superseded)
	}
}

func TestCurateKnowledgeSkipsSupportTickets(t *testing.T) {
	t.Parallel()
	current, superseded := domain.CurateKnowledge([]domain.Doc{
		doc("tkt_0001", "Customer asked about the fee", "support_ticket"),
		doc("pol_fee", "Fee", "policy"),
	})
	if !slices.Equal(ids(current), []string{"pol_fee"}) || len(superseded) != 0 {
		t.Errorf("current = %v, superseded = %v; tickets are not a source and not superseded", ids(current), superseded)
	}
}

func TestCurrentDocumentListsWhatItSupersedes(t *testing.T) {
	t.Parallel()
	current, _ := domain.CurateKnowledge([]domain.Doc{
		doc("pol_delivery_fee_v1_old", "Delivery fee (2024 archive)", "policy", "archive"),
		doc("pol_delivery_fee_v2", "Delivery fee (current)", "policy"),
		doc("ann_fee_archive", "Delivery fee (archive)", "announcement"),
		doc("ann_fee_current", "Delivery fee update", "announcement"),
		doc("howto_3_v0", "Cancel (legacy)", "howto"),
		doc("howto_3", "Cancel", "howto"),
	})
	want := map[string][]string{
		"pol_delivery_fee_v2": {"pol_delivery_fee_v1_old"},
		"ann_fee_current":     {"ann_fee_archive"},
		"howto_3":             {"howto_3_v0"},
	}
	for _, d := range current {
		if !slices.Equal(d.Supersedes, want[d.ID]) {
			t.Errorf("%s supersedes %v, want %v", d.ID, d.Supersedes, want[d.ID])
		}
	}
}

func TestAuthority(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		category string
		want     float64
	}{
		{"policy is the binding rule", "policy", 1.2},
		{"faq explains the rule", "faq", 1.0},
		{"howto explains the rule", "howto", 1.0},
		{"announcement can be out of date", "announcement", 0.8},
		{"support ticket is not a source", "support_ticket", 0},
		{"unknown category is not a source", "blog", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := domain.Authority(tt.category); got != tt.want {
				t.Errorf("Authority(%q) = %v, want %v", tt.category, got, tt.want)
			}
		})
	}
}

func TestOrderByAuthorityKeepsRankWithinACategory(t *testing.T) {
	t.Parallel()
	ranked := []domain.Doc{
		doc("faq_20", "", "faq"),
		doc("ann_fee_current", "", "announcement"),
		doc("pol_delivery_fee_v2", "", "policy"),
		doc("howto_2", "", "howto"),
		doc("pol_min_order", "", "policy"),
	}
	got := ids(domain.OrderByAuthority(ranked))
	want := []string{"pol_delivery_fee_v2", "pol_min_order", "faq_20", "howto_2", "ann_fee_current"}
	if !slices.Equal(got, want) {
		t.Errorf("OrderByAuthority() = %v, want %v", got, want)
	}
	if ranked[0].ID != "faq_20" {
		t.Error("OrderByAuthority changed its input")
	}
}
