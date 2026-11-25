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

// LeftOut returns the cart lines an order from the restaurant does not
// include, with the missing quantity. A cart at another restaurant leaves
// nothing out: it is a different order.
func (c Cart) LeftOut(restaurantID string, order []Line) []Line {
	if c.Empty() || c.RestaurantID != restaurantID {
		return nil
	}
	ordered := map[string]int{}
	for _, l := range order {
		ordered[l.ItemID] += l.Qty
	}
	var out []Line
	for _, l := range c.Lines {
		if missing := l.Qty - ordered[l.ItemID]; missing > 0 {
			out = append(out, Line{ItemID: l.ItemID, Qty: missing})
		}
		ordered[l.ItemID] = max(ordered[l.ItemID]-l.Qty, 0)
	}
	return out
}

// ContainedIn reports whether every cart line is part of an order with these
// items at this restaurant. An empty cart is never contained.
func (c Cart) ContainedIn(restaurantID string, items []Line) bool {
	if c.Empty() || c.RestaurantID != restaurantID {
		return false
	}
	ordered := map[string]int{}
	for _, l := range items {
		ordered[l.ItemID] += l.Qty
	}
	for _, l := range c.Lines {
		if ordered[l.ItemID] < l.Qty {
			return false
		}
		ordered[l.ItemID] -= l.Qty
	}
	return true
}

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
	// The fields below are set for orders placed through the assistant.
	Items          []Line
	Payment        PaymentPlan
	IdempotencyKey string
	Tips           []Tip
}

// Orders reads orders.
type Orders interface {
	// ListByUser returns the user's orders, newest first.
	ListByUser(ctx context.Context, userID string) ([]Order, error)
}

// ErrDuplicateKey means an order with the same idempotency_key exists.
var ErrDuplicateKey = errors.New("an order with this idempotency key already exists")

// Confirmations reads token records.
type Confirmations interface {
	Get(ctx context.Context, token string) (Confirmation, error)
}

// Tx is the view of the store inside a unit of work. Changes become visible
// only when the unit of work succeeds. Every write returns an error, so a
// database adapter can report a failed statement and roll back.
type Tx interface {
	User(id string) (User, error)
	SaveUser(u User) error
	Cart(userID string) (Cart, error)
	SaveCart(c Cart) error
	Confirmation(token string) (Confirmation, error)
	// ConfirmationsOf returns the user's token records.
	ConfirmationsOf(userID string) ([]Confirmation, error)
	SaveConfirmation(c Confirmation) error
	// OrderByKey returns the order made with this idempotency key, or
	// ErrNotFound.
	OrderByKey(idempotencyKey string) (Order, error)
	// OrderOf returns the user's order; another user's order is not found.
	OrderOf(userID, orderID string) (Order, error)
	// SaveOrder replaces an existing order.
	SaveOrder(o Order) error
	// AddOrder stores a new order; it fails with ErrDuplicateKey when the
	// key is already used.
	AddOrder(o Order) error
}

// UnitOfWork runs fn so that all its changes happen together or not at all.
// Spending a token and running its action always share one unit of work.
// fn must use only the Tx it is given.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(Tx) error) error
}
