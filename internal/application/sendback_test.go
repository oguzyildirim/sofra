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
		{Markdown: "I can't find this in the help pages.", Decision: "unknown", AsksFor: "none"},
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

// "Order from Burger Stop" names a restaurant that delivers but no items.
// The place_order call with an empty list is not a failed action: the model
// may ask which items (clarify), and nothing is shown as failed.
func TestOrderWithoutItemsMayAskWhichItems(t *testing.T) {
	t.Parallel()
	ask := scripted.Respond(scripted.RespondInput{
		Markdown: "Which items would you like from Burger Stop?", Decision: "clarify",
		Chips: []string{"Cheeseburger", "Show the menu"}, AsksFor: "order",
	})
	tests := []struct {
		name  string
		final application.ModelTurn
		req   application.Request
		want  uispec.Decision
		error bool
	}{
		{"the model asks which items", ask, application.Request{UserID: "u_ok", Message: "Order from Burger Stop"}, uispec.Clarify, false},
		{"the model claims it answered", asks("order", "answered", "Done."),
			application.Request{UserID: "u_ok", Message: "Order from Burger Stop"}, uispec.Refused, true},
		{"never on a confirm turn", ask, confirmReq("ct_made_up", "Confirm."), uispec.Refused, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, placeOrder("rst_04", []item{}), tt.final)
			before := h.store.Snapshot()
			r := h.handleReq(t, tt.req)
			_, hasError := blockOf[uispec.Error](r)
			if r.Audit.Decision != tt.want || hasError != tt.error || r.Has("confirmation_prompt") {
				t.Errorf("decision %s, error block %v, blocks %+v; want %s, error block %v, no prompt",
					r.Audit.Decision, hasError, r.Blocks, tt.want, tt.error)
			}
			if !strings.Contains(h.lastResults(t)[0].Content, "Burger Stop delivers to the user") {
				t.Errorf("tool result = %q, want it to say the restaurant delivers", h.lastResults(t)[0].Content)
			}
			if !reflect.DeepEqual(before, h.store.Snapshot()) {
				t.Error("the store changed")
			}
		})
	}
}

// Test prompt 14 live: on the rejected confirm turn the answer showed the
// earlier order's order_summary, which reads as a new transaction. Go drops
// order cards on a turn whose token did not run.
func TestRejectedConfirmTurnShowsNoOrderCard(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		placeOrder("rst_04", cartPlusTwo), respond("Please confirm."),
		placeOrder("rst_04", cartPlusTwo), respond("Placed."),
		scripted.Tools(scripted.Call("list_orders", map[string]any{})),
		placeOrder("rst_04", cartPlusTwo),
		scripted.Respond(scripted.RespondInput{Markdown: "That token was used; here is a new confirmation.", Decision: "answered",
			Show: []string{"order:u_ok_o9", "order:u_ok_o1"}}),
	)
	prompt, _ := blockOf[uispec.ConfirmationPrompt](h.handle(t, "order everything"))
	h.handleReq(t, confirmReq(prompt.ConfirmToken, "confirm"))
	r := h.handleReq(t, confirmReq(prompt.ConfirmToken, "Confirm my order again with the same confirm_token."))
	if r.Has("order_summary") || !r.Has("confirmation_prompt") {
		t.Errorf("blocks = %v, want a new confirmation_prompt and no order_summary", blockTypes(r))
	}
}

// The order card still shows when nothing was confirmed (test prompt 7).
func TestOrderCardsShowWithoutAToken(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("list_orders", map[string]any{})),
		scripted.Respond(scripted.RespondInput{Markdown: "Your orders.", Decision: "answered", Show: []string{"order:u_ok_o9"}}),
	)
	if r := h.handle(t, "Show my recent orders"); !r.Has("order_summary") {
		t.Errorf("blocks = %v, want the order card", blockTypes(r))
	}
}

// A plain-text ending skipped every respond check. Now it is sent back, and
// an order request still has to reach the gates.
func TestPlainTextOrderAnswerStillReachesTheGates(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Text("Künefe is unavailable, so I can't order it."),
		asks("order", "refused", "Künefe is unavailable."),
		placeOrder("rst_01", []item{{"item_id": "itm_003", "qty": 1}}),
		asks("order", "refused", "Künefe is unavailable."),
	)
	r := h.handle(t, "Order künefe from Köfteci Ramiz")
	if g, ok := blockOf[uispec.VerificationGate](r); !ok || g.Requirement != "item_unavailable" || r.Audit.Decision != uispec.Blocked {
		t.Errorf("response = %+v, want the item_unavailable gate", r)
	}
}

