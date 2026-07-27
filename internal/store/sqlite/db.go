package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"os"

	_ "modernc.org/sqlite" // register pure-Go SQLite driver
)

// currentSchemaVersion is the schema revision this binary understands. It is
// stored in the database via PRAGMA user_version. A database stamped with a
// higher version was written by a newer binary and is refused at open time
// rather than failing later, mid-flush.
//
// Version 0 means "legacy or fresh": databases created before versioning
// existed carry real data at version 0, so they are accepted and stamped.
const currentSchemaVersion = 1

// dbFileMode is the permission applied to the database file and its WAL/SHM
// sidecars. They hold chat transcripts, so they are owner-only.
const dbFileMode os.FileMode = 0o600

// schema contains the DDL for all tables used by the persistence layer.
//
// Tables are created with IF NOT EXISTS so the database is self-describing.
// Schema drift is handled by currentSchemaVersion plus targeted fixups such as
// ensureEventSourceColumn; there is no general migration machinery. To reset,
// delete the database file or drop/recreate tables manually.
//
// The tasks and settings tables are currently unused by the runtime; they are
// retained so existing databases keep round-tripping.
const schema = `
CREATE TABLE IF NOT EXISTS actions (
    id          TEXT PRIMARY KEY,
    type        TEXT NOT NULL,
    source      TEXT NOT NULL,
    correlation_id TEXT,
    parent_id   TEXT,
    payload_json TEXT,
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
    revision    INTEGER PRIMARY KEY,
    action_id   TEXT NOT NULL,
    type        TEXT NOT NULL,
    source      TEXT,
    payload_json TEXT,
    created_at  TEXT NOT NULL,
    FOREIGN KEY (action_id) REFERENCES actions(id)
);

CREATE TABLE IF NOT EXISTS tasks (
    id          TEXT PRIMARY KEY,
    parent_id   TEXT,
    state_path  TEXT,
    kind        TEXT NOT NULL,
    status      TEXT NOT NULL,
    progress_json TEXT,
    error       TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS snapshots (
    revision    INTEGER PRIMARY KEY,
    state_json  TEXT NOT NULL,
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
    key         TEXT PRIMARY KEY,
    value_json  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
`

// OpenDB opens (or creates) the SQLite database at the given path and applies
// the schema. Callers must close the returned *sql.DB when done.
func OpenDB(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	if err := checkSchemaVersion(db); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if err := ensureEventSourceColumn(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := stampSchemaVersion(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := restrictDBFileMode(dbPath); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

// checkSchemaVersion refuses a database written by a newer binary.
func checkSchemaVersion(db *sql.DB) error {
	version, err := readSchemaVersion(db)
	if err != nil {
		return err
	}
	if version > currentSchemaVersion {
		return fmt.Errorf("database schema version %d is newer than supported version %d: upgrade g0liteLLaMa or use a different database", version, currentSchemaVersion)
	}
	return nil
}

func readSchemaVersion(db *sql.DB) (int, error) {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

func stampSchemaVersion(db *sql.DB) error {
	version, err := readSchemaVersion(db)
	if err != nil {
		return err
	}
	if version == currentSchemaVersion {
		return nil
	}
	// PRAGMA user_version does not accept bound parameters.
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", currentSchemaVersion)); err != nil {
		return fmt.Errorf("stamp schema version %d: %w", currentSchemaVersion, err)
	}
	return nil
}

// restrictDBFileMode tightens the database file and its WAL/SHM sidecars to
// owner-only. The SQLite driver creates them with the process umask applied to
// 0666, which is typically world-readable. Sidecars may legitimately be absent.
func restrictDBFileMode(dbPath string) error {
	if err := os.Chmod(dbPath, dbFileMode); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("restrict db file mode: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Chmod(dbPath+suffix, dbFileMode); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("restrict db file mode: %w", err)
		}
	}
	return nil
}

func ensureEventSourceColumn(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(events)`)
	if err != nil {
		return fmt.Errorf("inspect events schema: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			return fmt.Errorf("scan events schema: %w", err)
		}
		if name == "source" {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read events schema: %w", err)
	}
	if _, err := db.Exec(`ALTER TABLE events ADD COLUMN source TEXT`); err != nil {
		return fmt.Errorf("add events.source column: %w", err)
	}
	return nil
}
