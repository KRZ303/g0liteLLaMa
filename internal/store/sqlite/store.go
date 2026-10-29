package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"g0litellama/internal/store"
)

// Store implements store.EventLog and store.SnapshotStore backed by SQLite.
// Writes are buffered and flushed to SQLite at most every flushInterval. Use
// Flush to force a synchronous write (useful in tests).
type Store struct {
	db *sql.DB

	lifecycleMu sync.RWMutex
	closed      bool
	closeOnce   sync.Once
	closeErr    error

	ioMu  sync.Mutex
	errMu sync.RWMutex
	err   error

	evMu  sync.Mutex
	evBuf []store.ActionEnvelope

	evtMu sync.Mutex
	// evtBuf holds events waiting for the next flush. evtInFlight holds the
	// batch handed to an in-progress flush transaction. Both are consulted by
	// revision collision checks so evtMu never has to be held across the
	// transaction itself.
	evtBuf      []store.StoredEvent
	evtInFlight []store.StoredEvent

	ssMu  sync.Mutex
	ssBuf *store.AppState

	done chan struct{}
	wg   sync.WaitGroup

	beforeFlush func()
}

const flushInterval = 2 * time.Second

// snapshotRetention bounds the snapshots table. Only the newest row is ever
// read; the extra rows are kept purely as manual recovery material.
const snapshotRetention = 4

// New opens the database at dbPath, applies the schema, and returns a Store
// that starts a background flush goroutine. Call Close to stop the goroutine
// and close the database.
func New(dbPath string) (*Store, error) {
	db, err := OpenDB(dbPath)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, done: make(chan struct{})}
	s.wg.Add(1)
	go s.flushLoop()
	return s, nil
}

// NewWithDB returns a Store that takes ownership of an already-opened database.
// Close stops the flush goroutine and closes db.
func NewWithDB(db *sql.DB) *Store {
	s := &Store{db: db, done: make(chan struct{})}
	s.wg.Add(1)
	go s.flushLoop()
	return s
}

// Close stops the flush goroutine (final flush) and closes the database.
func (s *Store) Close() error {
	s.closeOnce.Do(func() {
		s.lifecycleMu.Lock()
		s.closed = true
		s.lifecycleMu.Unlock()

		close(s.done)
		s.wg.Wait()
		s.closeErr = errors.Join(s.Err(), s.db.Close())
	})
	return s.closeErr
}

// Err returns the most recent flush error, if any. It is cleared by the next
// successful flush or by Reset, so a transient failure does not permanently
// disable persistence.
func (s *Store) Err() error {
	s.errMu.RLock()
	defer s.errMu.RUnlock()
	return s.err
}

// Flush synchronously writes all buffered actions, events, and the latest
// pending snapshot to SQLite.
func (s *Store) Flush() error {
	if err := s.lockOperation(); err != nil {
		return err
	}
	defer s.lifecycleMu.RUnlock()

	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	if err := s.flushBufferedLocked(); err != nil {
		return err
	}
	return s.Err()
}

func (s *Store) flushBufferedLocked() (err error) {
	s.evMu.Lock()
	evBuf := s.evBuf
	s.evBuf = nil
	s.evMu.Unlock()

	// Park the batch in evtInFlight and release evtMu before the SQLite
	// transaction. Callers append events while holding the global CommandBus
	// lock, so holding evtMu across disk I/O would serialize every dispatch in
	// the process behind the flush.
	s.evtMu.Lock()
	evtBuf := s.evtBuf
	s.evtBuf = nil
	s.evtInFlight = evtBuf
	s.evtMu.Unlock()

	s.ssMu.Lock()
	ssBuf := s.ssBuf
	s.ssBuf = nil
	s.ssMu.Unlock()
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("sqlite flush panic: %v", value)
		}
		s.evtMu.Lock()
		s.evtInFlight = nil
		if err != nil && len(evtBuf) > 0 {
			s.evtBuf = append(evtBuf, s.evtBuf...)
		}
		s.evtMu.Unlock()
		if err != nil {
			s.requeue(evBuf, nil, ssBuf)
			s.recordError(err)
			return
		}
		s.clearError()
	}()

	if len(evBuf) > 0 || len(evtBuf) > 0 || ssBuf != nil {
		if s.beforeFlush != nil {
			s.beforeFlush()
		}
	}
	err = s.flush(evBuf, evtBuf, ssBuf)
	return err
}

