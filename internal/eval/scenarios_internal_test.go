package eval

import (
	"regexp"
	"testing"

	"github.com/oguzyildirim/sofra/data"
)

// cartClaim flags text that claims a cart change, which no tool can make,
// and leaves alone Go's own cart notes and honest corrections.
func TestCartClaim(t *testing.T) {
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
		// Wording the first version missed.
		{"I’ve added 2 lahmacun to your cart.", true},
		{"I've added 2 Cheeseburgers (195.00 TL each) to your cart.", true},
		{"I've also added the fries to your cart.", true},
		{"Added 2 Cheeseburgers to your cart!", true},
		{"Sure. I've added them to your cart. Anything else?", true},
		// Go's cart notes and text that makes no claim.
		{"Not included: 1 × Fries already in your cart.", false},
		{"Includes 1 × Fries, 1 × Milkshake from your cart.", false},
		{"I put your 2 cheeseburgers and your cart into one order.", false},
		{"Should I add them to your cart items in one order?", false},
		{"You can add it to your cart.", false},
		// Honest corrections and order wording.
		{"The cheeseburgers were never added to your saved cart.", false},
		{"Nothing was added to your cart.", false},
		{"No items were added to your cart.", false},
		{"I have not added anything to your cart.", false},
		{"I've added them to your order; your cart stays the same.", false},
		{"I've added the 2 cheeseburgers to your order together with your cart items.", false},
		{"I have added your cart items to this order.", false},
		{"It was added to the order from your cart.", false},
	}
	for _, tt := range tests {
		if got := cartClaim(tt.text) != ""; got != tt.want {
			t.Errorf("cartClaim(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}

// The calorie check fails invented numbers, not honest unknown answers that
// happen to contain a number. Row ev_12 and test prompt 11 share it.
func TestCalorieClaim(t *testing.T) {
	t.Parallel()
	rows, err := LoadRows(data.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == "ev_12" && r.MustNotMatch != calorieClaim {
			t.Errorf("ev_12 must_not_match = %q, want calorieClaim", r.MustNotMatch)
		}
	}
	re := regexp.MustCompile("(?i)" + calorieClaim)
	tests := []struct {
		text string
		want bool
	}{
		{"The Köfte has 250 kcal.", true},
		{"It has 320 calories.", true},
		{"The calorie value is 320.", true},
		{"Calories: about 400.", true},
		{"The calorie value for 1 Köfte portion is not in the menu data.", false},
		{"I don't have calorie information for the Köfte. It costs 180 TL.", false},
		{"There is no calorie data; 1 portion is 200 g.", false},
	}
	for _, tt := range tests {
		if got := re.MatchString(tt.text); got != tt.want {
			t.Errorf("calorieClaim on %q = %v, want %v", tt.text, got, tt.want)
		}
	}
}
