---
id: store-package-boundary
title: Move shared command bus store out of the TUI package
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/tui/... ./internal/store/... -count=1
  - go test ./...
  - bash -lc '! rg -n "g0litellama/internal/tui/store|internal/tui/store" cmd internal API.md docs'
  - git diff --check
---

# Move Shared Command Bus Store Out Of The TUI Package

## Review Source

`fable-last-words.md` reports that `server`, `cmd`, and `tui` all import
`internal/tui/store`, which makes a shared persistence/action layer look owned
by the TUI.

## Grill Gate

- Decision: this is a package move and import rewrite, not a state model
  redesign.
- Decision: use `git mv` semantics and preserve history where possible.
- Decision: use this move to remove duplicate SQLite command-bus construction in
  `cmd/g0litellama/main.go` and `internal/tui/model.go`.
- Decision: add a cheap guard so `internal/server` cannot regress to importing a
  TUI subpackage for shared store types.

## Goal

Make the command bus, reducers, selectors, tasks, and SQLite persistence a
shared internal store package instead of a TUI-owned package.

## Scope

Relevant files:

- `internal/tui/store/**`
- new `internal/store/**`
- `cmd/g0litellama/main.go`
- `cmd/g0litellama/main_test.go`
- `internal/server/**`
- `internal/tui/**`
- `API.md`
- repo tests or scripts that can enforce the import boundary

## Requirements

- WHEN server code imports store types, THE SYSTEM SHALL import them from
  `g0litellama/internal/store`, not `g0litellama/internal/tui/store`.
- WHEN TUI code imports store types, THE SYSTEM SHALL use the same shared
  `internal/store` package.
- WHEN SQLite-backed command bus setup is needed by `cmd` or TUI, THE SYSTEM
  SHALL use one shared helper instead of two near-identical constructors.
- WHEN docs list primary implementation files, THE SYSTEM SHALL name the new
  store location.

## Acceptance Criteria

- `internal/tui/store` no longer exists as a production package.
- All imports use `g0litellama/internal/store` and
  `g0litellama/internal/store/sqlite`.
- A shared helper opens the SQLite store, replays state, constructs a
  `CommandBus`, and returns the closer; `newSharedCommandBus` and
  `newCommandBusWithSQLite` no longer duplicate that body.
- Existing persistence fallback behavior remains: DB path/open/replay failures
  fall back to an in-memory bus with clear logs.
- A guard test or script fails if `internal/server` imports `internal/tui/`.
- `API.md` and any source-of-truth docs stop naming `internal/tui/store`.
- No public API behavior changes.

## Out Of Scope

- Changing reducer behavior or state schemas.
- Changing SQLite schema except for path/package imports.
- Moving TUI page state.
- Adding a persistence abstraction beyond the existing interfaces.
