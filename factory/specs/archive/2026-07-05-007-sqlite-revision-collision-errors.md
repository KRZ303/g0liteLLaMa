---
id: sqlite-revision-collision-errors
title: SQLite event revision collisions surface as errors
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# SQLite Event Revision Collisions Surface As Errors

## Grill Gate

- Decision: treat this as `P1-5` from the verified TUI/store review.
- Decision: data loss must fail loudly; do not use `INSERT OR IGNORE` for
  committed event rows.
- Assumption: revision collisions indicate corruption, stale writers, or an
  unsupported multi-writer scenario.

## Goal

Stop silently dropping events when the SQLite event log sees a duplicate
revision.

## Scope

This slice owns SQLite event insertion and error propagation in
`internal/tui/store/sqlite`.

## Acceptance Criteria

- Duplicate revision inserts return an error instead of being silently ignored.
- `AppendEvents` propagates revision collision failures to its caller.
- The command bus/store path does not advance in-memory committed state after a
  failed durable append.
- Add a regression test that attempts a duplicate revision and asserts no event
  is lost silently.
- Normal single-writer append/replay behavior remains revision ordered.

## Out Of Scope

- Full multi-process writer support.
- Distributed locks.
- Changing the public action protocol.
