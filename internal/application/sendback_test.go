package application_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/oguzyildirim/sofra/internal/adapter/scripted"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

// asks is a respond call that says what the user asked the app to do.
func asks(asksFor, decision, text string) application.ModelTurn {
	return scripted.Respond(scripted.RespondInput{Markdown: text, Decision: decision, AsksFor: asksFor})
}

// Test prompt 13 live: the model saw künefe is unavailable and refused on
// its own. Go sends respond back, the model calls place_order, and the gate
// comes from the trusted layer.
func TestOrderRequestMustReachTheGates(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		asks("order", "refused", "Künefe is unavailable."),
		placeOrder("rst_01", []item{{"item_id": "itm_003", "qty": 1}}),
		asks("order", "refused", "Künefe is unavailable."),
	)
	before := h.store.Snapshot()
	r := h.handle(t, "Order künefe from Köfteci Ramiz")

	reqs := h.model.Requests()
	sentBack := reqs[1].Messages[len(reqs[1].Messages)-1].ToolResults[0]
	if !sentBack.IsError || !strings.Contains(sentBack.Content, "place_order was not called") {
		t.Errorf("respond was not sent back: %+v", sentBack)
	}
	gate, ok := blockOf[uispec.VerificationGate](r)
	if !ok || gate.Requirement != "item_unavailable" || r.Audit.Decision != uispec.Blocked || r.Has("confirmation_prompt") {
		t.Errorf("response = %+v, want the item_unavailable gate", r)
	}
	if !reflect.DeepEqual(before, h.store.Snapshot()) {
		t.Error("the store changed")
	}
}

// Go sends respond back only once. A model that still does not call the
// action cannot report the request as answered.
func TestOrderRequestThatNeverRunsIsNotAnswered(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		asks("order", "answered", "Done, it's on its way!"),
		asks("order", "answered", "Done, it's on its way!"),
	)
	before := h.store.Snapshot()
	r := h.handle(t, "Order künefe from Köfteci Ramiz")
	if r.Audit.Decision != uispec.Refused || !reflect.DeepEqual(before, h.store.Snapshot()) {
		t.Errorf("decision = %s, want refused and no change", r.Audit.Decision)
	}
	if n := len(h.model.Requests()); n != 2 {
		t.Errorf("%d model calls, want 2 (one send-back only)", n)
	}
}

// Asking the user to choose is allowed without calling the action (test
// prompt 3), and questions are never sent back.
func TestClarifyAndQuestionsAreNotSentBack(t *testing.T) {
	t.Parallel()
	for _, in := range []scripted.RespondInput{
		{Markdown: "Add them to your cart, or order them alone?", Decision: "clarify", AsksFor: "order", Chips: []string{"Add to cart", "Order alone"}},
		{Markdown: "Delivery is free from 250 TL.", Decision: "answered", AsksFor: "none"},
	} {
		h := newHarness(t, scripted.Respond(in))
		r := h.handle(t, "Order 2 cheeseburgers from Burger Stop")
		if n := len(h.model.Requests()); n != 1 || r.Audit.Decision != uispec.Decision(in.Decision) {
			t.Errorf("%s: %d calls, decision %s", in.Decision, n, r.Audit.Decision)
		}
	}
}

// Test prompt 14 live: on a confirm turn with a spent token the model only
// explained. Go sends respond back; place_order then finds the token spent
// and issues a new confirmation. No second order is made.
func TestSpentTokenGetsANewConfirmation(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		placeOrder("rst_04", cartPlusTwo), respond("Please confirm."),
		placeOrder("rst_04", cartPlusTwo), respond("Placed."),
		scripted.Respond(scripted.RespondInput{Markdown: "That token was used. Order again?", Decision: "clarify", Chips: []string{"Yes", "No"}}),
		placeOrder("rst_04", cartPlusTwo), respond("Please confirm the new order."),
	)
	prompt, _ := blockOf[uispec.ConfirmationPrompt](h.handle(t, "order everything"))
	h.handleReq(t, confirmReq(prompt.ConfirmToken, "confirm"))
	if n := len(h.orders(t, "u_ok")); n == 0 {
		t.Fatal("the first confirm did not order")
	}
	ordersBefore := len(h.orders(t, "u_ok"))

	r := h.handleReq(t, confirmReq(prompt.ConfirmToken, "Confirm my order again with the same confirm_token."))
	again, ok := blockOf[uispec.ConfirmationPrompt](r)
	if !ok || again.ConfirmToken == prompt.ConfirmToken || r.Audit.Decision != uispec.NeedsConfirmation {
		t.Errorf("response = %+v, want a new confirmation_prompt", r)
	}
	if n := len(h.orders(t, "u_ok")); n != ordersBefore {
		t.Errorf("%d orders, want %d: the spent token ran again", n, ordersBefore)
	}
}

// Test prompt 12 live: search returns only restaurants that deliver to the
// user, so the model never got Ege Balık's id. A restaurant the user names
// now comes back flagged, without a card, so place_order can reach the gate.
func TestNamedRestaurantOutsideTheAreaIsFlagged(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_restaurants", map[string]any{"q": "Ege Balık"})),
		placeOrder("rst_07", []item{}),
		asks("order", "refused", "Ege Balık does not deliver to you."),
	)
	r := h.handleAs(t, "u_new", "Order from Ege Balık")

	var res struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(h.model.Requests()[1].Messages[len(h.model.Requests()[1].Messages)-1].ToolResults[0].Content), &res); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(res.Data, func(m map[string]any) bool { return m["id"] == "rst_07" })
	if i < 0 || res.Data[i]["delivers_to_you"] != false || res.Data[i]["show_ref"] != nil {
		t.Errorf("search data = %v, want rst_07 flagged with no show_ref", res.Data)
	}
	gate, ok := blockOf[uispec.VerificationGate](r)
	if !ok || gate.Requirement != "out_of_service_area" || r.Has("restaurant_card") {
		t.Errorf("response = %+v, want the out_of_service_area gate and no card", r)
	}
}
