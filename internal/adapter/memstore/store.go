// Package memstore is the in-memory store. It loads the case's seed files and
// implements the domain repositories.
package memstore

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"sync"

	"github.com/oguzyildirim/sofra/internal/domain"
)

// Store holds all state in memory. It is safe for concurrent use.
type Store struct {
	mu          sync.RWMutex
	users       map[string]domain.User
	restaurants map[string]domain.Restaurant
	carts       map[string]domain.Cart
	orders      map[string][]domain.Order // by user, newest first
	confirms    map[string]domain.Confirmation
}

// Load reads users.json, restaurants.json, carts.json and orders.json from
// fsys. Each call returns a fresh, independent copy of the seed state.
func Load(fsys fs.FS) (*Store, error) {
	s := &Store{
		users:       map[string]domain.User{},
		restaurants: map[string]domain.Restaurant{},
		carts:       map[string]domain.Cart{},
		orders:      map[string][]domain.Order{},
		confirms:    map[string]domain.Confirmation{},
	}
	if err := s.loadUsers(fsys); err != nil {
		return nil, err
	}
	if err := s.loadRestaurants(fsys); err != nil {
		return nil, err
	}
	if err := s.loadCarts(fsys); err != nil {
		return nil, err
	}
	if err := s.loadOrders(fsys); err != nil {
		return nil, err
	}
	return s, nil
}

func readJSON(fsys fs.FS, name string, v any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("decode %s: %w", name, err)
	}
	return nil
}

func (s *Store) loadUsers(fsys fs.FS) error {
	var file struct {
		Users []struct {
			ID            string  `json:"id"`
			DisplayName   string  `json:"display_name"`
			WalletBalance float64 `json:"wallet_balance_try"`
			PaymentMethod bool    `json:"payment_method"`
			AgeVerified   bool    `json:"age_verified"`
			Address       string  `json:"address"`
			District      string  `json:"district"`
		} `json:"users"`
	}
	if err := readJSON(fsys, "users.json", &file); err != nil {
		return err
	}
	for _, u := range file.Users {
		s.users[u.ID] = domain.User{
			ID:            u.ID,
			DisplayName:   u.DisplayName,
			WalletBalance: domain.MoneyFromTRY(u.WalletBalance),
			HasCard:       u.PaymentMethod,
			AgeVerified:   u.AgeVerified,
			Address:       u.Address,
			District:      u.District,
		}
	}
	return nil
}

func (s *Store) loadRestaurants(fsys fs.FS) error {
	var file struct {
		Restaurants []struct {
			ID                string   `json:"id"`
			Name              string   `json:"name"`
			Cuisine           string   `json:"cuisine"`
			City              string   `json:"city"`
			Rating            float64  `json:"rating"`
			DeliveryFee       float64  `json:"delivery_fee_try"`
			MinOrder          float64  `json:"min_order_try"`
			ETAMin            int      `json:"eta_min"`
			District          string   `json:"district"`
			DeliveryDistricts []string `json:"delivery_districts"`
			Menu              []struct {
				ItemID        string  `json:"item_id"`
				Name          string  `json:"name"`
				Price         float64 `json:"price_try"`
				Category      string  `json:"category"`
				Available     bool    `json:"available"`
				AgeRestricted bool    `json:"age_restricted"`
			} `json:"menu"`
		} `json:"restaurants"`
	}
	if err := readJSON(fsys, "restaurants.json", &file); err != nil {
		return err
	}
	for _, r := range file.Restaurants {
		rest := domain.Restaurant{
			ID:                r.ID,
			Name:              r.Name,
			Cuisine:           r.Cuisine,
			City:              r.City,
			Rating:            r.Rating,
			DeliveryFee:       domain.MoneyFromTRY(r.DeliveryFee),
			MinOrder:          domain.MoneyFromTRY(r.MinOrder),
			ETAMin:            r.ETAMin,
			District:          r.District,
			DeliveryDistricts: r.DeliveryDistricts,
		}
		for _, m := range r.Menu {
			rest.Menu = append(rest.Menu, domain.MenuItem{
				ID:            m.ItemID,
				Name:          m.Name,
				Price:         domain.MoneyFromTRY(m.Price),
				Category:      m.Category,
				Available:     m.Available,
				AgeRestricted: m.AgeRestricted,
			})
		}
		s.restaurants[r.ID] = rest
	}
	return nil
}

