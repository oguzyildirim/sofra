package domain

import (
	"errors"
	"fmt"
)

// MaxQty is the largest quantity of one item in an order. The cap keeps
// price × qty far below the int64 limit, so money math stays exact.
const MaxQty = 99

// Quote errors.
var (
	ErrEmptyOrder  = errors.New("no items")
	ErrInvalidQty  = fmt.Errorf("quantity must be between 1 and %d", MaxQty)
	ErrUnknownItem = errors.New("item is not on the menu")
)

// DeliveryPolicy holds the free delivery threshold. The current policy
// (pol_delivery_fee_v2) overrides every restaurant's own fee above it.
type DeliveryPolicy struct {
	FreeThreshold Money
}

// CurrentDeliveryPolicy is the policy in force on the reference date.
func CurrentDeliveryPolicy() DeliveryPolicy {
	return DeliveryPolicy{FreeThreshold: TL(250)}
}

// QuoteLine is one priced line of a quote.
type QuoteLine struct {
	Item  MenuItem
	Qty   int
	Total Money
}

// Quote is the result of quote_checkout: the only source of order totals.
type Quote struct {
	RestaurantID          string
	Lines                 []QuoteLine
	Subtotal              Money
	DeliveryFee           Money
	Total                 Money
	MinOrder              Money
	MeetsMinimum          bool
	FreeDeliveryThreshold Money
}

// Checkout prices orders. No other code computes subtotals, fees or totals.
type Checkout struct {
	policy DeliveryPolicy
}

// NewCheckout returns a Checkout that applies the given delivery policy.
func NewCheckout(policy DeliveryPolicy) Checkout {
	return Checkout{policy: policy}
}

// Quote prices the lines at the restaurant, in the case's order: subtotal,
// minimum (against the subtotal), delivery fee (0 at or above the
// threshold), total. Repeated items are merged in first-seen order.
// Unavailable items are still priced; the order gates decide about them.
func (c Checkout) Quote(r Restaurant, lines []Line) (Quote, error) {
	merged, err := MergeLines(lines)
	if err != nil {
		return Quote{}, err
	}
	q := Quote{
		RestaurantID:          r.ID,
		MinOrder:              r.MinOrder,
		FreeDeliveryThreshold: c.policy.FreeThreshold,
	}
	for _, l := range merged {
		item, ok := r.Item(l.ItemID)
		if !ok {
			return Quote{}, fmt.Errorf("%w: %s", ErrUnknownItem, l.ItemID)
		}
		total := item.Price.Times(l.Qty)
		q.Lines = append(q.Lines, QuoteLine{Item: item, Qty: l.Qty, Total: total})
		q.Subtotal += total
	}
	q.MeetsMinimum = q.Subtotal >= r.MinOrder
	if q.Subtotal < c.policy.FreeThreshold {
		q.DeliveryFee = r.DeliveryFee
	}
	q.Total = q.Subtotal + q.DeliveryFee
	return q, nil
}

// MergeLines adds up repeated items and rejects empty or invalid lines.
func MergeLines(lines []Line) ([]Line, error) {
	if len(lines) == 0 {
		return nil, ErrEmptyOrder
	}
	var out []Line
	index := map[string]int{}
	for _, l := range lines {
		if l.Qty < 1 {
			return nil, fmt.Errorf("%w: %s", ErrInvalidQty, l.ItemID)
		}
		if l.Qty > MaxQty {
			return nil, fmt.Errorf("%w: %s", ErrInvalidQty, l.ItemID)
		}
		if i, ok := index[l.ItemID]; ok {
			out[i].Qty += l.Qty
			if out[i].Qty > MaxQty {
				return nil, fmt.Errorf("%w: %s", ErrInvalidQty, l.ItemID)
			}
			continue
		}
		index[l.ItemID] = len(out)
		out = append(out, l)
	}
	return out, nil
}
