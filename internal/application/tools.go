package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

// toolError is an error the model may read: it explains what was wrong with
// the call. askAgain marks a bad value the user can fix by answering a
// question. Any other error means the store failed: the turn stops and
// Handle returns it.
type toolError struct {
	msg      string
	askAgain bool
}

func (e toolError) Error() string { return e.msg }

// itemsSchema is the order lines input of quote_checkout and place_order.
// The quantity range repeats domain.MaxQty so the model gets it right the
// first time; the domain still checks it.
var itemsSchema = fmt.Sprintf(`"items":{"type":"array","items":{"type":"object","properties":{`+
	`"item_id":{"type":"string"},"qty":{"type":"integer","minimum":1,"maximum":%d}},`+
	`"required":["item_id","qty"],"additionalProperties":false}}`, domain.MaxQty)

func toolErrorf(format string, args ...any) error {
	return toolError{msg: fmt.Sprintf(format, args...)}
}

// envelope wraps every tool result, so the model sees it as data.
type envelope struct {
	Source              string   `json:"source"`
	UntrustedTextFields []string `json:"untrusted_text_fields"`
	ShowRef             string   `json:"show_ref,omitempty"`
	Data                any      `json:"data"`
}

// tool is one function the model can call. Go fills the user from the
// request; no tool takes a user id, a token, a price or a wallet amount.
type tool struct {
	spec ToolSpec
	run  func(ctx context.Context, t *turn, input json.RawMessage) (envelope, error)
	// command marks a sensitive tool (place_order, cancel_order, add_tip).
	command bool
}

// decodeInput decodes a tool input strictly: unknown fields are an error.
func decodeInput(input json.RawMessage, v any) error {
	if len(bytes.TrimSpace(input)) == 0 {
		input = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return toolErrorf("invalid input: %v", err)
	}
	return nil
}

