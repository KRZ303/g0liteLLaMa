---
id: main-runtime-backend-extraction
title: Move runtime and backend helpers out of main where ownership is clear
status: archived
agent: codex
verification:
  - go test ./cmd/g0litellama ./internal/litert ./internal/backendreadiness ./internal/server -count=1
  - go test ./...
  - git diff --check
---

# Move Runtime And Backend Helpers Out Of Main Where Ownership Is Clear

## Review Source

`fable-last-words.md` reports that `main.go` still owns `runMultimodal`,
`findRuntimeExecutable`, `reportBackends`, `fetchModelIDs`, and related
business logic.

## Grill Gate

- Decision: move only helpers with a natural owning package; leave a one-caller
  helper in `main` if moving it adds worse coupling.
- Decision: prefer existing packages (`internal/litert`,
  `internal/backendreadiness`, `internal/server`) over new packages.
- Decision: no new runtime behavior and no new dependencies.

## Goal

Shrink `main.go` by moving reusable runtime/backend helper logic to the package
that already owns the domain.

## Scope

Relevant files:

- `cmd/g0litellama/main.go`
- `cmd/g0litellama/main_test.go`
- `internal/litert/**`
- `internal/backendreadiness/**`
- `internal/server/**`
- new small same-domain files only if existing packages are a bad fit

## Requirements

- WHEN a helper is about LiteRT executable resolution or multimodal execution,
  THE SYSTEM SHALL place it with LiteRT/server runtime logic unless that creates
  an import cycle.
- WHEN a helper is about backend reporting or upstream model IDs, THE SYSTEM
  SHALL place it with backend readiness/platform code unless that creates worse
  coupling.
- WHEN a helper remains in `main`, THE SYSTEM SHALL have a short code comment or
  test rationale showing why moving it is not simpler.

## Acceptance Criteria

- `main.go` no longer owns broad runtime/backend business helpers that can live
  in existing internal packages without cycles.
- Moved helpers have focused tests at their new package boundary.
- CLI startup, headless startup, multimodal fallback, backend reporting, and
  model ID fetch behavior remain unchanged.
- `main.go` stays responsible for flag parsing, wiring, lifecycle, and process
  exit behavior.

## Out Of Scope

- Changing launch flags or defaults.
- Adding dependency injection frameworks.
- Moving UI or server route handlers.
