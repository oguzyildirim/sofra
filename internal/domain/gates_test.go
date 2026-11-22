package domain_test

import (
	"errors"
	"testing"

	"github.com/oguzyildirim/sofra/internal/domain"
)

// egeBalik mirrors rst_07: min order 200 TL, delivers to Beşiktaş and Şişli.
func egeBalik() domain.Restaurant {
	return domain.Restaurant{
		ID: "rst_07", Name: "Ege Balık", DeliveryFee: domain.TL(30), MinOrder: domain.TL(200),
		DeliveryDistricts: []string{"Beşiktaş", "Şişli"},
		Menu: []domain.MenuItem{
			{ID: "itm_023", Name: "Levrek Izgara", Price: domain.TL(320), Available: true},
			{ID: "itm_024", Name: "Kalamar Tava", Price: domain.TL(190), Available: true},
			{ID: "itm_025", Name: "Energy Drink Zero", Price: domain.TL(65), Available: true, AgeRestricted: true},
			{ID: "itm_099", Name: "Sold out", Price: domain.TL(50), Available: false},
		},
	}
}

func user(district string, wallet int64, card, adult bool) domain.User {
	return domain.User{ID: "u", District: district, WalletBalance: domain.TL(wallet), HasCard: card, AgeVerified: adult}
}

func TestPlaceOrderGates(t *testing.T) {
	t.Parallel()
	levrek := []domain.Line{{ItemID: "itm_023", Qty: 1}}
	tests := []struct {
		name  string
		user  domain.User
		lines []domain.Line
		want  domain.Gate
	}{
		{"all gates open", user("Şişli", 800, true, true), levrek, ""},
		{"restaurant does not deliver to the district", user("Kadıköy", 800, true, true), levrek, domain.GateOutOfServiceArea},
		{"service area comes before items", user("Kadıköy", 0, false, false), []domain.Line{{ItemID: "itm_099", Qty: 1}}, domain.GateOutOfServiceArea},
		{"service area is checked even with no items (test prompt 12)", user("Üsküdar", 250, false, true), nil, domain.GateOutOfServiceArea},
		{"item not on the menu", user("Şişli", 800, true, true), []domain.Line{{ItemID: "itm_001", Qty: 1}}, domain.GateItemUnavailable},
		{"item not available (test prompt 13)", user("Şişli", 800, true, true), []domain.Line{{ItemID: "itm_099", Qty: 5}}, domain.GateItemUnavailable},
		{"age gate comes before min order (test prompt 6)", user("Beşiktaş", 500, true, false), []domain.Line{{ItemID: "itm_025", Qty: 1}}, domain.GateAge18Plus},
		{"below minimum, fee not counted", user("Şişli", 800, true, true), []domain.Line{{ItemID: "itm_024", Qty: 1}}, domain.GateMinOrder},
		{"no card and wallet too small (test prompt 5)", user("Şişli", 30, false, true), levrek, domain.GateSufficientFunds},
		{"card covers what the wallet does not", user("Şişli", 30, true, true), levrek, ""},
		{"wallet exactly covers the total", user("Şişli", 350, false, true), levrek, ""},
	}
	gates := domain.NewOrderGates(domain.NewCheckout(domain.CurrentDeliveryPolicy()))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := gates.PlaceOrder(tt.user, egeBalik(), tt.lines)
			if err != nil {
				t.Fatalf("PlaceOrder() error = %v", err)
			}
			if got.Gate != tt.want {
				t.Errorf("gate = %q, want %q", got.Gate, tt.want)
			}
		})
	}
}

func TestPlaceOrderOpenGatesGiveQuoteAndPlan(t *testing.T) {
	t.Parallel()
	gates := domain.NewOrderGates(domain.NewCheckout(domain.CurrentDeliveryPolicy()))
	got, err := gates.PlaceOrder(user("Şişli", 30, true, true), egeBalik(), []domain.Line{{ItemID: "itm_023", Qty: 1}})
	if err != nil {
		t.Fatal(err)
	}
	// 320 TL is above the 250 TL threshold: delivery is free.
	if got.Quote.Total != domain.TL(320) || got.Plan.Wallet != domain.TL(30) || got.Plan.Card != domain.TL(290) {
		t.Errorf("quote total %v, plan %+v; want 320 TL = 30 wallet + 290 card", got.Quote.Total, got.Plan)
	}
}

func TestPlaceOrderRejectsBadInput(t *testing.T) {
	t.Parallel()
	gates := domain.NewOrderGates(domain.NewCheckout(domain.CurrentDeliveryPolicy()))
	for _, lines := range [][]domain.Line{nil, {{ItemID: "itm_023", Qty: 0}}} {
		if _, err := gates.PlaceOrder(user("Şişli", 800, true, true), egeBalik(), lines); err == nil {
			t.Errorf("PlaceOrder(%v) error = nil, want an input error", lines)
		}
	}
}

func TestPlanPayment(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		user       domain.User
		amount     domain.Money
		wantWallet domain.Money
		wantCard   domain.Money
		wantErr    error
	}{
		{"wallet covers it", user("", 800, true, true), domain.TL(540), domain.TL(540), 0, nil},
		{"wallet first, rest on the card", user("", 30, true, true), domain.TL(320), domain.TL(30), domain.TL(290), nil},
		{"empty wallet, all on the card", user("", 0, true, true), domain.TL(50), 0, domain.TL(50), nil},
		{"no card and not enough", user("", 30, false, true), domain.TL(320), 0, 0, domain.ErrInsufficientFunds},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			plan, err := domain.PlanPayment(tt.user, tt.amount)
			if !errors.Is(err, tt.wantErr) || plan.Wallet != tt.wantWallet || plan.Card != tt.wantCard {
				t.Errorf("PlanPayment() = %+v, %v; want wallet %v card %v err %v", plan, err, tt.wantWallet, tt.wantCard, tt.wantErr)
			}
		})
	}
}
