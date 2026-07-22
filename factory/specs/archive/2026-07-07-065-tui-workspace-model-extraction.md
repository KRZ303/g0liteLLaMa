---
id: tui-workspace-model-extraction
title: TUI workspace model extraction
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Workspace Model Extraction

## Review Source

The review notes that the root `Model` still owns unrelated workspace state:
chat, wizard, setup task maps, dashboard dropdowns, global menu, selected
runner, log viewports, runtime discovery/cache, backend readiness, and more.
The earlier specs stabilize behavior first; this later slice consolidates the
workspace ownership boundaries after the UX surface is less volatile.

## Grill Gate

- Decision: this is a later consolidation spec, not a blocker for the first
  stabilization passes.
- Decision: extract only boundaries that already exist in behavior; do not add a
  second TUI framework.
- Decision: root keeps shell, active workspace, viewport, and shared services.

## Goal

Reduce root `Model` ownership by moving workspace-specific state behind focused
workspace models.

## Scope

Relevant files:

- `internal/tui/model.go`
- `internal/tui/shell.go`
- `internal/tui/page_dashboard.go`
- `internal/tui/page_chat.go`
- `internal/tui/page_runners.go`
- `internal/tui/page_wizard.go`
- `internal/tui/page_setup.go`
- `internal/tui/component.go`
- `internal/tui/render.go`
- `internal/tui/input.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN the root model handles global input, THE SYSTEM SHALL keep ownership of
  shell state, active workspace, viewport size, command palette/global menu,
  and shared store/runtime services.
- WHEN Chat state changes, THE SYSTEM SHALL keep chat sessions, composer,
  stream state, chat scroll, and chat-local controls inside a Chat workspace
  model.
- WHEN Launch state changes, THE SYSTEM SHALL keep wizard selections, option
  pages, command editing, dropdowns, and launch-local modals inside a Launch
  workspace model.
- WHEN Setup state changes, THE SYSTEM SHALL keep setup readiness and
  setup-local confirmation/editor state inside a Setup workspace model.
- WHEN Runners state changes, THE SYSTEM SHALL keep selected runner, table
  focus, and log viewport state inside a Runners workspace model.
- WHEN Dashboard state changes, THE SYSTEM SHALL keep dashboard dropdown and
  route-selection state inside a Dashboard workspace model.
- WHEN workspaces interact, THE SYSTEM SHALL use explicit root commands or
  shared services rather than direct access to another workspace's internal
  fields.

## Acceptance Criteria

- Root `Model` no longer directly owns fields such as `chat`, `wizard`,
  `setupRuntimeTasks`, `setupModelTasks`, `setupProbeTasks`,
  `dashboardRunnerDropdown`, or workspace-local log/input state unless an
  acceptance note explains a deliberate temporary bridge.
- Each workspace has a focused `Update`, `Layout`, and `View` or frame-output
  boundary compatible with existing `Component`/frame primitives.
- No feature workspace reads or writes another workspace's internal fields
  directly.
- Tests cover cross-workspace transitions that preserve Chat, Launch, Setup,
  Runners, and Dashboard state.
- Rendered TUI E2E remains passing.
- Fresh screenshots are captured only if visible behavior changes and are not
  committed.

## Out Of Scope

- Visual redesign.
- New workspace features.
- Moving TUI code into new packages unless an existing file split becomes
  required for reviewability.
- Public API or OpenAPI changes.
