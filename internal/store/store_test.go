package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestCommandBusDispatchRevision(t *testing.T) {
	bus := NewCommandBus(AppState{})

	ctx := context.Background()
	initialRev := bus.State().Revision

	_, err := bus.Dispatch(ctx, ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "dashboard"}),
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	if got := bus.State().Revision; got != initialRev+1 {
		t.Errorf("expected revision %d, got %d", initialRev+1, got)
	}

	if got := bus.State().UI.ActiveTab; got != "dashboard" {
		t.Errorf("expected ActiveTab dashboard, got %q", got)
	}
}

func TestCommandBusAtomicCommit(t *testing.T) {
	bus := NewCommandBus(AppState{})

	ctx := context.Background()

	// Dispatch two tab selections in sequence.
	_, _ = bus.Dispatch(ctx, ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
	})
	_, _ = bus.Dispatch(ctx, ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "chat"}),
	})

	if got := bus.State().UI.ActiveTab; got != "chat" {
		t.Errorf("expected ActiveTab chat, got %q", got)
	}
	if got := bus.State().Revision; got != 2 {
		t.Errorf("expected revision 2, got %d", got)
	}

	log := bus.Log()
	if len(log) != 2 {
		t.Fatalf("expected 2 log entries, got %d", len(log))
	}
	if log[0].Revision != 1 {
		t.Errorf("expected first log revision 1, got %d", log[0].Revision)
	}
	if log[1].Revision != 2 {
		t.Errorf("expected second log revision 2, got %d", log[1].Revision)
	}
}

func TestCommandBusLogDropsOldest(t *testing.T) {
	bus := NewCommandBus(AppState{})
	ctx := context.Background()

	for i := 0; i < defaultCommandBusLogLimit+5; i++ {
		if _, err := bus.Dispatch(ctx, ActionEnvelope{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "dashboard"}),
		}); err != nil {
			t.Fatalf("Dispatch %d: %v", i, err)
		}
	}

	log := bus.Log()
	if len(log) != defaultCommandBusLogLimit {
		t.Fatalf("log length = %d, want %d", len(log), defaultCommandBusLogLimit)
	}
	if log[0].Revision != 6 {
		t.Fatalf("first retained revision = %d, want 6 after dropping oldest", log[0].Revision)
	}
	if last := log[len(log)-1].Revision; last != StateRevision(defaultCommandBusLogLimit+5) {
		t.Fatalf("last retained revision = %d, want %d", last, defaultCommandBusLogLimit+5)
	}
}

func TestCommandBusConcurrentSafe(t *testing.T) {
	bus := NewCommandBus(AppState{})
	ctx := context.Background()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 50; i++ {
			bus.Dispatch(ctx, ActionEnvelope{
				Type:    ActionTypeSelectTab,
				Source:  SourceTUI,
				Payload: MustPayload(SelectTabPayload{TabID: "dashboard"}),
			})
		}
		close(done)
	}()

	for i := 0; i < 50; i++ {
		bus.Dispatch(ctx, ActionEnvelope{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
		})
	}
	<-done

	if got := bus.State().Revision; got != 100 {
		t.Errorf("expected revision 100 after 100 dispatches, got %d", got)
	}
}

func TestReplaySameActionsSameState(t *testing.T) {
	actions := []ActionEnvelope{
		{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "dashboard"}),
		},
		{
			ID:      "custom-id",
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Time:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
			Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
		},
		{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "chat"}),
		},
		{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
		},
	}

	// Replay twice — must produce identical state.
	state1, n1 := Replay(actions)
	state2, n2 := Replay(actions)

	if n1 != n2 {
		t.Errorf("replayed action count differs: %d vs %d", n1, n2)
	}
	if n1 != len(actions) {
		t.Errorf("expected %d replayed, got %d", len(actions), n1)
	}
	if state1.UI.ActiveTab != state2.UI.ActiveTab {
		t.Errorf("ActiveTab mismatch: %q vs %q", state1.UI.ActiveTab, state2.UI.ActiveTab)
	}
	if state1.Revision != state2.Revision {
		t.Errorf("Revision mismatch: %d vs %d", state1.Revision, state2.Revision)
	}
}

