---
id: store-persistence-hardening
title: Add schema versioning, snapshot pruning, and a recoverable flush error
status: archived
agent: claude
verification:
  - go test ./internal/store/... ./internal/control/... -count=1
  - go test -race -count=2 ./internal/store/...
  - go test ./...
  - scripts/validate.sh
---

# Store Persistence Hardening

## Review Source

`opusreview.md` P2-5.

## Goal

The database survives version skew and transient errors, and does not grow
without bound.

## Dependencies

- None.

## Scope

- `internal/store/sqlite/db.go` (`:15-59`)
- `internal/store/store.go` (`:494-516`)
- `internal/control/operations.go` (`:581`)
- package tests

## Requirements

- WHEN opening the database, THE SYSTEM SHALL check a schema version and fail
  with a clear message on skew. Today there is no version or migration table,
  so an older binary silently opens a newer database and fails only later, at
  flush time.
- WHEN a flush fails, THE SYSTEM SHALL NOT permanently disable persistence. The
  error is currently sticky: one transient `SQLITE_BUSY` disables all future
  appends and snapshots, and also blocks `Reset`, which is the operator's only
  escape hatch. `Reset` in particular SHALL always be able to run.
- WHEN a snapshot is written, THE SYSTEM SHALL prune superseded rows. The
  `snapshots` table stores one full-AppState JSON row per revision, never
  prunes, and only the newest row is ever read.
- WHEN a dispatch fails during a control operation, THE SYSTEM SHALL surface
  the error. `internal/control/operations.go:581` discards it, so with
  persistence degraded a task stays `running` forever while its goroutine has
  already exited.
- WHEN appending an event, THE SYSTEM SHALL NOT hold `evtMu` across the whole
  SQLite transaction while the caller holds the global `CommandBus.mu`. That
  serializes every dispatch in the process behind disk I/O.
- WHEN creating the database file, THE SYSTEM SHALL use `0600`, not `0644` — it
  holds chat transcripts.

## Acceptance Criteria

- A test opens a database stamped with a newer schema version and asserts a
  clear, early failure.
- A test injects a transient flush error, asserts the next flush succeeds, and
  asserts `Reset` works while the error is outstanding. Prove all three fail
  pre-fix.
- A test writes many snapshot revisions and asserts the row count stays
  bounded.
- A test asserts a failed dispatch marks the task failed rather than leaving it
  `running`.
- A concurrency test shows dispatch throughput is no longer serialized behind
  the event transaction; a `-race -count=2` run stays clean.
- A test asserts the file mode is `0600`.

## Out Of Scope

- Removing the unused `tasks` and `settings` tables — note them, leave them.
- Changing the event log format.
