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
		logf("persistence: replay: %v — starting fresh", err)
		initialState = store.AppState{}
	}

	bus := store.NewCommandBus(initialState,
		store.WithEventLog(s),
		store.WithSnapshotStore(s),
	)
	return bus, s
}
