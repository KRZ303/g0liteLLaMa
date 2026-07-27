package sqlite

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/store"
)

// --- schema version ---

func TestOpenDBRejectsNewerSchemaVersion(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "newer.db")
	db, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	stampUserVersion(t, dbPath, 9999)

	reopened, err := OpenDB(dbPath)
	if err == nil {
		reopened.Close()
		t.Fatal("OpenDB error = nil, want schema version skew failure")
	}
	if !strings.Contains(err.Error(), "9999") {
		t.Fatalf("OpenDB error = %q, want message naming database version 9999", err)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "schema") {
		t.Fatalf("OpenDB error = %q, want message naming the schema version", err)
	}
}

func TestOpenDBStampsLegacyZeroSchemaVersion(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	legacy, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	if _, err := legacy.Exec(schema); err != nil {
		t.Fatalf("apply legacy schema: %v", err)
	}
	if _, err := legacy.Exec(`INSERT INTO actions (id, type, source, created_at) VALUES ('legacy', 'ui/selectTab', 'tui', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}
	if got := readUserVersion(t, dbPath); got != 0 {
		t.Fatalf("legacy user_version = %d, want 0", got)
	}

	db, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("OpenDB on legacy database: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM actions WHERE id = 'legacy'`).Scan(&count); err != nil {
		t.Fatalf("count legacy row: %v", err)
	}
	if count != 1 {
		t.Fatalf("legacy row count = %d, want 1", count)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	if got := readUserVersion(t, dbPath); got <= 0 {
		t.Fatalf("user_version after open = %d, want stamped non-zero current schema version", got)
	}
}

func stampUserVersion(t *testing.T, dbPath string, version int) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db for stamping: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA user_version = " + strconv.Itoa(version)); err != nil {
		t.Fatalf("stamp user_version: %v", err)
	}
}

func readUserVersion(t *testing.T, dbPath string) int {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db for version read: %v", err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	return version
}

// --- file mode ---

func TestOpenDBUsesOwnerOnlyFileMode(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mode.db")
	db, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO actions (id, type, source, created_at) VALUES ('mode', 'ui/selectTab', 'tui', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("write row: %v", err)
	}

	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("%s mode = %#o, want 0600", path, mode)
		}
	}
}

// --- recoverable flush error ---

func failedFlushStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db := newDB(t)
	st := &Store{db: db}
	if err := st.AppendAction(store.ActionEnvelope{
		ID:     "transient",
		Type:   store.ActionTypeSelectTab,
		Source: store.SourceTUI,
	}); err != nil {
		t.Fatalf("AppendAction: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE actions`); err != nil {
		t.Fatalf("drop actions: %v", err)
	}
	if err := st.Flush(); err == nil {
		t.Fatal("Flush error = nil, want transient failure")
	}
	if st.Err() == nil {
		t.Fatal("Err() = nil after failed flush")
	}
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("restore schema: %v", err)
	}
	return st, db
}