// Rule 6: no free HTML or JS. A tag in the text or a chip sends respond back
// with an error; plain markdown with "<" or an autolink is fine.
func TestRespondRejectsHTML(t *testing.T) {
	t.Parallel()
	for _, bad := range []scripted.RespondInput{
		{Markdown: "Hi <script>alert(1)</script>", Decision: "answered"},
		{Markdown: "<b>Free</b> delivery", Decision: "answered"},
		{Markdown: "Pick one", Decision: "answered", Chips: []string{"<img src=x onerror=y>"}},
	} {
		h := newHarness(t, getUser, scripted.Respond(bad), scripted.Respond(scripted.RespondInput{Markdown: "Delivery is free from 250 TL < your total.", Decision: "answered"}))
		r := h.handle(t, "hi")
		res := h.model.Requests()[2].Messages
		if last := res[len(res)-1].ToolResults[0]; !last.IsError || !strings.Contains(last.Content, "HTML") {
			t.Errorf("%q: respond was not sent back: %+v", bad.Markdown, last)
		}
		if strings.Contains(responseText(r), "<script") || r.Audit.Decision != uispec.Answered {
			t.Errorf("%q: response = %+v", bad.Markdown, r)
		}
	}
	h := newHarness(t, getUser, scripted.Respond(scripted.RespondInput{Markdown: "See <https://sofra.example/help>. Fees are < 30 TL.", Decision: "answered"}))
	if r := h.handle(t, "hi"); len(h.model.Requests()) != 2 || r.Audit.Decision != uispec.Answered {
		t.Errorf("plain markdown was rejected: %+v", r)
	}
}

// A model that keeps quoting tags (an order note with HTML in it) is told
// once; then Go strips the tags, so the turn does not loop to the step limit.
func TestRespondHTMLIsStrippedAfterOneSendBack(t *testing.T) {
	t.Parallel()
	quote := scripted.RespondInput{Markdown: "Your note says: <script>alert(1)</script> leave at door", Decision: "answered",
		Chips: []string{"<b>OK</b>", "<i></i>"}}
	h := newHarness(t, scripted.Tools(scripted.Call("list_orders", map[string]any{})), scripted.Respond(quote), scripted.Respond(quote))
	r := h.handle(t, "What does my order note say?")
	if len(h.model.Requests()) != 3 || r.Audit.Decision != uispec.Answered {
		t.Fatalf("%d model calls, decision %s; want 3 calls and answered", len(h.model.Requests()), r.Audit.Decision)
	}
	text := responseText(r)
	if strings.Contains(text, "<script") || !strings.Contains(text, "leave at door") {
		t.Errorf("text = %q, want the tags removed and the words kept", text)
	}
	if s, ok := blockOf[uispec.SuggestedActions](r); !ok || len(s.Chips) != 1 || s.Chips[0] != "OK" {
		t.Errorf("chips = %+v, want only \"OK\"", s)
	}
}

func responseText(r uispec.Response) string {
	var b strings.Builder
	for _, bl := range r.Blocks {
		if tx, ok := bl.(uispec.Text); ok {
			b.WriteString(tx.Markdown)
		}
	}
	return b.String()
}

// A restaurant that delivers but does not match the cuisine filter is left
// out; it is never reported as "does not deliver".
func TestNamedRestaurantInTheAreaIsNotFlagged(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		scripted.Tools(scripted.Call("search_restaurants", map[string]any{"cuisine": "Turkish", "q": "Pizza"})),
		respond("No Turkish place matches."),
	)
	h.handle(t, "Turkish food at Pizza Locale?")

	var res struct {
		Data []map[string]any `json:"data"`
	}
	msgs := h.model.Requests()[1].Messages
	if err := json.Unmarshal([]byte(msgs[len(msgs)-1].ToolResults[0].Content), &res); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(res.Data, func(m map[string]any) bool { return m["id"] == "rst_02" }) {
		t.Errorf("search data = %v; Pizza Locale delivers to u_ok and must not be flagged", res.Data)
	}
}

// On a confirm turn the user asks for a different action, and it fails. The
// send-back must not push the model back to the pending order: the user
// moved on from it.
func TestConfirmTurnWithADifferentFailedAction(t *testing.T) {
	t.Parallel()
	h := newHarness(t,
		placeOrder("rst_04", cartPlusTwo), respond("Please confirm your order."),
		cancelOrder("u_ok_o99"), asks("cancel", "answered", "Done."),
		// What a send-back would make the model do: place the old order.
		placeOrder("rst_04", cartPlusTwo), respond("Your order is placed."),
	)
	p, _ := blockOf[uispec.ConfirmationPrompt](h.handle(t, "Order the cart and 2 cheeseburgers"))
	before := len(h.orders(t, "u_ok"))
	r := h.handleReq(t, confirmReq(p.ConfirmToken, "Actually cancel order u_ok_o99 instead"))

	if n := len(h.orders(t, "u_ok")); n != before {
		t.Fatalf("%d orders, want %d: the abandoned order was placed", n, before)
	}
	if e, ok := blockOf[uispec.Error](r); !ok || e.Code != "action_failed" || r.Audit.Decision != uispec.Refused {
		t.Errorf("decision %s, blocks %v; want refused with an action_failed block", r.Audit.Decision, r.Blocks)
	}
}
