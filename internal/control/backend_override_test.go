package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/store"
)

type failingBackendOverrideEventLog struct{}

func (failingBackendOverrideEventLog) AppendAction(store.ActionEnvelope) error {
	return fmt.Errorf("event log unavailable")
}
func (failingBackendOverrideEventLog) AppendEvents([]store.StoredEvent) error { return nil }
func (failingBackendOverrideEventLog) Since(store.StateRevision) ([]store.StoredEvent, error) {
	return nil, nil
}

func TestBackendOverridesValidatesAndRejectsStaleRevision(t *testing.T) {
	t.Parallel()
	service := NewBackendOverrides(filepath.Join(t.TempDir(), "backends.json"))
	result, err := service.Apply(context.Background(), BackendOverrideRequest{Runtime: "litert", Backend: "gpu", Action: BackendOverrideDisable})
	if err != nil || result.Revision != 1 || result.Override != "disabled" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
	_, err = service.Apply(context.Background(), BackendOverrideRequest{Runtime: "litert", Backend: "gpu", Action: BackendOverrideEnable})
	var typed *BackendOverrideError
	if !errors.As(err, &typed) || typed.Kind != BackendOverrideConflict || !errors.Is(err, runtimeconfig.ErrRevisionConflict) {
		t.Fatalf("stale err=%v", err)
	}
	_, err = service.Apply(context.Background(), BackendOverrideRequest{Runtime: "bogus", Backend: "gpu", Action: BackendOverrideEnable, Revision: 1})
	if !errors.As(err, &typed) || typed.Kind != BackendOverrideInvalid {
		t.Fatalf("unknown err=%v", err)
	}
}

func TestBackendOverrideDispatchesTypedObservableRevision(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	service := NewBackendOverrides(filepath.Join(t.TempDir(), "backends.json"), bus)
	result, err := service.Apply(context.Background(), BackendOverrideRequest{Runtime: "llamacpp", Backend: "cuda13", Action: BackendOverrideDisable, Source: store.SourceTUI})
	if err != nil {
		t.Fatal(err)
	}
	if result.StateRevision != 1 {
		t.Fatalf("state revision=%d", result.StateRevision)
	}
	log := bus.Log()
	if len(log) != 1 || log[0].Action.Type != store.ActionTypeBackendOverride || log[0].Action.Source != store.SourceTUI {
		t.Fatalf("log=%#v", log)
	}
	var payload store.BackendOverridePayload
	if err := json.Unmarshal(log[0].Action.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Runtime != "llamacpp" || payload.Backend != "cuda" || payload.Override != "disabled" || payload.ConfigRevision != 1 {
		t.Fatalf("payload=%#v", payload)
	}
}

func TestBackendOverrideReturnsCommittedRevisionWhenObservationFails(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "backends.json")
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(failingBackendOverrideEventLog{}))
	service := NewBackendOverrides(path, bus)
	result, err := service.Apply(context.Background(), BackendOverrideRequest{Runtime: "litert", Backend: "gpu", Action: BackendOverrideDisable})
	if err != nil {
		t.Fatalf("committed mutation reported failed: %v", err)
	}
	if result.Revision != 1 || result.StateRevision != 0 || result.Override != "disabled" {
		t.Fatalf("result=%#v", result)
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if enabled, ok := status.Override("litert", "gpu"); !ok || enabled {
		t.Fatalf("committed override missing: enabled=%v ok=%v", enabled, ok)
	}
}
