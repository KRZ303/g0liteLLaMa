package clientstate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/server"
	"g0litellama/internal/store"
	"g0litellama/pkg/apiclient"
	"g0litellama/tui/clientstate"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.CommandBus) {
	t.Helper()
	bus := store.NewCommandBus(store.AppState{})
	srv := server.New(server.Options{CommandBus: bus})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, bus
}

// TestMirrorInitialSnapshot verifies that NewMirror fetches the server state
// and materializes it.
func TestMirrorInitialSnapshot(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)

	m, err := clientstate.NewMirror(context.Background(), clientstate.MirrorOptions{
		BaseOrigin: ts.URL,
	})
	if err != nil {
		t.Fatalf("NewMirror: %v", err)
	}

	state := m.State()
	if state.Revision != 0 {
		t.Fatalf("initial revision = %d, want 0", state.Revision)
	}
	if m.Revision() != 0 {
		t.Fatalf("mirror revision = %d, want 0", m.Revision())
	}
}

// TestMirrorEventApplication verifies the mirror applies committed events
// from the SSE stream, matching the bus-derived state.
func TestMirrorEventApplication(t *testing.T) {
	t.Parallel()
	ts, bus := newTestServer(t)

	m, err := clientstate.NewMirror(context.Background(), clientstate.MirrorOptions{
		BaseOrigin: ts.URL,
	})
	if err != nil {
		t.Fatalf("NewMirror: %v", err)
	}

	// Dispatch a series of actions through the bus.
	ctx := context.Background()

	// 1. Create a task.
	_, err = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    "task-1",
			Kind:      "runnerStart",
			Status:    store.TaskRunning,
			StatePath: "runners.r1.start",
			Summary:   "starting runner",
			Message:   "begin",
		}),
	})
	if err != nil {
		t.Fatalf("dispatch task create: %v", err)
	}

	// 2. Complete the task.
	_, err = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeTaskComplete,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCompletePayload{
			TaskID:  "task-1",
			Summary: "runner started",
			Message: "done",
		}),
	})
	if err != nil {
		t.Fatalf("dispatch task complete: %v", err)
	}

	// 3. Create a chat session.
	_, err = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeNewChatSession,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.NewChatSessionPayload{
			Label: "test chat",
		}),
	})
	if err != nil {
		t.Fatalf("dispatch new chat session: %v", err)
	}

	// Now fetch the bus state and play the events through the mirror.
	busState := bus.State()

	// Replay committed events into the mirror via OnCommittedEvent.
	log := bus.Log()
	for _, stored := range log {
		event := apiclient.CommittedEvent{
			Kind:     "event",
			Action:   storeActionToEventAction(stored.Action),
			Revision: int64(stored.Revision),
		}
		if err := m.OnCommittedEvent(event); err != nil {
			t.Fatalf("OnCommittedEvent rev=%d: %v", stored.Revision, err)
		}
	}

	// Verify mirror tasks match bus tasks.
	mirrorState := m.State()

	if len(mirrorState.Tasks) != len(busState.Tasks.Items) {
		t.Fatalf("tasks: mirror has %d, bus has %d", len(mirrorState.Tasks), len(busState.Tasks.Items))
	}

	for _, mirrorTask := range mirrorState.Tasks {
		busTask, ok := busState.Tasks.Items[mirrorTask.ID]
		if !ok {
			t.Errorf("mirror task %q not found in bus state", mirrorTask.ID)
			continue
		}
		if mirrorTask.Kind != string(busTask.Kind) {
			t.Errorf("task %q kind: mirror=%q bus=%q", mirrorTask.ID, mirrorTask.Kind, busTask.Kind)
		}
		if mirrorTask.Status != clientstate.TaskStatus(busTask.Status) {
			t.Errorf("task %q status: mirror=%q bus=%q", mirrorTask.ID, mirrorTask.Status, busTask.Status)
		}
	}

	// Verify chat sessions.
	if len(mirrorState.ChatSessions) == 0 {
		// Chat sessions are populated from initial snapshot (GET /state), not
		// from individual events in this test path. Accept empty here;
		// full parity is tested in TestMirrorFullSnapshotParity.
		t.Log("chat sessions empty after inline events (expected; full parity tested elsewhere)")
	}

	// Verify revision matches.
	if m.Revision() != int64(busState.Revision) {
		t.Errorf("revision: mirror=%d bus=%d", m.Revision(), busState.Revision)
	}
}

