package sqlite

import (
	"log"

	"g0litellama/internal/store"
)

// NewCommandBus opens SQLite persistence, replays stored state, and wires a
// CommandBus to the event log and snapshot store. It falls back to an in-memory
// bus when the persistence path or database cannot be opened.
func NewCommandBus(dbPath string, logf func(string, ...any)) (*store.CommandBus, *Store) {
	if logf == nil {
		logf = log.Printf
	}
	if dbPath == "" {
		var err error
		dbPath, err = DBPath()
		if err != nil {
			logf("persistence: resolve db path: %v — continuing without persistence", err)
			return store.NewCommandBus(store.AppState{}), nil
		}
	}

	s, err := New(dbPath)
	if err != nil {
		logf("persistence: open db %s: %v — continuing without persistence", dbPath, err)
		return store.NewCommandBus(store.AppState{}), nil
	}

	initialState, err := ReplayFromStore(s)
	if err != nil {
		// Never attach the event log to a fresh revision-0 bus. The log still
		// contains the old revisions, so every dispatch would be rejected as a
		// collision for the life of the process. Degrade exactly like the
		// open-failure path instead.
		logf("persistence: replay: %v — continuing without persistence", err)
		if closeErr := s.Close(); closeErr != nil {
			logf("persistence: close after replay failure: %v", closeErr)
		}
		return store.NewCommandBus(store.AppState{}), nil
	}

	bus := store.NewCommandBus(initialState,
		store.WithEventLog(s),
		store.WithSnapshotStore(s),
	)
	return bus, s
}
