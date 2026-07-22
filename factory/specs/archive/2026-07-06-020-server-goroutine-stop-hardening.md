---
id: server-goroutine-stop-hardening
title: Harden server goroutine boundaries and supervisor stop waits
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/supervisor ./internal/tui/store/sqlite -count=1
  - go test ./...
  - git diff --check
---

# Harden Server Goroutine Boundaries And Supervisor Stop Waits

## Grill Gate

- Decision: handle real process-safety gaps before broad refactors.
- Decision: recover only at long-lived goroutine boundaries that the program
  owns; do not hide panics inside reducers, locks, or ordinary request handlers.
- Decision: keep the fix boring: cleanup must still run, task state must still
  be observable, and stop paths must never wait forever.
- Assumption: `go.mod` is `go 1.26`, so route-loop capture is not a live
  compiler bug, but route registration should still be covered by a regression
  test and may use explicit capture for clarity.

## Goal

Prevent background goroutine panics and stuck process waits from taking down or
hanging the whole workbench.

## Scope

Relevant files:

- `internal/server/actions.go`
- `internal/server/routes.go`
- `internal/server/websocket.go`
- `internal/server/websocket_api.go`
- `internal/server/websocket_subscriptions.go`
- `internal/server/*_test.go`
- `internal/supervisor/process.go`
- `internal/supervisor/readiness.go`
- `internal/supervisor/*_test.go`
- `internal/tui/store/sqlite/store.go`
- `internal/tui/store/sqlite/*_test.go`

## Acceptance Criteria

- Native route registration has a regression test proving multiple registered
  routes dispatch to their own handlers, not one captured loop value.
- `registerNativeRoutes` may use explicit per-iteration capture even though the
  current `go 1.26` semantics already make this safe.
- `stopStartedProcess` keeps the existing graceful interrupt and kill behavior,
  but the post-kill wait is bounded and returns a clear error if the process
  still has not reported through `done`.
- Tests cover the bounded stop wait without requiring a real unkillable process.
- Server-owned async goroutines recover at the goroutine boundary, run cleanup,
  and record/log a failure instead of crashing the process:
  WebSocket runtime control work, WebSocket `api.request` work, log/status
  subscription loops, and runner start tasks.
- A panic in `runRunnerStartTask` unregisters the task cancel and attempts to
  mark the task failed when the command bus is still usable.
- SQLite `flushLoop` panic recovery always calls `wg.Done`, so `Close` cannot
  hang forever after a flush-loop panic.
- Recovery tests use injectable panics or fakes; they do not depend on process
  crashes or sleeps longer than normal test deadlines.
- No new dependency is added.

## Out Of Scope

- Adding panic recovery to every function.
- Changing reducer semantics or swallowing dispatch errors.
- Reworking process-group implementation.
- CI/CD pipeline changes.
