---
id: tui-runners-dashboard-api-migration
title: TUI-lift phase 3 - Runners and Dashboard workspaces over the API
status: archived
agent: codex
verification:
  - go test ./internal/tui/... ./internal/server/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 3 - Runners And Dashboard Workspaces Over The API

## Review Source

Runners and Dashboard pages (`internal/tui/page_runners.go`, `page_runner.go`,
`page_dashboard.go`) act on runners through in-process `control` interfaces and
render from `bus.State()`. HTTP equivalents already exist (`/g0litellama/v1/`
runners, status, hardware, launches, ws logs). This is the first page flip and
sets the migration pattern for the remaining workspaces.

## Grill Gate

- Decision: runner actions (start/stop/restart/create/edit/delete) go through
  the existing HTTP routes; runner state and logs come from the mirror and the
  WS subscription.
- Decision: any missing projection/endpoint discovered here is added to the
  server in this spec, with `API.md` and OpenAPI updated in the same change.
- Decision: rendered TUI behavior is preserved; this is a transport swap, not
  a redesign.

## Goal

Runners and Dashboard workspaces render and act exclusively through
`pkg/apiclient` plus the projection mirror, with zero reads of
`bus.State()` or in-process controller calls remaining in these pages.

## Dependencies

- `tui-projection-state-mirror`

## Scope

Relevant files:

- `internal/tui/page_runners.go`, `page_runner.go`, `page_dashboard.go`,
  `task_projection.go`, related commands/messages files
- `internal/server/` + `API.md` + `docs/openapi/g0litellama.openapi.json` for
  any gap-filling projections
- rendered TUI E2E under `e2e/`

## Requirements

- WHEN a runner action is triggered from these pages, THE SYSTEM SHALL issue
  the corresponding HTTP request and reflect progress through task
  projections from the mirror, including failure surfaces.
- WHEN runner logs are shown, THE SYSTEM SHALL stream them over the WS
  subscription instead of the in-process log source.
- WHEN the Dashboard renders health/status, THE SYSTEM SHALL read only mirror
  state fed by status snapshots and committed events.
- Every mouse and keyboard interaction currently available on these pages
  SHALL keep working unchanged.

## Acceptance Criteria

- No `store.CommandBus` reads and no `control.RunnerController` /
  `control.RuntimeController` calls remain in the three migrated page files
  and their direct helpers.
- Gap endpoints (if any) are documented in `API.md`, present in OpenAPI, and
  covered by server tests.
- Rendered TUI E2E for runners/dashboard stays green; a fresh screenshot of
  the Runners and Dashboard workspaces is captured (not committed).
- Direct `Model.Update` tests updated to drive the pages through client-backed
  messages rather than bus fixtures.

## Out Of Scope

- Chat, Launch, Setup, Benchmark pages.
- Removing the in-process wiring from `tui.Run` (later spec).
- Any visual redesign.
