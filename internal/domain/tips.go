package domain

import (
	"errors"
	"fmt"
	"time"
)

// Tip rules (pol_tip and the case's "Money rules for tips"), kept in one
// place: the window, the cap, wallet-first payment and adding, never
// editing, a tip.
const (
	// TipWindowDays is how long after delivery a tip may be left. The order
	// date stands for the delivery date (assumptions.md).
	TipWindowDays = 7
	// TipMax is the upper cap for one tip; the order total is the other.
	TipMax = Money(500 * 100)
)

// ErrTipAmount means the tip is zero, negative or above the cap.
var ErrTipAmount = errors.New("tip amount is not allowed")

// Tip is one tip on an order. Tips are never edited: a second tip is added.
type Tip struct {
	Amount  Money
	Payment PaymentPlan
	// Key is the idempotency_key of the confirmation that paid it.
	Key string
}

// WithTip returns the order with one more tip.
func (o Order) WithTip(t Tip) Order {
	o.Tips = append(append([]Tip(nil), o.Tips...), t)
	return o
}

// TipTotal is the sum of the order's tips.
func (o Order) TipTotal() Money {
	var sum Money
	for _, t := range o.Tips {
		sum += t.Amount
	}
	return sum
}

// HasTip reports whether a tip with this idempotency key exists.
func (o Order) HasTip(key string) bool {
	for _, t := range o.Tips {
		if t.Key == key {
			return true
		}
	}
	return false
}

// TipCap is the most all tips on the order may add up to: the order total or
// 500 TL, the lower. It counts every tip together (assumptions.md).
func (o Order) TipCap() Money { return min(o.Total, TipMax) }

// TipRoom is how much more may be tipped on the order.
func (o Order) TipRoom() Money { return max(o.TipCap()-o.TipTotal(), 0) }

// CancelOrder checks the one cancel gate: only a received order (not yet
// being prepared) can be cancelled.
func (g OrderGates) CancelOrder(o Order) Gate {
	if o.Status != OrderReceived {
		return GateNotCancellable
	}
	return ""
}

// AddTip checks, in the case's order: the tip window, the amount (an error,
// not a gate), then payment. now must be the configured clock.
func (g OrderGates) AddTip(u User, o Order, amount Money, now time.Time) (GateCheck, error) {
	expired, err := tipWindowClosed(o, now)
	if err != nil {
		return GateCheck{}, err
	}
	if expired {
		return GateCheck{Gate: GateTipWindowExpired}, nil
	}
	if amount <= 0 || amount > o.TipRoom() {
		return GateCheck{}, fmt.Errorf("%w: a tip of %s on order %s must be more than 0 and at most %s "+
			"(all tips together are capped at %s; %s is already tipped)", ErrTipAmount, amount, o.ID, o.TipRoom(), o.TipCap(), o.TipTotal())
	}
	plan, err := PlanPayment(u, amount)
	switch {
	case errors.Is(err, ErrInsufficientFunds):
		return GateCheck{Gate: GateSufficientFunds}, nil
	case err != nil:
		return GateCheck{}, fmt.Errorf("plan tip payment: %w", err)
	}
	return GateCheck{Plan: plan}, nil
}

// tipWindowClosed reports whether the order can no longer get a tip:
// cancelled orders never can; delivered orders can for TipWindowDays full
// calendar days after the order date; received orders always can.
func tipWindowClosed(o Order, now time.Time) (bool, error) {
	switch o.Status {
	case OrderCancelled:
		return true, nil
	case OrderReceived:
		return false, nil
	}
	day, err := time.ParseInLocation("2006-01-02", o.Date, now.Location())
	if err != nil {
		return false, fmt.Errorf("order %s date %q: %w", o.ID, o.Date, err)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	days := int(today.Sub(day).Hours() / 24)
	return days > TipWindowDays, nil
}
