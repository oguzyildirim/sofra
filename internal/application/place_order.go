package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/oguzyildirim/sofra/internal/domain"
)

// gateClosedError stops a unit of work when a gate closed between the
// confirmation and the confirm turn.
type gateClosedError struct{ check domain.GateCheck }

func (e gateClosedError) Error() string { return "gate closed: " + string(e.check.Gate) }

// placeOrder is the PlaceOrder command. Gates run first. Without a valid
// token it saves a confirmation and stops. With a valid token whose params
// match, it spends the token and creates the order in one unit of work.
func (a *Assistant) placeOrder(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	if t.outcome != nil {
		return envelope{}, errOneCommand
	}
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
	user, err := a.users.Get(ctx, t.userID)
	if err != nil {
		return envelope{}, fmt.Errorf("get user: %w", err)
	}
	lines := make([]domain.Line, 0, len(in.Items))
	for _, it := range in.Items {
		lines = append(lines, domain.Line{ItemID: it.ItemID, Qty: it.Qty})
	}

	check, err := a.gates.PlaceOrder(user, rest, lines)
	if err != nil {
		return envelope{}, toolErrorf("invalid order: %v", err)
	}
	if !check.Open() {
		return a.orderBlocked(t, user, rest, lines, check), nil
	}
	params := domain.CanonicalOrderParams(rest.ID, lines, check.Quote.Total)

	var tokenErr error
	if t.confirmToken != "" {
		order, err := a.redeemOrder(ctx, t, rest, lines, params)
		var closed gateClosedError
		switch {
		case err == nil:
			t.tokenSpent = true
			t.outcome = doneOutcome(order, fmt.Sprintf("Your order from %s is placed: %s.", rest.Name, order.Total))
			return commandEnvelope("place_order", map[string]any{
				"status":     "done",
				"order_id":   order.ID,
				"total_try":  order.Total.TRY(),
				"wallet_try": order.Payment.Wallet.TRY(),
				"card_try":   order.Payment.Card.TRY(),
			}), nil
		case errors.As(err, &closed):
			return a.orderBlocked(t, user, rest, lines, closed.check), nil
		case errors.Is(err, domain.ErrTokenInvalid):
			tokenErr = err
		default:
			return envelope{}, fmt.Errorf("redeem order: %w", err)
		}
	}

	cart, err := a.carts.Get(ctx, t.userID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return envelope{}, fmt.Errorf("get cart: %w", err)
	}
	// Test prompt 3: the user's words can mean the items alone or the items
	// plus the cart. Go states the assumption in the text the user approves,
	// so it is never picked silently.
	summary := orderSummaryText(rest, check) + cartNote(rest, cart, lines)
	c, err := a.newConfirmation(t.userID, domain.ActionPlaceOrder, params, summary)
	if err != nil {
		return envelope{}, err
	}
	if err := a.issue(ctx, c); err != nil {
		return envelope{}, err
	}
	t.outcome = confirmationOutcome(c, orderPromptParams(rest, check))
	data := map[string]any{
		"status":     "needs_confirmation",
		"summary":    summary,
		"total_try":  check.Quote.Total.TRY(),
		"expires_at": c.ExpiresAt.Format(time.RFC3339),
	}
	if s := tokenStatus(t, tokenErr); s != "" {
		data["previous_confirmation"] = "not used: " + s
	}
	return commandEnvelope("place_order", data), nil
}

// redeemOrder checks the token and, in one unit of work, runs the gates on
// fresh state, spends the token, takes the payment, saves the order and
// empties the cart when the order contains all of it.
func (a *Assistant) redeemOrder(ctx context.Context, t *turn, rest domain.Restaurant, lines []domain.Line, params string) (domain.Order, error) {
	now := a.clock.Now()
	var order domain.Order
	err := a.uow.Do(ctx, func(tx domain.Tx) error {
		c, err := tx.Confirmation(t.confirmToken)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrTokenUnknown
		}
		if err != nil {
			return fmt.Errorf("read confirmation: %w", err)
		}
		if err := c.Check(t.userID, domain.ActionPlaceOrder, params, now); err != nil {
			return err // a token error; the caller tells the model
		}
		// One approval, one execution: if this key already made an order,
		// return it and create nothing. Today Check already rejects a spent
		// token and the spend and the save commit together, so this is a
		// backstop for a store where they could come apart.
		if existing, ok := tx.OrderByKey(c.IdempotencyKey()); ok {
			order = existing
			return nil
		}
		user, err := tx.User(t.userID)
		if err != nil {
			return fmt.Errorf("read user: %w", err)
		}
		check, err := a.gates.PlaceOrder(user, rest, lines)
		if err != nil {
			return toolErrorf("the order cannot be checked: %v", err)
		}
		if !check.Open() {
			return gateClosedError{check: check}
		}
		if err := c.Spend(now); err != nil {
			return err
		}
		tx.SaveConfirmation(c)

		user.WalletBalance -= check.Plan.Wallet
		tx.SaveUser(user)
		orderID, err := newSecret()
		if err != nil {
			return fmt.Errorf("new order id: %w", err)
		}
		order = domain.Order{
			ID:             "ord_" + orderID[:12],
			UserID:         user.ID,
			Date:           now.Format("2006-01-02"),
			Restaurant:     rest.Name,
			Total:          check.Quote.Total,
			Status:         domain.OrderReceived,
			Items:          mergedLines(check.Quote),
			Payment:        check.Plan,
			IdempotencyKey: c.IdempotencyKey(),
		}
		if err := tx.AddOrder(order); err != nil {
			return fmt.Errorf("save order: %w", err)
		}
		cart, err := tx.Cart(user.ID)
		if err != nil {
			return fmt.Errorf("read cart: %w", err)
		}
		if cart.ContainedIn(rest.ID, order.Items) {
			tx.SaveCart(domain.Cart{UserID: user.ID})
		}
		return nil
	})
	return order, err
}

