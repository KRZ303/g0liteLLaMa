---
id: tui-five-workspace-contract
title: TUI five-workspace navigation contract
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Five-Workspace Navigation Contract

## Review Source

The review reports competing navigation models: bottom app bar, top/internal
tabs, dynamic per-runner tabs, nested chat sessions, context menus, and command
rail hints. The agreed structure-first direction is to lock the primary model
to five workspaces before removing runner tabs and adding a command palette.

## Grill Gate

- Decision: the five primary workspaces are Dashboard, Chat, Runners, Launch,
  and Setup.
- Decision: this slice defines navigation and persistence compatibility; the
  next slice removes the per-runner tab UI.
- Decision: persisted `runner:<id>` active tab values migrate to `runners` and
  preserve selected runner state when possible.
- Decision: keep visual styling stable.
- Decision: use typed workspace identifiers at the TUI boundary so new code
  does not add more stale string tab states.

## Goal

Make root navigation unambiguously workspace-based.

## Scope

Relevant files:

- `internal/tui/shell.go`
- `internal/tui/model.go`
- `internal/tui/input.go`
- `internal/tui/page_runners.go`
- `internal/tui/page_runner.go`
- `internal/store/store.go`
- `internal/store/reducers.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN the user presses `1` through `5`, THE SYSTEM SHALL switch to Dashboard,
  Chat, Runners, Launch, and Setup respectively.
- WHEN the user cycles with Tab/Shift+Tab or Left/Right in root navigation
  state, THE SYSTEM SHALL cycle only through those five workspaces.
- WHEN persisted UI/settings active tab is `runner:<id>`, THE SYSTEM SHALL
  migrate to the Runners workspace and select that runner if it exists.
- WHEN a runner is created or edited, THE SYSTEM SHALL return to the Runners
  workspace and select the affected runner without making it a top-level app.
- WHEN the current active tab is unknown, THE SYSTEM SHALL fall back to
  Dashboard.
- WHEN new root workspace code is added, THE SYSTEM SHALL use a typed
  `WorkspaceID` and constants for Dashboard, Chat, Runners, Launch, and Setup
  instead of raw string literals at call sites.

## Acceptance Criteria

- Define a same-package `WorkspaceID` type with constants for Dashboard, Chat,
  Runners, Launch, and Setup.
- `shellApps()` and root tab cycling expose only the five workspaces.
- Persisted active-tab load handles legacy `runner:<id>`, `models`, and other
  stale tab IDs without panic or blank view.
- Existing app key tests are updated to the five-workspace mapping.
- Tests cover legacy `runner:<id>` migration to Runners plus selected runner.
- Tests cover runner create/update returning to Runners without a dynamic
  top-level tab.
- Rendered TUI E2E navigation scenarios pass.
- Fresh screenshots are captured for the five workspace footer/navigation state
  and are not committed.

## Out Of Scope

- Removing the visible runner tab row inside Runners.
- Runners table/detail redesign.
- Command palette.
- Setup or Launch simplification.
