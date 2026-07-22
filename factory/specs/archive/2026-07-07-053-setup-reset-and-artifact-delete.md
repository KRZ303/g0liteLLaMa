---
id: setup-reset-and-artifact-delete
title: Setup page factory reset and artifact deletion
status: archived
agent: codex
verification:
  - go test ./internal/store ./internal/server ./internal/tui -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Setup Page Factory Reset And Artifact Deletion

## Goal

Add explicit Setup page maintenance controls for factory reset, deleting
downloaded runtimes, and deleting downloaded models.

## Grill Gate

- Decision: destructive actions require confirmation.
- Decision: factory reset clears app database state and config files; it does
  not delete models or runtimes unless the user chooses those separate options.
- Decision: delete only known local artifact roots, never arbitrary paths.
- Decision: prefer clearing open SQLite state through store APIs instead of
  deleting an open database file from under the process.

## Scope

Relevant files:

- `internal/store/`
- `internal/store/sqlite/`
- `internal/runtimeconfig/`
- `internal/catalog/`
- `internal/server/`
- `internal/tui/page_setup.go`
- `internal/tui/model.go`
- `models/README.md`
- `dist/README.md`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN the user chooses factory reset, THE SYSTEM SHALL require a confirmation
  step that names the database/config state being cleared.
- WHEN factory reset is confirmed, THE SYSTEM SHALL clear chat sessions,
  persisted settings, tasks, events/actions/snapshots as appropriate, and
  `runtime-config/backends.json`.
- WHEN factory reset completes, THE SYSTEM SHALL leave model files and runtime
  folders untouched unless the user selected the separate delete options.
- WHEN the user chooses to delete downloaded runtimes, THE SYSTEM SHALL allow
  deleting selected folders under `litert-runtimes/` and `llama-runtimes/` only.
- WHEN a selected runtime folder is deleted, THE SYSTEM SHALL clear the matching
  `.selected` marker if it pointed at that folder.
- WHEN the user chooses to delete downloaded models, THE SYSTEM SHALL delete
  selected catalog target files under the model root only and preserve
  placeholder/readme files.
- WHEN destructive cleanup runs while managed runners are active, THE SYSTEM
  SHALL block with a clear message or stop affected managed runners first using
  existing runner controls.

## Acceptance Criteria

- Add native maintenance API or command-bus actions for factory reset and
  artifact deletion, with documented request/response shapes.
- `API.md` and OpenAPI document destructive behavior, confirmation
  requirements, and path boundaries.
- SQLite-backed reset leaves the running process in a usable default state
  without requiring manual file deletion of an open database.
- In-memory command bus reset is also supported for tests and non-persistent
  runs.
- Runtime deletion rejects paths outside the configured runtime roots, deletes
  only selected local runtime folders, and refreshes Setup/Wizard runtime state.
- Model deletion rejects paths outside the model root, deletes only selected
  catalog target files, and refreshes catalog state.
- Confirmation UI is keyboard-accessible, mouse-compatible, and hard to trigger
  accidentally.
- Tests cover reset with SQLite, reset with in-memory store, backend config
  removal, runtime delete selected-marker cleanup, model delete path bounds,
  active-runner blocking or stopping behavior, and TUI confirmation flow.
- Rendered TUI E2E covers the maintenance section with fake/temp artifact roots.
- Fresh Setup screenshot evidence is captured in the implementation response
  and not committed.

## Out Of Scope

- Deleting global PATH runtimes.
- Deleting release artifacts under `dist/` unless a later spec requests it.
- Securely erasing files.
