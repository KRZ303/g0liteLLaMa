---
id: large-file-boundary-split
title: Deferred large file boundary split
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Deferred Large File Boundary Split

## Grill Gate

- Decision: this deferred cleanup is now queued because the user explicitly
  requested specs for deferred review items.
- Recommended default: split only one obvious same-package concern and avoid
  behavior changes.
- Assumption: no broad TUI or supervisor rewrite is desired.

## Goal

Reduce maintenance drag from one oversized file by moving a cohesive concern
into a same-package file with no behavior change.

## Scope

Choose one target from the reviewed large files, preferring the smallest safe
move:

- `internal/supervisor/supervisor.go`
- `internal/server/server_test.go`
- `internal/tui/model.go`
- `internal/tui/model_test.go`

## Acceptance Criteria

- Move one cohesive concern into a new same-package file without changing
  exported behavior.
- Keep public APIs, JSON contracts, and tests behavior unchanged.
- Avoid whitespace churn and unrelated rename work.
- Add no new abstractions or dependencies.
- `go test ./...` passes after the move.
- If no safe cohesive move is available, stop and report that this spec should
  be rejected rather than forcing a noisy refactor.

## Out Of Scope

- Multi-file architectural rewrite.
- Creating new packages.
- TUI visual changes.