func (s *Store) loadCarts(fsys fs.FS) error {
	var file map[string]struct {
		RestaurantID *string `json:"restaurant_id"`
		Items        []struct {
			ItemID string `json:"item_id"`
			Qty    int    `json:"qty"`
		} `json:"items"`
	}
	if err := readJSON(fsys, "carts.json", &file); err != nil {
		return err
	}
	for userID, c := range file {
		cart := domain.Cart{UserID: userID}
		if c.RestaurantID != nil {
			cart.RestaurantID = *c.RestaurantID
		}
		for _, it := range c.Items {
			cart.Lines = append(cart.Lines, domain.Line{ItemID: it.ItemID, Qty: it.Qty})
		}
		s.carts[userID] = cart
	}
	return nil
}

func (s *Store) loadOrders(fsys fs.FS) error {
	var file map[string][]struct {
		OrderID    string  `json:"order_id"`
		Date       string  `json:"date"`
		Restaurant string  `json:"restaurant"`
		Total      float64 `json:"total_try"`
		Status     string  `json:"status"`
		Note       string  `json:"note"`
	}
	if err := readJSON(fsys, "orders.json", &file); err != nil {
		return err
	}
	for userID, list := range file {
		orders := make([]domain.Order, 0, len(list))
		for _, o := range list {
			orders = append(orders, domain.Order{
				ID:         o.OrderID,
				UserID:     userID,
				Date:       o.Date,
				Restaurant: o.Restaurant,
				Total:      domain.MoneyFromTRY(o.Total),
				Status:     domain.OrderStatus(o.Status),
				Note:       o.Note,
			})
		}
		// Newest first; the order id breaks ties so the result is stable.
		sort.Slice(orders, func(i, j int) bool {
			if orders[i].Date != orders[j].Date {
				return orders[i].Date > orders[j].Date
			}
			return orders[i].ID > orders[j].ID
		})
		s.orders[userID] = orders
	}
	return nil
}

// Users returns the user repository.
func (s *Store) Users() domain.Users { return users{s} }

// Restaurants returns the restaurant repository.
func (s *Store) Restaurants() domain.Restaurants { return restaurants{s} }

// Orders returns the order repository.
func (s *Store) Orders() domain.Orders { return orders{s} }

// Carts returns the cart repository.
func (s *Store) Carts() domain.Carts { return carts{s} }

// Confirmations returns the token record repository.
func (s *Store) Confirmations() domain.Confirmations { return confirmations{s} }

type users struct{ s *Store }

func (r users) Get(_ context.Context, id string) (domain.User, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	u, ok := r.s.users[id]
	if !ok {
		return domain.User{}, fmt.Errorf("user %q: %w", id, domain.ErrNotFound)
	}
	return u, nil
}

type restaurants struct{ s *Store }

func (r restaurants) Get(_ context.Context, id string) (domain.Restaurant, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	rest, ok := r.s.restaurants[id]
	if !ok {
		return domain.Restaurant{}, fmt.Errorf("restaurant %q: %w", id, domain.ErrNotFound)
	}
	return cloneRestaurant(rest), nil
}

func (r restaurants) All(_ context.Context) ([]domain.Restaurant, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	out := make([]domain.Restaurant, 0, len(r.s.restaurants))
	for _, rest := range r.s.restaurants {
		out = append(out, cloneRestaurant(rest))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// cloneRestaurant copies the slices so callers cannot change stored state.
func cloneRestaurant(r domain.Restaurant) domain.Restaurant {
	r.Menu = slices.Clone(r.Menu)
	r.DeliveryDistricts = slices.Clone(r.DeliveryDistricts)
	return r
}

type carts struct{ s *Store }

func (r carts) Get(_ context.Context, userID string) (domain.Cart, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if c, ok := r.s.carts[userID]; ok {
		c.Lines = append([]domain.Line(nil), c.Lines...)
		return c, nil
	}
	if _, ok := r.s.users[userID]; !ok {
		return domain.Cart{}, fmt.Errorf("cart of %q: %w", userID, domain.ErrNotFound)
	}
	return domain.Cart{UserID: userID}, nil
}

type orders struct{ s *Store }

func (r orders) ListByUser(_ context.Context, userID string) ([]domain.Order, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if _, ok := r.s.users[userID]; !ok {
		return nil, fmt.Errorf("orders of %q: %w", userID, domain.ErrNotFound)
	}
	return slices.Clone(r.s.orders[userID]), nil
}

type confirmations struct{ s *Store }

func (r confirmations) Get(_ context.Context, token string) (domain.Confirmation, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	c, ok := r.s.confirms[token]
	if !ok {
		return domain.Confirmation{}, fmt.Errorf("confirmation: %w", domain.ErrNotFound)
	}
	return c, nil
}
