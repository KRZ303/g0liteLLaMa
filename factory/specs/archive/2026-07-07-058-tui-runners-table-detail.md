---
id: tui-runners-table-detail
title: Runners workspace table detail and logs
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Runners Workspace Table Detail And Logs

## Review Source

The review recommends removing per-runner top-level tabs and treating runners
as objects inside the Runners workspace. Current code still renders a `Runner
tabs` row and includes `RunnerPage` behavior for `runner:<id>` tab IDs.

## Grill Gate

- Decision: Runners is one workspace containing a table, selected runner
  detail, actions, and logs.
- Decision: keep existing runner lifecycle actions, selected runner state, and
  `ScrollBox` log behavior.
- Decision: remove dynamic top-level runner tabs rather than hiding them behind
  a compatibility flag unless a test proves a narrower bridge is needed.

## Goal

Replace runner tabs with a stable Runners table/detail/logs workspace.

## Scope

Relevant files:

- `internal/tui/page_runners.go`
- `internal/tui/page_runner.go`
- `internal/tui/shell.go`
- `internal/tui/hits.go`
- `internal/tui/input.go`
- `internal/tui/render.go`
- `internal/tui/model.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN multiple runners exist, THE SYSTEM SHALL show them as rows in the
  Runners workspace, not as top-level tabs.
- WHEN runner rows are rendered, THE SYSTEM SHALL expose at least these columns
  where data exists: `ID`, `Runtime`, `Role`, `Backend`, `State`, `Port`,
  `Route`, and `Task`.
- WHEN a runner row is selected by keyboard or mouse, THE SYSTEM SHALL update
  selected runner detail and logs in place.
- WHEN the selected runner has actions available, THE SYSTEM SHALL expose Start,
  Stop, Restart, Edit Command, and Close actions in the Runners workspace.
- WHEN logs are displayed, THE SYSTEM SHALL keep the existing pinned/manual
  scroll behavior and avoid rebuilding top-level tabs.
- WHEN legacy code requests `runner:<id>`, THE SYSTEM SHALL route to Runners and
  select the runner if it exists.
- WHEN keyboard focus is on the runners table, THE SYSTEM SHALL support
  Up/Down row selection, Enter detail focus or detail toggle, `s` start, `x`
  stop, `r` restart, and `l` log focus for the selected runner.

## Acceptance Criteria

- The visible `Runner tabs` row is removed from Runners.
- Dynamic `runner:<id>` entries are no longer returned by active tab/app lists.
- `RunnerPage` is deleted or reduced to a compatibility shim that routes to
  `RunnersPage`; no normal navigation path renders a top-level runner page.
- Tests cover keyboard row selection, mouse row selection, runner action
  buttons, log scrolling, and legacy `runner:<id>` fallback.
- Tests cover the documented table columns and keyboard shortcuts.
- Bun rendered E2E no longer expects runner top-level tabs and instead verifies
  table/detail/log interaction in Runners.
- Existing runner lifecycle API behavior is unchanged.
- Fresh Runners screenshot evidence is captured and not committed.

## Out Of Scope

- Command palette.
- Task progress projection beyond what earlier specs provide.
- Changing runner controller/server behavior.
- Setup/Launch redesign.
