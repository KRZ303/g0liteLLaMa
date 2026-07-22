---
id: main-supervisor-adapter-boundary
title: Move supervisor-server adapters out of main with parity tests
status: archived
agent: codex
verification:
  - go test ./cmd/g0litellama ./internal/server ./internal/supervisor -count=1
  - go test ./...
  - git diff --check
---

# Move Supervisor-Server Adapters Out Of Main With Parity Tests

## Review Source

`fable-last-words.md` reports that `cmd/g0litellama/main.go` contains adapter
types and hand-written field converters that are easy to drift.

## Grill Gate

- Decision: move adapter glue out of `main`, not into the supervisor or server
  packages where it would invert dependencies.
- Decision: keep conversion explicit; add parity tests instead of reflection
  magic in production code.
- Decision: do not change public API shape.

## Goal

Make `main.go` smaller and make supervisor-to-server conversion drift visible
in tests.

## Scope

Relevant files:

- `cmd/g0litellama/main.go`
- `cmd/g0litellama/main_test.go`
- new same-module adapter package if needed, such as
  `internal/supervisoradapter`
- `internal/server/actions.go`
- `internal/supervisor/supervisor.go`
- related tests

## Requirements

- WHEN `main` wires supervisor behavior into server interfaces, THE SYSTEM SHALL
  delegate adapter types and converters to a focused package or file.
- WHEN supervisor or server snapshot/spec/patch structs add fields, THE SYSTEM
  SHALL fail a parity test until the converter handles the new field or
  deliberately ignores it.
- WHEN adapters map runtime and runner fields, THE SYSTEM SHALL preserve current
  JSON/API behavior.

## Acceptance Criteria

- `supervisorRuntimeController`, `supervisorRunnerController`, and their
  conversion helpers are removed from `main.go` or reduced to thin wiring.
- A parity test checks relevant supervisor/server runtime status, runner spec,
  runner patch, runner snapshot, and route fields.
- Intentional field omissions are named in the parity test with a short reason.
- Existing server, supervisor, and main tests pass.
- No HTTP, WebSocket, OpenAPI, or TUI behavior changes.

## Out Of Scope

- Generating converters.
- Replacing explicit struct mapping with reflection in production.
- Changing supervisor or server public interfaces.
