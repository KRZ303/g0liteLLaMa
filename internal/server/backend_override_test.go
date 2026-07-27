package server

import (
	"net/http"
	"path/filepath"
	"testing"

	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

func TestBackendOverrideEndpointUsesTypedSharedServiceAndCAS(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{BackendOverrides: control.NewBackendOverrides(filepath.Join(t.TempDir(), "backends.json"), bus)}).Handler()
	first := requestJSON(t, handler, http.MethodPatch, "/g0litellama/v1/backend-overrides", map[string]any{"runtime": "litert", "backend": "gpu", "action": "disable", "revision": 0})
	var result control.BackendOverrideResult
	decodeResponse(t, first, &result)
	if first.Code != http.StatusOK || result.Revision != 1 {
		t.Fatalf("first status=%d body=%s", first.Code, first.Body.String())
	}
	if log := bus.Log(); len(log) != 1 || log[0].Action.Source != store.SourceAPI {
		t.Fatalf("observable log=%#v", log)
	}
	stale := requestJSON(t, handler, http.MethodPatch, "/g0litellama/v1/backend-overrides", map[string]any{"runtime": "litert", "backend": "gpu", "action": "enable", "revision": 0})
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale status=%d body=%s", stale.Code, stale.Body.String())
	}
	unknown := requestJSON(t, handler, http.MethodPatch, "/g0litellama/v1/backend-overrides", map[string]any{"runtime": "bad", "backend": "gpu", "action": "enable", "revision": 1})
	if unknown.Code != http.StatusBadRequest {
		t.Fatalf("unknown status=%d body=%s", unknown.Code, unknown.Body.String())
	}
}