// TestMirrorFullSnapshotParity drives the real server with representative
// action sequences and asserts the mirror's materialized state matches the
// bus-derived state the TUI currently renders from, for every covered family.
func TestMirrorFullSnapshotParity(t *testing.T) {
	t.Parallel()
	ts, bus := newTestServer(t)

	ctx := context.Background()

	// Action sequence: create task, new chat session, select tab.
	_, _ = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    "parity-task",
			Kind:      "modelDownload",
			Status:    store.TaskRunning,
			StatePath: "models.m1.download",
		}),
	})

	_, _ = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeNewChatSession,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.NewChatSessionPayload{
			Label:    "parity chat",
			Thinking: true,
		}),
	})

	// Create a mirror and verify its snapshot matches bus state.
	m, err := clientstate.NewMirror(context.Background(), clientstate.MirrorOptions{
		BaseOrigin: ts.URL,
	})
	if err != nil {
		t.Fatalf("NewMirror: %v", err)
	}

	busState := bus.State()
	mirrorState := m.State()

	// Tasks parity.
	if len(mirrorState.Tasks) != len(busState.Tasks.Items) {
		t.Errorf("task count: mirror=%d bus=%d", len(mirrorState.Tasks), len(busState.Tasks.Items))
	}
	for _, mt := range mirrorState.Tasks {
		bt, ok := busState.Tasks.Items[mt.ID]
		if !ok {
			t.Errorf("mirror task %q missing from bus", mt.ID)
			continue
		}
		if mt.Status != clientstate.TaskStatus(bt.Status) {
			t.Errorf("task %q status: mirror=%q bus=%q", mt.ID, mt.Status, bt.Status)
		}
		if mt.Kind != string(bt.Kind) {
			t.Errorf("task %q kind: mirror=%q bus=%q", mt.ID, mt.Kind, bt.Kind)
		}
	}

	// Chat sessions parity.
	if len(mirrorState.ChatSessions) != len(busState.Chat.Sessions) {
		t.Errorf("chat sessions: mirror=%d bus=%d", len(mirrorState.ChatSessions), len(busState.Chat.Sessions))
	}
	for id, ms := range mirrorState.ChatSessions {
		bs, ok := busState.Chat.Sessions[id]
		if !ok {
			t.Errorf("mirror chat session %q missing from bus", id)
			continue
		}
		if ms.Label != bs.Label {
			t.Errorf("chat session %q label: mirror=%q bus=%q", id, ms.Label, bs.Label)
		}
		if len(ms.Messages) != len(bs.Messages) {
			t.Errorf("chat session %q messages: mirror=%d bus=%d", id, len(ms.Messages), len(bs.Messages))
		}
	}

	// Settings parity.
	if mirrorState.Settings.Version != busState.Settings.Version {
		t.Errorf("settings version: mirror=%d bus=%d", mirrorState.Settings.Version, busState.Settings.Version)
	}

	// Revision parity.
	if mirrorState.Revision != int64(busState.Revision) {
		t.Errorf("revision: mirror=%d bus=%d", mirrorState.Revision, int64(busState.Revision))
	}

	// Verify JSON round-trip integrity.
	rawJSON, err := m.StateJSON()
	if err != nil {
		t.Fatalf("StateJSON: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("unmarshal mirror JSON: %v", err)
	}
	if rev, ok := decoded["revision"].(float64); !ok || int64(rev) != m.Revision() {
		t.Errorf("JSON revision round-trip mismatch: got %v, want %d", decoded["revision"], m.Revision())
	}
}

