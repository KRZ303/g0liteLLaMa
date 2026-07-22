---
id: action-payload-byte-isolation
title: Action payload byte isolation
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Action Payload Byte Isolation

## Grill Gate

- Decision: treat this as a P2 state ownership bug.
- Decision: keep `json.RawMessage` in the public action/event types.
- Assumption: cloning byte slices at command bus and persistence boundaries is
  enough; no schema or reducer redesign is needed.

## Goal

Prevent callers from mutating committed action or event payload bytes through
shared `json.RawMessage` backing arrays.

## Scope

This slice owns deep-copy boundaries for `ActionEnvelope.Payload`,
`StoredAction`, `StoredEvent.Payload`, command bus logs, subscribers, and SQLite
event/action buffers.

Relevant files:

- `internal/tui/store/command_bus.go`
- `internal/tui/store/store.go`
- `internal/tui/store/sqlite/store.go`
- `internal/tui/store/*_test.go`
- `internal/tui/store/sqlite/*_test.go`

## Acceptance Criteria

- Mutating an input `ActionEnvelope.Payload` after `Dispatch` cannot mutate the
  committed action log, subscriber payload, event log payload, or persisted
  SQLite payload.
- Mutating values returned from `CommandBus.Log()` cannot mutate internal bus
  log entries.
- Mutating event/action values passed to SQLite `AppendAction` or `AppendEvents`
  before flush cannot mutate what SQLite later persists.
- Add focused tests that fail before the fix for command bus log exposure and
  SQLite buffered payload aliasing.
- Reuse small local clone helpers; do not introduce a generic deep-copy package.

## Out Of Scope

- Changing action IDs, revisions, or payload schemas.
- Rewriting reducers.
- Replacing `json.RawMessage` with typed payload structs.
