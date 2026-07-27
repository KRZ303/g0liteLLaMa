---
id: tui-update-path-nonblocking
title: Finish F2 - remove the remaining blocking HTTP from Bubble Tea Update
status: archived
agent: claude
verification:
  - (cd tui && go test ./... -count=1)
  - (cd tui && go test -race ./...)
  - go test ./...
  - bun run e2e:tui
  - python3 scripts/check-architecture.py
  - scripts/validate.sh
---

# Finish F2 — No Blocking HTTP On The Update Path

## Review Source

`opusreview.md` P1-4 and P2-8. F2 (commit `7c9ff22`) converted the tick-driven
refresh but left every user-action-driven call synchronous, so its acceptance
criterion is met for the tick path only.

## Goal

No code path reachable from `Model.Update` performs a blocking network call.

## Dependencies

- None, but it is easier after `appboot-composition-root` only if that lands
  first; do not wait on it.

## Scope

- `tui/shell.go` (`setActiveTab` at `:372` — a blocking `apiDispatchAction`
  POST on every tab switch, reachable from both key and mouse handlers)
- `tui/task_projection.go:194`
- `tui/setup_api.go:361`
- `tui/chat_sessions.go:302,399,526,578`
- `tui/page_install.go:271,294`
- `tui/model.go` (message types, single-flight bookkeeping, error rendering)
- `tui/render.go` for the error surface

## Requirements

- WHEN a user action requires a network call, THE SYSTEM SHALL return a
  `tea.Cmd` that performs it off the event loop and delivers the result as a
  `tea.Msg`, following the pattern F2 established for `refreshMsg` /
  `setupDataMsg` / `launchDiscoveryMsg`.
- WHEN a `tea.Cmd` performs a request, THE SYSTEM SHALL use the model context,
  never `context.Background()`. `cancelRunnerTask` currently uses
  `context.Background()`, so Ctrl-C cannot interrupt it.
- WHEN an action's result arrives, THE SYSTEM SHALL apply it without clobbering
  state the user changed in the interim. An in-flight `refreshMsg` carrying a
  pre-mutation `Settings.ActiveTab` can today revert a tab the user just
  selected.
- WHEN a data fetch or action fails, THE SYSTEM SHALL render the error
  somewhere the user can see it. `m.dataError` and `launchDiscoveryError` are
  written today and read by no view, so API-level failures — which F2
  deliberately excluded from the connection banner — are silently swallowed.
- WHEN the mirror listener fires, THE SYSTEM SHALL avoid a full deep state
  clone plus complete reprojection per event. The listener fires per log line;
  coalesce or diff so a chatty runner does not dominate the render loop.

## Acceptance Criteria

- A test proves tab switching issues no synchronous request: assert `Update`
  returns promptly against a server that never responds, and prove the test
  fails against the pre-fix `setActiveTab`.
- A test per remaining call site proves the same, or one table-driven test
  covering all of them.
- A test proves a stale `refreshMsg` does not revert a newer local tab
  selection.
- A test proves a failed fetch produces visible text in `Model.View().Content`.
- A benchmark or counting test proves N mirror events no longer cause N full
  reprojections.
- `bun run e2e:tui` stays at 36/36.
- Fresh screenshot of the visible error surface, per `AGENTS.md`. Do not commit
  the screenshot.

## Out Of Scope

- The connection banner semantics from F3 — unchanged. API errors must still
  not escalate the banner.
- Changing the action-bus protocol.