func TestReplayEmptyActions(t *testing.T) {
	state, n := Replay(nil)
	if n != 0 {
		t.Errorf("expected 0 replayed, got %d", n)
	}
	if state.Revision != 0 {
		t.Errorf("expected revision 0, got %d", state.Revision)
	}
	if state.UI.ActiveTab != "" {
		t.Errorf("expected empty ActiveTab, got %q", state.UI.ActiveTab)
	}
}

func TestReplayDeterministicAcrossCalls(t *testing.T) {
	// Same sequence replayed three times must yield three identical states.
	actions := []ActionEnvelope{
		{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "dashboard"}),
		},
		{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "chat"}),
		},
		{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
		},
	}

	s0, _ := Replay(actions)
	s1, _ := Replay(actions)
	s2, _ := Replay(actions)

	if s0.UI.ActiveTab != s2.UI.ActiveTab {
		t.Fatalf("non-deterministic ActiveTab: %q vs %q", s0.UI.ActiveTab, s2.UI.ActiveTab)
	}
	if s0.UI.ActiveTab != s1.UI.ActiveTab {
		t.Fatalf("non-deterministic ActiveTab: %q vs %q", s0.UI.ActiveTab, s1.UI.ActiveTab)
	}
	if s0.Revision != s1.Revision || s1.Revision != s2.Revision {
		t.Fatal("non-deterministic revision across replays")
	}
}

func TestUnknownActionTypePassesThrough(t *testing.T) {
	bus := NewCommandBus(AppState{UI: UIState{ActiveTab: "dashboard"}})
	ctx := context.Background()

	_, err := bus.Dispatch(ctx, ActionEnvelope{
		Type:    ActionType("unknown:type"),
		Source:  SourceSystem,
		Payload: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("Dispatch unknown action: %v", err)
	}

	// State unchanged for unknown types.
	if got := bus.State().UI.ActiveTab; got != "dashboard" {
		t.Errorf("expected ActiveTab to remain dashboard, got %q", got)
	}
	// Revision still increments — action was accepted.
	if got := bus.State().Revision; got != 1 {
		t.Errorf("expected revision 1, got %d", got)
	}
}

func TestSettingsUpdateReducerMirrorsSharedState(t *testing.T) {
	stream := false
	state := RootReduce(AppState{}, ActionEnvelope{
		Type: ActionTypeSettingsUpdate,
		Payload: MustPayload(SettingsUpdatePayload{
			ChatDefaults: &ChatSettingsPatch{
				TargetRole: "embedding",
				Stream:     &stream,
			},
			WizardDefaults: &WizardSettingsPatch{
				Runtime: "llamacpp",
				Backend: "metal",
				Role:    "reranking",
				OptionOverrides: map[string]string{
					"ctx-size": "8192",
				},
			},
			UI: &UISettingsPatch{ActiveTab: "wizard"},
		}),
	})

	if state.Settings.Version != SettingsVersion {
		t.Fatalf("settings version = %d, want %d", state.Settings.Version, SettingsVersion)
	}
	if state.Settings.ChatDefaults.TargetRole != "embedding" || state.Settings.ChatDefaults.Stream {
		t.Fatalf("chat defaults = %#v", state.Settings.ChatDefaults)
	}
	if state.Wizard.Role != "reranking" || state.Wizard.OptionOverrides["ctx-size"] != "8192" {
		t.Fatalf("wizard state = %#v", state.Wizard)
	}
	if state.UI.ActiveTab != "wizard" || state.Settings.UI.ActiveTab != "wizard" {
		t.Fatalf("ui state = %#v settings=%#v", state.UI, state.Settings.UI)
	}
}

func TestChatSessionActionsSelectRenameAndClose(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC)
	state := AppState{}
	state = RootReduce(state, ActionEnvelope{
		ID:      "s1",
		Type:    ActionTypeNewChatSession,
		Source:  SourceTUI,
		Time:    now,
		Payload: MustPayload(NewChatSessionPayload{Label: "First"}),
	})
	state = RootReduce(state, ActionEnvelope{
		ID:      "s2",
		Type:    ActionTypeNewChatSession,
		Source:  SourceTUI,
		Time:    now.Add(time.Minute),
		Payload: MustPayload(NewChatSessionPayload{Label: "Second"}),
	})

	if got := state.Chat.ActiveSessionID; got != "s2" {
		t.Fatalf("active session = %q, want s2", got)
	}
	if got := state.Chat.Sessions["s1"].Label; got != "First" {
		t.Fatalf("s1 label = %q, want First", got)
	}

	state = RootReduce(state, ActionEnvelope{
		Type:    ActionTypeUpdateChatSession,
		Source:  SourceTUI,
		Time:    now.Add(90 * time.Second),
		Payload: MustPayload(UpdateChatSessionPayload{ID: "s1", RunnerID: "LM-M-2"}),
	})
	if got := state.Chat.Sessions["s1"].RunnerID; got != "LM-M-2" {
		t.Fatalf("s1 runner = %q, want LM-M-2", got)
	}

	state = RootReduce(state, ActionEnvelope{
		Type:    ActionTypeRenameChatSession,
		Source:  SourceTUI,
		Time:    now.Add(2 * time.Minute),
		Payload: MustPayload(RenameChatSessionPayload{ID: "s1", Label: "Renamed"}),
	})
	state = RootReduce(state, ActionEnvelope{
		Type:    ActionTypeSelectChatSession,
		Source:  SourceTUI,
		Time:    now.Add(3 * time.Minute),
		Payload: MustPayload(SelectChatSessionPayload{ID: "s1"}),
	})

	if got := state.Chat.Sessions["s1"].Label; got != "Renamed" {
		t.Fatalf("renamed label = %q, want Renamed", got)
	}
	if got := state.Chat.ActiveSessionID; got != "s1" {
		t.Fatalf("active after select = %q, want s1", got)
	}

	state = RootReduce(state, ActionEnvelope{
		Type:    ActionTypeCloseChatSession,
		Source:  SourceTUI,
		Time:    now.Add(4 * time.Minute),
		Payload: MustPayload(CloseChatSessionPayload{ID: "s1"}),
	})
	if _, ok := state.Chat.Sessions["s1"]; ok {
		t.Fatalf("s1 still present after close")
	}
	if got := state.Chat.ActiveSessionID; got != "s2" {
		t.Fatalf("active after close = %q, want s2", got)
	}

	state = RootReduce(state, ActionEnvelope{
		Type:    ActionTypeCloseChatSession,
		Source:  SourceTUI,
		Time:    now.Add(5 * time.Minute),
		Payload: MustPayload(CloseChatSessionPayload{ID: "s2"}),
	})
	if got := len(state.Chat.Sessions); got != 1 {
		t.Fatalf("sessions after closing last = %d, want 1", got)
	}
	if state.Chat.ActiveSessionID == "" {
		t.Fatalf("active session empty after closing last")
	}
	if _, ok := state.Chat.Sessions[state.Chat.ActiveSessionID]; !ok {
		t.Fatalf("active blank session missing")
	}
}

