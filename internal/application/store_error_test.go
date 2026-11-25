package application_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/oguzyildirim/sofra/internal/adapter/scripted"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/domain/knowledge"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

var errDisk = errors.New("disk full")

type failingUnitOfWork struct{}

func (failingUnitOfWork) Do(context.Context, func(domain.Tx) error) error { return errDisk }

type failingRetriever struct{}

func (failingRetriever) Search(context.Context, string, int) ([]knowledge.Doc, error) {
	return nil, errDisk
}

// A store failure is not a bad call: the turn stops and Handle returns the
// error, so it is not hidden behind a message written for the model.
func TestStoreFailureStopsTheTurn(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		edit func(*application.Deps)
		turn application.ModelTurn
	}{
		{"command", func(d *application.Deps) { d.UnitOfWork = failingUnitOfWork{} }, cancelOrder("u_ok_o9")},
		{"read tool", func(d *application.Deps) { d.Retriever = failingRetriever{} },
			scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "refund"}))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarnessWith(t, tt.edit, tt.turn, respond("Done!"))
			before := h.store.Snapshot()
			_, err := h.assistant.Handle(context.Background(), application.Request{UserID: "u_ok", Message: "do it"})
			if !errors.Is(err, errDisk) {
				t.Errorf("Handle() error = %v, want %v", err, errDisk)
			}
			if !reflect.DeepEqual(before, h.store.Snapshot()) {
				t.Error("a failed turn changed the store")
			}
		})
	}
}

// A confirm token sent with a turn that fails is still retired.
func TestStoreFailureRetiresTheSentToken(t *testing.T) {
	t.Parallel()
	failing := false
	h := newHarnessWith(t, func(d *application.Deps) { d.Retriever = switchRetriever{ok: d.Retriever, fail: &failing} },
		placeOrder("rst_04", cartPlusTwo), respond("Please confirm your order."),
		scripted.Tools(scripted.Call("search_knowledge", map[string]any{"query": "refund"})), respond("Done!"),
	)
	p, _ := blockOf[uispec.ConfirmationPrompt](h.handle(t, "Order the cart and 2 cheeseburgers"))
	failing = true
	if _, err := h.assistant.Handle(context.Background(), confirmReq(p.ConfirmToken, "confirm")); !errors.Is(err, errDisk) {
		t.Fatalf("Handle() error = %v, want %v", err, errDisk)
	}
	c, err := h.store.Confirmations().Get(context.Background(), p.ConfirmToken)
	if err != nil || c.Status != domain.ConfirmationVoid {
		t.Errorf("token status %q (err %v), want void", c.Status, err)
	}
}

// failingWrites fails one named Tx write, once, after it is armed: a
// database write that fails in the middle of the unit of work.
type failingWrites struct {
	inner domain.UnitOfWork
	mu    sync.Mutex
	fail  string
}

func (f *failingWrites) arm(method string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = method
}

// failNow reports whether method is the armed one, and disarms it.
func (f *failingWrites) failNow(method string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != method {
		return false
	}
	f.fail = ""
	return true
}

func (f *failingWrites) Do(ctx context.Context, fn func(domain.Tx) error) error {
	return f.inner.Do(ctx, func(tx domain.Tx) error { return fn(failingTx{Tx: tx, f: f}) })
}

type failingTx struct {
	domain.Tx
	f *failingWrites
}

func (t failingTx) SaveConfirmation(c domain.Confirmation) error {
	if t.f.failNow("SaveConfirmation") {
		return errDisk
	}
	return t.Tx.SaveConfirmation(c)
}

func (t failingTx) SaveUser(u domain.User) error {
	if t.f.failNow("SaveUser") {
		return errDisk
	}
	return t.Tx.SaveUser(u)
}

func (t failingTx) AddOrder(o domain.Order) error {
	if t.f.failNow("AddOrder") {
		return errDisk
	}
	return t.Tx.AddOrder(o)
}

func (t failingTx) SaveCart(c domain.Cart) error {
	if t.f.failNow("SaveCart") {
		return errDisk
	}
	return t.Tx.SaveCart(c)
}

// A write that fails inside the confirm turn's unit of work stops the turn
// and undoes everything: the token is not spent, no money moves and no order
// is saved, whichever write failed.
func TestFailedWriteWhileConfirmingChangesNothing(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"SaveConfirmation", "SaveUser", "AddOrder", "SaveCart"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			var uow *failingWrites
			h := newHarnessWith(t, func(d *application.Deps) {
				uow = &failingWrites{inner: d.UnitOfWork}
				d.UnitOfWork = uow
			},
				placeOrder("rst_04", cartPlusTwo), respond("Please confirm your order."),
				placeOrder("rst_04", cartPlusTwo), respond("Done!"),
			)
			p, _ := blockOf[uispec.ConfirmationPrompt](h.handle(t, "Order the cart and 2 cheeseburgers"))
			before := h.store.Snapshot()
			uow.arm(method)
			if _, err := h.assistant.Handle(context.Background(), confirmReq(p.ConfirmToken, "confirm")); !errors.Is(err, errDisk) {
				t.Fatalf("Handle() error = %v, want %v", err, errDisk)
			}
			if !reflect.DeepEqual(before, h.store.Snapshot()) {
				t.Error("a failed write left a change in the store")
			}
			if c, err := h.store.Confirmations().Get(context.Background(), p.ConfirmToken); err != nil || c.Status == domain.ConfirmationSpent {
				t.Errorf("token status %q (err %v), want not spent", c.Status, err)
			}
		})
	}
}

type switchRetriever struct {
	ok   application.Retriever
	fail *bool
}

func (r switchRetriever) Search(ctx context.Context, q string, k int) ([]knowledge.Doc, error) {
	if *r.fail {
		return nil, errDisk
	}
	return r.ok.Search(ctx, q, k)
}

type badCart struct{}

func (badCart) Get(context.Context, string) (domain.Cart, error) {
	return domain.Cart{UserID: "u_ok", RestaurantID: "rst_04", Lines: []domain.Line{{ItemID: "itm_013", Qty: 120}}}, nil
}

// Bad data is not a store failure: the model is told and the turn goes on.
func TestBadCartDataDoesNotStopTheTurn(t *testing.T) {
	t.Parallel()
	h := newHarnessWith(t, func(d *application.Deps) { d.Carts = badCart{} },
		scripted.Tools(scripted.Call("get_cart", map[string]any{})), respond("Your cart could not be priced."),
	)
	h.handle(t, "What is in my cart?")
	res := h.lastResults(t)
	if len(res) == 0 || !res[0].IsError || !strings.Contains(res[0].Content, "cannot be priced") {
		t.Errorf("model saw %+v, want a tool error about the cart", res)
	}
}