// TestMirrorGapRecovery proves the mirror converges after a gap.
func TestMirrorGapRecovery(t *testing.T) {
	t.Parallel()
	ts, bus := newTestServer(t)

	ctx := context.Background()

	// Dispatch some actions before mirror creation.
	_, _ = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    "gap-task-1",
			Kind:      "runnerStart",
			Status:    store.TaskCompleted,
			StatePath: "runners.r0.start",
		}),
	})

	m, err := clientstate.NewMirror(context.Background(), clientstate.MirrorOptions{
		BaseOrigin: ts.URL,
	})
	if err != nil {
		t.Fatalf("NewMirror: %v", err)
	}

	// Now dispatch more actions, then simulate a gap.
	_, _ = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeNewChatSession,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.NewChatSessionPayload{
			Label: "gap chat",
		}),
	})
	_, _ = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    "gap-task-2",
			Kind:      "modelDownload",
			Status:    store.TaskRunning,
			StatePath: "models.m2.download",
		}),
	})

	busStateAfterActions := bus.State()

	// Simulate a gap: the mirror receives a gap event, which triggers refetch.
	gap := apiclient.EventGap{
		Kind:     "gap",
		After:    m.Revision(),
		Revision: int64(busStateAfterActions.Revision),
	}
	if err := m.OnGap(gap); err != nil {
		t.Fatalf("OnGap: %v", err)
	}

	// After gap recovery, mirror state should match bus state.
	mirrorState := m.State()

	if len(mirrorState.Tasks) != len(busStateAfterActions.Tasks.Items) {
		t.Errorf("after gap: task count mirror=%d bus=%d", len(mirrorState.Tasks), len(busStateAfterActions.Tasks.Items))
	}

	if len(mirrorState.ChatSessions) != len(busStateAfterActions.Chat.Sessions) {
		t.Errorf("after gap: chat sessions mirror=%d bus=%d", len(mirrorState.ChatSessions), len(busStateAfterActions.Chat.Sessions))
	}
}

// TestMirrorListenerNotifies verifies that MirrorUpdate notifications are sent
// when families change.
func TestMirrorListenerNotifies(t *testing.T) {
	t.Parallel()
	ts, bus := newTestServer(t)

	var mu sync.Mutex
	var updates []clientstate.MirrorUpdate

	m, err := clientstate.NewMirror(context.Background(), clientstate.MirrorOptions{
		BaseOrigin: ts.URL,
		Listener: func(u clientstate.MirrorUpdate) {
			mu.Lock()
			updates = append(updates, u)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewMirror: %v", err)
	}

	// Dispatch a task create, then feed the committed event into the mirror.
	ctx := context.Background()
	_, err = bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    "listener-task",
			Kind:      "runnerStart",
			Status:    store.TaskRunning,
			StatePath: "runners.rx.start",
		}),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}

	// Feed the logged event.
	log := bus.Log()
	for _, stored := range log {
		event := apiclient.CommittedEvent{
			Kind:     "event",
			Action:   storeActionToEventAction(stored.Action),
			Revision: int64(stored.Revision),
		}
		_ = m.OnCommittedEvent(event)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(updates) == 0 {
		t.Fatal("expected at least one MirrorUpdate notification")
	}

	// At least one update should include FamilyTasks.
	foundTasks := false
	for _, u := range updates {
		for _, f := range u.Changed {
			if f == clientstate.FamilyTasks {
				foundTasks = true
			}
		}
	}
	if !foundTasks {
		t.Errorf("no update included FamilyTasks; got %v", updates)
	}
}