func TestCloseChatSessionSelectsNeighbor(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC)
	state, _ := Replay([]ActionEnvelope{
		{ID: "s1", Type: ActionTypeNewChatSession, Source: SourceTUI, Time: now, Payload: MustPayload(NewChatSessionPayload{Label: "Chat 1"})},
		{ID: "s2", Type: ActionTypeNewChatSession, Source: SourceTUI, Time: now.Add(time.Minute), Payload: MustPayload(NewChatSessionPayload{Label: "Chat 2"})},
		{ID: "s3", Type: ActionTypeNewChatSession, Source: SourceTUI, Time: now.Add(2 * time.Minute), Payload: MustPayload(NewChatSessionPayload{Label: "Chat 3"})},
		{Type: ActionTypeSelectChatSession, Source: SourceTUI, Time: now.Add(3 * time.Minute), Payload: MustPayload(SelectChatSessionPayload{ID: "s1"})},
		{Type: ActionTypeCloseChatSession, Source: SourceTUI, Time: now.Add(4 * time.Minute), Payload: MustPayload(CloseChatSessionPayload{ID: "s1"})},
	})
	if got := state.Chat.ActiveSessionID; got != "s2" {
		t.Fatalf("active after closing first = %q, want s2", got)
	}
}

func TestCommandBusDispatchRejectsEventLogError(t *testing.T) {
	wantErr := errors.New("append failed")
	bus := NewCommandBus(AppState{}, WithEventLog(failingEventLog{appendActionErr: wantErr}))

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Dispatch error = %v, want %v", err, wantErr)
	}
	if got := bus.State().Revision; got != 0 {
		t.Fatalf("revision = %d, want 0 after rejected action", got)
	}
	if got := len(bus.Log()); got != 0 {
		t.Fatalf("log length = %d, want 0 after rejected action", got)
	}
}

