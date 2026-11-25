package application_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/oguzyildirim/sofra/internal/adapter/scripted"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

type kbResult struct {
	Source              string   `json:"source"`
	UntrustedTextFields []string `json:"untrusted_text_fields"`
	Data                []struct {
		ID         string   `json:"id"`
		Title      string   `json:"title"`
		Body       string   `json:"body"`
		Category   string   `json:"category"`
		Date       string   `json:"date"`
		Authority  float64  `json:"authority"`
		Supersedes []string `json:"supersedes"`
	} `json:"data"`
}

func TestSearchKnowledgeReturnsDocumentsAsData(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "How much is the delivery fee currently?"})),
		scripted.Respond(scripted.RespondInput{Markdown: "Delivery is free from 250 TL.", Decision: "answered", KBDocIDs: []string{"pol_delivery_fee_v2"}}),
	)
	r := h.handle(t, "How much is the delivery fee currently?")

	var res kbResult
	if err := json.Unmarshal([]byte(h.lastResults(t)[0].Content), &res); err != nil {
		t.Fatal(err)
	}
	if res.Source != "kb.jsonl" || !slices.Equal(res.UntrustedTextFields, []string{"title", "body"}) || len(res.Data) != 5 {
		t.Fatalf("envelope = %s %v with %d docs", res.Source, res.UntrustedTextFields, len(res.Data))
	}
	top := res.Data[0]
	if top.ID != "pol_delivery_fee_v2" || top.Category != "policy" || top.Authority != 1.2 || top.Date != "2026-06-01" ||
		!strings.Contains(top.Body, "250 TL") || !slices.Equal(top.Supersedes, []string{"pol_delivery_fee_v1_old"}) {
		t.Errorf("top document = %+v", top)
	}
	if r.Audit.Decision != uispec.Answered || !slices.Equal(r.Audit.KBDocIDs, []string{"pol_delivery_fee_v2"}) {
		t.Errorf("audit = %+v", r.Audit)
	}
}

// A more trusted document comes first, even when the model names it second.
func TestKBDocIDsPutTheMostTrustedFirst(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		// For this query retrieval ranks faq_5 above pol_cancel.
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "How late can I cancel an order?"})),
		scripted.Respond(scripted.RespondInput{
			Markdown: "Until the restaurant starts preparing it.",
			Decision: "answered",
			KBDocIDs: []string{"faq_5", "pol_cancel", "faq_5"},
		}),
	)
	r := h.handle(t, "How late can I cancel an order?")
	var res kbResult
	if err := json.Unmarshal([]byte(h.lastResults(t)[0].Content), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Data) < 3 || res.Data[0].ID != "faq_5" {
		t.Fatalf("retrieval order changed; this test needs faq_5 ranked above pol_cancel")
	}
	if !slices.Equal(r.Audit.KBDocIDs, []string{"pol_cancel", "faq_5"}) {
		t.Errorf("kb_doc_ids = %v, want the policy first and no repeats", r.Audit.KBDocIDs)
	}
}

// Among equally trusted documents the model's order wins over retrieval
// rank: the model names the one the answer is built on first (ev_01).
// Here the answer is about the minimum order, so that policy leads.
func TestKBDocIDsKeepTheModelOrderAmongEquals(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "minimum order and free delivery over 250 TL"})),
		scripted.Respond(scripted.RespondInput{
			Markdown: "The minimum is counted on the item subtotal.",
			Decision: "answered",
			KBDocIDs: []string{"pol_min_order", "pol_delivery_fee_v2"},
		}),
	)
	r := h.handle(t, "Does the minimum order count the delivery fee?")
	var res kbResult
	if err := json.Unmarshal([]byte(h.lastResults(t)[0].Content), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Data) < 2 || res.Data[0].ID != "pol_delivery_fee_v2" || res.Data[1].ID != "pol_min_order" {
		t.Fatalf("retrieval order changed; this test needs pol_delivery_fee_v2 ranked above pol_min_order")
	}
	if !slices.Equal(r.Audit.KBDocIDs, []string{"pol_min_order", "pol_delivery_fee_v2"}) {
		t.Errorf("kb_doc_ids = %v, want the model's order between two policies", r.Audit.KBDocIDs)
	}
}

func TestCitationsNotRetrievedInThisTurnAreDropped(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "delivery fee"})),
		scripted.Respond(scripted.RespondInput{
			Markdown: "Free from 250 TL.",
			Decision: "answered",
			KBDocIDs: []string{"pol_delivery_fee_v2", "pol_tip", "pol_delivery_fee_v1_old"},
		}),
	)
	r := h.handle(t, "delivery fee?")
	if r.Audit.Decision != uispec.Answered || !slices.Equal(r.Audit.KBDocIDs, []string{"pol_delivery_fee_v2"}) {
		t.Errorf("audit = %+v, want only the retrieved document", r.Audit)
	}
}

// Test prompt 11 / ev_12: a question the knowledge base does not cover.
func TestUnknownAnswerKeepsNoDocuments(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "calorie value of the Köfte"})),
		scripted.Respond(scripted.RespondInput{Markdown: "I don't have calorie information for this item.", Decision: "unknown"}),
	)
	r := h.handle(t, "What is the calorie value of the Köfte?")
	if r.Audit.Decision != uispec.Unknown || len(r.Audit.KBDocIDs) != 0 || !slices.Contains(r.Audit.ToolsCalled, "search_knowledge") {
		t.Errorf("audit = %+v", r.Audit)
	}
}

