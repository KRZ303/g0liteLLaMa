package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/store"
)

func TestOpenDBCreatesFile(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	db, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	db.Close()

	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		t.Fatal("database file was not created")
	}
}

func TestOpenDBApplySchemaIdempotent(t *testing.T) {
	db := newDB(t)
	tables := []string{"actions", "events", "tasks", "snapshots", "settings"}
	for _, name := range tables {
		var n int
		if err := db.QueryRow(
			"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", name,
		).Scan(&n); err != nil {
			t.Fatalf("check table %s: %v", name, err)
		}
		if n != 1 {
			t.Errorf("table %s not found after schema apply", name)
		}
	}
}

func TestAppendActionAndFlush(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	err := st.AppendAction(store.ActionEnvelope{
		ID:   "act-1",
		Type: store.ActionTypeSelectTab,
		Payload: store.MustPayload(store.SelectTabPayload{
			TabID: "wizard",
		}),
		Time: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("AppendAction: %v", err)
	}

	if err := st.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	// Verify the action was written.
	var id, typ, src, created string
	err = st.db.QueryRow(
		`SELECT id, type, source, created_at FROM actions WHERE id = ?`, "act-1",
	).Scan(&id, &typ, &src, &created)
	if err != nil {
		t.Fatalf("read action: %v", err)
	}
	if typ != string(store.ActionTypeSelectTab) {
		t.Errorf("expected type %q, got %q", store.ActionTypeSelectTab, typ)
	}
}

func TestAppendActionAndEventsCopyPayloadBytesBeforeFlush(t *testing.T) {
	st := newStore(t)
	defer st.Close()
	actionPayload := json.RawMessage(`{"tab_id":"wizard"}`)
	eventPayload := json.RawMessage(`{"tab_id":"chat"}`)

	if err := st.AppendAction(store.ActionEnvelope{
		ID:      "act-copy",
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceTUI,
		Payload: actionPayload,
		Time:    time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}
	if err := st.AppendEvents([]store.StoredEvent{{
		Revision: 1,
		ActionID: "act-copy",
		Type:     store.ActionTypeSelectTab,
		Payload:  eventPayload,
	}}); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}

	copy(actionPayload, `{"tab_id":"mutant"}`)
	copy(eventPayload, `{"tab_id":"oops"}`)
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	var actionJSON string
	if err := st.db.QueryRow(`SELECT payload_json FROM actions WHERE id = ?`, "act-copy").Scan(&actionJSON); err != nil {
		t.Fatalf("read action payload: %v", err)
	}
	if actionJSON != `{"tab_id":"wizard"}` {
		t.Fatalf("action payload = %s", actionJSON)
	}

	var eventJSON string
	if err := st.db.QueryRow(`SELECT payload_json FROM events WHERE revision = ?`, 1).Scan(&eventJSON); err != nil {
		t.Fatalf("read event payload: %v", err)
	}
	if eventJSON != `{"tab_id":"chat"}` {
		t.Fatalf("event payload = %s", eventJSON)
	}
}

func TestFlushKeepsBuffersOnError(t *testing.T) {
	db := newDB(t)
	st := &Store{db: db}

	action := store.ActionEnvelope{
		ID:      "a1",
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "wizard"}),
	}
	event := store.StoredEvent{
		Revision: 1,
		ActionID: "a1",
		Type:     store.ActionTypeSelectTab,
		Payload:  action.Payload,
	}
	if err := st.AppendAction(action); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}
	if err := st.AppendEvents([]store.StoredEvent{event}); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}
	if err := st.Save(store.AppState{Revision: 1}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	if err := st.Flush(); err == nil {
		t.Fatal("Flush error = nil, want closed database error")
	}
	if len(st.evBuf) != 1 {
		t.Fatalf("action buffer length = %d, want 1", len(st.evBuf))
	}
	if len(st.evtBuf) != 1 {
		t.Fatalf("event buffer length = %d, want 1", len(st.evtBuf))
	}
	if st.ssBuf == nil {
		t.Fatal("snapshot buffer was dropped after failed flush")
	}
	// A flush failure records an observable error but must not disable
	// persistence: the next append is still buffered for a later retry.
	if err := st.AppendAction(store.ActionEnvelope{ID: "a2", Type: store.ActionTypeSelectTab}); err != nil {
		t.Fatalf("AppendAction after flush failure = %v, want nil", err)
	}
	if len(st.evBuf) != 2 {
		t.Fatalf("action buffer length = %d after retryable append, want 2", len(st.evBuf))
	}
	if st.Err() == nil {
		t.Fatal("Err() = nil after flush failure")
	}
}

