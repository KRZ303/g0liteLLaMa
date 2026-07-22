---
id: supervisor-runtime-mode-dead-code
title: Remove unused supervisor runtimeMode path
status: active
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Remove Unused Supervisor RuntimeMode Path

## Grill Gate

- Decision: treat this as `P3-1` from the verified supervisor/runtime review.
- Decision: delete dead code when there are zero real callers.
- Assumption: this cleanup should not change runtime behavior.

## Goal

Remove the unused `runtimeMode` path so future runtime changes do not maintain
or test a misleading branch.

## Scope

This slice owns the unused supervisor runtime mode helper/state and direct
tests/docs that reference it.

## Acceptance Criteria

- Repo-wide search shows no remaining unused `runtimeMode` helper/state path.
- Behavior covered by active runtime/backend selection code remains unchanged.
- Delete tests that only exercised dead code, or move their useful assertions to
  active code paths.
- `go test ./...` passes after cleanup.

## Out Of Scope

- Renaming runtime backends.
- Changing launch defaults.
- Refactoring unrelated supervisor code.