func TestCommandBusDispatchRejectsSnapshotError(t *testing.T) {
	wantErr := errors.New("snapshot failed")
	bus := NewCommandBus(AppState{}, WithSnapshotStore(failingSnapshotStore{saveErr: wantErr}), WithSnapshotInterval(1))

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Dispatch error = %v, want %v", err, wantErr)
	}
	if got := bus.State().Revision; got != 0 {
		t.Fatalf("revision = %d, want 0 after rejected action", got)
	}
	if got := len(bus.Log()); got != 0 {
		t.Fatalf("log length = %d, want 0 after rejected action", got)
	}
}

func TestCommandBusDispatchSnapshotErrorDoesNotAppendMixedBackendEvents(t *testing.T) {
	wantErr := errors.New("snapshot failed")
	log := &payloadRecordingEventLog{}
	bus := NewCommandBus(AppState{}, WithEventLog(log), WithSnapshotStore(failingSnapshotStore{saveErr: wantErr}), WithSnapshotInterval(1))

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Dispatch error = %v, want %v", err, wantErr)
	}
	if got := bus.State().Revision; got != 0 {
		t.Fatalf("revision = %d, want 0 after rejected action", got)
	}
	if got := len(bus.Log()); got != 0 {
		t.Fatalf("log length = %d, want 0 after rejected action", got)
	}
	if len(log.actions) != 0 || len(log.events) != 0 {
		t.Fatalf("event log persisted rejected action: actions=%d events=%d", len(log.actions), len(log.events))
	}
}

func TestCommandBusDispatchEventLogErrorRollsBackMixedBackendSnapshot(t *testing.T) {
	wantErr := errors.New("append failed")
	log := failingEventLog{appendActionErr: wantErr}
	snapshots := &recordingSnapshotStore{}
	bus := NewCommandBus(AppState{}, WithEventLog(log), WithSnapshotStore(snapshots), WithSnapshotInterval(1))

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Dispatch error = %v, want %v", err, wantErr)
	}
	if got := bus.State().Revision; got != 0 {
		t.Fatalf("revision = %d, want 0 after rejected action", got)
	}
	if got := snapshots.lastState.Revision; got != 0 {
		t.Fatalf("snapshot revision = %d, want rollback to 0", got)
	}
}

func TestCommandBusDispatchAtomicEventLogErrorRollsBackMixedBackendSnapshot(t *testing.T) {
	wantErr := errors.New("append failed")
	log := failingAtomicEventLog{err: wantErr}
	snapshots := &recordingSnapshotStore{}
	bus := NewCommandBus(AppState{}, WithEventLog(log), WithSnapshotStore(snapshots), WithSnapshotInterval(1))

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Dispatch error = %v, want %v", err, wantErr)
	}
	if got := bus.State().Revision; got != 0 {
		t.Fatalf("revision = %d, want 0 after rejected action", got)
	}
	if got := snapshots.lastState.Revision; got != 0 {
		t.Fatalf("snapshot revision = %d, want rollback to 0", got)
	}
}

func TestCommandBusDispatchSnapshotErrorDoesNotMutateNestedState(t *testing.T) {
	wantErr := errors.New("snapshot failed")
	bus := NewCommandBus(AppState{
		Chat: ChatState{
			Sessions: map[string]ChatSession{
				"chat-1": {ID: "chat-1", Label: "original"},
			},
			ActiveSessionID: "chat-1",
		},
	}, WithSnapshotStore(failingSnapshotStore{saveErr: wantErr}), WithSnapshotInterval(1))

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeRenameChatSession,
		Source:  SourceTUI,
		Payload: MustPayload(RenameChatSessionPayload{ID: "chat-1", Label: "changed"}),
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Dispatch error = %v, want %v", err, wantErr)
	}
	if got := bus.State().Chat.Sessions["chat-1"].Label; got != "original" {
		t.Fatalf("label = %q, want original after rejected action", got)
	}
	if got := bus.State().Revision; got != 0 {
		t.Fatalf("revision = %d, want 0 after rejected action", got)
	}
}

