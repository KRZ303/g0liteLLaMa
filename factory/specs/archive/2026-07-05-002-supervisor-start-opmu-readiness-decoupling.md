---
id: supervisor-start-opmu-readiness-decoupling
title: Supervisor startup does not monopolize opMu through import/readiness
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Supervisor Startup Does Not Monopolize OpMu Through Import/Readiness

## Grill Gate

- Decision: treat this as `P0-2` from the verified process-management review.
- Decision: keep startup serialized only where shared runner maps require it.
- Assumption: model import/prep and readiness waits are slow external work and
  should not run under the global supervisor operation mutex.

## Goal

Prevent one slow startup, model import, or readiness wait from blocking
unrelated supervisor operations for the full readiness timeout.

## Scope

This slice owns `StartRunner` locking, startup readiness waits, and LiteRT model
import execution paths used by supervisor launch.

Relevant files:

- `internal/supervisor/supervisor.go`
- `internal/litert/litert.go`
- `cmd/g0litellama/main.go`
- `internal/supervisor/*_test.go`
- `internal/litert/*_test.go`

## Acceptance Criteria

- `StartRunner` holds the global operation mutex only while reading or mutating
  shared supervisor state.
- Readiness polling and external model import commands run outside the global
  operation mutex.
- Slow startup for one runner does not block stop/list/snapshot operations for
  unrelated existing runners longer than necessary to read shared state.
- LiteRT import command output is bounded or streamed so a noisy import cannot
  grow memory without limit.
- Add a regression test that proves a slow readiness/import path no longer
  blocks an unrelated supervisor operation until timeout.

## Out Of Scope

- Changing CLI flags or native API request schemas.
- Replacing the readiness model with a new health protocol.
- Adding a global startup queue.
