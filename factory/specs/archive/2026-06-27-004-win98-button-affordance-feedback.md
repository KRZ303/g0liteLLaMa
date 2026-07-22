---
id: win98-button-affordance-feedback
title: Win98-style visible TUI buttons and click feedback
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Win98-Style Visible TUI Buttons And Click Feedback

## Goal

Make clickable TUI actions look like separate buttons with visible press feedback instead of flat text separated by divider characters.

## Evidence

- Screenshots show top and bottom action bars rendered as flat labels separated by vertical bars.
- User wants each button visible as a distinct boxed button, with Win98-like click feedback.

## Scope

This slice owns shared TUI button rendering and mouse feedback for top bars, bottom bars, and action rows in `internal/tui`. It should centralize the smallest shared helper needed so existing controls can adopt one visual style without rewriting every tab.

## Requirements

- WHEN an action is clickable, THE SYSTEM SHALL render it as a distinct button box, not only text separated by `|`.
- WHEN action buttons render in top or bottom bars, THE SYSTEM SHALL keep every button visually separated from neighbors.
- WHEN a button is disabled, THE SYSTEM SHALL render a disabled state that is distinct from enabled and pressed states.
- WHEN the pointer clicks a button, THE SYSTEM SHALL show immediate pressed visual feedback for that click cycle.
- WHEN the click is released or the next frame renders, THE SYSTEM SHALL return the button to normal or selected state.
- WHEN a button is selected/current, THE SYSTEM SHALL show selected state separately from pressed state.
- WHEN terminal width is limited, THE SYSTEM SHALL truncate or hide low-priority button labels without overlapping adjacent UI.
- WHEN a button is activated by keyboard, THE SYSTEM SHALL keep existing keyboard behavior and may show the same pressed feedback if practical.

## Acceptance Criteria

- Bottom action bar buttons render as distinct boxes at a 150x44 viewport.
- Top/status action buttons or tab-like controls that are clickable render as distinct boxes where they act as buttons.
- Existing text-only status fields that are not clickable remain plain status text.
- Mouse click feedback is visible in rendered state tests or E2E screenshots.
- Button rendering is implemented through a shared helper or existing component path, not four copied string styles.
- Hit targets align with visible boxes.
- Add Go tests for enabled, disabled, selected, pressed, and narrow-width button rendering.
- Rendered TUI E2E covers at least one bottom-bar click and one tab/action click showing the pressed state.
- Capture a fresh visible TUI screenshot before finishing implementation and remove temporary screenshot test files.

## Out Scope

- Theme editor.
- Full CSS-like style system.
- New actions or navigation model changes.