func TestCommandBusStateReturnsIsolatedState(t *testing.T) {
	bus := NewCommandBus(AppState{
		Runners: RunnersState{
			Runners: []RunnerSnapshot{{ID: "runner-1", Command: []string{"old"}, Capabilities: map[string]string{"chat": "true"}, LiteRT: &LiteRTSettings{Backend: "cpu", UpstreamDefaults: []string{"cache"}}}},
			Routes:  map[string]string{"main": "runner-1"},
		},
		Chat: ChatState{
			Sessions: map[string]ChatSession{
				"chat-1": {ID: "chat-1", Messages: []ChatMessage{{Role: "user", Content: "old"}}},
			},
		},
		Wizard: WizardState{OptionOverrides: map[string]string{"threads": "4"}},
		Tasks: TaskState{Items: map[string]Task{
			"task-1": {ID: "task-1", Events: []TaskEvent{{Message: "old"}}},
		}},
	})

	state := bus.State()
	state.Runners.Runners[0].ID = "changed"
	state.Runners.Runners[0].Command[0] = "changed"
	state.Runners.Runners[0].Capabilities["chat"] = "false"
	state.Runners.Runners[0].LiteRT.UpstreamDefaults[0] = "changed"
	state.Runners.Routes["main"] = "changed"
	session := state.Chat.Sessions["chat-1"]
	session.Messages[0].Content = "changed"
	state.Chat.Sessions["chat-1"] = session
	state.Wizard.OptionOverrides["threads"] = "8"
	task := state.Tasks.Items["task-1"]
	task.Events[0].Message = "changed"
	state.Tasks.Items["task-1"] = task

	got := bus.State()
	if got.Runners.Runners[0].ID != "runner-1" || got.Runners.Runners[0].Command[0] != "old" || got.Runners.Runners[0].Capabilities["chat"] != "true" {
		t.Fatalf("runner state mutated: %#v", got.Runners.Runners[0])
	}
	if got.Runners.Runners[0].LiteRT.UpstreamDefaults[0] != "cache" {
		t.Fatalf("runner LiteRT settings mutated: %#v", got.Runners.Runners[0].LiteRT)
	}
	if got.Runners.Routes["main"] != "runner-1" {
		t.Fatalf("route mutated: %#v", got.Runners.Routes)
	}
	if got.Chat.Sessions["chat-1"].Messages[0].Content != "old" {
		t.Fatalf("chat message mutated: %#v", got.Chat.Sessions["chat-1"].Messages)
	}
	if got.Wizard.OptionOverrides["threads"] != "4" {
		t.Fatalf("wizard options mutated: %#v", got.Wizard.OptionOverrides)
	}
	if got.Tasks.Items["task-1"].Events[0].Message != "old" {
		t.Fatalf("task events mutated: %#v", got.Tasks.Items["task-1"].Events)
	}
}

