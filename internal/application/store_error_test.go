package application_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/oguzyildirim/sofra/internal/adapter/scripted"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/domain"
)

var errDisk = errors.New("disk full")

type failingUnitOfWork struct{}

func (failingUnitOfWork) Do(context.Context, func(domain.Tx) error) error { return errDisk }

type failingRetriever struct{}

func (failingRetriever) Search(context.Context, string, int) ([]domain.Doc, error) {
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
