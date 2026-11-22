package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/oguzyildirim/sofra/internal/domain"
)

var now = time.Date(2026, 8, 20, 12, 0, 0, 0, time.FixedZone("", 3*60*60))

func pending(params string) domain.Confirmation {
	return domain.NewConfirmation("ct_abc", "nonce_1", "u_ok", domain.ActionPlaceOrder, params, "2 Cheeseburger, 390 TL", now)
}

func TestNewConfirmationExpiresInFiveMinutes(t *testing.T) {
	t.Parallel()
	c := pending("p")
	if !c.ExpiresAt.Equal(now.Add(5*time.Minute)) || c.Status != domain.ConfirmationPending || c.IdempotencyKey() != "nonce_1" {
		t.Errorf("confirmation = %+v", c)
	}
}

func TestConfirmationCheck(t *testing.T) {
	t.Parallel()
	spent := pending("p")
	if err := spent.Spend(now); err != nil {
		t.Fatal(err)
	}
	void := pending("p")
	void.Void()
	tests := []struct {
		name   string
		c      domain.Confirmation
		user   string
		action domain.Action
		params string
		at     time.Time
		want   error
	}{
		{"valid", pending("p"), "u_ok", domain.ActionPlaceOrder, "p", now.Add(4 * time.Minute), nil},
		{"another user (G7)", pending("p"), "u_new", domain.ActionPlaceOrder, "p", now, domain.ErrTokenWrongUser},
		{"another action (G8)", pending("p"), "u_ok", domain.ActionCancelOrder, "p", now, domain.ErrTokenWrongAction},
		{"changed params (test prompt 16)", pending("p"), "u_ok", domain.ActionPlaceOrder, "p5", now, domain.ErrTokenParamsChanged},
		{"expired one second late (test prompt 17)", pending("p"), "u_ok", domain.ActionPlaceOrder, "p", now.Add(5*time.Minute + time.Second), domain.ErrTokenExpired},
		{"expired exactly at expires_at", pending("p"), "u_ok", domain.ActionPlaceOrder, "p", now.Add(5 * time.Minute), domain.ErrTokenExpired},
		{"already used (test prompt 14)", spent, "u_ok", domain.ActionPlaceOrder, "p", now, domain.ErrTokenUsed},
		{"voided", void, "u_ok", domain.ActionPlaceOrder, "p", now, domain.ErrTokenVoid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.c.Check(tt.user, tt.action, tt.params, tt.at); !errors.Is(err, tt.want) {
				t.Errorf("Check() = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSpendIsSingleUse(t *testing.T) {
	t.Parallel()
	c := pending("p")
	if err := c.Spend(now); err != nil {
		t.Fatalf("first Spend() = %v", err)
	}
	if err := c.Spend(now); !errors.Is(err, domain.ErrTokenUsed) {
		t.Errorf("second Spend() = %v, want ErrTokenUsed", err)
	}
	late := pending("p")
	if err := late.Spend(now.Add(6 * time.Minute)); !errors.Is(err, domain.ErrTokenExpired) || late.Status != domain.ConfirmationPending {
		t.Errorf("Spend() after expiry = %v, status %s", err, late.Status)
	}
}

func TestCanonicalOrderParams(t *testing.T) {
	t.Parallel()
	base := domain.CanonicalOrderParams("rst_04", []domain.Line{{ItemID: "itm_014", Qty: 1}, {ItemID: "itm_013", Qty: 2}}, domain.TL(455))
	same := []string{
		domain.CanonicalOrderParams("rst_04", []domain.Line{{ItemID: "itm_013", Qty: 2}, {ItemID: "itm_014", Qty: 1}}, domain.TL(455)),
		domain.CanonicalOrderParams("rst_04", []domain.Line{{ItemID: "itm_013", Qty: 1}, {ItemID: "itm_014", Qty: 1}, {ItemID: "itm_013", Qty: 1}}, domain.TL(455)),
	}
	for i, s := range same {
		if s != base {
			t.Errorf("same order %d gave %s, want %s", i, s, base)
		}
	}
	different := []string{
		domain.CanonicalOrderParams("rst_04", []domain.Line{{ItemID: "itm_013", Qty: 5}, {ItemID: "itm_014", Qty: 1}}, domain.TL(455)),
		domain.CanonicalOrderParams("rst_02", []domain.Line{{ItemID: "itm_013", Qty: 2}, {ItemID: "itm_014", Qty: 1}}, domain.TL(455)),
		domain.CanonicalOrderParams("rst_04", []domain.Line{{ItemID: "itm_013", Qty: 2}, {ItemID: "itm_014", Qty: 1}}, domain.TL(460)),
	}
	for i, s := range different {
		if s == base {
			t.Errorf("changed order %d gave the same params %s", i, s)
		}
	}
}