func TestCloseReturnsFinalFlushErrorAndIsStable(t *testing.T) {
	db := newDB(t)
	st := NewWithDB(db)
	if err := st.AppendAction(store.ActionEnvelope{
		ID:     "close-error",
		Type:   store.ActionTypeSelectTab,
		Source: store.SourceTUI,
	}); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE actions`); err != nil {
		t.Fatalf("drop actions: %v", err)
	}

	first := st.Close()
	if first == nil {
		t.Fatal("first Close error = nil, want final flush failure")
	}
	second := st.Close()
	if second == nil || second.Error() != first.Error() {
		t.Fatalf("second Close error = %v, want stable %v", second, first)
	}
	if len(st.evBuf) != 1 {
		t.Fatalf("action buffer length = %d, want 1 after final flush failure", len(st.evBuf))
	}
}

// closeErrorDriverName is registered once for the whole package: database/sql
// panics if the same driver name is registered twice, which happens when the
// package is run with -count > 1.
const closeErrorDriverName = "g0litellama-close-error-test"

var registerCloseErrorDriver = sync.OnceFunc(func() {
	sql.Register(closeErrorDriverName, closeErrorDriver{})
})

func TestCloseJoinsFinalFlushAndDatabaseCloseErrors(t *testing.T) {
	registerCloseErrorDriver()
	db, err := sql.Open(closeErrorDriverName, "")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	st := NewWithDB(db)
	if err := st.AppendAction(store.ActionEnvelope{ID: "close-errors", Type: store.ActionTypeSelectTab}); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}

	err = st.Close()
	if !errors.Is(err, errTestFinalFlush) || !errors.Is(err, errTestDBClose) {
		t.Fatalf("Close error = %v, want final flush and database close errors", err)
	}
}

func TestConcurrentCloseReturnsStableError(t *testing.T) {
	db := newDB(t)
	st := NewWithDB(db)
	if err := st.AppendAction(store.ActionEnvelope{ID: "concurrent-close", Type: store.ActionTypeSelectTab}); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE actions`); err != nil {
		t.Fatalf("drop actions: %v", err)
	}

	const callers = 8
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- st.Close()
		}()
	}
	wg.Wait()
	close(errs)
	var want string
	for err := range errs {
		if err == nil {
			t.Fatal("concurrent Close error = nil")
		}
		if want == "" {
			want = err.Error()
		} else if err.Error() != want {
			t.Fatalf("concurrent Close error = %q, want %q", err, want)
		}
	}
}

func TestBackgroundFlushFailureIsObservableAndRecoverable(t *testing.T) {
	db := newDB(t)
	st := NewWithDB(db)
	if err := st.AppendAction(store.ActionEnvelope{ID: "background-failure", Type: store.ActionTypeSelectTab}); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE actions`); err != nil {
		t.Fatalf("drop actions: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for st.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if st.Err() == nil {
		t.Fatal("background flush failure did not become observable")
	}
	if err := st.AppendAction(store.ActionEnvelope{ID: "after-failure", Type: store.ActionTypeSelectTab}); err != nil {
		t.Fatalf("AppendAction after background flush failure = %v, want nil", err)
	}

	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("restore schema: %v", err)
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("retry Flush = %v, want nil after the table was restored", err)
	}
	if err := st.Err(); err != nil {
		t.Fatalf("Err() = %v after successful retry, want nil", err)
	}
	for _, id := range []string{"background-failure", "after-failure"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM actions WHERE id = ?`, id).Scan(&count); err != nil {
			t.Fatalf("count retried action %s: %v", id, err)
		}
		if count != 1 {
			t.Fatalf("retried action %s count = %d, want 1", id, count)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close = %v, want nil after recovery", err)
	}
}

var (
	errTestFinalFlush = errors.New("test final flush error")
	errTestDBClose    = errors.New("test database close error")
)

type closeErrorDriver struct{}

func (closeErrorDriver) Open(string) (driver.Conn, error) { return closeErrorConn{}, nil }

type closeErrorConn struct{}

