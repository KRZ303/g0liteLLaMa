package store

import (
	"context"
	"testing"
)

func TestRunnerRegistryRestoreActionKeepsChatRunnerSelection(t *testing.T) {
	t.Parallel()

	bus := NewCommandBus(AppState{
		Chat: ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]ChatSession{
				"chat-1": {ID: "chat-1", RunnerID: "external-main"},
			},
		},
	})
	registry := RunnerRegistry{
		Version: RunnerRegistryVersion,
		Runners: []RunnerDefinition{{
			ID: "external-main", Runtime: "litert", Role: "main", Backend: "gpu",
			Host: "127.0.0.1", Port: 9704, Upstream: "http://127.0.0.1:9704", RestartPolicy: "on-failure",
			LiteRT: &LiteRTSettings{Backend: "gpu", GPUDecodeStepsPerSync: 7},
		}},
		Routes: map[string]string{"main": "external-main"},
	}
	if _, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeRunnerRegistrySet,
		Source:  SourceSystem,
		Payload: MustPayload(RunnerRegistrySetPayload{Registry: registry}),
	}); err != nil {
		t.Fatalf("dispatch registry restore: %v", err)
	}
	registry.Runners[0].ID = "mutated"
	registry.Routes["main"] = "mutated"

	state := bus.State()
	if got := state.Chat.Sessions["chat-1"].RunnerID; got != "external-main" {
		t.Fatalf("chat runner selection = %q", got)
	}
	if got := state.RunnerRegistry.Runners[0].ID; got != "external-main" {
		t.Fatalf("persisted runner id = %q", got)
	}
	if got := state.RunnerRegistry.Runners[0].RestartPolicy; got != "on-failure" {
		t.Fatalf("persisted restart policy = %q", got)
	}
	if got := state.RunnerRegistry.Runners[0].LiteRT.GPUDecodeStepsPerSync; got != 7 {
		t.Fatalf("persisted GPU decode steps = %d", got)
	}
	if got := state.RunnerRegistry.Routes["main"]; got != "external-main" {
		t.Fatalf("persisted route = %q", got)
	}
}
