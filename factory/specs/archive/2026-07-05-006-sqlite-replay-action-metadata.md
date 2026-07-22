---
id: sqlite-replay-action-metadata
title: SQLite replay preserves action Source and Time
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# SQLite Replay Preserves Action Source And Time

## Grill Gate

- Decision: treat this as `P1-4` from the verified TUI/store review.
- Decision: preserve the event-sourced store shape; fix replay metadata.
- Assumption: reducers may continue to rely on action metadata such as `Time`.

## Goal

Make SQLite-backed replay reconstruct actions with the same metadata that was
accepted into the command bus, including `Source` and `Time`.

## Scope

This slice owns SQLite event persistence and replay in
`internal/tui/store/sqlite`.

Relevant files:

- `internal/tui/store/persist.go`
- `internal/tui/store/sqlite/db.go`
- `internal/tui/store/sqlite/store.go`
- `internal/tui/store/sqlite/*_test.go`

## Acceptance Criteria

- Persisted event rows contain enough action metadata to replay `Source` and
  `Time` without zero-value substitution.
- Replay into a fresh store produces the same reducer-visible action metadata
  as the original dispatch.
- Existing databases are handled with a small migration or backward-compatible
  fallback that does not crash on old rows.
- Add a regression test that dispatches an action with non-zero metadata,
  reopens/replays the SQLite log, and asserts the metadata is preserved.
- Event revision ordering remains unchanged.

## Out Of Scope

- Replacing SQLite.
- Persisting every transient UI field.
- Changing action payload schemas beyond metadata storage.
