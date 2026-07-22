---
id: runner-task-cancel-honors-operation-context
title: Runner task cancellation reaches supervisor start operations
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/supervisor -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Runner Task Cancellation Reaches Supervisor Start Operations

## Review Gate

- Decision: treat this as `P1-1` from the deep code and architecture review.
- Decision: preserve cancellation for request/task operations while keeping a
  successfully spawned child process independent after it is registered.
- Assumption: current `context.WithoutCancel` adapter wiring makes task cancel
  and WebSocket `api.cancel` report cancellation without stopping real
  import/readiness work already in progress.

## Goal

Make runner start/restart cancellation reach the concrete supervisor operation
instead of being stripped at the app adapter boundary.

## Scope

This slice owns runner and runtime controller context propagation for start and
restart operations.

Relevant files:

- `cmd/g0litellama/main.go`
- `cmd/g0litellama/main_test.go`
- `internal/server/actions.go`
- `internal/server/server.go`
- `internal/server/websocket.go`
- `internal/server/task_action_test.go`
- `internal/server/server_test.go`
- `internal/supervisor/supervisor.go`
- `internal/supervisor/supervisor_test.go`

## Acceptance Criteria

- Canceling an in-flight `runner:start` or `runner:restart` task cancels the
  operation context used by supervisor import/readiness work.
- WebSocket `api.cancel` cancels in-flight runtime or runner start/restart work
  through the same concrete controller path.
- Successful runner starts still leave the launched child process managed by the
  supervisor after the request context ends.
- `context.WithoutCancel` remains limited to the spawned child-process context,
  not the pre-spawn import/readiness operation context.
- Tests cover the concrete adapter/controller wiring that previously used
  `context.WithoutCancel`.
- If task, WebSocket, or API error behavior changes, update `API.md`,
  `docs/openapi/g0litellama.openapi.json`, and run
  `python3 scripts/check-openapi.py`.

## Out Of Scope

- Redesigning task state storage.
- Changing the runner process lifecycle after a successful start.
- Adding authentication or rate limiting.
