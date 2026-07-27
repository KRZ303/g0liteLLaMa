---
id: supervisor-lifecycle-hardening
title: Fix the supervisor restart budget, registry restore, and shutdown races
status: archived
agent: claude
verification:
  - go test ./internal/supervisor/... -count=1
  - go test -race -count=2 ./internal/supervisor/...
  - go test ./...
  - scripts/runtime-backend-e2e.sh
  - scripts/validate.sh
---

# Supervisor Lifecycle Hardening

## Review Source

`opusreview.md` P2-4. Five distinct defects in one package; keep them together
because they interact.

## Goal

Auto-restart stays available for the life of a healthy runner, and no lifecycle
transition can leak a process, a goroutine, or a wedged record.

## Dependencies

- `process-tree-ownership` should land first; both touch the kill path.

## Scope

- `internal/supervisor/health.go` (`:191-201`)
- `internal/supervisor/registry.go` (`restoreRegistry` at `:102`)
- `internal/supervisor/process.go` (`:126`, `stopStartedProcess`)
- `internal/supervisor/supervisor.go` (shutdown latch)
- package tests

## Requirements

- WHEN a runner recovers and stays healthy, THE SYSTEM SHALL reset its restart
  attempt counter. `RestartAttempts` is incremented and never reset, so a
  runner that crashes three times over three days permanently loses
  auto-restart.
- WHEN the registry is restored, THE SYSTEM SHALL stop live children and cancel
  their health monitors before replacing `s.runners`. `restoreRegistry`
  currently swaps the map wholesale, leaking both.
- WHEN killing a process group, THE SYSTEM SHALL issue the group kill before
  the child is reaped. Today `kill(-pid)` runs after the reap, so it can land
  on a recycled pgid.
- WHEN the supervisor is shutting down, THE SYSTEM SHALL reject or await
  in-flight `StartRunner` calls. A start racing teardown can spawn a child that
  shutdown's snapshot never sees.
- WHEN `stopStartedProcess` escalates to SIGKILL, THE SYSTEM SHALL continue
  reaping rather than giving up after one second. Abandoning the wait wedges
  the record so every later lifecycle operation returns "is stopping".

## Acceptance Criteria

- A test proves a runner that crashes, restarts, and stays healthy past the
  reset threshold regains its full restart budget. Prove it fails pre-fix.
- A test proves `restoreRegistry` stops the previously registered child and
  that its health monitor goroutine exits. Use `goleak` or an explicit
  goroutine count.
- A test proves a `StartRunner` racing `Shutdown` either fails cleanly or is
  awaited, and leaves no child behind. Run it under `-race -count=2`.
- A test proves a process ignoring SIGKILL-then-timeout does not permanently
  wedge the record.
- `go test -race -count=2 ./internal/supervisor/...` clean.

## Out Of Scope

- Cross-platform tree kill — covered by `process-tree-ownership`.
- Changing the restart policy's limits, only when the counter resets.
