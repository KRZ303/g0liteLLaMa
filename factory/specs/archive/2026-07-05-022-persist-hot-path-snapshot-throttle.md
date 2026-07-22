---
id: persist-hot-path-snapshot-throttle
title: Throttle command bus snapshotting off the dispatch hot path
status: archived
agent: codex
verification:
  - go test ./internal/tui/store/... -count=1
  - go test ./internal/server -run 'TestProxyObservation' -count=1
  - go test ./...
  - git diff --check
---

# Throttle Command Bus Snapshotting Off The Dispatch Hot Path

## Grill Gate

- Decision: from the verified architecture review (`opusreview.md` H1 / §5),
  `CommandBus.Dispatch` deep-clones `AppState` three times and writes a full-state
  SQLite snapshot on every action, including one `proxy:response-chunk` action per
  streamed `Read`.
- Decision: replace save-on-every-action with **snapshot every N accepted actions
  (default 50) plus a snapshot on graceful shutdown**; event replay reconstructs the
  tail between snapshots.
- Decision: `proxy:*` observation actions must not trigger a snapshot save.
- Assumption: the event log already durably records every action, so skipping
  intermediate snapshots does not lose data; `ReplayFromStore` covers the gap.

## Goal

Remove the per-action full-state SQLite snapshot write (and, where possible, the
per-dispatch collision `SELECT`) from the streaming proxy path without weakening
crash-recovery correctness.

## Scope

This slice owns the snapshot cadence in the command bus and its SQLite backend.

Relevant files:

- `internal/tui/store/command_bus.go`
- `internal/tui/store/store.go`
- `internal/tui/store/sqlite/store.go`
- `internal/tui/store/*_test.go`
- `internal/tui/store/sqlite/*_test.go`

## Acceptance Criteria

- Snapshots are persisted at most once per N accepted actions (N configurable,
  sane default such as 50) and once on graceful shutdown/close.
- `proxy:request-start`, `proxy:response-chunk`, `proxy:response-end`, and
  `proxy:response-error` actions never trigger a snapshot save.
- Event-log appends still occur for every accepted action (durability unchanged).
- `ReplayFromStore` still rebuilds correct state from the latest snapshot plus the
  event tail after a mid-interval stop.
- A test demonstrates that dispatching many `proxy:response-chunk` actions produces
  at most one snapshot write over that interval.
- Existing dispatch, replay, and revision-collision behavior remains correct.
- Prefer a `UNIQUE(revision)` constraint on `events` over the per-append
  `SELECT ... WHERE revision = ?` collision check if it can be done without breaking
  existing databases; otherwise leave the check and note why.

## Out Of Scope

- Making dispatch asynchronous or reordering proxy observation.
- Removing the event log or changing the action schema.
- Compressing or pruning historical snapshot rows.
