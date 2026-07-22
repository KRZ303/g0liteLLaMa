---
id: supervisor-process-group-termination
title: Supervisor terminates spawned process trees
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Supervisor Terminates Spawned Process Trees

## Grill Gate

- Decision: treat this as `P1-2` from the verified process-management review.
- Decision: use native OS process-group or job-object behavior behind small
  platform-specific helpers.
- Assumption: stopping a managed runner should clean up children it spawned, not
  only the direct process.

## Goal

Make supervisor stop/kill semantics terminate the full process tree for managed
runtime launches on supported platforms.

## Scope

This slice owns process launch attributes and termination helpers used by
`internal/supervisor`.

Relevant files:

- `internal/supervisor/supervisor.go`
- `internal/supervisor/*_unix.go`
- `internal/supervisor/*_windows.go`
- `internal/supervisor/*_test.go`

## Acceptance Criteria

- Managed runner processes are launched in a termination group appropriate for
  the current OS.
- Forced stop terminates children that remain alive after the direct runner
  process exits or ignores graceful shutdown.
- Stop still works on platforms where process groups/job objects are partially
  unavailable, with a clear fallback comment or helper behavior.
- Add tests around the termination helper where practical without relying on
  external runtimes.
- Existing external runner records are not killed because they are not owned by
  the supervisor.

## Out Of Scope

- Container supervision.
- Cross-process locking.
- Replacing `os/exec`.
