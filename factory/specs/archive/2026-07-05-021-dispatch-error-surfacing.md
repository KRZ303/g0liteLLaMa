---
id: dispatch-error-surfacing
title: Dispatch errors are surfaced to callers and UI
status: archived
agent: codex
verification:
  - go test ./internal/tui -run 'Test(ChatCompletionRestoresOnDispatchFailure|ChatThinkingToggleRestoresOnDispatchFailure|ChatSettingRestoresOnDispatchFailure|CreateChatSessionSurfacesDispatchFailure)' -count=1
  - go test ./internal/server -run TestProxyObservationLogsDispatchFailureAndPreservesTraffic -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Dispatch Errors Are Surfaced To Callers And UI

## Grill Gate

- Decision: treat this as `P3-7` from the verified TUI/store and proxy/service
  review.
- Decision: surface existing dispatch failures through logs, API errors, or TUI
  notices; do not build a new error framework.
- Assumption: ignored dispatch failures can create false local UI state after a
  rejected action.

## Goal

Stop silently ignoring command bus dispatch failures in proxy observation and
TUI flows.

## Scope

This slice owns call sites that currently drop dispatch errors after issuing
store actions.

Relevant files:

- `internal/server/observe.go`
- `internal/tui/model.go`
- `internal/tui/store/*`
- `internal/server/*_test.go`
- `internal/tui/*_test.go`

## Acceptance Criteria

- Proxy observation dispatch failures are logged or otherwise surfaced without
  panicking the request path.
- TUI dispatch failures produce a visible notice/status and avoid applying
  follow-up local state that assumes the rejected action committed.
- Tests cover at least one server-side dispatch failure and one TUI-side
  dispatch failure.
- Successful dispatch behavior remains unchanged.
- Do not introduce a broad new error abstraction when direct error handling is
  enough.

## Out Of Scope

- Retrying failed dispatches.
- Replacing the command bus.
- Telemetry/export integrations.
