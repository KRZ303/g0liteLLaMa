---
id: supervisor-lifecycle-boundary-split
title: Split supervisor lifecycle code without changing runner behavior
status: archived
agent: codex
verification:
  - go test ./internal/supervisor -count=1
  - go test -race ./internal/supervisor
  - go test ./...
  - scripts/runtime-backend-e2e.sh
  - git diff --check
---

# Split Supervisor Lifecycle Code Without Changing Runner Behavior

## Grill Gate

- Decision: full hotspot pass includes `internal/supervisor/supervisor.go`.
- Decision: risk-first means no broad supervisor rewrite; move one cohesive
  lifecycle concern at a time behind existing tests.
- Assumption: same-package files are enough; public supervisor APIs should stay
  stable unless an implementation spec proves a clean break is safer.

## Goal

Reduce supervisor file size and lifecycle coupling by moving process command,
platform termination, validation, and readiness helpers into focused
same-package files while preserving runner behavior.

## Scope

This slice owns a behavior-preserving supervisor file split.

Relevant files:

- `internal/supervisor/supervisor.go`
- new `internal/supervisor/command.go` or equivalent
- new `internal/supervisor/process.go` or equivalent
- new `internal/supervisor/validation.go` or equivalent
- new `internal/supervisor/readiness.go` or equivalent
- `internal/supervisor/*_test.go`
- `e2e/*runtime*`

## Acceptance Criteria

- Move command-line parsing and executable resolution into a focused file with
  existing Windows path and implicit-CWD tests still passing.
- Move process termination/process-group helpers into a focused file with
  StopRunner and process-tree tests still passing.
- Move backend/port validation helpers into a focused file with validation tests
  still passing.
- Keep StartRunner/StopRunner lifecycle ordering and task cancellation behavior
  unchanged.
- Race instrumentation passes for `./internal/supervisor`.
- Real runtime/backend E2E still passes or skips only for documented missing
  local prerequisites.
- Add no generic lifecycle framework, interface, or dependency.

## Out Of Scope

- Changing runner launch semantics.
- Adding authentication or sandboxing.
- Replacing process management primitives.