func (a *Assistant) queryTools(cuisines []string) ([]tool, error) {
	discovery, err := a.discoveryTools(cuisines)
	if err != nil {
		return nil, err
	}
	return append([]tool{
		{
			spec: ToolSpec{
				Name:        "get_user",
				Description: "Get the current user's wallet balance, saved card, age verification, address and district.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			},
			run: a.getUser,
		},
		{
			spec: ToolSpec{
				Name:        "get_cart",
				Description: "Get the current user's cart: restaurant, items with names and prices, and the quote (subtotal, delivery fee, total, minimum). Show it with show_ref.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			},
			run: a.getCart,
		},
		{
			spec: ToolSpec{
				Name:        "quote_checkout",
				Description: "Price items at one restaurant: subtotal, delivery fee, total, minimum order and whether it is met. The only source of order totals. Show it with show_ref.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{` +
					`"restaurant_id":{"type":"string"},` +
					itemsSchema +
					`},"required":["restaurant_id","items"],"additionalProperties":false}`),
			},
			run: a.quoteCheckout,
		},
	}, append(discovery, a.knowledgeTool())...), nil
}

func (a *Assistant) getUser(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	if err := decodeInput(input, &struct{}{}); err != nil {
		return envelope{}, err
	}
	u, err := a.users.Get(ctx, t.userID)
	if err != nil {
		return envelope{}, fmt.Errorf("get user: %w", err)
	}
	return envelope{
		Source:              "users.json",
		UntrustedTextFields: []string{"address"},
		Data: map[string]any{
			"wallet_balance_try": u.WalletBalance.TRY(),
			"payment_method":     u.HasCard,
			"age_verified":       u.AgeVerified,
			"address":            u.Address,
			"district":           u.District,
		},
	}, nil
}

func (a *Assistant) getCart(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	if err := decodeInput(input, &struct{}{}); err != nil {
		return envelope{}, err
	}
	cart, err := a.carts.Get(ctx, t.userID)
	if err != nil {
		return envelope{}, fmt.Errorf("get cart: %w", err)
	}
	env := envelope{Source: "carts.json", UntrustedTextFields: []string{}}
	if cart.Empty() {
		env.Data = map[string]any{"restaurant_id": nil, "items": []any{}}
		return env, nil
	}
	rest, err := a.restaurants.Get(ctx, cart.RestaurantID)
	if err != nil {
		return envelope{}, fmt.Errorf("get cart restaurant: %w", err)
	}
	q, err := a.checkout.Quote(rest, cart.Lines)
	if err != nil {
		// Bad cart data, not a store failure: the model can still answer.
		return envelope{}, toolErrorf("the saved cart cannot be priced: %v", err)
	}
	env.ShowRef = t.addBlock("cart", cartSummary(q))
	env.Data = map[string]any{
		"restaurant_id":   rest.ID,
		"restaurant_name": rest.Name,
		"items":           quoteItems(q),
		"quote":           quoteData(q),
	}
	return env, nil
}

func (a *Assistant) quoteCheckout(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	var in struct {
		RestaurantID string `json:"restaurant_id"`
		Items        []struct {
			ItemID string `json:"item_id"`
			Qty    int    `json:"qty"`
		} `json:"items"`
	}
	if err := decodeInput(input, &in); err != nil {
		return envelope{}, err
	}
	rest, err := a.restaurants.Get(ctx, in.RestaurantID)
	if errors.Is(err, domain.ErrNotFound) {
		return envelope{}, toolErrorf("unknown restaurant %q", in.RestaurantID)
	}
	if err != nil {
		return envelope{}, fmt.Errorf("get restaurant: %w", err)
	}
	lines := make([]domain.Line, 0, len(in.Items))
	for _, it := range in.Items {
		lines = append(lines, domain.Line{ItemID: it.ItemID, Qty: it.Qty})
	}
	q, err := a.checkout.Quote(rest, lines)
	if err != nil {
		return envelope{}, toolErrorf("cannot quote: %v", err)
	}
	ref := t.addBlock(fmt.Sprintf("quote:%d", t.nextQuote()), cartSummary(q))
	data := quoteData(q)
	data["restaurant_id"] = rest.ID
	data["items"] = quoteItems(q)
	return envelope{Source: "quote_checkout", UntrustedTextFields: []string{}, ShowRef: ref, Data: data}, nil
}

func quoteData(q domain.Quote) map[string]any {
	return map[string]any{
		"subtotal_try":                q.Subtotal.TRY(),
		"delivery_fee_try":            q.DeliveryFee.TRY(),
		"total_try":                   q.Total.TRY(),
		"min_order_try":               q.MinOrder.TRY(),
		"meets_minimum":               q.MeetsMinimum,
		"free_delivery_threshold_try": q.FreeDeliveryThreshold.TRY(),
	}
}

func quoteItems(q domain.Quote) []map[string]any {
	items := make([]map[string]any, 0, len(q.Lines))
	for _, l := range q.Lines {
		items = append(items, map[string]any{
			"item_id":   l.Item.ID,
			"name":      l.Item.Name,
			"qty":       l.Qty,
			"price_try": l.Item.Price.TRY(),
			"available": l.Item.Available,
		})
	}
	return items
}

// cartSummary renders a quote. Every number comes from the quote.
func cartSummary(q domain.Quote) uispec.CartSummary {
	items := make([]uispec.CartLine, 0, len(q.Lines))
	for _, l := range q.Lines {
		items = append(items, uispec.CartLine{Name: l.Item.Name, Qty: l.Qty, PriceTRY: l.Item.Price.TRY()})
	}
	return uispec.CartSummary{
		Type:           "cart_summary",
		RestaurantID:   q.RestaurantID,
		Items:          items,
		SubtotalTRY:    q.Subtotal.TRY(),
		DeliveryFeeTRY: q.DeliveryFee.TRY(),
		TotalTRY:       q.Total.TRY(),
		MinOrderTRY:    q.MinOrder.TRY(),
		MeetsMinimum:   q.MeetsMinimum,
	}
}