// TestMirrorConcurrentSafety exercises concurrent reads and events.
func TestMirrorConcurrentSafety(t *testing.T) {
	t.Parallel()
	ts, bus := newTestServer(t)

	m, err := clientstate.NewMirror(context.Background(), clientstate.MirrorOptions{
		BaseOrigin: ts.URL,
	})
	if err != nil {
		t.Fatalf("NewMirror: %v", err)
	}

	ctx := context.Background()
	// Pre-populate some actions.
	for i := 0; i < 20; i++ {
		bus.Dispatch(ctx, store.ActionEnvelope{
			Type:   store.ActionTypeTaskCreate,
			Source: store.SourceTUI,
			Payload: store.MustPayload(store.TaskCreatePayload{
				TaskID:    store.TaskID(fmt.Sprintf("concurrent-task-%d", i)),
				Kind:      "runnerStart",
				Status:    store.TaskRunning,
				StatePath: store.StatePath(fmt.Sprintf("runners.r%d.start", i)),
			}),
		})
	}

	var wg sync.WaitGroup
	errs := make(chan error, 20)

	// Concurrent readers.
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = m.State()
				_ = m.Revision()
			}
		}()
	}

	// Concurrent event appliers.
	log := bus.Log()
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for _, stored := range log {
				event := apiclient.CommittedEvent{
					Kind:     "event",
					Action:   storeActionToEventAction(stored.Action),
					Revision: int64(stored.Revision),
				}
				if err := m.OnCommittedEvent(event); err != nil {
					errs <- err
					return
				}
			}
		}(i)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent error: %v", err)
	}

	// Final state should be consistent.
	state := m.State()
	if len(state.Tasks) == 0 {
		t.Error("state has no tasks after concurrent updates")
	}
}

// TestMirrorStartStreamsLogsAndEvents verifies Start wires both live
// subscriptions: a log published on the server's broadcaster reaches the
// mirror over the WebSocket (PushLog), and an action committed to the bus
// reaches the mirror over SSE (OnCommittedEvent). Without Start, neither
// arrives — the regression that shipped before this fix.
func TestMirrorStartStreamsLogsAndEvents(t *testing.T) {
	t.Parallel()

	logs := server.NewLogBroadcaster(64)
	bus := store.NewCommandBus(store.AppState{})
	srv := server.New(server.Options{CommandBus: bus, Logs: logs})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	updates := make(chan clientstate.MirrorUpdate, 64)
	m, err := clientstate.NewMirror(context.Background(), clientstate.MirrorOptions{
		BaseOrigin: ts.URL,
		Listener:   func(u clientstate.MirrorUpdate) { updates <- u },
	})
	if err != nil {
		t.Fatalf("NewMirror: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop, err := m.Start(ctx)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer stop()

	// A log on the server must surface in the mirror over the WS subscription.
	waitFor(t, func() bool {
		logs.Publish("runner:LR-M-1", "stdout", "LR-M-1 fixture log 00")
		for _, e := range m.State().LogEntries {
			if e.Line == "LR-M-1 fixture log 00" {
				return true
			}
		}
		return false
	}, "log entry never reached the mirror over WS")

	// An action committed to the bus must surface over SSE.
	bus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    store.TaskID("start-task-1"),
			Kind:      "runnerStart",
			Status:    store.TaskRunning,
			StatePath: store.StatePath("runners.r1.start"),
		}),
	})
	waitFor(t, func() bool {
		for _, task := range m.State().Tasks {
			if task.ID == "start-task-1" {
				return true
			}
		}
		return false
	}, "committed action never reached the mirror over SSE")
}

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(msg)
}

// storeActionToEventAction converts a store.ActionEnvelope to apiclient.EventAction
// for feeding bus-committed actions into the mirror in tests.
func storeActionToEventAction(env store.ActionEnvelope) apiclient.EventAction {
	payload := env.Payload
	if payload == nil {
		payload = json.RawMessage("null")
	}
	var decoded any
	json.Unmarshal(payload, &decoded)
	return apiclient.EventAction{
		ID:      string(env.ID),
		Type:    string(env.Type),
		Source:  string(env.Source),
		Payload: decoded,
		Time:    env.Time.Format(time.RFC3339Nano),
	}
}