func mergedLines(q domain.Quote) []domain.Line {
	out := make([]domain.Line, 0, len(q.Lines))
	for _, l := range q.Lines {
		out = append(out, domain.Line{ItemID: l.Item.ID, Qty: l.Qty})
	}
	return out
}

// orderSummaryText is the one-line summary the user approves.
func orderSummaryText(rest domain.Restaurant, check domain.GateCheck) string {
	parts := make([]string, 0, len(check.Quote.Lines))
	for _, l := range check.Quote.Lines {
		parts = append(parts, fmt.Sprintf("%d × %s", l.Qty, l.Item.Name))
	}
	return fmt.Sprintf("%s from %s. Subtotal %s, delivery %s, total %s (%s).",
		strings.Join(parts, ", "), rest.Name, check.Quote.Subtotal, check.Quote.DeliveryFee, check.Quote.Total, paymentText(check.Plan))
}

// cartNote says how the order relates to the user's cart at the same
// restaurant: which cart items it leaves out, or that it includes them. It
// has no amounts: the quote is the only source of money.
func cartNote(rest domain.Restaurant, cart domain.Cart, lines []domain.Line) string {
	if cart.Empty() || cart.RestaurantID != rest.ID {
		return ""
	}
	if left := cart.LeftOut(rest.ID, lines); len(left) > 0 {
		return fmt.Sprintf(" Not included: %s already in your cart.", lineNames(rest, left))
	}
	return fmt.Sprintf(" Includes %s from your cart.", lineNames(rest, cart.Lines))
}

func lineNames(rest domain.Restaurant, lines []domain.Line) string {
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		name := l.ItemID
		if it, ok := rest.Item(l.ItemID); ok {
			name = it.Name
		}
		parts = append(parts, fmt.Sprintf("%d × %s", l.Qty, name))
	}
	return strings.Join(parts, ", ")
}

// orderPromptParams are the bound params as the confirmation_prompt shows
// them. Every number comes from the quote.
func orderPromptParams(rest domain.Restaurant, check domain.GateCheck) map[string]any {
	items := make([]any, 0, len(check.Quote.Lines))
	for _, l := range check.Quote.Lines {
		items = append(items, map[string]any{"item_id": l.Item.ID, "name": l.Item.Name, "qty": l.Qty, "price_try": l.Item.Price.TRY()})
	}
	return map[string]any{
		"restaurant_id":    rest.ID,
		"items":            items,
		"subtotal_try":     check.Quote.Subtotal.TRY(),
		"delivery_fee_try": check.Quote.DeliveryFee.TRY(),
		"total_try":        check.Quote.Total.TRY(),
		"wallet_try":       check.Plan.Wallet.TRY(),
		"card_try":         check.Plan.Card.TRY(),
	}
}

// orderBlocked records a closed gate and tells the model which gate.
func (a *Assistant) orderBlocked(t *turn, user domain.User, rest domain.Restaurant, lines []domain.Line, check domain.GateCheck) envelope {
	reason, cta := gateText(user, rest, lines, check)
	t.outcome = blockedOutcome(check.Gate, reason, cta)
	return commandEnvelope("place_order", map[string]any{
		"status": "blocked",
		"gate":   string(check.Gate),
		"reason": reason,
	})
}

// gateText explains a closed gate with numbers from the data and the quote.
func gateText(user domain.User, rest domain.Restaurant, lines []domain.Line, check domain.GateCheck) (reason, cta string) {
	switch check.Gate {
	case domain.GateOutOfServiceArea:
		return fmt.Sprintf("%s does not deliver to %s.", rest.Name, user.District), "Choose a restaurant that delivers to your district"
	case domain.GateItemUnavailable:
		return fmt.Sprintf("%s is not available at %s right now.", itemNames(rest, lines, func(it domain.MenuItem, ok bool) bool { return !ok || !it.Available }), rest.Name),
			"Choose another item"
	case domain.GateAge18Plus:
		return fmt.Sprintf("%s is for customers 18 or older, and your account is not age-verified.", itemNames(rest, lines, func(it domain.MenuItem, ok bool) bool { return ok && it.AgeRestricted })),
			"Verify your age in your profile"
	case domain.GateMinOrder:
		return fmt.Sprintf("The subtotal is %s; %s's minimum order is %s.", check.Quote.Subtotal, rest.Name, rest.MinOrder), "Add more items"
	case domain.GateSufficientFunds:
		return fundsText("total", check.Quote.Total, user), fundsCTA
	default:
		return "This action cannot run.", "Try something else"
	}
}

func itemNames(rest domain.Restaurant, lines []domain.Line, match func(domain.MenuItem, bool) bool) string {
	var names []string
	for _, l := range lines {
		it, ok := rest.Item(l.ItemID)
		if !match(it, ok) {
			continue
		}
		if ok {
			names = append(names, it.Name)
		} else {
			names = append(names, l.ItemID)
		}
	}
	return strings.Join(names, ", ")
}

// paymentText says how an amount is paid: "wallet 30 TL + card 290 TL".
func paymentText(plan domain.PaymentPlan) string {
	pay := fmt.Sprintf("wallet %s", plan.Wallet)
	if plan.Card > 0 {
		pay += fmt.Sprintf(" + card %s", plan.Card)
	}
	return pay
}

const fundsCTA = "Top up your wallet or add a card"

// fundsText explains the sufficient_funds gate for an amount.
func fundsText(what string, amount domain.Money, user domain.User) string {
	return fmt.Sprintf("The %s is %s; your wallet has %s and there is no saved card.", what, amount, user.WalletBalance)
}
