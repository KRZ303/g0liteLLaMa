---
id: tui-store-task-projection
title: TUI projects store task state for long operations
status: archived
agent: codex
verification:
  - go test ./internal/store ./internal/server ./internal/tui -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Projects Store Task State For Long Operations

## Review Source

The review reports perceived hangs because downloads, installs, backend probes,
runner lifecycle actions, maintenance, and chat work often complete as
one-shot commands with little shared progress state. The repo already has
`store.Task`, task action types, cancellable server task handling, and native
task projection for several server-side operations. The TUI still keeps
page-local maps such as `setupRuntimeTasks`, `setupModelTasks`, and
`setupProbeTasks`.

Current verified code has task kinds for `runnerStart`, `runtimeInstall`,
`runtimeDelete`, and `backendProbe`. Model download currently lives in
`internal/server/server.go` in `handleModelDownload`, not in a dedicated
`model_download.go` file.

## Grill Gate

- Decision: reuse the existing store task model; do not add a parallel TUI task
  manager.
- Decision: extend task kinds only where the serialized task state needs to
  represent an operation that is long-running or cancellable.
- Decision: if serialized task state changes, update `API.md`, OpenAPI, and
  `python3 scripts/check-openapi.py` evidence in the same implementation.
- Decision: keep operation semantics unchanged; this slice is about visibility,
  cancellation state, and failure surfacing.

## Goal

Make long operations visible and cancellable in the TUI through the existing
store task projection.

## Scope

Relevant files:

- `internal/store/task.go`
- `internal/store/reducers.go`
- `internal/server/actions.go`
- `internal/server/backend_probe.go`
- `internal/server/runtime_installer.go`
- `internal/server/server.go`
- `internal/tui/model.go`
- `internal/tui/page_setup.go`
- `internal/tui/page_runners.go`
- `internal/tui/page_chat.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Required Inventory

Implementation must fill or update this inventory in the spec notes or tests
before coding the projection:

| Operation | Current task-backed? | Required outcome |
| --- | --- | --- |
| runner start | partial: native action exists; runner resource path may be direct | project existing task state and close any TUI-visible gap |
| runner stop | no verified task kind | add task kind if blocking, or explicitly defer as fast/sync with visible failure handling |
| runner restart | no verified task kind | add task kind if blocking, or explicitly defer as fast/sync with visible failure handling |
| runtime install | yes | project |
| runtime select | no | mark fast/sync unless code proves it can block |
| runtime delete | yes | project |
| model download | no | add task kind/projection or document a narrower reason it cannot use store tasks yet |
| model delete | no | mark fast/sync or add task state if deletion can block |
| backend probe | yes | project |
| chat completion | no store task; chat-local state exists | add task/projection or keep chat-local with an explicit reason and active/failed visibility |
| maintenance | no verified task kind | add task/projection or mark fast/sync with visible failure handling |

## Final Inventory

| Operation | Final coverage |
| --- | --- |
| runner start | Existing `runnerStart` tasks project into the Runners Task column and footer summary. TUI runner buttons still call the runner controller directly; REST/action-bus runner start remains task-backed. |
| runner stop | Deferred as direct/synchronous TUI controller action with existing visible failure notice; no new task kind. |
| runner restart | Deferred as direct/synchronous TUI controller action with existing visible failure notice; no new task kind. |
| runtime install | TUI creates `runtimeInstall` task records and Setup reads running/failed/completed state from `store.Tasks.Items`. |
| runtime select | Deferred as direct/synchronous installer action with visible failure notice; no task kind. |
| runtime delete | TUI creates `runtimeDelete` task records after confirmation and Setup/footer read the projection. |
| model download | Added `modelDownload` task kind for TUI-created model download tasks; Setup disables duplicate downloads and shows running/failed/completed state from `store.Tasks.Items`. |
| model delete | Deferred as direct/synchronous confirmed maintenance action with visible failure notice; no task kind. |
| backend probe | TUI creates `backendProbe` task records and Setup/footer read the projection. |
| chat completion | Kept chat-local because existing `ChatSession.Busy`, `Status`, cancel handle, and stream state already provide active/error/cancel visibility without changing public task state. |
| maintenance | Runtime delete is task-backed. Factory reset and model delete remain confirmed direct/synchronous maintenance actions with visible failure notices. |

## Requirements

- WHEN a runtime install/delete, model download, backend probe, runner lifecycle
  operation, setup maintenance action, or chat completion runs, THE SYSTEM SHALL
  either expose visible task state in the TUI or record an explicit inventory
  decision that the operation is fast/synchronous and still surfaces failure.
- WHEN an operation is running, THE SYSTEM SHALL disable duplicate action
  buttons for the same resource using task state rather than page-local boolean
  maps where practical.
- WHEN a task fails or is cancelled, THE SYSTEM SHALL show the failure/cancel
  status in the relevant workspace and keep the app responsive.
- WHEN a task exposes cancel behavior through the existing action API, THE
  SYSTEM SHALL surface a TUI cancel action.
- WHEN task state is serialized through public native state/action APIs, THE
  SYSTEM SHALL keep `API.md` and OpenAPI aligned.

## Acceptance Criteria

- The implementation updates the Required Inventory with actual final coverage
  and any conscious deferrals.
- Setup runtime/model/probe UI reads active state from `store.Tasks.Items` for
  every backing operation that creates task actions.
- Page-local setup task maps are deleted or narrowed to only operations that
  genuinely cannot use store tasks yet, with a `ponytail:` comment naming that
  ceiling and the upgrade path.
- Dashboard or footer shows a compact active/failed task summary.
- Setup shows inline progress/failure for runtime installs, model downloads,
  and backend probes.
- Runners shows runner lifecycle task state next to the selected runner or row.
- Chat shows active completion state and keeps the existing cancel button
  behavior.
- Tests cover task projection into Setup, Dashboard/footer, Runners, and Chat.
- Tests cover at least one operation previously missing from `store.Task`
  coverage if any such operation remains long-running after inventory.
- If task kinds or JSON state shape change, `API.md`,
  `docs/openapi/g0litellama.openapi.json`, and `python3 scripts/check-openapi.py`
  are updated in the same change.
- Fresh screenshots are captured for visible task state and are not committed.

## Out Of Scope

- A new task engine.
- Changing operation ordering or backend behavior.
- New HTTP routes.
- Streaming throttle; the previous spec owns stream batching.
