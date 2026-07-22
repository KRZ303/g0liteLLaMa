---
id: tui-chat-page-component-rewrite
title: Chat page component rewrite
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Chat Page Component Rewrite

## Goal

Move Chat into a real `ChatPage` parent model with child components for session
tabs, status, settings, transcript, thinking stream, composer, and popovers.
The composer must never be cropped by transcript or thinking history.

## Grill Gate

- Decision: composer and footer are hard viewport invariants.
- Decision: transcript receives leftover height after fixed chat controls.
- Decision: every chat visible control must be mouse-compatible.
- Decision: chat remains backed by existing sessions/store and streaming code.

## Requirements

- WHEN Chat renders, THE SYSTEM SHALL lay out fixed zones first: sessions, status
  row, settings toolbar, composer, and shell footer.
- WHEN remaining height is computed, THE SYSTEM SHALL give it to transcript and
  optional thinking scrollboxes without hiding the composer.
- WHEN Chat history grows, THE SYSTEM SHALL scroll inside `ScrollBox`, not grow
  the page beyond viewport.
- WHEN thinking stream is visible, THE SYSTEM SHALL allocate bounded rows and
  preserve composer visibility.
- WHEN Chat settings render, THE SYSTEM SHALL render each setting as a reusable
  button or select control with owned hit targets.
- WHEN session tabs render, THE SYSTEM SHALL render tab selection and close as
  explicit button/tab hit targets.
- WHEN idle composer renders, THE SYSTEM SHALL show a visible `>` send button
  owned by the composer component.
- WHEN a request is running, THE SYSTEM SHALL show a visible `X` abort button
  owned by the composer component.
- WHEN user clicks send, abort, settings, session tab, close, transcript
  scrollbar, or input, THE SYSTEM SHALL dispatch through `ChatPage.Hits()`.
- WHEN user types printable characters in focused composer, THE SYSTEM SHALL
  treat them as text unless explicit slash command popup is active.
- WHEN popovers render for settings, commands, custom values, or system prompt,
  THE SYSTEM SHALL use the shared `Popover` component and stay inside viewport.

## Acceptance Criteria

- Add `ChatPage` and child component structs in `internal/tui` with layout,
  view, update, and hit target ownership.
- Remove chat-specific hitbox entries from `buttonHitRegistry()` except a
  temporary compatibility shim if needed for one commit.
- Chat send, abort, session close, settings dropdown, command popup, transcript
  scrolling, and thinking toggle work with mouse and keyboard.
- Existing chat session persistence and streaming behavior remain intact.
- Add Go tests for composer-first vertical allocation, transcript overflow,
  thinking pane bounds, hit target alignment, printable input, send, abort,
  session close, and settings popover layout.
- Rendered TUI E2E covers chat typing, send button, abort button, close tab,
  settings dropdown, long response, and 150x44 viewport composer visibility.
- Capture fresh screenshots for idle chat, long transcript chat, and thinking
  pane chat.

## Out Scope

- Rich markdown rendering.
- New chat commands.
- API changes.
