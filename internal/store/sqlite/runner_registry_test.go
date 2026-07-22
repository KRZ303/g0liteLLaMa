package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"g0litellama/internal/store"
)

func TestReplayRestoresRunnerRegistryAndChatRunnerSelection(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "registry.db")
	first, err := New(dbPath)
	if err != nil {
		t.Fatalf("open first store: %v", err)
	}
	bus := store.NewCommandBus(store.AppState{
		Chat: store.ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]store.ChatSession{
				"chat-1": {ID: "chat-1", RunnerID: "external-main"},
			},
		},
	}, store.WithEventLog(first), store.WithSnapshotStore(first), store.WithSnapshotInterval(1))
	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		Type:   store.ActionTypeRunnerRegistrySet,
		Source: store.SourceSystem,
		Payload: store.MustPayload(store.RunnerRegistrySetPayload{Registry: store.RunnerRegistry{
			Version: store.RunnerRegistryVersion,
			Runners: []store.RunnerDefinition{{
				ID: "external-main", Runtime: "llamacpp", Role: "main", Backend: "cpu",
				Host: "127.0.0.1", Port: 9741, Upstream: "http://127.0.0.1:9741", RestartPolicy: "on-failure",
			}},
			Routes: map[string]string{"main": "external-main"},
		}}),
	}); err != nil {
		t.Fatalf("persist registry: %v", err)
	}
	if err := bus.Close(); err != nil {
		t.Fatalf("close bus: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	second, err := New(dbPath)
	if err != nil {
		t.Fatalf("open second store: %v", err)
	}
	defer second.Close()
	state, err := ReplayFromStore(second)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if got := state.RunnerRegistry.Routes["main"]; got != "external-main" {
		t.Fatalf("restored route = %q", got)
	}
	if got := state.RunnerRegistry.Runners[0].RestartPolicy; got != "on-failure" {
		t.Fatalf("restored restart policy = %q", got)
	}
	if got := state.Chat.Sessions["chat-1"].RunnerID; got != "external-main" {
		t.Fatalf("restored chat runner selection = %q", got)
	}
}
