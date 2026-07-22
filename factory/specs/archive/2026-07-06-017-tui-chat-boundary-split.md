---
id: tui-chat-boundary-split
title: Split TUI chat page state and rendering boundaries
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Split TUI Chat Page State And Rendering Boundaries

## Grill Gate

- Decision: full hotspot pass includes TUI hotspot files.
- Decision: risk-first means visible behavior must be screenshot/E2E verified
  after each TUI boundary move.
- Assumption: the existing submodel framework is the preferred local pattern for
  carving TUI code; do not invent a new component system.

## Goal

Reduce chat TUI maintenance risk by moving cohesive chat page state,
request-building, and rendering helpers behind focused same-package boundaries
without changing visible behavior.

## Scope

This slice owns the chat page boundary in the TUI.

Relevant files:

- `internal/tui/page_chat.go`
- `internal/tui/chat_api.go`
- `internal/tui/model.go`
- `internal/tui/submodel.go`
- new `internal/tui/chat_model.go` or equivalent
- new `internal/tui/chat_render.go` or equivalent
- `internal/tui/*_test.go`
- `e2e/*tui*`

## Acceptance Criteria

- Chat request payload construction remains in one tested place, including
  generation settings and long SSE line handling.
- Chat page rendering helpers are separated from network request code.
- Any root `Model` delegation uses the existing submodel seam rather than a new
  abstraction.
- Keyboard and mouse behavior for session tabs, send/cancel, settings controls,
  and scrolling remains unchanged.
- Rendered TUI E2E passes.
- A fresh screenshot is captured for any visible chat rendering move and is
  reported in the implementation response; do not commit screenshot artifacts.
- No palette, copy, or layout redesign is included.

## Out Of Scope

- Changing chat API schemas.
- Reworking the store or command bus.
- Replacing Bubble Tea, bubbles, or lipgloss imports.
