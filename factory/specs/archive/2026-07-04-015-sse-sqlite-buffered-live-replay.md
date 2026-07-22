---
id: sse-sqlite-buffered-live-replay
title: SSE SQLite buffered live replay correctness
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# SSE SQLite Buffered Live Replay Correctness

## Grill Gate

- Decision: treat this as a P1 correctness regression from the post-implementation
  review.
- Decision: keep the existing SSE endpoint and SQLite event log architecture.
- Assumption: no user input is needed because the intended contract is already
  revision-backed replay when an event log is configured.

## Goal

Make `GET /g0litellama/v1/events/stream` deliver committed live events when the
default SQLite-backed command bus has not flushed its buffered events yet.

## Scope

This slice owns the interaction between SSE replay/catch-up, `CommandBus`
subscriber notifications, and the SQLite event log buffering path.

Relevant files:

- `internal/server/actions.go`
- `internal/tui/store/sqlite/store.go`
- `internal/server/actions_test.go`
- `internal/tui/store/sqlite/*_test.go`

## Acceptance Criteria

- A live SSE client connected to the default SQLite-backed bus receives the
  action that triggered the subscriber notification without waiting for the
  periodic SQLite flush or a later action.
- `EventsSince`/`Since` must not hide unflushed events that have already been
  accepted by `AppendEvents`.
- Replay and catch-up behavior remains revision ordered and does not duplicate
  events across flushed and buffered storage.
- Add a test using a real SQLite event log path that fails before the fix for a
  live event emitted before the flush interval.
- Keep no-log SSE behavior best-effort as already documented.

## Out Of Scope

- Replacing SSE with WebSockets.
- Replacing SQLite buffering with a new persistence layer.
- Adding external queues or dependencies.
- Changing public action payload schemas.
