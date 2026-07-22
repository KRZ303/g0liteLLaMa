---
id: command-bus-state-isolation
title: Command bus state isolation and atomic commit safety
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Command Bus State Isolation

## Grill Gate

- Decision: treat the review finding as a correctness bug, not a cleanup task.
- Decision: preserve the existing reducer and persistence architecture.
- Assumption: cloning at the command bus boundary is acceptable if it is the
  smallest fix that preserves atomic dispatch semantics.

## Goal

Make `store.CommandBus` state ownership explicit so failed dispatches and
external callers cannot mutate live state through shallow map or slice aliases.

## Scope

This slice owns `internal/tui/store` state isolation around `CommandBus`,
reducers, persistence failure paths, and state reads. It must not redesign the
store, replace reducers, or change public action shapes.

## Acceptance Criteria

- `Dispatch` must not mutate the committed bus state before event log and
  snapshot persistence have succeeded.
- `State()` must return a state value that callers can inspect without being
  able to mutate the bus's internal maps or slices.
- The state returned from `Dispatch` must not expose mutable aliases back into
  the bus.
- Existing reducer behavior and revision increments remain unchanged for
  successful dispatches.
- Add tests that fail before the fix for:
  - a persistence failure after a reducer mutates an existing nested map,
  - caller mutation of a returned `State()`,
  - caller mutation of the `Dispatch` return value.
- Keep the fix local to store state ownership; do not introduce a new state
  management abstraction.

## Out Of Scope

- Rewriting reducers to be fully persistent data structures.
- Changing SQLite schema or event log format.
- Changing API, TUI, or proxy action contracts.
