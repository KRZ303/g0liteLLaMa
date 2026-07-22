---
id: tui-chat-state-submodel
title: Move chat TUI state behind a focused submodel
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Move Chat TUI State Behind A Focused Submodel

## Review Source

`fable-last-words.md` reports that `Model` still owns dozens of flat `chat*`
fields even after the submodel seam was introduced.

## Grill Gate

- Decision: move one cohesive chat state block; do not rewrite the whole TUI.
- Decision: use the existing `tuiSubmodel`/same-package seams rather than a new
  component framework.
- Decision: preserve rendering, keyboard behavior, mouse behavior, and store
  persistence.

## Goal

Reduce root `Model` coupling by moving chat state and mutations into a focused
chat model while keeping visible behavior unchanged.

## Scope

Relevant files:

- `internal/tui/model.go`
- `internal/tui/chat_model.go`
- `internal/tui/chat_api.go`
- `internal/tui/chat_sessions.go`
- `internal/tui/page_chat.go`
- `internal/tui/hits.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN chat state is mutated, THE SYSTEM SHALL mutate it through the focused
  chat state owner instead of direct root `Model.chat*` fields.
- WHEN chat request payloads are built, THE SYSTEM SHALL keep existing
  generation settings and runner selection behavior.
- WHEN chat mouse hit targets are rendered or handled, THE SYSTEM SHALL preserve
  explicit hit target behavior and shall not add new rendered-text discovery.
- WHEN chat sessions persist through the command bus, THE SYSTEM SHALL preserve
  current rollback/error behavior or replace it with a smaller tested helper.

## Acceptance Criteria

- Root `Model` no longer exposes the moved chat state as separate top-level
  `chat*` fields; the state is grouped behind a `chatModel` field or equivalent
  focused owner.
- Chat send, abort, clear, session switch, close, rename, settings, thinking,
  runner selector, scrolling, and streaming behavior remain covered by tests.
- Existing chat E2E scenarios pass without copy/layout regressions.
- Any visible chat movement is accompanied by a fresh screenshot in the
  implementation response; screenshots are not committed.
- No public HTTP, WebSocket, or store schema changes.
- No palette, copy, or layout redesign.

## Out Of Scope

- Moving wizard, runner, setup, or dashboard state.
- Changing chat API schemas.
- Replacing Bubble Tea, bubbles, lipgloss, or the current page system.
