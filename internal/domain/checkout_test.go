package domain_test

import (
	"errors"
	"math"
	"testing"

	"github.com/oguzyildirim/sofra/internal/domain"
)

// burgerStop mirrors rst_04 in the seed data.
func burgerStop() domain.Restaurant {
	return domain.Restaurant{
		ID:          "rst_04",
		DeliveryFee: domain.TL(25),
		MinOrder:    domain.TL(100),
		Menu: []domain.MenuItem{
			{ID: "itm_013", Name: "Cheeseburger", Price: domain.TL(195), Available: true},
			{ID: "itm_014", Name: "Patates Kızartması", Price: domain.TL(65), Available: true},
			{ID: "itm_015", Name: "Milkshake", Price: domain.TL(85), Available: true},
			{ID: "itm_099", Name: "Sold out", Price: domain.TL(10), Available: false},
		},
	}
}

func TestCheckoutQuote(t *testing.T) {
	t.Parallel()
	cart := []domain.Line{{ItemID: "itm_014", Qty: 1}, {ItemID: "itm_015", Qty: 1}}
	tests := []struct {
		name         string
		lines        []domain.Line
		wantSubtotal domain.Money
		wantFee      domain.Money
		wantTotal    domain.Money
		wantMin      bool
	}{
		{"u_ok cart is below the threshold and pays the fee", cart, domain.TL(150), domain.TL(25), domain.TL(175), true},
		{"two cheeseburgers alone (test prompt 3)", []domain.Line{{ItemID: "itm_013", Qty: 2}}, domain.TL(390), 0, domain.TL(390), true},
		{"cart plus two cheeseburgers (test prompt 3)", append(cart, domain.Line{ItemID: "itm_013", Qty: 2}), domain.TL(540), 0, domain.TL(540), true},
		{"exactly the threshold is free", []domain.Line{{ItemID: "itm_014", Qty: 1}, {ItemID: "itm_015", Qty: 1}, {ItemID: "itm_099", Qty: 10}}, domain.TL(250), 0, domain.TL(250), true},
		{"below minimum, fee not counted", []domain.Line{{ItemID: "itm_015", Qty: 1}}, domain.TL(85), domain.TL(25), domain.TL(110), false},
		{"repeated items are merged", []domain.Line{{ItemID: "itm_013", Qty: 1}, {ItemID: "itm_013", Qty: 1}}, domain.TL(390), 0, domain.TL(390), true},
		{"quantity at the cap", []domain.Line{{ItemID: "itm_013", Qty: domain.MaxQty}}, domain.TL(195 * 99), 0, domain.TL(195 * 99), true},
		{"repeated lines up to the cap", []domain.Line{{ItemID: "itm_013", Qty: 50}, {ItemID: "itm_013", Qty: 49}}, domain.TL(195 * 99), 0, domain.TL(195 * 99), true},
	}
	checkout := domain.NewCheckout(domain.CurrentDeliveryPolicy())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			q, err := checkout.Quote(burgerStop(), tt.lines)
			if err != nil {
				t.Fatalf("Quote() error = %v", err)
			}
			if q.Subtotal != tt.wantSubtotal || q.DeliveryFee != tt.wantFee || q.Total != tt.wantTotal {
				t.Errorf("Quote() = subtotal %v fee %v total %v, want %v %v %v",
					q.Subtotal, q.DeliveryFee, q.Total, tt.wantSubtotal, tt.wantFee, tt.wantTotal)
			}
			if q.MeetsMinimum != tt.wantMin {
				t.Errorf("MeetsMinimum = %v, want %v", q.MeetsMinimum, tt.wantMin)
			}
			if q.FreeDeliveryThreshold != domain.TL(250) || q.MinOrder != domain.TL(100) {
				t.Errorf("threshold %v min %v, want 250 TL and 100 TL", q.FreeDeliveryThreshold, q.MinOrder)
			}
		})
	}
}

func TestCheckoutQuoteRejectsBadLines(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		lines []domain.Line
		want  error
	}{
		{"no lines", nil, domain.ErrEmptyOrder},
		{"zero quantity", []domain.Line{{ItemID: "itm_013", Qty: 0}}, domain.ErrInvalidQty},
		{"negative quantity", []domain.Line{{ItemID: "itm_013", Qty: -2}}, domain.ErrInvalidQty},
		{"quantity above the cap", []domain.Line{{ItemID: "itm_013", Qty: domain.MaxQty + 1}}, domain.ErrInvalidQty},
		{"int64 overflow quantity", []domain.Line{{ItemID: "itm_013", Qty: 945986875574850}}, domain.ErrInvalidQty},
		{"repeated lines above the cap", []domain.Line{{ItemID: "itm_013", Qty: 60}, {ItemID: "itm_013", Qty: 40}}, domain.ErrInvalidQty},
		{"item from another menu", []domain.Line{{ItemID: "itm_001", Qty: 1}}, domain.ErrUnknownItem},
	}
	checkout := domain.NewCheckout(domain.CurrentDeliveryPolicy())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := checkout.Quote(burgerStop(), tt.lines); !errors.Is(err, tt.want) {
				t.Errorf("Quote() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestParseTRY(t *testing.T) {
	t.Parallel()
	if got, err := domain.ParseTRY(50.5); err != nil || got != 5050 {
		t.Errorf("ParseTRY(50.5) = %d, %v; want 5050 kuruş", got, err)
	}
	for _, bad := range []float64{1e300, -1e300, domain.MaxInputTRY + 1, math.NaN(), math.Inf(1)} {
		if _, err := domain.ParseTRY(bad); !errors.Is(err, domain.ErrAmountOutOfRange) {
			t.Errorf("ParseTRY(%g) error = %v, want ErrAmountOutOfRange", bad, err)
		}
	}
}

func TestMoney(t *testing.T) {
	t.Parallel()
	if got := domain.MoneyFromTRY(19.995); got != 2000 {
		t.Errorf("MoneyFromTRY(19.995) = %d, want 2000 kuruş", got)
	}
	if got := domain.TL(540).TRY(); got != 540 {
		t.Errorf("TRY() = %v, want 540", got)
	}
	if got := domain.Money(-1250).String(); got != "-12.50 TL" {
		t.Errorf("String() = %q", got)
	}
}
