---
id: chat-settings-cog-toolbar
title: Chat settings collapsed behind cog toolbar
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Chat Settings Collapsed Behind Cog Toolbar

## Goal

Replace the wide settings/options row above the chat transcript with one compact settings button beside chat status and tokens-per-second, below chat tabs.

## Evidence

- User requests options above the chat transcript be grouped into one settings/cogwheel button next to the status/tokens-per-second tab and below chat tabs.
- Current chat view exposes several settings controls directly, taking vertical and horizontal space.

## Grill Gate

- Question: Where should the settings button live?
  Recommended answer: same row as chat status and tokens/s, directly below chat session tabs.
- Question: Should the button use a glyph or text?
  Recommended answer: use terminal-safe `Settings` if cog glyph width/style is unreliable; use a cog only if rendered TUI proves stable.
- Question: Should settings content stay the same?
  Recommended answer: yes, only collapse existing controls behind one popover/menu; do not add new settings.

## Requirements

- WHEN Chat renders, THE SYSTEM SHALL show session tabs first, then one compact status row containing status, tokens/s, and one settings button.
- WHEN Chat renders, THE SYSTEM SHALL not show the full settings/options row above the transcript.
- WHEN the user clicks the settings button, THE SYSTEM SHALL open a bounded settings popover/menu containing existing controls: Thinking, Target, System, Temperature, Top P, Max Tokens, Stream, Show/Hide Thinking, and Close where still relevant.
- WHEN the settings popover is open, THE SYSTEM SHALL keep each setting mouse-clickable and keyboard-accessible through existing shortcuts.
- WHEN a setting opens a nested choice/custom editor, THE SYSTEM SHALL keep it bounded and not cover the composer/footer incoherently.
- WHEN viewport is 150x44, THE SYSTEM SHALL keep transcript, optional thinking pane, composer, and bottom bar visible.

## Acceptance Criteria

- Add Go layout tests proving settings controls are hidden until settings button opens.
- Add Go hit tests for settings button and settings popover options.
- Add rendered TUI E2E mouse test opening settings and changing Thinking or Stream.
- Existing chat send, transcript scroll, and session tab tests still pass.
- Capture a fresh Chat screenshot showing tabs, status/tokens row, settings button, transcript, and composer.

## Out Scope

- New settings.
- Chat transcript redesign.
- API/schema changes.
