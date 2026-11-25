package memstore_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/oguzyildirim/sofra/data"
	"github.com/oguzyildirim/sofra/internal/adapter/memstore"
	"github.com/oguzyildirim/sofra/internal/domain"
)

var now = time.Date(2026, 8, 20, 12, 0, 0, 0, time.FixedZone("", 3*60*60))

func fresh(t *testing.T) *memstore.Store {
	t.Helper()
	s, err := memstore.Load(data.FS)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newOrder(key string) domain.Order {
	return domain.Order{ID: "ord_" + key, UserID: "u_ok", Date: "2026-08-20", Restaurant: "Burger Stop",
		Total: domain.TL(390), Status: domain.OrderReceived, IdempotencyKey: key}
}

func TestUnitOfWorkCommits(t *testing.T) {
	t.Parallel()
	s := fresh(t)
	ctx := context.Background()
	err := s.Do(ctx, func(tx domain.Tx) error {
		u, err := tx.User("u_ok")
		if err != nil {
			return err
		}
		u.WalletBalance -= domain.TL(390)
		if err := tx.SaveUser(u); err != nil {
			return err
		}
		return tx.AddOrder(newOrder("k1"))
	})
	if err != nil {
		t.Fatalf("Do() = %v", err)
	}
	u, _ := s.Users().Get(ctx, "u_ok")
	orders, _ := s.Orders().ListByUser(ctx, "u_ok")
	if u.WalletBalance != domain.TL(410) || len(orders) != 11 || orders[0].ID != "ord_k1" {
		t.Errorf("after commit: wallet %v, %d orders, newest %s", u.WalletBalance, len(orders), orders[0].ID)
	}
}

func TestUnitOfWorkRollsBackOnError(t *testing.T) {
	t.Parallel()
	s := fresh(t)
	before := s.Snapshot()
	boom := errors.New("boom")
	err := s.Do(context.Background(), func(tx domain.Tx) error {
		u, _ := tx.User("u_ok")
		u.WalletBalance = 0
		if err := tx.SaveUser(u); err != nil {
			return err
		}
		if err := tx.SaveCart(domain.Cart{UserID: "u_ok"}); err != nil {
			return err
		}
		if err := tx.AddOrder(newOrder("k1")); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Do() = %v, want boom", err)
	}
	if after := s.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Errorf("state changed after a failed unit of work:\nbefore %+v\nafter  %+v", before, after)
	}
}

// G13: one approval, one execution. A second order with the same
// idempotency_key is refused, and the first can be found by its key.
func TestIdempotencyKeyIsUnique(t *testing.T) {
	t.Parallel()
	s := fresh(t)
	ctx := context.Background()
	add := func() error { return s.Do(ctx, func(tx domain.Tx) error { return tx.AddOrder(newOrder("nonce_1")) }) }
	if err := add(); err != nil {
		t.Fatal(err)
	}
	if err := add(); !errors.Is(err, domain.ErrDuplicateKey) {
		t.Errorf("second AddOrder = %v, want ErrDuplicateKey", err)
	}
	orders, _ := s.Orders().ListByUser(ctx, "u_ok")
	if len(orders) != 11 {
		t.Errorf("%d orders, want 11 (one new)", len(orders))
	}
	err := s.Do(ctx, func(tx domain.Tx) error {
		o, err := tx.OrderByKey("nonce_1")
		if err != nil || o.ID != "ord_nonce_1" {
			t.Errorf("OrderByKey = %+v, %v", o, err)
		}
		if _, err := tx.OrderByKey("no_such_key"); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("OrderByKey(unknown) error = %v, want ErrNotFound", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestConfirmationsAreStored(t *testing.T) {
	t.Parallel()
	s := fresh(t)
	ctx := context.Background()
	c := domain.NewConfirmation("ct_1", "n1", "u_ok", domain.ActionPlaceOrder, "p", "summary", now)
	if err := s.Do(ctx, func(tx domain.Tx) error { return tx.SaveConfirmation(c) }); err != nil {
		t.Fatal(err)
	}
	got, err := s.Confirmations().Get(ctx, "ct_1")
	if err != nil || got.Status != domain.ConfirmationPending || got.Nonce != "n1" {
		t.Errorf("Get(ct_1) = %+v, %v", got, err)
	}
	if _, err := s.Confirmations().Get(ctx, "abc123"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get(abc123) = %v, want ErrNotFound", err)
	}
}
