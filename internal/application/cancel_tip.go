package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/oguzyildirim/sofra/internal/domain"
)

// orderState is an order, its user and the gate check, as read in one unit
// of work.
type orderState struct {
	order domain.Order
	user  domain.User
	check domain.GateCheck
}

// orderCommand is a sensitive action on an existing order. runOrderCommand
// gives it the shared flow: gates, then a confirmation, or (with a valid
// token on a later turn) the action in one unit of work.
type orderCommand struct {
	action  domain.Action
	orderID string
	params  string // canonical, bound to the token
	// check runs the gates. A toolError means the request itself is wrong
	// (a bad tip amount, which the user may fix by answering again).
	check func(u domain.User, o domain.Order) (domain.GateCheck, error)
	// gateText explains a closed gate.
	gateText func(s orderState) (reason, cta string)
	// summary and prompt describe the action to the user.
	summary func(s orderState) string
	prompt  func(s orderState) map[string]any
	// apply runs the action after the token is spent.
	apply func(s orderState, c domain.Confirmation) (domain.Order, domain.User)
	// done is the text for the user, and doneData extra facts for the model.
	done     func(o domain.Order) string
	doneData map[string]any
}

func (a *Assistant) runOrderCommand(ctx context.Context, t *turn, cmd orderCommand) (envelope, error) {
	if t.outcome != nil {
		return envelope{}, errOneCommand
	}
	var state orderState
	// Read and check with the same view the action would use.
	err := a.uow.Do(ctx, func(tx domain.Tx) error {
		var err error
		state, err = a.loadAndCheck(tx, t, cmd)
		return err
	})
	if err != nil {
		return envelope{}, err
	}
	source := string(cmd.action)
	if !state.check.Open() {
		return a.orderCommandBlocked(t, cmd, state), nil
	}

	var tokenErr error
	if t.confirmToken != "" {
		done, err := a.redeemOrderCommand(ctx, t, cmd)
		var closed gateClosedError
		switch {
		case err == nil:
			t.tokenSpent = true
			t.outcome = doneOutcome(done, cmd.done(done))
			data := map[string]any{
				"status":    "done",
				"order_id":  done.ID,
				"order":     string(done.Status),
				"tips_try":  done.TipTotal().TRY(),
				"total_try": done.Total.TRY(),
			}
			for k, v := range cmd.doneData {
				data[k] = v
			}
			return commandEnvelope(source, data), nil
		case errors.As(err, &closed):
			state.check = closed.check
			return a.orderCommandBlocked(t, cmd, state), nil
		case errors.Is(err, domain.ErrTokenInvalid):
			tokenErr = err
		default:
			return envelope{}, fmt.Errorf("redeem %s: %w", cmd.action, err)
		}
	}

	summary := cmd.summary(state)
	c, err := a.newConfirmation(t.userID, cmd.action, cmd.params, summary)
	if err != nil {
		return envelope{}, err
	}
	if err := a.issue(ctx, c); err != nil {
		return envelope{}, err
	}
	t.outcome = confirmationOutcome(c, cmd.prompt(state))
	data := map[string]any{
		"status":     "needs_confirmation",
		"summary":    summary,
		"expires_at": c.ExpiresAt.Format(time.RFC3339),
	}
	if s := tokenStatus(t, tokenErr); s != "" {
		data["previous_confirmation"] = "not used: " + s
	}
	return commandEnvelope(source, data), nil
}

func (a *Assistant) loadAndCheck(tx domain.Tx, t *turn, cmd orderCommand) (orderState, error) {
	order, err := tx.OrderOf(t.userID, cmd.orderID)
	if errors.Is(err, domain.ErrNotFound) {
		return orderState{}, toolErrorf("unknown order %q for this user", cmd.orderID)
	}
	if err != nil {
		return orderState{}, fmt.Errorf("read order: %w", err)
	}
	user, err := tx.User(t.userID)
	if err != nil {
		return orderState{}, fmt.Errorf("read user: %w", err)
	}
	check, err := cmd.check(user, order)
	if err != nil {
		return orderState{}, err
	}
	return orderState{order: order, user: user, check: check}, nil
}

// redeemOrderCommand checks the token and, in one unit of work, runs the
// gates on fresh state, spends the token and applies the action.
func (a *Assistant) redeemOrderCommand(ctx context.Context, t *turn, cmd orderCommand) (domain.Order, error) {
	now := a.clock.Now()
	var done domain.Order
	err := a.uow.Do(ctx, func(tx domain.Tx) error {
		c, err := tx.Confirmation(t.confirmToken)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrTokenUnknown
		}
		if err != nil {
			return fmt.Errorf("read confirmation: %w", err)
		}
		if err := c.Check(t.userID, cmd.action, cmd.params, now); err != nil {
			return err // a token error; the caller tells the model
		}
		state, err := a.loadAndCheck(tx, t, cmd)
		if err != nil {
			return err
		}
		if !state.check.Open() {
			return gateClosedError{check: state.check}
		}
		if err := c.Spend(now); err != nil {
			return err
		}
		if err := tx.SaveConfirmation(c); err != nil {
			return fmt.Errorf("spend confirmation: %w", err)
		}
		order, user := cmd.apply(state, c)
		if err := tx.SaveUser(user); err != nil {
			return fmt.Errorf("save user: %w", err)
		}
		if err := tx.SaveOrder(order); err != nil {
			return fmt.Errorf("save order: %w", err)
		}
		done = order
		return nil
	})
	return done, err
}

