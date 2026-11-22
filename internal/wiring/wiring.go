// Package wiring is the composition root: it builds a fresh store and the
// assistant around a model and a clock. The CLI and the eval share it, so
// both run the same program.
package wiring

import (
	"context"
	"fmt"

	"github.com/oguzyildirim/sofra/data"
	"github.com/oguzyildirim/sofra/internal/adapter/memstore"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

// World is one independent copy of the program: its own seed state and the
// assistant that works on it.
type World struct {
	Assistant *application.Assistant
	Store     *memstore.Store
}

// Build loads fresh seed data and wires the assistant. The knowledge index
// is read-only and may be shared between worlds.
func Build(ctx context.Context, model application.Model, clock application.Clock, index application.Retriever) (*World, error) {
	store, err := memstore.Load(data.FS)
	if err != nil {
		return nil, fmt.Errorf("load seed data: %w", err)
	}
	validator, err := uispec.NewValidator()
	if err != nil {
		return nil, fmt.Errorf("create validator: %w", err)
	}
	a, err := application.NewAssistant(ctx, application.Deps{
		Model:         model,
		Clock:         clock,
		Users:         store.Users(),
		Restaurants:   store.Restaurants(),
		Carts:         store.Carts(),
		Orders:        store.Orders(),
		Confirmations: store.Confirmations(),
		UnitOfWork:    store,
		Retriever:     index,
		Checkout:      domain.NewCheckout(domain.CurrentDeliveryPolicy()),
		Validator:     validator,
	})
	if err != nil {
		return nil, fmt.Errorf("create assistant: %w", err)
	}
	return &World{Assistant: a, Store: store}, nil
}
