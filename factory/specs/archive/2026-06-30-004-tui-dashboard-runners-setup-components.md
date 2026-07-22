---
id: tui-dashboard-runners-setup-components
title: Dashboard, Runners, Runner, and Setup page components
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Dashboard, Runners, Runner, And Setup Page Components

## Goal

Migrate the remaining routed non-chat, non-wizard pages into page components:
Dashboard, Setup, Runners overview, and dynamic Runner detail pages.

## Grill Gate

- Decision: keep existing page content and controller behavior.
- Decision: selected runner log scrollbox remains the Runners overview log box.
- Decision: runner detail controls remain Start, Stop, Restart, Edit Cmd, Close.
- Decision: Setup backend toggles remain persisted through current
  `runtime-config` helpers.

## Requirements

- WHEN Dashboard renders runner route choices, THE SYSTEM SHALL use page-owned
  select/dropdown hit targets.
- WHEN Setup renders backend rows, THE SYSTEM SHALL use a `SelectList` with
  selected row, enabled/disabled state, keyboard navigation, and mouse toggle.
- WHEN Runners overview renders role defaults, THE SYSTEM SHALL use route choice
  controls with explicit hit targets.
- WHEN Runners overview renders runner tabs, THE SYSTEM SHALL use reusable
  `Tabs` or `ButtonGroup` components and explicit selected state.
- WHEN selected runner logs render, THE SYSTEM SHALL use `ScrollBox` with
  page-owned hit targets and wheel handling.
- WHEN dynamic Runner page renders controls, THE SYSTEM SHALL render Start,
  Stop, Restart, Edit Cmd, and Close through shared buttons.
- WHEN runner edit panel renders, THE SYSTEM SHALL use a bounded editor
  component or popover with explicit save/cancel behavior.
- WHEN any migrated page receives mouse wheel or click events, THE SYSTEM SHALL
  dispatch through page hits, not rendered text search.

## Acceptance Criteria

- Add `DashboardPage`, `SetupPage`, `RunnersPage`, and `RunnerPage`.
- Root `activeContentView()` delegates these pages through the component path.
- Route selector, setup row toggle, runner tabs, runner log scroll, and runner
  action controls remain mouse-compatible and keyboard-compatible.
- Remove corresponding dashboard, setup, runners, and runner-detail entries
  from `buttonHitRegistry()`.
- Add Go tests for each page's layout, hits, keyboard update path, mouse update
  path, and managed viewport bounds.
- Rendered TUI E2E covers startup dashboard, setup visibility, runner creation,
  runners overview tab selection, route selector, log scroll, and runner action
  controls.
- Capture fresh screenshots for dashboard, setup, runners overview, and runner
  detail pages.

## Out Scope

- Reintroducing Models, Logs, or Settings as routed pages.
- Changing runner lifecycle controller behavior.
- API route changes.
