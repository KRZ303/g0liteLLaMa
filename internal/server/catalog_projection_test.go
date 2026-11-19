package server

import (
	"context"
	"testing"

	"g0litellama/internal/catalog"
	"g0litellama/internal/store"
)

func TestDefaultCatalogProjectionRefreshDoesNotAdvanceUnchangedRevision(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	srv := New(Options{CommandBus: bus, ModelCatalog: catalog.NewDefault(t.TempDir())})
	defer srv.Close()
	if err := srv.refreshStateProjections(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := bus.State().Revision
	if first == 0 {
		t.Fatal("initial catalog projection did not publish")
	}
	if err := srv.refreshStateProjections(context.Background()); err != nil {
		t.Fatal(err)
	}
	if second := bus.State().Revision; second != first {
		t.Fatalf("unchanged catalog advanced projection revision: %d -> %d", first, second)
	}
}
