---
id: tui-context-action-popovers
title: TUI context action popovers
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Context Action Popovers

## Grill Gate

- Decision: build after `tui-shell-taskbar-navigation` and preferably after `chat-runner-session-controls`.
- Decision: right-click actions belong in popovers, not hidden key-only flows.
- Decision: taskbar app buttons, runner inner tabs, and chat inner tabs should all have right-click actions.
- Decision: runner-tab right-click popover mirrors actions visible inside the runner tab.
- Decision: chat-tab right-click popover includes the action to change the underlying runner.
- Open question: none.

## Execution Protocol

- The supervisor MUST stage and execute this spec through Loop Factory.
- The supervisor MUST delegate implementation to a scoped implementer subagent.
- The implementer subagent prompt MUST require using `caveman` and `ponytail` skills.
- The supervisor MUST delegate review/validation to an independent reviewer-validator subagent after implementation.
- The reviewer-validator subagent prompt MUST require using `caveman` and `ponytail` skills.
- The supervisor owns scope control, verification commands, git staging/commit/push decisions, and final reporting.
- Subagents MUST NOT widen scope beyond this spec or edit unrelated files.

## Goal

Make actions discoverable from the things they act on: right-clicking taskbar apps, runner tabs, and chat tabs should open compact action popovers.

## Scope

This slice owns TUI right-click hitboxes and context popovers for shell taskbar apps, runner inner tabs, and chat inner tabs. It should reuse existing `Popover` and button-hit plumbing.

## Requirements

- WHEN the user right-clicks a taskbar app, THE SYSTEM SHALL open a context popover for that app.
- WHEN the user right-clicks a runner inner tab, THE SYSTEM SHALL open a popover with the same actions visible inside that runner view.
- WHEN the user right-clicks a chat inner tab, THE SYSTEM SHALL open a popover with chat session actions and runner-switch action.
- WHEN a context popover is open, THE SYSTEM SHALL keep it bounded inside the viewport.
- WHEN the user clicks outside a context popover or presses Esc, THE SYSTEM SHALL close it.
- WHEN the user selects an action inside a context popover, THE SYSTEM SHALL execute the existing action path and close the popover.

## Acceptance Criteria

- Add right-click hit targets for taskbar app buttons.
- Add right-click hit targets for runner inner tabs.
- Add right-click hit targets for chat inner tabs.
- Taskbar app popovers include only app-relevant actions; no speculative actions.
- Runner tab popover includes existing runner actions: start, stop, restart, edit command, close, and existing inspect/open controls already shown in the runner tab.
- Chat tab popover includes select, rename if already supported, close, new, and change runner.
- Context popovers use existing `Popover` styling and bounded layout.
- Existing left-click navigation and action behavior remains unchanged.
- Go tests cover hit detection and action dispatch for each popover family.
- Rendered TUI E2E covers right-click runner tab action popover and right-click chat tab change-runner action.
- Capture fresh screenshot evidence and remove temporary screenshot tests before finishing.

## Out Scope

- New runner actions not already present elsewhere.
- Full command palette.
- Thinking stream display.
- Palette restyling beyond context popover fit.
- API changes.
