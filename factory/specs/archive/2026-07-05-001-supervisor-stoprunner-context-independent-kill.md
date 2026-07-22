---
id: supervisor-stoprunner-context-independent-kill
title: Supervisor StopRunner cannot wedge behind canceled contexts
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Supervisor StopRunner Cannot Wedge Behind Canceled Contexts

## Grill Gate

- Decision: treat this as `P0-1` from the verified process-management review.
- Decision: keep the existing public stop API; fix the supervisor lifecycle
  internals.
- Assumption: callers may pass canceled or short-lived contexts, but cleanup
  must still progress to termination and state release.

## Goal

Make `StopRunner` complete runner cleanup without being able to block the
supervisor behind `opMu` forever when the caller context is canceled.

## Scope

This slice owns stop orchestration in `internal/supervisor/supervisor.go` and
tests that exercise a hung or slow child process.

## Acceptance Criteria

- `StopRunner` does not hold the global operation mutex while waiting on a
  child process that may ignore graceful shutdown.
- Stop cleanup uses an internal bounded grace period that can escalate to
  forced termination even when the caller context is already canceled.
- A stuck stop for one runner does not prevent independent supervisor
  operations that do not require that runner from making progress.
- Runner state is released or marked terminal exactly once after forced stop.
- Add a regression test that fails before the fix by canceling the caller
  context while the child remains alive.

## Out Of Scope

- Redesigning runner records or public HTTP route schemas.
- Adding a process supervisor dependency.
- Changing default runner launch behavior.
