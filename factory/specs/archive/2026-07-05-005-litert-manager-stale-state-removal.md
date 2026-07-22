---
id: litert-manager-stale-state-removal
title: Remove or deprecate stale LiteRT Manager state path
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Remove Or Deprecate Stale LiteRT Manager State Path

## Grill Gate

- Decision: treat this as `P1-3` from the verified process-management review.
- Decision: prefer deleting unused stale state code over repairing a path with
  no production callers.
- Assumption: `internal/litert.Manager` is not the active supervisor runtime
  owner and should not publish misleading running state.

## Goal

Remove or clearly deprecate the stale LiteRT Manager process-state path so tests
and future code cannot accidentally rely on incorrect runtime lifecycle state.

## Scope

This slice owns `internal/litert` manager APIs and their tests.

## Acceptance Criteria

- Production-unreachable `Manager` lifecycle code is deleted if no real caller
  needs it.
- If deletion would be too disruptive, the remaining API is marked deprecated
  and tests cover its corrected terminal-state behavior.
- No code path marks a LiteRT process running before it has actually started and
  survived immediate startup failure.
- Caller-context cancellation cannot leave stale running state behind.
- Remove or update tests that only preserve the stale implementation.

## Out Of Scope

- Rewriting the active `Supervisor`.
- Adding new runtime backends.
- Changing public HTTP APIs unless a removed exported behavior was documented.
