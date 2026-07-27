---
id: process-tree-ownership
title: Stop orphaning managed runtimes when the TUI exits
status: archived
agent: claude
verification:
  - go test ./internal/supervisor/... -count=1
  - (cd tui && go test ./cmd/... -count=1)
  - go test -race ./...
  - go test ./...
  - scripts/validate.sh
---

# Stop Orphaning Managed Runtimes When The TUI Exits

## Review Source

`opusreview.md` P1-3.

## Goal

Quitting the TUI leaves no `litert-lm` or `llama-server` process behind on any
platform.

## Dependencies

- None.

## Scope

- `tui/cmd/g0litellama-tui/main.go` (shutdown path, currently SIGKILLs the
  core's process group at `:157`)
- `tui/cmd/g0litellama-tui/sidecar.go`, `sidecar_unix.go`, `sidecar_windows.go`
- `internal/supervisor/process_unix.go`, `process_windows.go` if the kill
  helpers are shared
- `tui/cmd/g0litellama-tui/sidecar_unix_test.go`, `sidecar_windows_test.go`

## Requirements

- WHEN the TUI owns the core and shuts down, THE SYSTEM SHALL signal the child
  group with SIGTERM first and wait a bounded interval for the core to exit.
  The core already installs `signal.NotifyContext`, so a graceful signal
  reaches `lifecycle.Close` → `closeManagedRunners`; the present SIGKILL kills
  the core before any of that runs, and managed runtimes started with
  `context.WithoutCancel` in their own process group survive.
- WHEN the graceful interval elapses without the child exiting, THE SYSTEM
  SHALL escalate to SIGKILL on the group as a fallback.
- WHEN the TUI shuts down on Windows, THE SYSTEM SHALL terminate the whole
  tree. `cmd.Process.Kill()` on the single child always leaks the grandchild
  runtime; use a Job Object or `taskkill /T /F`.
- WHEN the TUI is in `--connect` attach mode, THE SYSTEM SHALL NOT signal the
  remote core at all. This behaviour already holds and must be preserved by a
  test.
- WHEN the core exits gracefully, THE SYSTEM SHALL have flushed the runner
  registry before the process ends.

## Acceptance Criteria

- `sidecar_unix_test.go:112-115` currently spawns a fake `sleep 120`
  grandchild that outlives the test and asserts nothing about it. Extend it to
  assert the grandchild is gone after shutdown, and prove the assertion fails
  against the pre-fix teardown.
- A test proves the graceful path is taken first and the SIGKILL fallback only
  fires when the child ignores SIGTERM.
- A test on the Windows path proves the tree kill is issued; it may be a unit
  test of the kill helper if a real tree is not spawnable in CI.
- A test proves attach mode issues no signal to the remote.
- No stray processes after `bun run e2e:tui`. Check with
  `pgrep -f g0litellama` before and after.

## Out Of Scope

- The supervisor's own restart/registry lifecycle gaps — separate spec.
- Changing `context.WithoutCancel` for managed runtimes; detaching the runtime
  from the request context is deliberate and stays.
