package sqlite

import (
	"errors"
	"fmt"
	"log"

	"g0litellama/internal/store"
)

// OpenCommandBus opens SQLite persistence and replays the stored state.
func OpenCommandBus(dbPath string) (*store.CommandBus, *Store, error) {
	persistence, err := New(dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open database %q: %w", dbPath, err)
	}
	state, err := ReplayFromStoreStrict(persistence)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("replay database %q: %w", dbPath, err), persistence.Close())
	}
	bus := store.NewCommandBus(state,
		store.WithEventLog(persistence),
		store.WithSnapshotStore(persistence),
	)
	return bus, persistence, nil
}

// NewCommandBus preserves the standalone probe's persistence API. It logs
// failures and returns nil for both results.
func NewCommandBus(dbPath string, logf func(string, ...any)) (*store.CommandBus, *Store) {
	if logf == nil {
		logf = log.Printf
	}
	if dbPath == "" {
		var err error
		dbPath, err = DBPath()
		if err != nil {
			logf("persistence: resolve database path: %v", err)
			return nil, nil
		}
	}
	bus, persistence, err := OpenCommandBus(dbPath)
	if err != nil {
		logf("persistence: %v", err)
	}
	return bus, persistence
}
