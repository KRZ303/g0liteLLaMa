---
id: supervisor-lifecycle-pipeline-locks
title: Reduce supervisor lifecycle duplication and global lock scope
status: archived
agent: codex
verification:
  - go test ./internal/supervisor -count=1
  - go test -race ./internal/supervisor
  - go test ./...
  - scripts/runtime-backend-e2e.sh
  - git diff --check
---

# Reduce Supervisor Lifecycle Duplication And Global Lock Scope

## Review Source

`fable-last-words.md` reports duplicate start/restart paths, a global `opMu`
that can serialize unrelated runner lifecycle work, and restart behavior that
cannot interrupt a hung `StateStarting` runner.

## Grill Gate

- Decision: fix lifecycle shape inside the existing supervisor package; do not
  introduce a generic lifecycle framework.
- Decision: preserve public supervisor/server APIs unless tests prove a smaller
  compatible surface is impossible.
- Decision: prefer per-runner serialization over a global lifecycle lock where
  it reduces unrelated blocking.

## Goal

Make start/restart/stop behavior easier to reason about and prevent one slow
runner lifecycle operation from blocking unrelated runners.

## Scope

Relevant files:

- `internal/supervisor/supervisor.go`
- `internal/supervisor/process.go`
- `internal/supervisor/command.go`
- `internal/supervisor/readiness.go`
- `internal/supervisor/validation.go`
- `internal/supervisor/*_test.go`

## Requirements

- WHEN one runner is waiting through stop grace or startup readiness, THE SYSTEM
  SHALL NOT block unrelated runner lifecycle operations behind a global
  supervisor operation mutex.
- WHEN LiteRT and llama.cpp runners start, THE SYSTEM SHALL share the common
  spawn, publish, readiness, and mark-running pipeline.
- WHEN default LiteRT start/restart applies a patch, THE SYSTEM SHALL reuse the
  generic runner start/restart path where practical.
- WHEN a runner is stuck in `StateStarting`, THE SYSTEM SHALL allow restart to
  stop the stale start and begin a fresh start, or SHALL document and test why
  stop-only remains the supported interruption path.

## Acceptance Criteria

- Common lifecycle steps are factored into one tested pipeline or a small set of
  helpers used by both LiteRT and llama.cpp starts.
- `StartDefaultLiteRT` and `RestartDefaultLiteRT` no longer copy most of
  `StartRunner` and `RestartRunner`; patch-specific behavior is isolated.
- Per-runner locking or equivalent tests prove a slow stop/start on runner A
  does not block stop/start on runner B.
- Tests cover restart behavior while a runner is in `StateStarting`.
- Existing process-group termination, command-line parsing, endpoint collision,
  route ownership, and readiness tests still pass.
- Race instrumentation passes for `./internal/supervisor`.

## Out Of Scope

- Changing runner command flags or model import semantics.
- Adding sandboxing or authentication.
- Replacing process management primitives.
