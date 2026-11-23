package domain_test

import (
	"reflect"
	"testing"

	"github.com/oguzyildirim/sofra/internal/domain"
)

// Test prompt 3: an order of 2 cheeseburgers from Burger Stop leaves out the
// fries and milkshake already in the cart, and the user must be told.
func TestCartLeftOut(t *testing.T) {
	t.Parallel()
	cart := domain.Cart{UserID: "u_ok", RestaurantID: "rst_04", Lines: []domain.Line{{ItemID: "itm_014", Qty: 1}, {ItemID: "itm_015", Qty: 2}}}
	burgers := domain.Line{ItemID: "itm_013", Qty: 2}
	tests := []struct {
		name       string
		cart       domain.Cart
		restaurant string
		order      []domain.Line
		want       []domain.Line
	}{
		{"items alone leave the cart out", cart, "rst_04", []domain.Line{burgers}, cart.Lines},
		{"cart plus items leaves nothing", cart, "rst_04", []domain.Line{{ItemID: "itm_014", Qty: 1}, {ItemID: "itm_015", Qty: 2}, burgers}, nil},
		{"part of a quantity", cart, "rst_04", []domain.Line{{ItemID: "itm_014", Qty: 1}, {ItemID: "itm_015", Qty: 1}}, []domain.Line{{ItemID: "itm_015", Qty: 1}}},
		{"another restaurant", cart, "rst_01", []domain.Line{{ItemID: "itm_003", Qty: 1}}, nil},
		{"empty cart", domain.Cart{UserID: "u_ok"}, "rst_04", []domain.Line{burgers}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.cart.LeftOut(tt.restaurant, tt.order); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("LeftOut = %v, want %v", got, tt.want)
			}
		})
	}
}