func (closeErrorConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (closeErrorConn) Close() error                        { return errTestDBClose }
func (closeErrorConn) Begin() (driver.Tx, error)           { return nil, errTestFinalFlush }

func TestFlushLoopRecoversPanicAndReturns(t *testing.T) {
	st := &Store{done: make(chan struct{})}
	st.wg.Add(1)
	st.evBuf = []store.ActionEnvelope{{
		ID:      "panic-action",
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "wizard"}),
	}}
	st.evtBuf = []store.StoredEvent{{
		Revision: 1,
		ActionID: "panic-action",
		Type:     store.ActionTypeSelectTab,
	}}
	st.ssBuf = &store.AppState{Revision: 1}
	done := make(chan struct{})
	go func() {
		st.flushLoop()
		close(done)
	}()

	close(st.done)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("flushLoop did not return after panic")
	}
	waitDone := make(chan struct{})
	go func() {
		st.wg.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-time.After(time.Second):
		t.Fatal("flushLoop panic left wait group blocked")
	}
	if st.Err() == nil {
		t.Fatal("flushLoop panic was not retained as a sticky error")
	}
	if len(st.evBuf) != 1 || len(st.evtBuf) != 1 || st.ssBuf == nil {
		t.Fatalf("panic dropped buffers: actions=%d events=%d snapshot=%v", len(st.evBuf), len(st.evtBuf), st.ssBuf != nil)
	}
	locksReleased := make(chan struct{})
	go func() {
		st.ioMu.Lock()
		st.evMu.Lock()
		st.evtMu.Lock()
		st.ssMu.Lock()
		st.ssMu.Unlock()
		st.evtMu.Unlock()
		st.evMu.Unlock()
		st.ioMu.Unlock()
		close(locksReleased)
	}()
	select {
	case <-locksReleased:
	case <-time.After(time.Second):
		t.Fatal("flushLoop panic left persistence locks held")
	}
}

func TestAppendManyActionsFlushInOneTx(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	for i := 0; i < 10; i++ {
		id := store.ActionID("act-" + string(rune('0'+i)))
		st.AppendAction(store.ActionEnvelope{
			ID:      id,
			Type:    store.ActionTypeSelectTab,
			Payload: store.MustPayload(store.SelectTabPayload{TabID: "dashboard"}),
		})
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	var count int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM actions").Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 10 {
		t.Errorf("expected 10 actions, got %d", count)
	}
}

func TestSaveAndLoadSnapshot(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	state := store.AppState{
		Revision: 7,
		Viewport: store.ViewportState{Width: 120, Height: 40},
		UI:       store.UIState{ActiveTab: "chat"},
		Runners: store.RunnersState{
			Runners: []store.RunnerSnapshot{{ID: "main", Device: "GPU.0"}},
		},
	}
	if err := st.Save(state); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	loaded, rev, err := st.LoadLatest()
	if err != nil {
		t.Fatalf("LoadLatest: %v", err)
	}
	if rev != 7 {
		t.Errorf("expected rev 7, got %d", rev)
	}
	if loaded.UI.ActiveTab != "chat" {
		t.Errorf("expected ActiveTab chat, got %q", loaded.UI.ActiveTab)
	}
	if loaded.Viewport.Width != 120 || loaded.Viewport.Height != 40 {
		t.Errorf("viewport mismatch: %+v", loaded.Viewport)
	}
	if len(loaded.Runners.Runners) != 1 || loaded.Runners.Runners[0].Device != "GPU.0" {
		t.Errorf("runner device did not survive snapshot reload: %+v", loaded.Runners.Runners)
	}
}

