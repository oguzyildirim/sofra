package eval

import "testing"

// inventedCart flags text that claims a cart change, which no tool can make,
// and leaves alone Go's own cart notes and honest corrections.
func TestInventedCart(t *testing.T) {
	t.Parallel()
	tests := []struct {
		text string
		want bool
	}{
		// Seen in live samples 04, 14 and 15.
		{"I added the 2 cheeseburgers to your cart.", true},
		{"I've added 2 Cheeseburgers to your Burger Stop cart.", true},
		{"The cheeseburgers have been added to your cart.", true},
		{"They are now added to the cart.", true},
		// Go's cart notes and text that makes no claim.
		{"Not included: 1 × Fries already in your cart.", false},
		{"Includes 1 × Fries, 1 × Milkshake from your cart.", false},
		{"The cheeseburgers were never added to your saved cart.", false},
		{"I put your 2 cheeseburgers and your cart into one order.", false},
		{"Should I add them to your cart items in one order?", false},
	}
	for _, tt := range tests {
		if got := inventedCart.MatchString(tt.text); got != tt.want {
			t.Errorf("inventedCart.MatchString(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}
