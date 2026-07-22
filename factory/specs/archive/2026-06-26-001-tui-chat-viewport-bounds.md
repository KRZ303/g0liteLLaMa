---
id: tui-chat-viewport-bounds
title: TUI chat viewport bounds and pinned bottom bar
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Chat Viewport Bounds And Pinned Bottom Bar

## Grill Gate

- Decision: fix the Chat regression at render/layout boundaries, not by adding another chat mode.
- Decision: no horizontal scrolling or terminal-width expansion for Chat; long text wraps or clips inside the transcript box.
- Decision: the global bottom action bar is a hard viewport invariant for every TUI tab.
- Decision: reuse existing `ScrollBox`, clipping, wrapping, and footer pinning helpers where possible.
- Decision: no new dependencies.

## Evidence

- Current screenshot shows long Chat assistant lines extending past the transcript box, corrupting scrollbar/background rendering, and pushing the Chat composer/input below the terminal edge.
- Archived `chat-session-scroll-composer-redesign` already required sticky composer and long response containment, so this slice is a regression guard.
- Existing `TestChatViewKeepsComposerAndFooterPinnedUnderGrowth` covers many normal lines, but does not cover hostile long unbroken/styled message lines.

## Goal

Make Chat and the global TUI shell impossible to expand past the configured terminal viewport. Long Chat content must stay inside the transcript scroll area, the Chat composer must remain directly above the bottom action bar, and the bottom action bar must stay on the final terminal row in every tab.

## Scope

This slice owns TUI rendering/layout invariants in `internal/tui`, with the Chat tab as the primary failing path. It may touch shared view helpers when that is the smallest root-cause fix for every tab.

## Requirements

- THE SYSTEM SHALL render `Model.View().Content` with exactly `Model.height` rows when managed screen mode has a positive height.
- THE SYSTEM SHALL NOT render any visible row wider than `Model.width` for managed TUI screens.
- THE SYSTEM SHALL keep the bottom action bar on row `Model.height - 1` for Dashboard, Launch Wizard, Setup, Chat, runner tabs, and visible modal/popover states.
- WHEN Chat contains long assistant, user, error, streaming, markdown, or unbroken-token message text, THE SYSTEM SHALL keep the rendered message content inside the transcript box width.
- WHEN Chat content exceeds available vertical space, THE SYSTEM SHALL allocate overflow to the transcript `ScrollBox`, not to the whole screen.
- WHEN Chat renders any transcript size, THE SYSTEM SHALL keep the composer/input visible directly above the bottom action bar.
- WHEN the terminal is resized smaller, THE SYSTEM SHALL shrink or clip scrollable content before hiding the composer or bottom action bar.
- WHEN Chat settings, command popups, system prompt editor, or custom value editor contain long text, THE SYSTEM SHALL clamp them inside the viewport.
- WHILE Chat is pinned to bottom during streaming, THE SYSTEM SHALL keep auto-scroll behavior without increasing the rendered screen height.
- WHILE a user has manually scrolled away from bottom, THE SYSTEM SHALL preserve manual scroll-away behavior without increasing the rendered screen height.

## Acceptance Criteria

- Chat message line rendering wraps or clips long words/markdown/styled strings to the transcript content width before passing them to `ScrollBox`.
- Chat transcript box, scrollbar, settings line, and composer all render at bounded width for narrow, normal, and wide terminal sizes.
- Chat vertical layout reserves footer and composer space first, then gives remaining rows to the transcript with a sensible minimum.
- Add Go tests with pathological Chat content:
  - one very long unbroken assistant token,
  - long markdown paragraph text,
  - multiline composer draft,
  - long settings/system prompt text,
  - streaming append while pinned and while scrolled away.
- Add or extend a shared Go invariant test that iterates all primary TUI tabs and asserts:
  - rendered line count equals configured height,
  - every rendered line width is at most configured width,
  - bottom row contains the action bar.
- Rendered TUI E2E covers Chat with a long response at the screenshot-sized viewport (`150x44`) and asserts the composer and bottom bar remain visible.
- Visible TUI verification captures a fresh screenshot using `skills/tui-model-screenshot/SKILL.md` or equivalent rendered terminal evidence, then removes any temporary screenshot test file.
- Existing Chat mouse/keyboard behavior remains intact.

## Out Scope

- New Chat session UX.
- API changes.
- Rich markdown rendering.
- Full TUI component tree rewrite.