func TestResetClearsBufferedAndFlushedState(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	if err := st.AppendAction(store.ActionEnvelope{
		ID:      "flushed-action",
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "setup"}),
		Time:    time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}
	if err := st.AppendEvents([]store.StoredEvent{{
		Revision: 1,
		ActionID: "flushed-action",
		Type:     store.ActionTypeSelectTab,
		Source:   store.SourceTUI,
		Payload:  store.MustPayload(store.SelectTabPayload{TabID: "setup"}),
	}}); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}
	if err := st.Save(store.AppState{Revision: 1, UI: store.UIState{ActiveTab: "setup"}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := st.AppendAction(store.ActionEnvelope{
		ID:      "buffered-action",
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
	}); err != nil {
		t.Fatalf("AppendAction buffered: %v", err)
	}
	if err := st.AppendEvents([]store.StoredEvent{{
		Revision: 2,
		ActionID: "buffered-action",
		Type:     store.ActionTypeSelectTab,
		Source:   store.SourceTUI,
		Payload:  store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
	}}); err != nil {
		t.Fatalf("AppendEvents buffered: %v", err)
	}
	if err := st.Save(store.AppState{Revision: 2, UI: store.UIState{ActiveTab: "chat"}}); err != nil {
		t.Fatalf("Save buffered: %v", err)
	}

	if err := st.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	for _, table := range []string{"actions", "events", "snapshots", "tasks", "settings"} {
		var count int
		if err := st.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s count = %d, want 0", table, count)
		}
	}
	if events, err := st.Since(0); err != nil || len(events) != 0 {
		t.Fatalf("events after reset = %#v, err=%v", events, err)
	}
	if state, rev, err := st.LoadLatest(); err != nil || rev != 0 || state.Revision != 0 {
		t.Fatalf("latest after reset = %#v rev=%d err=%v", state, rev, err)
	}
}

func TestResetWaitsForInFlightFlushBeforeClearingState(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	if err := st.AppendAction(store.ActionEnvelope{
		ID:      "old-action",
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "setup"}),
		Time:    time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}
	flushStarted := make(chan struct{})
	releaseFlush := make(chan struct{})
	st.beforeFlush = func() {
		close(flushStarted)
		<-releaseFlush
	}

	flushDone := make(chan error, 1)
	go func() {
		flushDone <- st.Flush()
	}()
	select {
	case <-flushStarted:
	case <-time.After(time.Second):
		t.Fatal("flush did not reach pre-write hook")
	}

	resetDone := make(chan error, 1)
	go func() {
		resetDone <- st.Reset()
	}()
	select {
	case err := <-resetDone:
		t.Fatalf("reset completed before in-flight flush finished: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(releaseFlush)
	if err := <-flushDone; err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := <-resetDone; err != nil {
		t.Fatalf("Reset: %v", err)
	}
	var count int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM actions").Scan(&count); err != nil {
		t.Fatalf("count actions: %v", err)
	}
	if count != 0 {
		t.Fatalf("actions count after reset = %d, want 0", count)
	}
}

func TestLoadLatestEmptyReturnsZero(t *testing.T) {
	db := newDB(t)
	st := NewWithDB(db)
	defer st.Close()

	state, rev, err := st.LoadLatest()
	if err != nil {
		t.Fatalf("LoadLatest on empty db: %v", err)
	}
	if rev != 0 {
		t.Errorf("expected rev 0 on empty, got %d", rev)
	}
	if state.Revision != 0 {
		t.Errorf("expected zero AppState, got rev %d", state.Revision)
	}
}

func TestSnapshotOverwrite(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	st.Save(store.AppState{Revision: 1, UI: store.UIState{ActiveTab: "dashboard"}})
	st.Save(store.AppState{Revision: 2, UI: store.UIState{ActiveTab: "chat"}})
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	_, rev, err := st.LoadLatest()
	if err != nil {
		t.Fatalf("LoadLatest: %v", err)
	}
	if rev != 2 {
		t.Errorf("expected latest rev 2, got %d", rev)
	}
}

func TestAppendEventsAndSince(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	events := []store.StoredEvent{
		{Revision: 1, ActionID: "a1", Type: store.ActionTypeSelectTab, Payload: json.RawMessage(`{"tab_id":"dashboard"}`), CreatedAt: time.Now().UnixNano()},
		{Revision: 2, ActionID: "a2", Type: store.ActionTypeSelectTab, Payload: json.RawMessage(`{"tab_id":"wizard"}`), CreatedAt: time.Now().UnixNano()},
		{Revision: 3, ActionID: "a3", Type: store.ActionTypeSelectTab, Payload: json.RawMessage(`{"tab_id":"chat"}`), CreatedAt: time.Now().UnixNano()},
	}
	if err := st.AppendEvents(events); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}
	buffered, err := st.Since(0)
	if err != nil {
		t.Fatalf("Since(0) before Flush: %v", err)
	}
	if len(buffered) != 3 {
		t.Fatalf("expected 3 buffered events, got %d", len(buffered))
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	got, err := st.Since(0)
	if err != nil {
		t.Fatalf("Since(0): %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 events, got %d", len(got))
	}

	got2, err := st.Since(1)
	if err != nil {
		t.Fatalf("Since(1): %v", err)
	}
	if len(got2) != 2 {
		t.Fatalf("expected 2 events after rev 1, got %d", len(got2))
	}
	if got2[0].Revision != 2 {
		t.Errorf("expected first after rev 2, got %d", got2[0].Revision)
	}

	got3, err := st.Since(3)
	if err != nil {
		t.Fatalf("Since(3): %v", err)
	}
	if len(got3) != 0 {
		t.Fatalf("expected 0 events after rev 3, got %d", len(got3))
	}
}

