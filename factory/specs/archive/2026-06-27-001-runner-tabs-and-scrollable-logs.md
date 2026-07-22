---
id: runner-tabs-and-scrollable-logs
title: Runner tabs below dashboard and scrollable logs
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Runner Tabs Below Dashboard And Scrollable Logs

## Goal

Make the Runners tab usable when multiple runners exist: runner tabs live below the info dashboard, and each runner log window scrolls like Chat transcript instead of acting like static text.

## Evidence

- Screenshot shows the Runners tab with only a dashboard panel and no per-runner tab strip below it.
- User reports log windows should be scrollable like Chat.

## Scope

This slice owns Runners tab layout and runner log viewing behavior in `internal/tui`. It should reuse existing `ScrollBox` and layout primitives. It does not change runner lifecycle APIs or runtime startup behavior unless existing actions are already wired and only need UI exposure.

## Requirements

- WHEN the Runners tab renders, THE SYSTEM SHALL show the runner info dashboard at the top.
- WHEN at least one runner exists, THE SYSTEM SHALL show runner tabs directly below the dashboard.
- WHEN a runner tab is selected, THE SYSTEM SHALL show that runner's logs in a bounded scrollable log window.
- WHEN log content exceeds the log window height, THE SYSTEM SHALL keep logs inside the log window and expose scrollbar feedback.
- WHEN the user scrolls a runner log window with mouse wheel or keyboard navigation, THE SYSTEM SHALL update only that log viewport.
- WHEN the active runner receives new log lines while pinned at bottom, THE SYSTEM SHALL auto-scroll to the newest log line.
- WHEN the user has manually scrolled away from the bottom, THE SYSTEM SHALL preserve that scroll position while new log lines arrive.
- WHEN no runners exist, THE SYSTEM SHALL render a compact empty state without leaving broken tab controls.

## Acceptance Criteria

- Runner tabs appear below the dashboard, not only in the global bottom action bar.
- Runner log content uses existing scroll behavior compatible with Chat transcript semantics.
- Mouse click selects runner tabs.
- Mouse wheel scrolls the selected runner log window.
- Keyboard navigation can switch runner tabs and scroll logs.
- Long log lines are wrapped or clipped inside the log window and cannot corrupt adjacent panels, footer, or dashboard.
- Viewport resize recomputes dashboard, tabs, and log window bounds.
- Add Go tests for no runners, one runner, multiple runners, long log lines, and pinned-bottom vs manual-scroll behavior.
- Rendered TUI E2E covers selecting a runner tab and scrolling its logs.
- Capture a fresh visible TUI screenshot before finishing implementation and remove temporary screenshot test files.

## Out Scope

- New runner lifecycle actions.
- Log persistence changes.
- API schema changes.
