package application_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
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
