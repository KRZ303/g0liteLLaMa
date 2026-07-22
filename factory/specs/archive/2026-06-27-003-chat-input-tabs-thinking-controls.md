---
id: chat-input-tabs-thinking-controls
title: Chat input, close tabs, thinking, send and abort controls
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Chat Input, Close Tabs, Thinking, Send And Abort Controls

## Goal

Fix Chat regressions that make normal typing and session control unreliable: numbers must type into the composer, thinking text must stay readable, chat tabs need close buttons, and the composer needs visible send and abort controls.

## Evidence

- Screenshot shows chat tabs without close controls.
- Screenshot shows thinking stream text/background corruption.
- Screenshot shows composer with text labels instead of right-side send/abort controls.
- User reports number input is intercepted by actions instead of inserted into Chat text.

## Scope

This slice owns Chat tab input routing, session tab close affordances, thinking stream rendering, and composer controls in `internal/tui`. Reuse existing chat session, scrollbox, and text area behavior. Do not redesign the full Chat layout beyond these regressions.

## Requirements

- WHEN Chat composer has focus and the user types any digit `0` through `9`, THE SYSTEM SHALL insert that digit into the composer text.
- WHEN Chat composer has focus and the user types printable characters, THE SYSTEM SHALL prefer text entry over global actions unless an explicit command mode is active.
- WHEN global action shortcuts exist, THE SYSTEM SHALL not steal normal printable input from the focused composer.
- WHEN session tabs render, THE SYSTEM SHALL show an `X` close target inside each closable chat tab.
- WHEN the user clicks a chat tab `X`, THE SYSTEM SHALL close that session using existing close-session behavior.
- WHEN closing the active session, THE SYSTEM SHALL select a predictable neighbor or create a blank session if none remain.
- WHEN a chat request is idle, THE SYSTEM SHALL show a visible `>` send button at the right corner of the composer.
- WHEN a chat request is running, THE SYSTEM SHALL show a visible `X` abort button at the right corner of the composer.
- WHEN the user clicks `>`, THE SYSTEM SHALL send the current composer draft.
- WHEN the user clicks abort `X`, THE SYSTEM SHALL cancel the running request and keep partial assistant text if any.
- WHEN thinking stream content renders, THE SYSTEM SHALL use readable foreground/background styling and stay clipped inside its panel.
- WHEN thinking content scrolls, THE SYSTEM SHALL keep scrollbar/background rendering coherent.

## Acceptance Criteria

- Digits type into the composer in Chat instead of triggering actions.
- Existing explicit keyboard shortcuts still work when Chat composer is not focused.
- Chat tab close `X` is visible, mouse-clickable, and keyboard-accessible.
- The close target does not accidentally select the tab when the intended action is close.
- Composer send `>` and abort `X` controls are boxed or otherwise visually distinct.
- Send is disabled or harmless when the draft is empty.
- Abort is shown only while a request is in progress.
- Thinking stream no longer paints dark unreadable blocks over light text or leaks background outside its panel.
- Add Go tests for digit input, printable input precedence, close-tab behavior, send button, abort button, and thinking panel rendering bounds.
- Rendered TUI E2E covers typing digits, sending with `>`, aborting with `X`, and closing a chat tab.
- Capture a fresh visible TUI screenshot before finishing implementation and remove temporary screenshot test files.

## Out Scope

- Rich chat transcript redesign.
- New slash commands.
- API schema changes unless existing chat action schemas must change.
