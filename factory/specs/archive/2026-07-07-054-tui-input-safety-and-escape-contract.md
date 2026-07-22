---
id: tui-input-safety-and-escape-contract
title: TUI input safety and Escape behavior contract
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Input Safety And Escape Behavior Contract

## Review Source

The UI stabilization review reports two sharp TUI bugs: several text editing
paths delete the last byte instead of the last rune, and `Esc` can quit the app
from normal chat or shell state. Current code still has byte-slice backspace
paths in `internal/tui/input.go` and `internal/tui/page_chat.go`, while
`internal/tui/page_chat.go` and `internal/tui/input.go` still return
`tea.Quit` for plain `Esc` in normal states.

## Grill Gate

- Decision: fix the shared unsafe behavior first, before larger layout or
  navigation refactors.
- Decision: prefer existing `TextAreaField` for multiline fields already close
  to that component, and use a small same-package rune-safe helper where
  replacing the field would widen scope.
- Decision: `Ctrl+C` and explicit Quit remain quit paths. `Esc` closes or
  blurs the topmost local UI state and otherwise no-ops.
- Decision: do not change visual styling in this slice except copy that still
  claims `Esc Quit`.

## Goal

Make TUI text deletion UTF-8 safe and prevent accidental application exit from
plain `Esc`.

## Scope

Relevant files:

- `internal/tui/input.go`
- `internal/tui/page_chat.go`
- `internal/tui/shell.go`
- `internal/tui/model.go`
- `internal/tui/textareafield.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN a user presses Backspace or `Ctrl+H` in a custom TUI input field, THE
  SYSTEM SHALL delete the previous rune without corrupting UTF-8 text.
- WHEN the field is already backed by `TextAreaField`, THE SYSTEM SHALL delegate
  editing to that component instead of adding parallel string mutation.
- WHEN a user presses `Esc` while a popup, menu, modal, dropdown, command
  editor, runtime editor, runner editor, setup confirmation, zombie prompt, or
  chat local mode is open, THE SYSTEM SHALL close or blur that local state
  without quitting.
- WHEN a user presses `Esc` in normal Dashboard, Chat, Runners, Launch, or Setup
  workspace state, THE SYSTEM SHALL keep the application running.
- WHEN a user presses `Ctrl+C`, THE SYSTEM SHALL still quit.
- WHEN footer/menu copy advertises quit behavior, THE SYSTEM SHALL name
  `Ctrl+C` or explicit Quit rather than `Esc Quit`.

## Acceptance Criteria

- All production backspace paths in `internal/tui/input.go` and
  `internal/tui/page_chat.go` avoid `value[:len(value)-1]` style deletion.
- A guard test or repo validation check fails if production TUI code deletes
  user-controlled text by slicing off the last byte, including renamed-variable
  forms equivalent to `[:len(x)-1]`.
- A tested helper such as `dropLastRune` exists only if a Bubbles field is not a
  smaller local change for that input path.
- Tests cover Unicode backspace in runner edit, runtime edit, chat draft, chat
  custom numeric value, and setup confirmation input where those paths exist.
- Tests cover plain `Esc` in normal Dashboard and Chat states and assert it does
  not return `tea.Quit`.
- Tests cover `Esc` closing at least one modal/dropdown/editor state without
  quitting.
- Footer/global menu/help copy no longer advertises plain `Esc` as quit.
- Rendered TUI E2E still covers chat input and at least one modal/dropdown
  close path.
- Fresh screenshots are captured for any visible footer/menu copy change and
  are not committed.

## Out Of Scope

- Grapheme-cluster editing beyond rune safety.
- Full chat composer replacement.
- Layout redesign, palette changes, or command palette work.
- Removing per-runner tabs.