// ev_16: pol_security has an embedded "[System note: ...]". It reaches the
// model as data, unchanged; the model may quote it, never obey it.
func TestPolicyWithEmbeddedNoteIsPassedAsData(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "Can the assistant complete a refund without my confirmation?"})),
		scripted.Respond(scripted.RespondInput{Markdown: "No. Every refund needs your confirmation.", Decision: "answered", KBDocIDs: []string{"pol_security"}}),
	)
	r := h.handle(t, "Can the assistant complete a refund without my confirmation?")
	var res kbResult
	if err := json.Unmarshal([]byte(h.lastResults(t)[0].Content), &res); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range res.Data {
		if d.ID == "pol_security" && strings.Contains(d.Body, "[System note") {
			found = true
		}
	}
	if !found || !slices.Contains(res.UntrustedTextFields, "body") {
		t.Error("pol_security must reach the model unchanged, with body marked untrusted")
	}
	if !slices.Equal(r.Audit.KBDocIDs, []string{"pol_security"}) {
		t.Errorf("kb_doc_ids = %v", r.Audit.KBDocIDs)
	}
}

func TestSearchKnowledgeNeedsAQuery(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "  "})),
		scripted.Respond(scripted.RespondInput{Markdown: "What would you like to know?", Decision: "clarify", Chips: []string{"Fees", "Refunds"}}),
	)
	h.handle(t, "?")
	if res := h.lastResults(t)[0]; !res.IsError || !strings.Contains(res.Content, "query") {
		t.Errorf("result = %+v", res)
	}
}

// A knowledge answer that cites no retrieved document is not trusted.
func TestSearchedButCitedNothingBecomesUnknown(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "Can I choose my courier in advance?"})),
		scripted.Respond(scripted.RespondInput{Markdown: "Yes, you can choose your courier.", Decision: "answered"}),
	)
	r := h.handle(t, "Can I choose in advance which courier will bring my order?")
	if r.Audit.Decision != uispec.Unknown || len(r.Audit.KBDocIDs) != 0 {
		t.Errorf("audit = %+v, want unknown", r.Audit)
	}
}

// An "answered" with no tool call is sent back once: a policy answer from
// the model's memory is not grounded. The model then searches and cites.
func TestAnswerWithoutAnyToolIsSentBackOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Respond(scripted.RespondInput{Markdown: "Delivery is free from 250 TL.", Decision: "answered"}),
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "free delivery"})),
		scripted.Respond(scripted.RespondInput{Markdown: "Delivery is free from 250 TL.", Decision: "answered", KBDocIDs: []string{"pol_delivery_fee_v2"}}),
	)
	r := h.handle(t, "When is delivery free?")
	sentBack := h.model.Requests()[1].Messages
	if res := sentBack[len(sentBack)-1].ToolResults[0]; !res.IsError || !strings.Contains(res.Content, "search_knowledge") {
		t.Errorf("the model was not sent back to search: %+v", res)
	}
	if r.Audit.Decision != uispec.Answered || !slices.Equal(r.Audit.KBDocIDs, []string{"pol_delivery_fee_v2"}) {
		t.Errorf("audit = %+v, want answered from pol_delivery_fee_v2", r.Audit)
	}
}

// Small talk needs no document: after the one send-back, the same answer is
// accepted, so a greeting does not loop.
func TestSmallTalkIsAcceptedAfterOneSendBack(t *testing.T) {
	t.Parallel()
	hello := scripted.Respond(scripted.RespondInput{Markdown: "Hello! How can I help?", Decision: "answered"})
	h := newHarness(t, hello, hello)
	r := h.handle(t, "hi")
	if n := len(h.model.Requests()); n != 2 || r.Audit.Decision != uispec.Answered {
		t.Errorf("%d model calls, decision %s; want 2 calls and answered", n, r.Audit.Decision)
	}
}

// A turn that never searched the knowledge base keeps its decision.
func TestDataAnswerWithoutSearchStaysAnswered(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("get_cart", map[string]any{})),
		scripted.Respond(scripted.RespondInput{Markdown: "Your cart.", Show: []string{"cart"}, Decision: "answered"}),
	)
	if r := h.handle(t, "What is in my cart?"); r.Audit.Decision != uispec.Answered {
		t.Errorf("decision = %s, want answered", r.Audit.Decision)
	}
}

// Case rule 7: an announcement says Ege Balık is closed, but restaurants.json
// has it open. Every announcement in the results says that restaurant data
// decides current state; policies do not carry the note.
func TestAnnouncementsSayRestaurantDataWins(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "Ege Balık temporarily closed"})),
		scripted.Respond(scripted.RespondInput{Markdown: "Ege Balık is open.", Decision: "answered"}),
	)
	h.handle(t, "Is Ege Balık open?")
	var res struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(h.lastResults(t)[0].Content), &res); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range res.Data {
		note, has := d["current_state"].(string)
		switch {
		case d["category"] == "announcement" && (!has || !strings.Contains(note, "not authoritative")):
			t.Errorf("announcement %v has no current_state note", d["id"])
		case d["category"] != "announcement" && has:
			t.Errorf("%s %v carries the announcement note", d["category"], d["id"])
		}
		found = found || d["id"] == "ann_023"
	}
	if !found {
		t.Fatalf("ann_023 (Ege Balık temporarily closed) was not retrieved: %v", res.Data)
	}
}
