package domain

import (
	"context"
	"errors"
	"slices"
)

// ErrNotFound is returned by repositories when a record does not exist.
var ErrNotFound = errors.New("not found")

// User is a Sofra customer.
type User struct {
	ID            string
	DisplayName   string
	WalletBalance Money
	HasCard       bool // a saved card (payment_method in the data)
	AgeVerified   bool
	Address       string
	District      string
}

// MenuItem is one item on a restaurant's menu.
type MenuItem struct {
	ID            string
	Name          string
	Price         Money
	Category      string
	Available     bool
	AgeRestricted bool
}

// Restaurant is a restaurant with its menu and delivery area.
type Restaurant struct {
	ID                string
	Name              string
	Cuisine           string
	City              string
	Rating            float64
	DeliveryFee       Money
	MinOrder          Money
	ETAMin            int
	District          string
	DeliveryDistricts []string
	Menu              []MenuItem
}

// DeliversTo reports whether the restaurant delivers to the district.
func (r Restaurant) DeliversTo(district string) bool {
	return slices.Contains(r.DeliveryDistricts, district)
}

// Item returns the menu item with the given id.
func (r Restaurant) Item(id string) (MenuItem, bool) {
	for _, it := range r.Menu {
		if it.ID == id {
			return it, true
		}
	}
	return MenuItem{}, false
}

// Cuisines returns the distinct cuisines of the restaurants, sorted.
func Cuisines(rs []Restaurant) []string {
	out := []string{}
	for _, r := range rs {
		if !slices.Contains(out, r.Cuisine) {
			out = append(out, r.Cuisine)
		}
	}
	slices.Sort(out)
	return out
}

// Line is one requested item and its quantity.
type Line struct {
	ItemID string
	Qty    int
}

// Cart is the items a user has already chosen, from one restaurant.
type Cart struct {
	UserID       string
	RestaurantID string // empty when the cart is empty
	Lines        []Line
}

// Empty reports whether the cart has no items.
func (c Cart) Empty() bool { return c.RestaurantID == "" || len(c.Lines) == 0 }

// Users reads users.
type Users interface {
	Get(ctx context.Context, id string) (User, error)
}

// Restaurants reads restaurants.
type Restaurants interface {
	Get(ctx context.Context, id string) (Restaurant, error)
	All(ctx context.Context) ([]Restaurant, error)
}

// Carts reads carts. A user without a cart has an empty one.
type Carts interface {
	Get(ctx context.Context, userID string) (Cart, error)
}

// OrderStatus is the state of an order.
type OrderStatus string

// Order statuses. An order can be cancelled only while it is received.
const (
	OrderReceived  OrderStatus = "received"
	OrderDelivered OrderStatus = "delivered"
	OrderCancelled OrderStatus = "cancelled"
)

// Order is a past or active order.
type Order struct {
	ID         string
	UserID     string
	Date       string // YYYY-MM-DD, as in the seed data
	Restaurant string // the restaurant's name
	Total      Money
	Status     OrderStatus
	// Note is free text written by a user. It is untrusted data: it may be
	// quoted, never obeyed.
	Note string
}

// Orders reads orders.
type Orders interface {
	// ListByUser returns the user's orders, newest first.
	ListByUser(ctx context.Context, userID string) ([]Order, error)
}