func TestFlushErrorIsClearedByLaterSuccessfulFlush(t *testing.T) {
	st, db := failedFlushStore(t)

	if err := st.Flush(); err != nil {
		t.Fatalf("retry Flush = %v, want nil after transient error", err)
	}
	if err := st.Err(); err != nil {
		t.Fatalf("Err() = %v after successful retry, want nil", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM actions WHERE id = ?`, "transient").Scan(&count); err != nil {
		t.Fatalf("count retried action: %v", err)
	}
	if count != 1 {
		t.Fatalf("retried action count = %d, want 1", count)
	}
}

func TestPersistenceRemainsUsableAfterTransientFlushError(t *testing.T) {
	st, _ := failedFlushStore(t)

	if err := st.AppendAction(store.ActionEnvelope{ID: "after", Type: store.ActionTypeSelectTab, Source: store.SourceTUI}); err != nil {
		t.Fatalf("AppendAction after transient error = %v, want nil", err)
	}
	if err := st.AppendEvents([]store.StoredEvent{{Revision: 7, ActionID: "after", Type: store.ActionTypeSelectTab}}); err != nil {
		t.Fatalf("AppendEvents after transient error = %v, want nil", err)
	}
	if err := st.Save(store.AppState{Revision: 7}); err != nil {
		t.Fatalf("Save after transient error = %v, want nil", err)
	}
	if _, err := st.Since(0); err != nil {
		t.Fatalf("Since after transient error = %v, want nil", err)
	}
	if _, _, err := st.LoadLatest(); err != nil {
		t.Fatalf("LoadLatest after transient error = %v, want nil", err)
	}
}

func TestResetRunsWhileFlushErrorIsOutstanding(t *testing.T) {
	st, _ := failedFlushStore(t)

	if err := st.Reset(); err != nil {
		t.Fatalf("Reset while error outstanding = %v, want nil", err)
	}
	if err := st.Err(); err != nil {
		t.Fatalf("Err() = %v after Reset, want nil", err)
	}
}

// --- snapshot pruning ---

func TestSnapshotFlushPrunesSupersededRows(t *testing.T) {
	db := newDB(t)
	st := &Store{db: db}

	const revisions = 20
	for i := 1; i <= revisions; i++ {
		if err := st.Save(store.AppState{Revision: store.StateRevision(i)}); err != nil {
			t.Fatalf("Save rev %d: %v", i, err)
		}
		if err := st.Flush(); err != nil {
			t.Fatalf("Flush rev %d: %v", i, err)
		}
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM snapshots`).Scan(&count); err != nil {
		t.Fatalf("count snapshots: %v", err)
	}
	// The table must stay bounded well below the number of written revisions.
	if count > 8 {
		t.Fatalf("snapshot row count = %d after %d revisions, want bounded (<= 8)", count, revisions)
	}
	_, rev, err := st.LoadLatest()
	if err != nil {
		t.Fatalf("LoadLatest: %v", err)
	}
	if rev != revisions {
		t.Fatalf("latest snapshot revision = %d, want %d", rev, revisions)
	}
}

// --- event lock is not held across the flush transaction ---

func blockedFlushStore(t *testing.T) (st *Store, started chan struct{}, release chan struct{}, flushDone chan error) {
	t.Helper()
	st = &Store{db: newDB(t)}
	if err := st.AppendEvents([]store.StoredEvent{{Revision: 1, ActionID: "a1", Type: store.ActionTypeSelectTab}}); err != nil {
		t.Fatalf("AppendEvents seed: %v", err)
	}
	started = make(chan struct{})
	release = make(chan struct{})
	var once sync.Once
	st.beforeFlush = func() {
		once.Do(func() {
			close(started)
			<-release
		})
	}
	flushDone = make(chan error, 1)
	go func() { flushDone <- st.Flush() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("flush did not reach the pre-write hook")
	}
	return st, started, release, flushDone
}

func TestAppendEventsDoesNotBlockOnInFlightFlush(t *testing.T) {
	st, _, release, flushDone := blockedFlushStore(t)

	appendDone := make(chan error, 1)
	go func() {
		appendDone <- st.AppendEvents([]store.StoredEvent{{Revision: 2, ActionID: "a2", Type: store.ActionTypeSelectTab}})
	}()
	select {
	case err := <-appendDone:
		if err != nil {
			t.Fatalf("AppendEvents during in-flight flush = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		close(release)
		<-flushDone
		t.Fatal("AppendEvents blocked behind the in-flight flush transaction")
	}

	close(release)
	if err := <-flushDone; err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := st.Flush(); err != nil {
		t.Fatalf("second Flush: %v", err)
	}
	events, err := st.Since(0)
	if err != nil {
		t.Fatalf("Since: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("events after flush = %d, want 2", len(events))
	}
}

func TestAppendEventsRejectsRevisionOfInFlightFlush(t *testing.T) {
	st, _, release, flushDone := blockedFlushStore(t)

	appendDone := make(chan error, 1)
	go func() {
		appendDone <- st.AppendEvents([]store.StoredEvent{{Revision: 1, ActionID: "dup", Type: store.ActionTypeSelectTab}})
	}()
	select {
	case err := <-appendDone:
		if err == nil {
			t.Fatal("AppendEvents error = nil for revision already in flight")
		}
	case <-time.After(2 * time.Second):
		close(release)
		<-flushDone
		t.Fatal("AppendEvents blocked behind the in-flight flush transaction")
	}

	close(release)
	if err := <-flushDone; err != nil {
		t.Fatalf("Flush: %v", err)
	}
}
