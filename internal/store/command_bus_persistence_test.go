package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCommandBusPersistsBeforeCommitAndPublish(t *testing.T) {
	backend := &orderedPersistenceBackend{}
	bus := NewCommandBus(AppState{}, WithEventLog(backend), WithSnapshotStore(backend), WithSnapshotInterval(1))
	sub := bus.Subscribe()

	if _, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "chat"}),
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	select {
	case <-sub:
	default:
		t.Fatal("subscriber did not receive committed action")
	}
	if got := strings.Join(backend.order, ","); got != "append-action-events,save-snapshot" {
		t.Fatalf("persistence order = %q, want append-action-events,save-snapshot", got)
	}
	if got := backend.saved.Revision; got != bus.State().Revision {
		t.Fatalf("snapshot revision = %d, want committed revision %d", got, bus.State().Revision)
	}
}

func TestCommandBusSkipsPreSaveWhenSnapshotRollbackPointUnreadable(t *testing.T) {
	backend := &unreadableSnapshotStore{}
	bus := NewCommandBus(
		AppState{},
		WithEventLog(failingAtomicEventLog{err: errors.New("append failed")}),
		WithSnapshotStore(backend),
		WithSnapshotInterval(1),
	)

	if _, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "chat"}),
	}); err == nil {
		t.Fatal("Dispatch error = nil, want append failure")
	}
	if backend.saves != 0 {
		t.Fatalf("snapshot saves = %d, want 0 without a readable rollback point", backend.saves)
	}
}

type unreadableSnapshotStore struct {
	saves int
}

func (s *unreadableSnapshotStore) LoadLatest() (AppState, StateRevision, error) {
	return AppState{}, 0, errors.New("snapshot unreadable")
}

func (s *unreadableSnapshotStore) Save(AppState) error {
	s.saves++
	return nil
}

func TestCommandBusResetClearsStateLogAndPersistence(t *testing.T) {
	backend := &orderedPersistenceBackend{}
	bus := NewCommandBus(AppState{
		Chat: ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]ChatSession{
				"chat-1": {ID: "chat-1", Source: SourceTUI},
			},
		},
		Settings: EffectiveSettings(AppState{}),
		Tasks: TaskState{Items: map[string]Task{
			"task-1": {ID: "task-1", Status: TaskRunning},
		}},
		UI: UIState{ActiveTab: "setup"},
	}, WithEventLog(backend), WithSnapshotStore(backend), WithSnapshotInterval(1))

	if _, err := bus.Dispatch(context.Background(), ActionEnvelope{
		Type:    ActionTypeSelectTab,
		Source:  SourceTUI,
		Payload: MustPayload(SelectTabPayload{TabID: "chat"}),
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(bus.Log()) == 0 {
		t.Fatal("test setup did not create command log")
	}

	if err := bus.Reset(context.Background()); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	state := bus.State()
	if state.Revision != 0 || len(state.Chat.Sessions) != 0 || len(state.Tasks.Items) != 0 || state.UI.ActiveTab != "" || state.Settings.Version != 0 {
		t.Fatalf("state after reset = %#v", state)
	}
	if len(bus.Log()) != 0 {
		t.Fatalf("log length after reset = %d, want 0", len(bus.Log()))
	}
	if backend.resetCount != 1 {
		t.Fatalf("persistence reset count = %d, want 1", backend.resetCount)
	}
}

type orderedPersistenceBackend struct {
	order      []string
	saved      AppState
	resetCount int
}

func (b *orderedPersistenceBackend) AppendAction(ActionEnvelope) error {
	b.order = append(b.order, "append-action")
	return nil
}

func (b *orderedPersistenceBackend) AppendEvents([]StoredEvent) error {
	b.order = append(b.order, "append-events")
	return nil
}

func (b *orderedPersistenceBackend) AppendActionAndEvents(ActionEnvelope, []StoredEvent) error {
	b.order = append(b.order, "append-action-events")
	return nil
}

func (b *orderedPersistenceBackend) Since(StateRevision) ([]StoredEvent, error) {
	return nil, nil
}

func (b *orderedPersistenceBackend) LoadLatest() (AppState, StateRevision, error) {
	return b.saved, b.saved.Revision, nil
}

func (b *orderedPersistenceBackend) Save(state AppState) error {
	b.order = append(b.order, "save-snapshot")
	b.saved = state
	return nil
}

func (b *orderedPersistenceBackend) Reset() error {
	b.order = append(b.order, "reset")
	b.saved = AppState{}
	b.resetCount++
	return nil
}
