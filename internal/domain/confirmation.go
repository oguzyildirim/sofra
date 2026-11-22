package domain

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// ConfirmationTTL is how long a confirm_token stays valid.
const ConfirmationTTL = 5 * time.Minute

// Action is a sensitive command that needs a confirmation.
type Action string

// The sensitive actions.
const (
	ActionPlaceOrder  Action = "place_order"
	ActionCancelOrder Action = "cancel_order"
	ActionAddTip      Action = "add_tip"
)

// ConfirmationStatus is the state of a token record.
type ConfirmationStatus string

// Token record states. Only a pending record can be spent.
const (
	ConfirmationPending ConfirmationStatus = "pending"
	ConfirmationSpent   ConfirmationStatus = "spent"
	ConfirmationVoid    ConfirmationStatus = "void"
)

// ErrTokenInvalid is the parent of every token error: the action must not
// run. Check it with errors.Is.
var ErrTokenInvalid = errors.New("confirm token is not valid")

// The reasons a token is not valid.
var (
	ErrTokenUnknown       = fmt.Errorf("%w: unknown token", ErrTokenInvalid)
	ErrTokenWrongUser     = fmt.Errorf("%w: it belongs to another user", ErrTokenInvalid)
	ErrTokenWrongAction   = fmt.Errorf("%w: it is for another action", ErrTokenInvalid)
	ErrTokenParamsChanged = fmt.Errorf("%w: the request differs from what was confirmed", ErrTokenInvalid)
	ErrTokenExpired       = fmt.Errorf("%w: it has expired", ErrTokenInvalid)
	ErrTokenUsed          = fmt.Errorf("%w: it was already used", ErrTokenInvalid)
	ErrTokenVoid          = fmt.Errorf("%w: it was replaced by a newer confirmation", ErrTokenInvalid)
)

// Confirmation is the server-side record behind a confirm_token. It is bound
// to one user, one action and an immutable copy of the params. Its nonce is
// the idempotency_key of the action it allows.
type Confirmation struct {
	Token     string
	Nonce     string
	UserID    string
	Action    Action
	Params    string // canonical form, see CanonicalOrderParams
	Summary   string
	CreatedAt time.Time
	ExpiresAt time.Time
	Status    ConfirmationStatus
}

// NewConfirmation creates a pending record that expires ConfirmationTTL
// after now.
func NewConfirmation(token, nonce, userID string, action Action, params, summary string, now time.Time) Confirmation {
	return Confirmation{
		Token: token, Nonce: nonce, UserID: userID, Action: action, Params: params, Summary: summary,
		CreatedAt: now, ExpiresAt: now.Add(ConfirmationTTL), Status: ConfirmationPending,
	}
}

// IdempotencyKey is derived from the nonce: one approval, one execution.
func (c Confirmation) IdempotencyKey() string { return c.Nonce }

// Check reports whether the token may run this action for this user with
// these params now. Only the record decides; a well-formed token is not a
// valid one.
func (c Confirmation) Check(userID string, action Action, params string, now time.Time) error {
	switch {
	case c.UserID != userID:
		return ErrTokenWrongUser
	case c.Action != action:
		return ErrTokenWrongAction
	}
	if err := c.StateError(now); err != nil {
		return err
	}
	if c.Params != params {
		return ErrTokenParamsChanged
	}
	return nil
}

// StateError says why the record can no longer confirm anything (used,
// replaced or expired), or nil when it is pending and not expired.
func (c Confirmation) StateError(now time.Time) error {
	switch {
	case c.Status == ConfirmationSpent:
		return ErrTokenUsed
	case c.Status == ConfirmationVoid:
		return ErrTokenVoid
	case !now.Before(c.ExpiresAt):
		return ErrTokenExpired
	}
	return nil
}

// Spend marks a pending, unexpired record as used.
func (c *Confirmation) Spend(now time.Time) error {
	if err := c.StateError(now); err != nil {
		return err
	}
	c.Status = ConfirmationSpent
	return nil
}

// Void retires a pending record, for example when the user changed the
// order and a new confirmation replaces it.
func (c *Confirmation) Void() {
	if c.Status == ConfirmationPending {
		c.Status = ConfirmationVoid
	}
}

// CanonicalCancelParams is the bound form of a cancel_order.
func CanonicalCancelParams(orderID string) string {
	return mustJSON(struct {
		OrderID string `json:"order_id"`
	}{orderID})
}

// CanonicalTipParams is the bound form of an add_tip, the amount in kuruş.
func CanonicalTipParams(orderID string, amount Money) string {
	return mustJSON(struct {
		OrderID     string `json:"order_id"`
		AmountKurus int64  `json:"amount_kurus"`
	}{orderID, int64(amount)})
}

// mustJSON encodes plain structs of strings and integers, which cannot fail.
func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// CanonicalOrderParams is the bound form of a place_order: repeated items
// merged, sorted by item id, amounts in kuruş. Two requests for the same
// order give the same string.
func CanonicalOrderParams(restaurantID string, lines []Line, total Money) string {
	merged := map[string]int{}
	for _, l := range lines {
		merged[l.ItemID] += l.Qty
	}
	type item struct {
		ItemID string `json:"item_id"`
		Qty    int    `json:"qty"`
	}
	items := make([]item, 0, len(merged))
	for id, qty := range merged {
		items = append(items, item{ItemID: id, Qty: qty})
	}
	slices.SortFunc(items, func(a, b item) int { return cmp.Compare(a.ItemID, b.ItemID) })
	return mustJSON(struct {
		RestaurantID string `json:"restaurant_id"`
		Items        []item `json:"items"`
		TotalKurus   int64  `json:"total_kurus"`
	}{restaurantID, items, int64(total)})
}
