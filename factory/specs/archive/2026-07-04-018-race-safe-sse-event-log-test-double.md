---
id: race-safe-sse-event-log-test-double
title: Race-safe SSE event log test double
status: archived
agent: codex
verification:
  - go test -race ./internal/server
  - go test ./...
  - git diff --check
---

# Race-Safe SSE Event Log Test Double

## Grill Gate

- Decision: treat this as a P3 test harness defect, not production behavior.
- Decision: fix the existing fake instead of replacing the whole SSE test suite.
- Assumption: a mutex around the fake event log state is enough.

## Goal

Make the SSE action event-log test double safe under the race detector so
`go test -race ./internal/server` can validate the handler without reporting
fake-only data races.

## Scope

This slice owns only the test helper used by SSE handler tests and any minimal
test updates needed to keep behavior coverage intact.

Relevant files:

- `internal/server/actions_test.go`

## Acceptance Criteria

- `go test -race ./internal/server` passes.
- Existing SSE replay, overflow, and live delivery tests keep asserting the same
  behavior.
- The fake event log serializes access to shared slices/maps used by
  `AppendEvents`, `AppendAction`, and `Since`.
- No production code changes are made unless a production race is discovered
  while fixing the test helper.

## Out Of Scope

- Reworking production event log persistence.
- Adding a new test framework.
- Broad cleanup of unrelated server tests.