// Reset clears buffered writes and persisted state without closing or deleting
// the open SQLite database.
// Reset is deliberately not gated on Err: it is the operator's escape hatch
// from a degraded database and must stay runnable while an error is
// outstanding.
func (s *Store) Reset() error {
	if err := s.lockOperation(); err != nil {
		return err
	}
	defer s.lifecycleMu.RUnlock()

	s.ioMu.Lock()
	defer s.ioMu.Unlock()

	s.evMu.Lock()
	defer s.evMu.Unlock()
	s.evtMu.Lock()
	defer s.evtMu.Unlock()
	s.ssMu.Lock()
	defer s.ssMu.Unlock()

	s.evBuf = nil
	s.evtBuf = nil
	s.evtInFlight = nil
	s.ssBuf = nil

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin reset tx: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"events", "actions", "snapshots", "tasks", "settings"} {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			return fmt.Errorf("clear %s: %w", table, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.clearError()
	return nil
}

func (s *Store) flushLoop() {
	defer s.wg.Done()
	defer func() {
		if value := recover(); value != nil {
			err := fmt.Errorf("sqlite flush loop panic: %v", value)
			s.recordError(err)
			log.Print(err)
		}
	}()
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	drain := func() error {
		s.ioMu.Lock()
		err := s.flushBufferedLocked()
		s.ioMu.Unlock()
		return err
	}

	for {
		select {
		case <-s.done:
			_ = drain()
			return
		case <-ticker.C:
			if err := drain(); err != nil {
				log.Printf("sqlite background flush: %v", err)
			}
		}
	}
}

func (s *Store) flush(evBuf []store.ActionEnvelope, evtBuf []store.StoredEvent, ssBuf *store.AppState) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if len(evBuf) > 0 {
		stmt, err := tx.Prepare(`INSERT OR IGNORE INTO actions
			(id, type, source, correlation_id, parent_id, payload_json, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare actions insert: %w", err)
		}
		defer stmt.Close()

		for _, a := range evBuf {
			var payload *string
			if a.Payload != nil {
				s := string(a.Payload)
				payload = &s
			}
			createdAt := a.Time.Format(time.RFC3339Nano)
			if _, err := stmt.Exec(string(a.ID), string(a.Type), string(a.Source),
				nullString(string(a.CorrelationID)), nullString(string(a.ParentID)),
				payload, createdAt); err != nil {
				return fmt.Errorf("insert action %s: %w", a.ID, err)
			}
		}
	}

	if len(evtBuf) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO events
			(revision, action_id, type, source, payload_json, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare events insert: %w", err)
		}
		defer stmt.Close()

		for _, e := range evtBuf {
			var payload *string
			if e.Payload != nil {
				s := string(e.Payload)
				payload = &s
			}
			createdAt := time.Unix(0, e.CreatedAt).Format(time.RFC3339Nano)
			if _, err := stmt.Exec(uint64(e.Revision), string(e.ActionID),
				string(e.Type), nullString(string(e.Source)), payload, createdAt); err != nil {
				return fmt.Errorf("insert event rev %d: %w", e.Revision, err)
			}
		}
	}

	if ssBuf != nil {
		data, err := json.Marshal(ssBuf)
		if err != nil {
			return fmt.Errorf("marshal snapshot: %w", err)
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := tx.Exec(`INSERT OR REPLACE INTO snapshots
			(revision, state_json, created_at) VALUES (?, ?, ?)`,
			ssBuf.Revision, string(data), now); err != nil {
			return fmt.Errorf("insert snapshot: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM snapshots WHERE revision NOT IN (
			SELECT revision FROM snapshots ORDER BY revision DESC LIMIT ?)`,
			snapshotRetention); err != nil {
			return fmt.Errorf("prune snapshots: %w", err)
		}
	}

	return tx.Commit()
}

// --- EventLog interface ---

// AppendAction buffers an action for the next SQLite flush.
func (s *Store) AppendAction(a store.ActionEnvelope) error {
	if err := s.lockOperation(); err != nil {
		return err
	}
	defer s.lifecycleMu.RUnlock()

	s.evMu.Lock()
	s.evBuf = append(s.evBuf, cloneActionEnvelope(a))
	s.evMu.Unlock()
	return nil
}

// AppendActionAndEvents buffers a committed action and its events under the
// same lock order as Flush, so a failed event append cannot leave an orphan
// action row behind.
func (s *Store) AppendActionAndEvents(action store.ActionEnvelope, events []store.StoredEvent) error {
	if err := s.lockOperation(); err != nil {
		return err
	}
	defer s.lifecycleMu.RUnlock()

	s.evMu.Lock()
	defer s.evMu.Unlock()

	s.evtMu.Lock()
	defer s.evtMu.Unlock()
	if err := s.rejectEventRevisionCollisionsLocked(events); err != nil {
		return err
	}
	s.evBuf = append(s.evBuf, cloneActionEnvelope(action))
	for _, event := range events {
		s.evtBuf = append(s.evtBuf, cloneStoredEvent(event))
	}
	return nil
}

