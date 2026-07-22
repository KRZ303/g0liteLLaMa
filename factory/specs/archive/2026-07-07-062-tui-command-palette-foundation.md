---
id: tui-command-palette-foundation
title: TUI command palette foundation
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Command Palette Foundation

## Review Source

The review recommends a keyboard-first command palette for common operator
actions after the workspace model is stable. This slice adds only the palette
foundation and dispatches through existing handlers.

## Grill Gate

- Decision: use `Ctrl+K` for the command palette.
- Decision: start with existing actions only; no new backend capabilities.
- Decision: keep Setup and Launch visual cleanup in separate later specs.
- Decision: simple substring filtering is enough.

## Goal

Add a minimal command palette that exposes common workspace and runner actions
without duplicating business logic.

## Scope

Relevant files:

- `internal/tui/shell.go`
- `internal/tui/input.go`
- `internal/tui/hits.go`
- `internal/tui/model.go`
- `internal/tui/page_chat.go`
- `internal/tui/page_runners.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Command Semantics

- `create runner`: switch to Launch and focus the default create flow; do not
  start a runner until the existing Launch start handler runs.
- `download required models`: use the same Setup source and missing-required
  model selection as the existing Setup download action.
- `start selected runner`, `stop selected runner`, and `restart selected
  runner`: use the selected runner in the Runners workspace.
- `quit`: dispatch the existing explicit Quit path. If active task handling
  already has a confirmation path, reuse it; otherwise keep the current explicit
  quit behavior unchanged.

## Requirements

- WHEN the user presses `Ctrl+K`, THE SYSTEM SHALL open a command palette
  overlay without changing the active workspace.
- WHEN the palette is open, THE SYSTEM SHALL support filtering by typed text,
  selecting with Up/Down, executing with Enter, and closing with `Esc`.
- WHEN commands are listed, THE SYSTEM SHALL include switch workspace, start
  selected runner, stop selected runner, restart selected runner, create runner,
  download required models, run backend probes, new chat, and quit where those
  commands are available.
- WHEN a command is unavailable, THE SYSTEM SHALL hide it or show it disabled
  with a clear reason.
- WHEN a command executes, THE SYSTEM SHALL dispatch through existing TUI
  handlers rather than duplicating runner/setup/chat business logic.

## Acceptance Criteria

- `Ctrl+K` opens the palette from each primary workspace.
- Palette filtering, Up/Down selection, Enter execution, and `Esc` close are
  covered by Go tests.
- Palette commands dispatch through existing TUI handlers and do not duplicate
  runner/setup/chat business logic.
- Unavailable commands are hidden or disabled with tested reasons.
- `Esc` closes the palette without quitting.
- Bun rendered E2E covers command palette open/filter/execute.
- Fresh command palette screenshot evidence is captured and not committed.

## Out Of Scope

- Setup checklist redesign.
- Launch default-path redesign.
- New server capabilities or routes.
- Fuzzy ranking beyond simple substring matching.
- Full visual redesign or palette restyle.
- Reintroducing per-runner tabs.
