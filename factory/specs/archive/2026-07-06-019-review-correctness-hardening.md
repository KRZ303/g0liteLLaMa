---
id: review-correctness-hardening
title: Fix verified review correctness risks before refactor
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/redact ./internal/runnerbackend -count=1
  - go test ./internal/tui ./internal/supervisor ./internal/tui/store/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Fix Verified Review Correctness Risks Before Refactor

## Grill Gate

- Decision: group verified correctness findings into one slice so the behavior
  contract is stable before broad architecture work.
- Decision: use the smallest root-cause fixes in the existing TUI, supervisor,
  command bus, and server lifecycle paths; do not introduce new packages or
  async dispatch.
- Decision: update `API.md` and OpenAPI only if the implemented route/error
  behavior changes the documented public contract.
- Assumption: preserving current UI/API behavior is required except where the
  review finding identifies unsafe or misleading behavior.

## Goal

Close the current verified correctness gaps found in review before any broader
architecture refactor starts.

## Scope

This slice owns bounded TUI chat response reads, runner route activation
semantics, command bus persistence ordering, server background-task lifecycle,
and small security/enum test coverage gaps.

Relevant files:

- `internal/tui/chat_api.go`
- `internal/tui/chat_model_test.go`
- `internal/server/actions.go`
- `internal/server/capabilities.go`
- `internal/server/server.go`
- `internal/server/*_test.go`
- `internal/supervisor/supervisor.go`
- `internal/supervisor/*_test.go`
- `internal/tui/store/command_bus.go`
- `internal/tui/store/*_test.go`
- `internal/tui/store/sqlite/*_test.go`
- `internal/redact/redact.go`
- new `internal/redact/*_test.go`
- `internal/runnerbackend/backend.go`
- new `internal/runnerbackend/*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- TUI non-streaming chat completions read response bodies through a fixed cap
  instead of unbounded `io.ReadAll`.
- TUI streaming chat error responses also read through the same bounded path.
- Oversized chat response/error bodies return a clear, actionable error without
  loading the full body into memory.
- Tests cover both non-streaming and streaming error-body cap behavior.
- Creating a managed runner does not make an existing working `/v1/*` route
  unroutable while the new runner is only `created` or otherwise not routeable.
- A managed runner becomes the active role route only when it is routeable, or
  route ownership is explicitly requested through the existing route API.
- External runner registration and intentional route replacement keep their
  current tested behavior unless a documented contract update is required.
- Tests prove creating a not-yet-started managed runner does not steal a working
  route, and that successful start/explicit route still select the intended
  runner.
- `CommandBus.Dispatch` cannot persist replayable events for an action whose
  snapshot save rejects the in-memory commit when event log and snapshot store
  are separate backends.
- Tests cover the mixed-backend failure ordering so a rejected dispatch leaves
  both bus state and replayable event log unchanged.
- Existing SQLite replay, SSE, proxy observation, and task behavior still pass.
- Stale backend-status refresh work is tied to server lifecycle instead of an
  unbounded process-global `context.Background()`.
- Runner start tasks derive from server lifecycle plus per-task cancel state, so
  server shutdown cancels in-flight start work and unregisters the task cancel.
- Tests cover backend refresh cancellation and runner-start task cancellation
  through the server-scoped context.
- `internal/redact` has focused tests covering empty secrets, env-driven
  secrets, repeated occurrences, and overlapping secret values without leaking
  configured raw secrets.
- `internal/runnerbackend` has focused tests covering every exported backend
  constant and representative invalid values.
- No public API error-shape change is made unless the docs and OpenAPI are
  updated in the same diff.

## Out Of Scope

- Splitting files for readability.
- Redesigning route selection UI.
- Adding authentication or changing the runner command-execution trust boundary.
- Replacing SQLite persistence or making command dispatch asynchronous.
- Standardizing legacy text error responses for runner, model, proxy,
  multimodal, or WebSocket handshake routes; queue a separate API contract spec
  if that behavior should change.
