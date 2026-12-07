package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"g0litellama/internal/catalog"
	"g0litellama/internal/store"
)

func TestDefaultCatalogProjectionRefreshDoesNotAdvanceUnchangedRevision(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	folder := t.TempDir()
	srv := New(Options{CommandBus: bus, ModelCatalog: catalog.NewDefault(folder)})
	defer srv.Close()
	if err := srv.refreshStateProjections(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := bus.State().Revision
	if first == 0 {
		t.Fatal("initial catalog projection did not publish")
	}
	// Local files belong to the live inventory. Scanning them must not journal their paths.
	if err := os.WriteFile(filepath.Join(folder, "local.litertlm"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := srv.refreshStateProjections(context.Background()); err != nil {
		t.Fatal(err)
	}
	if second := bus.State().Revision; second != first {
		t.Fatalf("unchanged catalog advanced projection revision: %d -> %d", first, second)
	}
}