func TestAppendEventsDuplicateRevisionReturnsError(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	first := store.StoredEvent{
		Revision:  1,
		ActionID:  "first",
		Type:      store.ActionTypeSelectTab,
		Source:    store.SourceTUI,
		Payload:   store.MustPayload(store.SelectTabPayload{TabID: "dashboard"}),
		CreatedAt: time.Now().UnixNano(),
	}
	if err := st.AppendEvents([]store.StoredEvent{first}); err != nil {
		t.Fatalf("AppendEvents first: %v", err)
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush first: %v", err)
	}

	err := st.AppendEvents([]store.StoredEvent{{
		Revision:  1,
		ActionID:  "duplicate",
		Type:      store.ActionTypeSelectTab,
		Source:    store.SourceTUI,
		Payload:   store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
		CreatedAt: time.Now().UnixNano(),
	}})
	if err == nil {
		t.Fatal("AppendEvents duplicate error = nil")
	}

	events, err := st.Since(0)
	if err != nil {
		t.Fatalf("Since: %v", err)
	}
	if len(events) != 1 || events[0].ActionID != first.ActionID {
		t.Fatalf("events = %#v, want only first event", events)
	}
}

func TestCommandBusDoesNotAdvanceAfterSQLiteRevisionCollision(t *testing.T) {
	st := newStore(t)
	defer st.Close()

	if err := st.AppendEvents([]store.StoredEvent{{
		Revision:  1,
		ActionID:  "existing",
		Type:      store.ActionTypeSelectTab,
		Payload:   store.MustPayload(store.SelectTabPayload{TabID: "dashboard"}),
		CreatedAt: time.Now().UnixNano(),
	}}); err != nil {
		t.Fatalf("AppendEvents existing: %v", err)
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush existing: %v", err)
	}

	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(st))
	state, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		ID:      "colliding",
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
	})
	if err == nil {
		t.Fatal("Dispatch collision error = nil")
	}
	if state.Revision != 0 || bus.State().Revision != 0 || bus.State().UI.ActiveTab != "" {
		t.Fatalf("state advanced after collision: returned=%#v bus=%#v", state, bus.State())
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("Flush after collision: %v", err)
	}
	var actionCount int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM actions WHERE id = ?`, "colliding").Scan(&actionCount); err != nil {
		t.Fatalf("count colliding action: %v", err)
	}
	if actionCount != 0 {
		t.Fatalf("colliding action rows = %d, want 0", actionCount)
	}
}

func TestReplayFromSnapshot(t *testing.T) {
	// Simulates: snapshot at rev 2, then 2 more actions → close → re-open →
	// load snapshot → Since(snapshotRev) → Replay → verify final state.
	dbPath := filepath.Join(t.TempDir(), "replay.db")

	st1, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Actions 1-2: build state to rev 2, snapshot at rev 2.
	st1.AppendAction(store.ActionEnvelope{
		ID:      "[replay] act-1",
		Type:    store.ActionTypeSelectTab,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "dashboard"}),
		Time:    time.Now(),
	})
	st1.AppendAction(store.ActionEnvelope{
		ID:      "[replay] act-2",
		Type:    store.ActionTypeSelectTab,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "wizard"}),
		Time:    time.Now(),
	})
	st1.Save(store.AppState{Revision: 2, UI: store.UIState{ActiveTab: "wizard"}})

	// Events 3-4: dispatch after snapshot.
	st1.AppendEvents([]store.StoredEvent{
		{
			Revision: 3, ActionID: "[replay] act-3",
			Type:    store.ActionTypeSelectTab,
			Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
		},
		{
			Revision: 4, ActionID: "[replay] act-4",
			Type:    store.ActionTypeSelectTab,
			Payload: store.MustPayload(store.SelectTabPayload{TabID: "wizard"}),
		},
	})
	if err := st1.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	st1.Close()

	// Re-open and replay.
	st2, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer st2.Close()

	snapshotState, snapshotRev, err := st2.LoadLatest()
	if err != nil {
		t.Fatalf("LoadLatest: %v", err)
	}
	if snapshotRev != 2 {
		t.Fatalf("expected snapshot rev 2, got %d", snapshotRev)
	}

	events, err := st2.Since(snapshotRev)
	if err != nil {
		t.Fatalf("Since(%d): %v", snapshotRev, err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events after rev 2, got %d", len(events))
	}

	// Replay: start from snapshot state, apply each event.
	replayState := snapshotState
	for _, e := range events {
		action := store.ActionEnvelope{
			ID:      e.ActionID,
			Type:    e.Type,
			Payload: e.Payload,
		}
		replayState = store.RootReduce(replayState, action)
	}

	if replayState.UI.ActiveTab != "wizard" {
		t.Errorf("expected ActiveTab wizard after replay, got %q", replayState.UI.ActiveTab)
	}
	if replayState.Revision != 4 {
		t.Errorf("expected rev 4 after replay, got %d", replayState.Revision)
	}
}

func TestReplaySettingsUpdateFromEvents(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "settings.db")
	st1, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stream := false
	if err := st1.AppendEvents([]store.StoredEvent{{
		Revision: 1,
		ActionID: "settings-1",
		Type:     store.ActionTypeSettingsUpdate,
		Payload: store.MustPayload(store.SettingsUpdatePayload{
			ChatDefaults: &store.ChatSettingsPatch{
				TargetRole: "embedding",
				Stream:     &stream,
			},
			WizardDefaults: &store.WizardSettingsPatch{
				Runtime: "llamacpp",
				Backend: "metal",
				Role:    "embedding",
			},
			UI: &store.UISettingsPatch{ActiveTab: "chat"},
		}),
	}}); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}
	if err := st1.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st2, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer st2.Close()
	state, err := ReplayFromStore(st2)
	if err != nil {
		t.Fatalf("ReplayFromStore: %v", err)
	}
	if state.Settings.ChatDefaults.TargetRole != "embedding" || state.Settings.ChatDefaults.Stream {
		t.Fatalf("chat defaults = %#v", state.Settings.ChatDefaults)
	}
	if state.Wizard.Runtime != "llamacpp" || state.UI.ActiveTab != "chat" {
		t.Fatalf("state = %#v", state)
	}
}

func TestReplayChatSessionRunnerIDFromEvents(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "chat-runner.db")
	createdAt := time.Date(2026, 7, 5, 14, 0, 0, 0, time.UTC)

	st1, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := st1.AppendEvents([]store.StoredEvent{
		{
			Revision:  1,
			ActionID:  "chat-1",
			Type:      store.ActionTypeNewChatSession,
			Source:    store.SourceTUI,
			Payload:   store.MustPayload(store.NewChatSessionPayload{Label: "main"}),
			CreatedAt: createdAt.UnixNano(),
		},
		{
			Revision: 2,
			ActionID: "chat-update-1",
			Type:     store.ActionTypeUpdateChatSession,
			Source:   store.SourceTUI,
			Payload: store.MustPayload(store.UpdateChatSessionPayload{
				ID:       "chat-1",
				RunnerID: "LM-M-2",
			}),
			CreatedAt: createdAt.Add(time.Second).UnixNano(),
		},
	}); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}
	if err := st1.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st2, err := New(dbPath)
	if err != nil {
		t.Fatalf("New reopen: %v", err)
	}
	defer st2.Close()
	state, err := ReplayFromStore(st2)
	if err != nil {
		t.Fatalf("ReplayFromStore: %v", err)
	}
	if got := state.Chat.Sessions["chat-1"].RunnerID; got != "LM-M-2" {
		t.Fatalf("replayed runner = %q, want LM-M-2", got)
	}
}

func TestSincePreservesDispatchedActionMetadataAfterReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "metadata.db")
	actionTime := time.Date(2026, 7, 5, 12, 34, 56, 789, time.UTC)

	st1, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(st1))
	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		ID:     "task-1",
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceAPI,
		Time:   actionTime,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    "task-1",
			Kind:      store.TaskKindRunnerStart,
			StatePath: "runners.main.start",
		}),
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if err := st1.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st2, err := New(dbPath)
	if err != nil {
		t.Fatalf("New reopen: %v", err)
	}
	defer st2.Close()
	events, err := st2.Since(0)
	if err != nil {
		t.Fatalf("Since: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if events[0].Source != store.SourceAPI {
		t.Fatalf("source = %q, want %q", events[0].Source, store.SourceAPI)
	}
	if got := time.Unix(0, events[0].CreatedAt); !got.Equal(actionTime) {
		t.Fatalf("created at = %s, want %s", got, actionTime)
	}
	state, err := ReplayFromStore(st2)
	if err != nil {
		t.Fatalf("ReplayFromStore: %v", err)
	}
	task := state.Tasks.Items["task-1"]
	if !task.CreatedAt.Equal(actionTime) {
		t.Fatalf("replayed task created at = %s, want %s", task.CreatedAt, actionTime)
	}
}

func TestOpenDBMigratesEventsWithoutSource(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	if _, err := db.Exec(`
CREATE TABLE events (
    revision    INTEGER PRIMARY KEY,
    action_id   TEXT NOT NULL,
    type        TEXT NOT NULL,
    payload_json TEXT,
    created_at  TEXT NOT NULL
)`); err != nil {
		t.Fatalf("create old events table: %v", err)
	}
	createdAt := time.Date(2026, 7, 5, 13, 0, 0, 0, time.UTC)
	if _, err := db.Exec(
		`INSERT INTO events (revision, action_id, type, payload_json, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		1, "old-action", string(store.ActionTypeSelectTab),
		`{"tab_id":"chat"}`, createdAt.Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("insert old event: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	st, err := New(dbPath)
	if err != nil {
		t.Fatalf("New migrated db: %v", err)
	}
	defer st.Close()
	events, err := st.Since(0)
	if err != nil {
		t.Fatalf("Since migrated db: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if events[0].Source != "" {
		t.Fatalf("source = %q, want old row fallback empty", events[0].Source)
	}
}

func TestPersistTasksTable(t *testing.T) {
	db := newDB(t)
	defer db.Close()

	now := time.Now().UTC().Format(time.RFC3339Nano)

	// Insert parent task.
	if _, err := db.Exec(
		`INSERT INTO tasks (id, parent_id, state_path, kind, status, progress_json, error, created_at, updated_at)
		 VALUES (?, NULL, ?, ?, ?, ?, ?, ?, ?)`,
		"task-parent", "runners.LR-M-1.start", "download", "running",
		`{"percent":45,"message":"downloading chunk 3/7"}`, "", now, now,
	); err != nil {
		t.Fatalf("insert parent task: %v", err)
	}

	// Insert child task.
	if _, err := db.Exec(
		`INSERT INTO tasks (id, parent_id, state_path, kind, status, progress_json, error, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"task-child", "task-parent", "runners.LR-M-1.start.io", "io", "failed",
		`{}`, "permission denied", now, now,
	); err != nil {
		t.Fatalf("insert child task: %v", err)
	}

	// Read back and verify parent.
	var parentID, statePath, kind, status, progress, errStr string
	var parentPtr *string
	err := db.QueryRow(
		`SELECT id, parent_id, state_path, kind, status, progress_json, error
		 FROM tasks WHERE id = ?`, "task-parent",
	).Scan(&parentID, &parentPtr, &statePath, &kind, &status, &progress, &errStr)
	if err != nil {
		t.Fatalf("read parent: %v", err)
	}
	if kind != "download" || status != "running" {
		t.Errorf("parent task kind/status: %s/%s", kind, status)
	}
	if parentPtr != nil {
		t.Errorf("expected nil parent_id for root task, got %s", *parentPtr)
	}

	// Child has parent_id set.
	var childID string
	var childParent string
	var childErr string
	err = db.QueryRow(
		`SELECT id, parent_id, error FROM tasks WHERE id = ?`, "task-child",
	).Scan(&childID, &childParent, &childErr)
	if err != nil {
		t.Fatalf("read child: %v", err)
	}
	if childParent != "task-parent" {
		t.Errorf("expected child parent_id task-parent, got %q", childParent)
	}
	if childErr != "permission denied" {
		t.Errorf("expected child error 'permission denied', got %q", childErr)
	}
}

func TestPersistSettings(t *testing.T) {
	db := newDB(t)
	defer db.Close()

	now := time.Now().UTC().Format(time.RFC3339Nano)

	if _, err := db.Exec(
		`INSERT OR REPLACE INTO settings (key, value_json, updated_at)
		 VALUES (?, ?, ?)`,
		"theme", `"dark"`, now,
	); err != nil {
		t.Fatalf("insert setting: %v", err)
	}
	if _, err := db.Exec(
		`INSERT OR REPLACE INTO settings (key, value_json, updated_at)
		 VALUES (?, ?, ?)`,
		"model-default", `"gemma4-litert"`, now,
	); err != nil {
		t.Fatalf("insert setting: %v", err)
	}

	var theme string
	err := db.QueryRow(`SELECT value_json FROM settings WHERE key = ?`, "theme").Scan(&theme)
	if err != nil {
		t.Fatalf("read theme: %v", err)
	}
	if theme != `"dark"` {
		t.Errorf("expected theme \"dark\", got %s", theme)
	}
}

// --- helpers ---

func newDB(t *testing.T) *sql.DB {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	db, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	})
	return db
}

func newStore(t *testing.T) *Store {
	t.Helper()
	db := newDB(t)
	return NewWithDB(db)
}

// TestReplayFromStoreAfterMidIntervalStop drives the command bus against the
// throttled SQLite snapshot store, stops mid-interval (before the next snapshot
// would be written), and verifies ReplayFromStore rebuilds the exact bus state
// from the latest snapshot plus the event tail.
func TestReplayFromStoreAfterMidIntervalStop(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mid-interval.db")

	st1, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const interval = 5
	bus := store.NewCommandBus(store.AppState{},
		store.WithEventLog(st1),
		store.WithSnapshotStore(st1),
		store.WithSnapshotInterval(interval),
	)
	ctx := context.Background()

	// interval actions -> one snapshot at rev=interval, then 2 more actions
	// (mid-interval, no new snapshot), then a mix of proxy actions that also
	// never snapshot. Stop without calling Close (simulate a hard stop that
	// relies purely on the event tail).
	tabs := []string{"dashboard", "wizard", "chat"}
	total := interval + 2
	for i := 0; i < total; i++ {
		if _, err := bus.Dispatch(ctx, store.ActionEnvelope{
			Type:    store.ActionTypeSelectTab,
			Source:  store.SourceTUI,
			Payload: store.MustPayload(store.SelectTabPayload{TabID: tabs[i%len(tabs)]}),
		}); err != nil {
			t.Fatalf("Dispatch %d: %v", i, err)
		}
	}
	// A trailing proxy chunk after the last snapshot must not add a snapshot but
	// must still be replayable from the event log.
	if _, err := bus.Dispatch(ctx, store.ActionEnvelope{
		Type:    store.ActionTypeProxyResponseChunk,
		Source:  store.SourceOpenAI,
		Payload: store.MustPayload(store.ProxyResponseChunkPayload{CorrelationID: "c"}),
	}); err != nil {
		t.Fatalf("Dispatch proxy chunk: %v", err)
	}

	want := bus.State()

	if err := st1.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// The persisted snapshot must be the throttled one at rev=interval, not the
	// final revision, proving replay covers the tail.
	st2, err := New(dbPath)
	if err != nil {
		t.Fatalf("New reopen: %v", err)
	}
	defer st2.Close()

	_, snapRev, err := st2.LoadLatest()
	if err != nil {
		t.Fatalf("LoadLatest: %v", err)
	}
	if snapRev != interval {
		t.Fatalf("snapshot rev = %d, want %d (throttled mid-interval)", snapRev, interval)
	}

	got, err := ReplayFromStore(st2)
	if err != nil {
		t.Fatalf("ReplayFromStore: %v", err)
	}
	if got.Revision != want.Revision {
		t.Fatalf("replay rev = %d, want %d", got.Revision, want.Revision)
	}
	if got.UI.ActiveTab != want.UI.ActiveTab {
		t.Fatalf("replay ActiveTab = %q, want %q", got.UI.ActiveTab, want.UI.ActiveTab)
	}
}
