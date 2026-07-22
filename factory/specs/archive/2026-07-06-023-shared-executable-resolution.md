---
id: shared-executable-resolution
title: Share executable resolution across LiteRT and supervisor
status: archived
agent: codex
verification:
  - go test ./internal/supervisor ./internal/litert ./internal/platform -count=1
  - go test ./...
  - git diff --check
---

# Share Executable Resolution Across LiteRT And Supervisor

## Grill Gate

- Decision: extract the duplicated executable lookup rules only once, into an
  existing low-level package if it fits; do not add a dependency.
- Decision: preserve the security behavior that rejects implicit current
  directory executables.
- Decision: command previews may stay previews, but start-time executable lookup
  errors must remain visible to callers and UI.
- Assumption: this is refactor plus test coverage, not a runtime feature change.

## Goal

Remove duplicated executable resolution logic and keep PATH/current-directory
security behavior consistent for LiteRT and llama.cpp runners.

## Scope

Relevant files:

- `internal/supervisor/command.go`
- `internal/supervisor/*_test.go`
- `internal/litert/litert.go`
- `internal/litert/*_test.go`
- `internal/platform/*`
- new same-package helper files as needed

## Acceptance Criteria

- There is one implementation of executable path resolution, implicit current
  directory rejection, symlink-normalized current/executable directory
  comparison, and executable-bit handling.
- `internal/litert` and `internal/supervisor` both call the shared helper.
- Existing error messages that users see when a configured runtime executable is
  missing remain as specific as they are now or become more actionable.
- Tests cover explicit absolute/relative paths, PATH lookup, implicit current
  directory rejection, symlink-normalized directory comparison, and Windows
  executable-bit behavior through a pure helper.
- Runner command preview behavior is documented by tests: generated default
  command previews are not proof that the binary exists, and start still
  surfaces executable lookup failures.
- No new package is introduced if `internal/platform` is sufficient.

## Out Of Scope

- Downloading or installing runtimes.
- Changing model catalog behavior.
- Adding shell command parsing features.
- CI/CD pipeline changes.
