package domain_test

import (
	"errors"
	"testing"

	"github.com/oguzyildirim/sofra/internal/domain"
)

func order(status domain.OrderStatus, date string, total int64) domain.Order {
	return domain.Order{ID: "o1", UserID: "u", Date: date, Total: domain.TL(total), Status: status}
}

func TestCancelOrderGate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status domain.OrderStatus
		want   domain.Gate
	}{
		{"received can be cancelled (test prompt 18)", domain.OrderReceived, ""},
		{"delivered cannot (test prompt 19)", domain.OrderDelivered, domain.GateNotCancellable},
		{"cancelled cannot", domain.OrderCancelled, domain.GateNotCancellable},
	}
	gates := domain.NewOrderGates(domain.NewCheckout(domain.CurrentDeliveryPolicy()))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := gates.CancelOrder(order(tt.status, "2026-08-19", 260)); got != tt.want {
				t.Errorf("CancelOrder() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAddTipGates(t *testing.T) {
	t.Parallel()
	rich := user("Kadıköy", 800, true, true)
	tests := []struct {
		name    string
		user    domain.User
		order   domain.Order
		amount  domain.Money
		want    domain.Gate
		wantErr error
	}{
		{"received order can get a tip", rich, order(domain.OrderReceived, "2026-08-19", 260), domain.TL(50), "", nil},
		{"delivered exactly 7 days ago is still in the window", rich, order(domain.OrderDelivered, "2026-08-13", 260), domain.TL(50), "", nil},
		{"delivered 8 days ago is too late", rich, order(domain.OrderDelivered, "2026-08-12", 260), domain.TL(50), domain.GateTipWindowExpired, nil},
		{"delivered 2026-07-10 is too late (test prompt 20)", rich, order(domain.OrderDelivered, "2026-07-10", 145), domain.TL(50), domain.GateTipWindowExpired, nil},
		{"cancelled order gets no tip", rich, order(domain.OrderCancelled, "2026-08-19", 260), domain.TL(50), domain.GateTipWindowExpired, nil},
		{"window comes before the amount check", rich, order(domain.OrderCancelled, "2026-08-19", 260), domain.TL(0), domain.GateTipWindowExpired, nil},
		{"zero is not a tip", rich, order(domain.OrderReceived, "2026-08-19", 260), 0, "", domain.ErrTipAmount},
		{"negative is not a tip", rich, order(domain.OrderReceived, "2026-08-19", 260), domain.TL(-5), "", domain.ErrTipAmount},
		{"cap is the order total", rich, order(domain.OrderReceived, "2026-08-19", 260), domain.TL(261), "", domain.ErrTipAmount},
		{"exactly the order total is allowed", rich, order(domain.OrderReceived, "2026-08-19", 260), domain.TL(260), "", nil},
		{"cap is 500 TL for a large order", rich, order(domain.OrderReceived, "2026-08-19", 900), domain.MoneyFromTRY(500.01), "", domain.ErrTipAmount},
		{"500 TL on a large order is allowed", rich, order(domain.OrderReceived, "2026-08-19", 900), domain.TL(500), "", nil},
		{"no card and wallet too small", user("Kadıköy", 20, false, true), order(domain.OrderReceived, "2026-08-19", 260), domain.TL(50), domain.GateSufficientFunds, nil},
		{"card pays what the wallet cannot", user("Kadıköy", 20, true, true), order(domain.OrderReceived, "2026-08-19", 260), domain.TL(50), "", nil},
	}
	gates := domain.NewOrderGates(domain.NewCheckout(domain.CurrentDeliveryPolicy()))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := gates.AddTip(tt.user, tt.order, tt.amount, now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("AddTip() error = %v, want %v", err, tt.wantErr)
			}
			if got.Gate != tt.want {
				t.Errorf("gate = %q, want %q", got.Gate, tt.want)
			}
		})
	}
}

func TestTipPlanIsWalletFirst(t *testing.T) {
	t.Parallel()
	gates := domain.NewOrderGates(domain.NewCheckout(domain.CurrentDeliveryPolicy()))
	got, err := gates.AddTip(user("Kadıköy", 20, true, true), order(domain.OrderReceived, "2026-08-19", 260), domain.TL(50), now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Plan.Wallet != domain.TL(20) || got.Plan.Card != domain.TL(30) {
		t.Errorf("plan = %+v, want 20 TL wallet + 30 TL card", got.Plan)
	}
}

func TestTipsAreAddedNotReplaced(t *testing.T) {
	t.Parallel()
	o := order(domain.OrderReceived, "2026-08-19", 260)
	o = o.WithTip(domain.Tip{Amount: domain.TL(50), Key: "k1"})
	o = o.WithTip(domain.Tip{Amount: domain.TL(30), Key: "k2"})
	if len(o.Tips) != 2 || o.TipTotal() != domain.TL(80) {
		t.Errorf("tips = %+v, total %v; want 50 + 30 = 80 TL", o.Tips, o.TipTotal())
	}
	if !o.HasTip("k1") || o.HasTip("k3") {
		t.Error("HasTip does not find tips by their idempotency key")
	}
}

// The cap counts every tip on the order together (assumptions.md).
func TestTipCapIsCumulative(t *testing.T) {
	t.Parallel()
	gates := domain.NewOrderGates(domain.NewCheckout(domain.CurrentDeliveryPolicy()))
	rich := user("Kadıköy", 800, true, true)
	o := order(domain.OrderReceived, "2026-08-19", 260).WithTip(domain.Tip{Amount: domain.TL(200), Key: "k1"})
	tests := []struct {
		name    string
		order   domain.Order
		amount  domain.Money
		wantErr error
	}{
		{"what is left of the cap is allowed", o, domain.TL(60), nil},
		{"one kuruş over what is left is not", o, domain.TL(60) + 1, domain.ErrTipAmount},
		{"a full cap already used leaves nothing", o.WithTip(domain.Tip{Amount: domain.TL(60), Key: "k2"}), domain.TL(1), domain.ErrTipAmount},
		{"the 500 TL cap also counts earlier tips", order(domain.OrderReceived, "2026-08-19", 900).WithTip(domain.Tip{Amount: domain.TL(450), Key: "k1"}), domain.TL(51), domain.ErrTipAmount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := gates.AddTip(rich, tt.order, tt.amount, now); !errors.Is(err, tt.wantErr) {
				t.Errorf("AddTip() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
	if got := o.TipRoom(); got != domain.TL(60) {
		t.Errorf("TipRoom() = %v, want 60 TL", got)
	}
}
