---
id: action-id-rand-error-handling
title: Deferred action ID rand error handling
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Deferred Action ID Rand Error Handling

## Grill Gate

- Decision: unchecked `crypto/rand` in action ID generation is low risk, but
  easy to make explicit.
- Recommended default: reuse the store package's checked action ID generation
  pattern if practical.
- Assumption: action ID format must remain a 32-character hex string.

## Goal

Make server-generated action IDs handle `crypto/rand` errors explicitly instead
of ignoring them.

## Scope

This slice owns `internal/server/actions.go` action ID creation and direct
callers that require updated error handling.

## Acceptance Criteria

- Server action ID generation no longer ignores the `crypto/rand` error.
- On ID generation failure, handlers return a structured internal API error
  instead of dispatching a zero/randomly invalid ID.
- Successful ID format and existing action behavior remain unchanged.
- Add a small testable seam or helper test that proves the failure path without
  adding a broad ID provider abstraction.
- Do not change store action ID generation unless needed for reuse.

## Out Of Scope

- Changing action ID format.
- Adding UUID dependencies.
- Refactoring all ID generation in the repo.