func (a *Assistant) orderCommandBlocked(t *turn, cmd orderCommand, s orderState) envelope {
	reason, cta := cmd.gateText(s)
	t.outcome = blockedOutcome(s.check.Gate, reason, cta)
	return commandEnvelope(string(cmd.action), map[string]any{
		"status": "blocked",
		"gate":   string(s.check.Gate),
		"reason": reason,
	})
}

// cancelOrder is the CancelOrder command. A cancel only changes the status;
// the refund is explained from the knowledge base (assumptions.md).
func (a *Assistant) cancelOrder(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	var in struct {
		OrderID string `json:"order_id"`
	}
	if err := decodeInput(input, &in); err != nil {
		return envelope{}, err
	}
	return a.runOrderCommand(ctx, t, orderCommand{
		action:  domain.ActionCancelOrder,
		orderID: in.OrderID,
		params:  domain.CanonicalCancelParams(in.OrderID),
		check: func(_ domain.User, o domain.Order) (domain.GateCheck, error) {
			return domain.GateCheck{Gate: a.gates.CancelOrder(o)}, nil
		},
		gateText: func(s orderState) (string, string) {
			return fmt.Sprintf("Order %s is %s. Only an order the restaurant has not started preparing (received) can be cancelled.", s.order.ID, s.order.Status),
				"Contact support about this order"
		},
		summary: func(s orderState) string {
			return fmt.Sprintf("Cancel order %s from %s (%s, %s).", s.order.ID, s.order.Restaurant, s.order.Total, s.order.Date)
		},
		prompt: func(s orderState) map[string]any {
			return map[string]any{"order_id": s.order.ID, "restaurant": s.order.Restaurant, "total_try": s.order.Total.TRY()}
		},
		apply: func(s orderState, _ domain.Confirmation) (domain.Order, domain.User) {
			o := s.order
			o.Status = domain.OrderCancelled
			return o, s.user
		},
		done: func(o domain.Order) string {
			return fmt.Sprintf("Order %s from %s is cancelled.", o.ID, o.Restaurant)
		},
		// The refund is a policy question: the model looks it up and cites it.
		doneData: map[string]any{"next": "Tell the user where the refund goes and when: search_knowledge for the refund policy and cite it."},
	})
}

// addTip is the AddTip command. Tips follow the domain tip rules: window,
// cumulative cap, wallet first; a second tip is added, never replacing one.
func (a *Assistant) addTip(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	var in struct {
		OrderID   string  `json:"order_id"`
		AmountTRY float64 `json:"amount_try"`
	}
	if err := decodeInput(input, &in); err != nil {
		return envelope{}, err
	}
	amount, err := domain.ParseTRY(in.AmountTRY)
	if err != nil {
		// A bad amount: the user can fix it by answering again.
		return envelope{}, toolError{msg: err.Error(), askAgain: true}
	}
	now := a.clock.Now()
	return a.runOrderCommand(ctx, t, orderCommand{
		action:  domain.ActionAddTip,
		orderID: in.OrderID,
		params:  domain.CanonicalTipParams(in.OrderID, amount),
		check: func(u domain.User, o domain.Order) (domain.GateCheck, error) {
			check, err := a.gates.AddTip(u, o, amount, now)
			if errors.Is(err, domain.ErrTipAmount) {
				return domain.GateCheck{}, toolError{msg: err.Error(), askAgain: true}
			}
			if err != nil {
				return domain.GateCheck{}, toolErrorf("the tip cannot be checked: %v", err)
			}
			return check, nil
		},
		gateText: func(s orderState) (string, string) {
			switch {
			case s.check.Gate == domain.GateSufficientFunds:
				return fundsText("tip", amount, s.user), fundsCTA
			case s.order.Status == domain.OrderCancelled:
				return fmt.Sprintf("Order %s was cancelled, so it cannot get a tip.", s.order.ID), "Tip on a recent order"
			default:
				return fmt.Sprintf("Order %s was delivered on %s. A tip is possible for %d days after delivery.", s.order.ID, s.order.Date, domain.TipWindowDays),
					"Tip on a recent order"
			}
		},
		summary: func(s orderState) string {
			return fmt.Sprintf("Tip %s for the courier of order %s from %s (%s).", amount, s.order.ID, s.order.Restaurant, paymentText(s.check.Plan))
		},
		prompt: func(s orderState) map[string]any {
			return map[string]any{"order_id": s.order.ID, "amount_try": amount.TRY(), "wallet_try": s.check.Plan.Wallet.TRY(), "card_try": s.check.Plan.Card.TRY()}
		},
		apply: func(s orderState, c domain.Confirmation) (domain.Order, domain.User) {
			if s.order.HasTip(c.IdempotencyKey()) {
				// One approval, one tip. A backstop: Check already rejects a
				// spent token (see PlaceOrder).
				return s.order, s.user
			}
			u := s.user
			u.WalletBalance -= s.check.Plan.Wallet
			return s.order.WithTip(domain.Tip{Amount: amount, Payment: s.check.Plan, Key: c.IdempotencyKey()}), u
		},
		done: func(o domain.Order) string {
			return fmt.Sprintf("Thank you! The tip on order %s is sent; tips on this order now total %s.", o.ID, o.TipTotal())
		},
	})
}
