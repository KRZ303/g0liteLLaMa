package sqlite

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/store"
)

func TestNewCommandBusReplayFailureReturnsNilAndPreservesEvents(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "replay-failure.db")
	persistence, err := New(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = persistence.Close() })
	action := store.ActionEnvelope{
		ID: "durable-action", Type: store.ActionTypeSelectTab, Source: store.SourceAPI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
		Time:    time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC),
	}
	if err := persistence.AppendActionAndEvents(action, []store.StoredEvent{{
		Revision: 1, ActionID: action.ID, Type: action.Type, Source: action.Source,
		Payload: action.Payload, CreatedAt: action.Time.UnixNano(),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := persistence.Flush(); err != nil {
		t.Fatal(err)
	}
	// Preserve every durable value while making the replay query fail after open.
	if _, err := persistence.db.Exec(`ALTER TABLE events RENAME COLUMN created_at TO stored_created_at`); err != nil {
		t.Fatal(err)
	}
	var originalCreated string
	if err := persistence.db.QueryRow(`SELECT stored_created_at FROM events WHERE revision = 1`).Scan(&originalCreated); err != nil {
		t.Fatal(err)
	}
	if err := persistence.Close(); err != nil {
		t.Fatal(err)
	}
	var messages []string
	bus, backend := NewCommandBus(dbPath, func(format string, args ...any) {
		messages = append(messages, fmt.Sprintf(format, args...))
	})
	if bus != nil || backend != nil {
		t.Fatal("replay failure returned a command bus or persistence")
	}
	if !strings.Contains(strings.Join(messages, "\n"), "persistence: replay database") {
		t.Fatalf("missing replay failure diagnostic: %q", messages)
	}
	db, err := OpenDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var revision int
	var id, typ, source, payload, created string
	if err := db.QueryRow(`SELECT revision, action_id, type, source, payload_json, stored_created_at FROM events`).Scan(
		&revision, &id, &typ, &source, &payload, &created,
	); err != nil {
		t.Fatal(err)
	}
	if revision != 1 || id != string(action.ID) || typ != string(action.Type) || source != string(action.Source) ||
		payload != string(action.Payload) || created != originalCreated {
		t.Fatalf("durable event changed: %d %q %q %q %q %q", revision, id, typ, source, payload, created)
	}
	for table, want := range map[string]int{"events": 1, "actions": 1, "snapshots": 0} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Fatalf("durable %s count = %d, want %d", table, count, want)
		}
	}
}
