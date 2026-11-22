package memstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/oguzyildirim/sofra/data"
	"github.com/oguzyildirim/sofra/internal/adapter/memstore"
	"github.com/oguzyildirim/sofra/internal/domain"
)

func TestLoadSeeds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := memstore.Load(data.FS)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	u, err := s.Users().Get(ctx, "u_ok")
	if err != nil {
		t.Fatalf("Users().Get(u_ok) error = %v", err)
	}
	if u.WalletBalance != domain.TL(800) || !u.HasCard || !u.AgeVerified || u.District != "Kadıköy" {
		t.Errorf("u_ok = %+v", u)
	}

	all, err := s.Restaurants().All(ctx)
	if err != nil || len(all) != 11 {
		t.Fatalf("Restaurants().All() = %d restaurants, err %v; want 11", len(all), err)
	}
	rest, err := s.Restaurants().Get(ctx, "rst_04")
	if err != nil {
		t.Fatalf("Restaurants().Get(rst_04) error = %v", err)
	}
	if item, ok := rest.Item("itm_013"); !ok || item.Price != domain.TL(195) {
		t.Errorf("rst_04 itm_013 = %+v, %v; want Cheeseburger 195 TL", item, ok)
	}

	cart, err := s.Carts().Get(ctx, "u_ok")
	if err != nil {
		t.Fatalf("Carts().Get(u_ok) error = %v", err)
	}
	if cart.RestaurantID != "rst_04" || len(cart.Lines) != 2 {
		t.Errorf("u_ok cart = %+v", cart)
	}
	empty, err := s.Carts().Get(ctx, "u_lowbalance")
	if err != nil || !empty.Empty() {
		t.Errorf("u_lowbalance cart = %+v, err %v; want empty", empty, err)
	}
}

func TestNotFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := memstore.Load(data.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Users().Get(ctx, "u_nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Users().Get() error = %v, want ErrNotFound", err)
	}
	if _, err := s.Restaurants().Get(ctx, "rst_99"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Restaurants().Get() error = %v, want ErrNotFound", err)
	}
	if _, err := s.Carts().Get(ctx, "u_nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Carts().Get() error = %v, want ErrNotFound", err)
	}
}

func TestLoadReturnsIndependentCopies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := memstore.Load(data.FS)
	if err != nil {
		t.Fatal(err)
	}
	b, err := memstore.Load(data.FS)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := a.Carts().Get(ctx, "u_ok")
	ca.Lines[0].Qty = 99
	cb, _ := b.Carts().Get(ctx, "u_ok")
	again, _ := a.Carts().Get(ctx, "u_ok")
	if cb.Lines[0].Qty != 1 || again.Lines[0].Qty != 1 {
		t.Errorf("a caller changed stored state: b=%d a=%d", cb.Lines[0].Qty, again.Lines[0].Qty)
	}
}