func TestCommandBusDispatchReturnsIsolatedState(t *testing.T) {
	bus := NewCommandBus(AppState{})

	state, err := bus.Dispatch(context.Background(), ActionEnvelope{
		ID:      "chat-1",
		Type:    ActionTypeNewChatSession,
		Source:  SourceTUI,
		Payload: MustPayload(NewChatSessionPayload{Label: "original"}),
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	session := state.Chat.Sessions["chat-1"]
	session.Label = "changed"
	state.Chat.Sessions["chat-1"] = session

	if got := bus.State().Chat.Sessions["chat-1"].Label; got != "original" {
		t.Fatalf("label = %q, want original after mutating dispatch return", got)
	}
}

func TestCommandBusDispatchCopiesPayloadBytes(t *testing.T) {
	events := &payloadRecordingEventLog{}
	bus := NewCommandBus(AppState{}, WithEventLog(events))
	sub := bus.Subscribe()
	payload := json.RawMessage(`{"tab_id":"wizard"}`)

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		ID:      "payload-copy",
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: payload,
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	copy(payload, `{"tab_id":"mutant"}`)

	log := bus.Log()
	if got := string(log[0].Action.Payload); got != `{"tab_id":"wizard"}` {
		t.Fatalf("log payload = %s", got)
	}

	select {
	case stored := <-sub:
		if got := string(stored.Action.Payload); got != `{"tab_id":"wizard"}` {
			t.Fatalf("subscriber payload = %s", got)
		}
	default:
		t.Fatal("expected action on subscription channel")
	}

	if got := string(events.actions[0].Payload); got != `{"tab_id":"wizard"}` {
		t.Fatalf("event log action payload = %s", got)
	}
	if got := string(events.events[0].Payload); got != `{"tab_id":"wizard"}` {
		t.Fatalf("event log event payload = %s", got)
	}
}

func TestCommandBusLogReturnsIsolatedPayloadBytes(t *testing.T) {
	bus := NewCommandBus(AppState{})

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		ID:      "payload-copy",
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: json.RawMessage(`{"tab_id":"wizard"}`),
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	log := bus.Log()
	copy(log[0].Action.Payload, `{"tab_id":"mutant"}`)

	if got := string(bus.Log()[0].Action.Payload); got != `{"tab_id":"wizard"}` {
		t.Fatalf("stored log payload = %s", got)
	}
}

func TestCommandBusEventsSinceReturnsIsolatedPayloadBytes(t *testing.T) {
	events := &payloadRecordingEventLog{events: []StoredEvent{{
		Revision: 1,
		ActionID: "payload-copy",
		Type:     ActionTypeSelectTab,
		Payload:  json.RawMessage(`{"tab_id":"wizard"}`),
	}}}
	bus := NewCommandBus(AppState{}, WithEventLog(events))

	got, err := bus.EventsSince(0)
	if err != nil {
		t.Fatalf("EventsSince: %v", err)
	}
	copy(got[0].Payload, `{"tab_id":"mutant"}`)

	again, err := bus.EventsSince(0)
	if err != nil {
		t.Fatalf("EventsSince again: %v", err)
	}
	if got := string(again[0].Payload); got != `{"tab_id":"wizard"}` {
		t.Fatalf("stored event payload = %s", got)
	}
}

func TestSubscriptionReceivesActions(t *testing.T) {
	bus := NewCommandBus(AppState{})
	ctx := context.Background()
	sub := bus.Subscribe()

	_, err := bus.Dispatch(ctx, ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	select {
	case sa := <-sub:
		if sa.Action.Type != ActionTypeSelectTab {
			t.Errorf("expected SelectTab type, got %q", sa.Action.Type)
		}
		if sa.Revision != 1 {
			t.Errorf("expected revision 1, got %d", sa.Revision)
		}
	default:
		t.Fatal("expected action on subscription channel")
	}
}

type failingEventLog struct {
	appendActionErr error
	appendEventsErr error
}

func (f failingEventLog) AppendAction(ActionEnvelope) error {
	return f.appendActionErr
}

func (f failingEventLog) AppendEvents([]StoredEvent) error {
	return f.appendEventsErr
}

func (f failingEventLog) Since(StateRevision) ([]StoredEvent, error) {
	return nil, nil
}

type failingAtomicEventLog struct {
	err error
}

func (f failingAtomicEventLog) AppendAction(ActionEnvelope) error {
	return nil
}

func (f failingAtomicEventLog) AppendEvents([]StoredEvent) error {
	return nil
}

func (f failingAtomicEventLog) AppendActionAndEvents(ActionEnvelope, []StoredEvent) error {
	return f.err
}

func (f failingAtomicEventLog) Since(StateRevision) ([]StoredEvent, error) {
	return nil, nil
}

type failingSnapshotStore struct {
	saveErr error
}

func (f failingSnapshotStore) LoadLatest() (AppState, StateRevision, error) {
	return AppState{}, 0, nil
}

func (f failingSnapshotStore) Save(AppState) error {
	return f.saveErr
}

type countingSnapshotStore struct {
	saves     int
	lastState AppState
}

func (c *countingSnapshotStore) LoadLatest() (AppState, StateRevision, error) {
	return c.lastState, c.lastState.Revision, nil
}

func (c *countingSnapshotStore) Save(state AppState) error {
	c.saves++
	c.lastState = state
	return nil
}

type recordingSnapshotStore struct {
	lastState AppState
	saves     int
}

func (r *recordingSnapshotStore) LoadLatest() (AppState, StateRevision, error) {
	return r.lastState, r.lastState.Revision, nil
}

func (r *recordingSnapshotStore) Save(state AppState) error {
	r.saves++
	r.lastState = state
	return nil
}

// TestProxyChunksNeverSnapshot proves that dispatching many proxy observation
// actions produces no snapshot writes over the interval (at most one).
func TestProxyChunksNeverSnapshot(t *testing.T) {
	ss := &countingSnapshotStore{}
	bus := NewCommandBus(AppState{}, WithSnapshotStore(ss), WithSnapshotInterval(50))
	ctx := context.Background()

	for i := 0; i < 500; i++ {
		if _, err := bus.Dispatch(ctx, ActionEnvelope{
			Type:    ActionTypeProxyResponseChunk,
			Source:  SourceOpenAI,
			Payload: MustPayload(ProxyResponseChunkPayload{CorrelationID: "c", Index: i}),
		}); err != nil {
			t.Fatalf("Dispatch chunk %d: %v", i, err)
		}
	}

	if ss.saves > 1 {
		t.Fatalf("proxy chunks triggered %d snapshot saves, want at most 1", ss.saves)
	}
	if ss.saves != 0 {
		t.Fatalf("proxy chunks triggered %d snapshot saves, want 0", ss.saves)
	}
}

// TestSnapshotThrottleInterval verifies snapshots persist at most once per N
// accepted non-proxy actions.
func TestSnapshotThrottleInterval(t *testing.T) {
	ss := &countingSnapshotStore{}
	const interval = 10
	bus := NewCommandBus(AppState{}, WithSnapshotStore(ss), WithSnapshotInterval(interval))
	ctx := context.Background()

	for i := 0; i < interval*3; i++ {
		if _, err := bus.Dispatch(ctx, ActionEnvelope{
			Type:    ActionTypeSelectTab,
			Source:  SourceTUI,
			Payload: MustPayload(SelectTabPayload{TabID: "wizard"}),
		}); err != nil {
			t.Fatalf("Dispatch %d: %v", i, err)
		}
	}

	if ss.saves != 3 {
		t.Fatalf("snapshot saves = %d, want 3 over %d actions", ss.saves, interval*3)
	}
}

// TestCloseSnapshotsFinalState verifies Close persists a final snapshot capturing
// actions dispatched since the last throttled save, including proxy actions.
func TestCloseSnapshotsFinalState(t *testing.T) {
	ss := &countingSnapshotStore{}
	bus := NewCommandBus(AppState{}, WithSnapshotStore(ss), WithSnapshotInterval(50))
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		if _, err := bus.Dispatch(ctx, ActionEnvelope{
			Type:    ActionTypeProxyResponseChunk,
			Source:  SourceOpenAI,
			Payload: MustPayload(ProxyResponseChunkPayload{CorrelationID: "c", Index: i}),
		}); err != nil {
			t.Fatalf("Dispatch chunk %d: %v", i, err)
		}
	}
	if ss.saves != 0 {
		t.Fatalf("saves before close = %d, want 0", ss.saves)
	}

	wantRev := bus.State().Revision
	if err := bus.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if ss.saves != 1 {
		t.Fatalf("saves after close = %d, want 1", ss.saves)
	}
	if ss.lastState.Revision != wantRev {
		t.Fatalf("final snapshot rev = %d, want %d", ss.lastState.Revision, wantRev)
	}

	// A second Close with no new actions must not save again.
	if err := bus.Close(); err != nil {
		t.Fatalf("Close again: %v", err)
	}
	if ss.saves != 1 {
		t.Fatalf("saves after second close = %d, want 1", ss.saves)
	}
}

type payloadRecordingEventLog struct {
	actions []ActionEnvelope
	events  []StoredEvent
}

func (r *payloadRecordingEventLog) AppendAction(action ActionEnvelope) error {
	r.actions = append(r.actions, action)
	return nil
}

func (r *payloadRecordingEventLog) AppendEvents(events []StoredEvent) error {
	r.events = append(r.events, events...)
	return nil
}

func (r *payloadRecordingEventLog) Since(StateRevision) ([]StoredEvent, error) {
	return r.events, nil
}
