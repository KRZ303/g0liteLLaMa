---
id: task-backed-operations-runner-registry
title: Phase 2 - Task-backed operations and persistent runner registry
status: archived
agent: codex
verification:
  - go test ./internal/supervisor ./internal/server ./internal/store/... ./internal/tui/... -count=1
  - go test -race ./internal/server ./internal/supervisor ./internal/store/... ./internal/tui/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - scripts/validate.sh
  - git diff --check
---

# Phase 2 - Task-Backed Operations And Persistent Runner Registry

## Review Source

The review found that TUI runner operations impose a 30-second deadline over a
supervisor designed for three-minute startup, long Setup operations cannot be
cancelled from the release TUI, and persisted runner snapshots are never used
to restore the runner registry after restart. Persisted chat sessions can
therefore reference runner IDs that disappear on the next launch.

## Grill Gate

- Decision: this is phase 2 of 4 and starts only after phase 1 is accepted and
  archived.
- Decision: long TUI operations use the existing command-bus task lifecycle and
  cancellable operation contexts; do not add another task framework.
- Decision: remove the fixed 30-second TUI runner lifecycle cutoff. Startup is
  bounded by the supervisor operation deadline and explicit task cancellation.
- Decision: persist desired runner definitions and role routes, not transient
  PIDs, process handles, `starting` state, or stale runtime errors.
- Decision: restored managed runners start in a stopped/created state and do not
  auto-start in interactive mode. Headless default-runner behavior remains
  unchanged.
- Decision: external runners may restore as external after their target and
  schema validate; phase 3 owns ongoing health evaluation.
- Decision: visible cancellation controls must support keyboard and mouse.
- Decision: no CI work is part of this review batch.

## Goal

Give release users cancellable, observable long-running operations and restore
their runner definitions, route choices, and chat runner references safely
across process restarts.

## Scope

Relevant files:

- `internal/store/`
- `internal/store/sqlite/`
- `internal/supervisor/`
- `internal/supervisoradapter/`
- `internal/server/actions.go`
- `internal/server/restful_shim.go`
- `internal/server/runtime_installer.go`
- `internal/server/backend_probe.go`
- `internal/tui/commands.go`
- `internal/tui/task_projection.go`
- `internal/tui/page_setup.go`
- `internal/tui/page_runners.go`
- `internal/tui/page_wizard.go`
- `internal/tui/model.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN Launch creates and starts a runner, THE SYSTEM SHALL expose one task that
  remains running through import, process startup, and readiness probing.
- WHILE a runner start or restart task is active, THE SYSTEM SHALL allow the
  user to cancel it from the TUI without waiting for a fixed 30-second timeout.
- WHEN runtime install, runtime delete, model download, or backend probe work is
  active in Setup, THE SYSTEM SHALL show its task state and a cancel action.
- WHEN a TUI task is cancelled, THE SYSTEM SHALL cancel its concrete operation
  context and commit a terminal `cancelled` task state exactly once.
- WHEN the process restarts, THE SYSTEM SHALL restore persisted runner
  definitions and explicit role-route selections before chat/session state is
  presented to the operator.
- WHEN a managed runner definition is restored, THE SYSTEM SHALL discard its
  old PID and transient lifecycle state and SHALL require an explicit start in
  interactive mode.
- WHEN a persisted definition is invalid under the current schema or points to
  a missing executable/model, THE SYSTEM SHALL retain an inspectable unavailable
  runner or report a precise restore error; it SHALL NOT abort the whole app.
- WHEN a persisted chat session names a restored runner, THE SYSTEM SHALL keep
  the selection. WHEN the runner cannot be restored, THE SYSTEM SHALL keep the
  chat history and expose the missing selection clearly.
- WHEN runner definitions or routes are created, updated, closed, or changed,
  THE SYSTEM SHALL persist the desired registry atomically with the action that
  represents the change or through one documented consistency boundary.

## Acceptance Criteria

- Introduce a versioned persisted runner-definition shape distinct from live
  `RunnerSnapshot`; it excludes PID, process state, log sequence, and transient
  errors.
- Startup restoration is deterministic and tested for managed main, embedding,
  reranking, external, explicit route, invalid-entry, and missing-artifact
  cases.
- Closing a runner removes its persisted definition and only removes routes it
  owns.
- TUI start/restart no longer uses `context.WithTimeout(..., 30*time.Second)` as
  the operation lifetime.
- Runner create/start, runtime install/delete, model download, and backend probe
  tasks have visible running, completed, failed, and cancelled states.
- Every visible cancel action is keyboard-accessible and mouse-compatible.
- Cancellation tests prove concrete model/runtime/probe/supervisor work receives
  context cancellation and no later completion overwrites `cancelled`.
- API and OpenAPI document any new runner registry, task kind, cancellation, or
  restore-visible fields.
- Rendered TUI E2E covers a long-running cancellable operation and a restored
  runner selection.
- Fresh screenshots show the running-task cancel affordance and restored runner
  state; screenshots are evidence only and are not committed.

## Out Of Scope

- Automatic restart policy or periodic runner health checks; phase 3 owns them.
- Persisting live process handles or attempting to adopt arbitrary old PIDs.
- Auto-starting all restored runners.
- Broad transport/application package refactoring; phase 4 owns it.
- CI configuration.