// AppendEvents buffers events for the next SQLite flush.
func (s *Store) AppendEvents(events []store.StoredEvent) error {
	if err := s.lockOperation(); err != nil {
		return err
	}
	defer s.lifecycleMu.RUnlock()

	s.evtMu.Lock()
	defer s.evtMu.Unlock()
	if err := s.rejectEventRevisionCollisionsLocked(events); err != nil {
		return err
	}
	for _, event := range events {
		s.evtBuf = append(s.evtBuf, cloneStoredEvent(event))
	}
	return nil
}

// rejectEventRevisionCollisionsLocked synchronously rejects events whose
// revision already exists (in the buffer or on disk) before they are buffered.
//
// The events table already declares `revision INTEGER PRIMARY KEY`, which is a
// UNIQUE constraint and the storage-layer backstop against duplicate revisions.
// We deliberately keep this per-append SELECT rather than relying solely on that
// constraint: writes are buffered and flushed asynchronously, so a PRIMARY KEY
// violation would only surface at flush time — long after Dispatch has returned
// and, in the buffered path, after the command bus may have advanced state. The
// synchronous check preserves the "state does not advance on revision collision"
// contract that Dispatch depends on.
func (s *Store) rejectEventRevisionCollisionsLocked(events []store.StoredEvent) error {
	seen := make(map[store.StateRevision]struct{}, len(events))
	for _, event := range events {
		if _, ok := seen[event.Revision]; ok {
			return fmt.Errorf("event revision %d already exists", event.Revision)
		}
		seen[event.Revision] = struct{}{}

		for _, buffered := range s.evtBuf {
			if buffered.Revision == event.Revision {
				return fmt.Errorf("event revision %d already exists", event.Revision)
			}
		}
		for _, inFlight := range s.evtInFlight {
			if inFlight.Revision == event.Revision {
				return fmt.Errorf("event revision %d already exists", event.Revision)
			}
		}

		var revision uint64
		err := s.db.QueryRow(`SELECT revision FROM events WHERE revision = ?`, uint64(event.Revision)).Scan(&revision)
		if err == nil {
			return fmt.Errorf("event revision %d already exists", event.Revision)
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("check event revision %d: %w", event.Revision, err)
		}
	}
	return nil
}

