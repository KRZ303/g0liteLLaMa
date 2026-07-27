---
id: tui-core-sidecar-lifecycle
title: TUI-lift phase 9 - Core sidecar lifecycle and --connect
status: archived
agent: codex
verification:
  - go test ./cmd/... ./internal/tui/... -count=1
  - go test -race ./cmd/...
  - go test ./...
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 9 - Core Sidecar Lifecycle And --connect

## Review Source

Grill gate decided the TUI hosts the core as a child process (sidecar), the
same pattern the Tauri shell uses (`desktop/src-tauri/src/process_tree.rs`,
`readiness.rs`), keeping the core binary story identical for every current and
future front-end: spawn or attach. The `-headless` mode and desktop-service
readiness/session machinery already exist in `cmd/g0litellama`.

## Grill Gate

- Decision: TUI mode re-executes its own binary with `-headless` as the child
  core process on an ephemeral loopback port - one distributable, two
  processes.
- Decision: `--connect <url>` attaches to an already-running core and skips
  the spawn; lifecycle ownership then stays with that core.
- Decision: on TUI exit the spawned core's process tree is terminated; on
  child death the TUI surfaces a reconnect/fatal state instead of rendering
  stale state.
- Decision: reuse the existing desktop-service session/readiness contracts
  where they fit rather than inventing a TUI-specific handshake.

## Goal

Plain `g0litellama` spawns a headless core child and runs the TUI as its
client; `g0litellama --connect <url>` runs the TUI against any reachable
core.

## Dependencies

- `tui-inprocess-wiring-removal`

## Scope

Relevant files:

- `cmd/g0litellama/main.go`, `desktop.go` (shared spawn/readiness helpers)
- new sidecar lifecycle code (spawn, readiness poll, shutdown, process-tree
  kill) shared with or mirroring the supervisor/desktop platform code
- `internal/tui` connection-state surfaces (reconnecting/lost banners)
- `API.md` only if session/handshake behavior changes

## Requirements

- WHEN TUI mode starts, THE SYSTEM SHALL spawn the child with `-headless`, an
  ephemeral loopback port, and inherited app-root flags, then wait for
  readiness with a bounded timeout and a clear failure message.
- WHEN the TUI exits (quit, signal, panic), THE SYSTEM SHALL terminate the
  child process tree without orphaning runners' supervisor cleanup.
- WHEN the child dies unexpectedly, THE TUI SHALL show a terminal failure
  state with the child's exit diagnostics.
- WHEN `--connect` is supplied, THE SYSTEM SHALL not spawn, SHALL validate
  reachability before entering the UI, and SHALL never terminate the remote
  core.
- Loopback-only binding rules and unsafe-bind flags keep their existing
  semantics for the spawned child.

## Acceptance Criteria

- E2E-style test proves: spawn, readiness, full TUI session, clean exit, zero
  child process/listener residue on macOS (Windows/Linux strategies covered by
  unit tests of the platform kill path).
- `--connect` against an already-running headless core passes a rendered TUI
  smoke; disconnect mid-session shows the reconnect/lost surface.
- Signal-interrupted TUI (SIGINT/SIGTERM) still reaps the child tree.
- Rendered TUI E2E stays green under the new default process shape; fresh
  screenshot captured (not committed).

## Out Of Scope

- Module split (final spec).
- Remote (non-loopback) connect hardening beyond existing unsafe-bind rules.
- Desktop/Tauri lifecycle changes.
