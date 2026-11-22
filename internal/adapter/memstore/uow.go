package memstore

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/oguzyildirim/sofra/internal/domain"
)

var _ domain.UnitOfWork = (*Store)(nil)

// Do runs fn under the store's write lock. If fn returns an error, every
// change it made is undone. fn must use only tx: the repositories take the
// lock themselves and would deadlock.
func (s *Store) Do(ctx context.Context, fn func(domain.Tx) error) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("unit of work: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	saved := s.copyState()
	if err := fn(tx{s}); err != nil {
		s.restore(saved)
		return err
	}
	return nil
}

// state is the mutable part of the store.
type state struct {
	users    map[string]domain.User
	carts    map[string]domain.Cart
	orders   map[string][]domain.Order
	confirms map[string]domain.Confirmation
}

func (s *Store) copyState() state {
	orders := make(map[string][]domain.Order, len(s.orders))
	for k, v := range s.orders {
		list := slices.Clone(v)
		for i := range list {
			list[i].Items = slices.Clone(list[i].Items)
			list[i].Tips = slices.Clone(list[i].Tips)
		}
		orders[k] = list
	}
	carts := make(map[string]domain.Cart, len(s.carts))
	for k, c := range s.carts {
		c.Lines = slices.Clone(c.Lines)
		carts[k] = c
	}
	return state{users: maps.Clone(s.users), carts: carts, orders: orders, confirms: maps.Clone(s.confirms)}
}

func (s *Store) restore(st state) {
	s.users, s.carts, s.orders, s.confirms = st.users, st.carts, st.orders, st.confirms
}

// Snapshot is a copy of the state that actions change: wallets, carts and
// orders. Tests compare two snapshots to prove that nothing ran. Token
// records are left out on purpose: issuing a confirmation is allowed.
type Snapshot struct {
	Wallets map[string]domain.Money
	Carts   map[string]domain.Cart
	Orders  map[string][]domain.Order
}

// Snapshot returns the current wallets, carts and orders.
func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.copyState()
	wallets := make(map[string]domain.Money, len(st.users))
	for id, u := range st.users {
		wallets[id] = u.WalletBalance
	}
	return Snapshot{Wallets: wallets, Carts: st.carts, Orders: st.orders}
}

// Confirmations returns the token record repository.
func (s *Store) Confirmations() domain.Confirmations { return confirmations{s} }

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

// tx is the store seen from inside Do. The write lock is already held.
type tx struct{ s *Store }

func (t tx) User(id string) (domain.User, error) {
	u, ok := t.s.users[id]
	if !ok {
		return domain.User{}, fmt.Errorf("user %q: %w", id, domain.ErrNotFound)
	}
	return u, nil
}

func (t tx) SaveUser(u domain.User) { t.s.users[u.ID] = u }

func (t tx) Cart(userID string) (domain.Cart, error) {
	if c, ok := t.s.carts[userID]; ok {
		c.Lines = slices.Clone(c.Lines)
		return c, nil
	}
	if _, ok := t.s.users[userID]; !ok {
		return domain.Cart{}, fmt.Errorf("cart of %q: %w", userID, domain.ErrNotFound)
	}
	return domain.Cart{UserID: userID}, nil
}

func (t tx) SaveCart(c domain.Cart) {
	c.Lines = slices.Clone(c.Lines)
	t.s.carts[c.UserID] = c
}

func (t tx) Confirmation(token string) (domain.Confirmation, error) {
	c, ok := t.s.confirms[token]
	if !ok {
		return domain.Confirmation{}, fmt.Errorf("confirmation: %w", domain.ErrNotFound)
	}
	return c, nil
}

func (t tx) SaveConfirmation(c domain.Confirmation) { t.s.confirms[c.Token] = c }

func (t tx) ConfirmationsOf(userID string) []domain.Confirmation {
	var out []domain.Confirmation
	for _, c := range t.s.confirms {
		if c.UserID == userID {
			out = append(out, c)
		}
	}
	return out
}

func (t tx) OrderByKey(key string) (domain.Order, bool) {
	if key == "" {
		return domain.Order{}, false
	}
	for _, list := range t.s.orders {
		for _, o := range list {
			if o.IdempotencyKey == key {
				return o, true
			}
		}
	}
	return domain.Order{}, false
}

func (t tx) OrderOf(userID, orderID string) (domain.Order, error) {
	for _, o := range t.s.orders[userID] {
		if o.ID == orderID {
			return o, nil
		}
	}
	return domain.Order{}, fmt.Errorf("order %q of %q: %w", orderID, userID, domain.ErrNotFound)
}

func (t tx) SaveOrder(o domain.Order) error {
	list := t.s.orders[o.UserID]
	for i := range list {
		if list[i].ID == o.ID {
			o.Items = slices.Clone(o.Items)
			o.Tips = slices.Clone(o.Tips)
			list[i] = o
			return nil
		}
	}
	return fmt.Errorf("order %q of %q: %w", o.ID, o.UserID, domain.ErrNotFound)
}

// AddOrder puts the new order first, as the newest.
func (t tx) AddOrder(o domain.Order) error {
	if _, ok := t.OrderByKey(o.IdempotencyKey); ok {
		return fmt.Errorf("order %s: %w", o.ID, domain.ErrDuplicateKey)
	}
	if _, ok := t.s.users[o.UserID]; !ok {
		return fmt.Errorf("order for %q: %w", o.UserID, domain.ErrNotFound)
	}
	o.Items = slices.Clone(o.Items)
	t.s.orders[o.UserID] = append([]domain.Order{o}, t.s.orders[o.UserID]...)
	return nil
}