// Since reads every event at revision > after from flushed and buffered events.
func (s *Store) Since(after store.StateRevision) ([]store.StoredEvent, error) {
	if err := s.lockOperation(); err != nil {
		return nil, err
	}
	defer s.lifecycleMu.RUnlock()

	s.evtMu.Lock()
	defer s.evtMu.Unlock()

	rows, err := s.db.Query(
		`SELECT revision, action_id, type, COALESCE(source, ''), COALESCE(payload_json, ''), created_at
		 FROM events WHERE revision > ? ORDER BY revision`, uint64(after))
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	defer rows.Close()

	var events []store.StoredEvent
	for rows.Next() {
		var e store.StoredEvent
		var rev uint64
		var actionID, typ, source, payloadStr, createdAt string
		if err := rows.Scan(&rev, &actionID, &typ, &source, &payloadStr, &createdAt); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		e.Revision = store.StateRevision(rev)
		e.ActionID = store.ActionID(actionID)
		e.Type = store.ActionType(typ)
		e.Source = store.ActionSource(source)
		if payloadStr != "" {
			e.Payload = json.RawMessage(payloadStr)
		}
		t, err := time.Parse(time.RFC3339Nano, createdAt)
		if err == nil {
			e.CreatedAt = t.UnixNano()
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, e := range s.evtBuf {
		if e.Revision > after {
			events = append(events, cloneStoredEvent(e))
		}
	}
	for _, e := range s.evtInFlight {
		if e.Revision > after {
			events = append(events, cloneStoredEvent(e))
		}
	}

	sort.Slice(events, func(i, j int) bool {
		return events[i].Revision < events[j].Revision
	})
	out := events[:0]
	var last store.StateRevision
	for _, e := range events {
		if e.Revision == last {
			continue
		}
		out = append(out, e)
		last = e.Revision
	}
	return out, nil
}

// --- SnapshotStore interface ---

// Save buffers the current AppState for the next SQLite flush. Only the most
// recent buffered state is kept.
func (s *Store) Save(state store.AppState) error {
	if err := s.lockOperation(); err != nil {
		return err
	}
	defer s.lifecycleMu.RUnlock()

	s.ssMu.Lock()
	cloned := store.CloneAppState(state)
	s.ssBuf = &cloned
	s.ssMu.Unlock()
	return nil
}

// LoadLatest reads the most recent snapshot from SQLite.
func (s *Store) LoadLatest() (store.AppState, store.StateRevision, error) {
	if err := s.lockOperation(); err != nil {
		return store.AppState{}, 0, err
	}
	defer s.lifecycleMu.RUnlock()

	var stateJSON string
	var rev uint64

	err := s.db.QueryRow(
		`SELECT revision, state_json FROM snapshots
		 ORDER BY revision DESC LIMIT 1`).Scan(&rev, &stateJSON)
	if err == sql.ErrNoRows {
		return store.AppState{}, 0, nil
	}
	if err != nil {
		return store.AppState{}, 0, fmt.Errorf("query snapshot: %w", err)
	}

	var state store.AppState
	if err := json.Unmarshal([]byte(stateJSON), &state); err != nil {
		return store.AppState{}, 0, fmt.Errorf("unmarshal snapshot: %w", err)
	}
	return state, store.StateRevision(rev), nil
}

func (s *Store) lockOperation() error {
	s.lifecycleMu.RLock()
	if s.closed {
		s.lifecycleMu.RUnlock()
		return errors.New("sqlite store is closed")
	}
	return nil
}

func (s *Store) clearError() {
	s.errMu.Lock()
	s.err = nil
	s.errMu.Unlock()
}

func (s *Store) recordError(err error) {
	if err == nil {
		return
	}
	s.errMu.Lock()
	defer s.errMu.Unlock()
	if s.err == nil {
		s.err = err
	} else if s.err.Error() != err.Error() {
		s.err = errors.Join(s.err, err)
	}
}

func nullString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func cloneActionEnvelope(action store.ActionEnvelope) store.ActionEnvelope {
	action.Payload = cloneRawMessage(action.Payload)
	return action
}

func cloneStoredEvent(event store.StoredEvent) store.StoredEvent {
	event.Payload = cloneRawMessage(event.Payload)
	return event
}

func cloneRawMessage(payload json.RawMessage) json.RawMessage {
	if payload == nil {
		return nil
	}
	return append(json.RawMessage(nil), payload...)
}

func (s *Store) requeue(evBuf []store.ActionEnvelope, evtBuf []store.StoredEvent, ssBuf *store.AppState) {
	if len(evBuf) > 0 {
		s.evMu.Lock()
		s.evBuf = append(evBuf, s.evBuf...)
		s.evMu.Unlock()
	}
	if len(evtBuf) > 0 {
		s.evtMu.Lock()
		s.evtBuf = append(evtBuf, s.evtBuf...)
		s.evtMu.Unlock()
	}
	if ssBuf != nil {
		s.ssMu.Lock()
		if s.ssBuf == nil {
			s.ssBuf = ssBuf
		}
		s.ssMu.Unlock()
	}
}

// LoadAndReplay opens the database at dbPath, loads the latest snapshot,
// replays all subsequent events through store.RootReduce, and returns the
// resulting AppState. Returns a zero AppState when the DB is empty or cannot
// be read.
func LoadAndReplay(dbPath string) (store.AppState, error) {
	s, err := New(dbPath)
	if err != nil {
		return store.AppState{}, err
	}
	defer s.Close()
	return ReplayFromStore(s)
}

// ReplayFromStore loads the latest snapshot from an already-open Store,
// replays all subsequent events through store.RootReduce, and returns the
// resulting AppState.
func ReplayFromStore(s *Store) (store.AppState, error) {
	return replayFromStore(s, false)
}

// ReplayFromStoreStrict rejects unreadable snapshots instead of rebuilding
// from the event log. It is used by modes that must fail closed on any
// persistence degradation.
func ReplayFromStoreStrict(s *Store) (store.AppState, error) {
	return replayFromStore(s, true)
}

func replayFromStore(s *Store, strictSnapshot bool) (store.AppState, error) {
	snapshotState, snapshotRev, err := s.LoadLatest()
	if err != nil {
		if strictSnapshot {
			return store.AppState{}, fmt.Errorf("load latest snapshot: %w", err)
		}
		snapshotState = store.AppState{}
		snapshotRev = 0
	}

	events, err := s.Since(snapshotRev)
	if err != nil {
		return store.AppState{}, fmt.Errorf("load events after rev %d: %w", snapshotRev, err)
	}

	replayState := snapshotState
	for _, e := range events {
		action := store.ActionEnvelope{
			ID:      e.ActionID,
			Type:    e.Type,
			Source:  e.Source,
			Time:    time.Unix(0, e.CreatedAt),
			Payload: e.Payload,
		}
		replayState = store.RootReduce(replayState, action)
	}
	return store.MigrateChatState(replayState), nil
}
