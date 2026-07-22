---
id: runtimeconfig-atomic-write-lock
title: Runtime config writes are atomic and serialized
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Runtime Config Writes Are Atomic And Serialized

## Grill Gate

- Decision: treat this as `P2-4` from the verified supervisor/runtime review.
- Decision: use standard library temp-file plus rename and a small process-local
  lock.
- Assumption: cross-process locking is out of scope unless tests prove current
  callers need it.

## Goal

Prevent runtime configuration updates from losing data or leaving partially
written JSON after concurrent writes or process interruption.

## Scope

This slice owns `internal/runtimeconfig/config.go` read/modify/write behavior
and tests.

## Acceptance Criteria

- In-process runtime config read/modify/write operations are serialized.
- Config saves write to a temp file, fsync when practical, and rename over the
  target instead of writing directly to the final path.
- Parse failures preserve the existing file and return a useful error.
- Add a concurrency regression test that fails before the fix under concurrent
  updates.
- Existing config file paths and JSON schema remain unchanged.

## Out Of Scope

- Cross-process file locks.
- New config formats.
- UI changes.
