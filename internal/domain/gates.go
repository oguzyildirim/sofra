package domain

import (
	"errors"
	"fmt"
)

// Gate is one check before a command. A closed gate stops the command.
type Gate string

// The gates, as the verification_gate block names them.
const (
	GateOutOfServiceArea Gate = "out_of_service_area"
	GateItemUnavailable  Gate = "item_unavailable"
	GateAge18Plus        Gate = "age_18_plus"
	GateMinOrder         Gate = "min_order"
	GateSufficientFunds  Gate = "sufficient_funds"
	GateNotCancellable   Gate = "not_cancellable"
	GateTipWindowExpired Gate = "tip_window_expired"
)

// ErrInsufficientFunds means neither the wallet nor a saved card can pay.
var ErrInsufficientFunds = errors.New("insufficient funds")

// PaymentPlan is how an amount is paid: the wallet first, the rest from the
// saved card.
type PaymentPlan struct {
	Wallet Money
	Card   Money
}

// PlanPayment splits an amount between the wallet and the card.
func PlanPayment(u User, amount Money) (PaymentPlan, error) {
	if u.WalletBalance >= amount {
		return PaymentPlan{Wallet: amount}, nil
	}
	if !u.HasCard {
		return PaymentPlan{}, ErrInsufficientFunds
	}
	wallet := max(u.WalletBalance, 0)
	return PaymentPlan{Wallet: wallet, Card: amount - wallet}, nil
}

// GateCheck is the result of a gate check. Gate is empty when every gate is
// open; then Quote and Plan describe the order.
type GateCheck struct {
	Gate  Gate
	Quote Quote
	Plan  PaymentPlan
}

// Open reports whether every gate is open.
func (g GateCheck) Open() bool { return g.Gate == "" }

// OrderGates runs the gates of each command, in the case's order, and stops
// at the first closed gate.
type OrderGates struct {
	checkout Checkout
}

// NewOrderGates returns the gates; totals come from checkout.
func NewOrderGates(checkout Checkout) OrderGates { return OrderGates{checkout: checkout} }

// PlaceOrder checks, in the case's order: service area, items (on the menu
// and available), age, minimum order, payment. The service area comes first,
// so it is checked even before the items are. An error means the input is
// invalid (no items, a quantity outside 1..MaxQty).
func (g OrderGates) PlaceOrder(u User, r Restaurant, lines []Line) (GateCheck, error) {
	if !r.DeliversTo(u.District) {
		return GateCheck{Gate: GateOutOfServiceArea}, nil
	}
	merged, err := MergeLines(lines)
	if err != nil {
		return GateCheck{}, err
	}
	ageRestricted := false
	for _, l := range merged {
		item, ok := r.Item(l.ItemID)
		if !ok || !item.Available {
			return GateCheck{Gate: GateItemUnavailable}, nil
		}
		ageRestricted = ageRestricted || item.AgeRestricted
	}
	if ageRestricted && !u.AgeVerified {
		return GateCheck{Gate: GateAge18Plus}, nil
	}
	q, err := g.checkout.Quote(r, merged)
	if err != nil {
		return GateCheck{}, fmt.Errorf("quote order: %w", err)
	}
	if !q.MeetsMinimum {
		return GateCheck{Gate: GateMinOrder, Quote: q}, nil
	}
	plan, err := PlanPayment(u, q.Total)
	if errors.Is(err, ErrInsufficientFunds) {
		return GateCheck{Gate: GateSufficientFunds, Quote: q}, nil
	}
	return GateCheck{Quote: q, Plan: plan}, nil
}

// CancelOrder checks the one cancel gate: only a received order (not yet
// being prepared) can be cancelled.
func (g OrderGates) CancelOrder(o Order) Gate {
	if o.Status != OrderReceived {
		return GateNotCancellable
	}
	return ""
}
