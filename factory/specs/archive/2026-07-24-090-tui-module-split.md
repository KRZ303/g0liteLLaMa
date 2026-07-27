---
id: tui-module-split
title: TUI-lift phase 10 - Extract the TUI into its own Go module
status: archived
agent: codex
verification:
  - go build ./... && (cd tui && go build ./...)
  - go test ./...
  - cd tui && go test ./...
  - python3 scripts/check-architecture.py
  - scripts/build-release.sh dist
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 10 - Extract The TUI Into Its Own Go Module

## Review Source

With the TUI a pure API consumer over `pkg/apiclient` and a sidecar host, the
module split becomes mechanical - and it is the proof of the whole series:
Go's `internal/` visibility rule makes it impossible for an external TUI
module to reach core internals ever again.

## Grill Gate

- Decision: core+cmd stay the root module; the TUI moves to a nested module
  (e.g. `tui/` with its own `go.mod`), wired for development via `go.work`.
- Decision: the TUI module imports only the core's public packages
  (`pkg/apiclient` and, if needed, a public boot package for the embedded
  spawn path); the root module never imports the TUI module.
- Decision: the combined TUI binary is built from the TUI module's `cmd`; the
  root module keeps building the headless/desktop `g0litellama` binary.
- Assumption (open question if wrong): module path naming and whether
  `go.work` is committed follow whatever keeps `go test ./...` from the root
  meaningful; record the choice in `README.md`.

## Goal

Two Go modules with one-way public-API-only dependency: root (core, cmd,
desktop service) and `tui/` (TUI front-end plus its combined binary),
matching the target packaging: core exe, TUI exe = core + TUI, Tauri exe =
core + web UI + host integration.

## Dependencies

- `tui-core-sidecar-lifecycle`

## Scope

Relevant files:

- move `internal/tui/` into the `tui/` module; split any shared pure types
  into `pkg/` if both sides genuinely need them
- new `tui/go.mod`, root `go.work` handling, CI/verification scripts
- `cmd/g0litellama` TUI-mode entry relocates to the TUI module's `cmd`
- `scripts/build-release.sh`, `build-debug.sh`, PowerShell twins, `e2e/` TUI
  harness paths
- `README.md`, `AGENTS.md` project map, `scripts/check-architecture.py`

## Requirements

- THE TUI MODULE SHALL compile without any `g0litellama/internal/...` import;
  the compiler, not a lint rule, enforces the boundary.
- THE ROOT MODULE SHALL build the headless/desktop binary with no reference to
  the TUI module.
- Release scripts SHALL produce the same artifact set as today (core binary,
  TUI binary, desktop bundle inputs) from the split layout.
- Repo verification commands in `AGENTS.md`/`README.md` SHALL be updated to
  cover both modules.

## Acceptance Criteria

- `go build ./...` in each module succeeds independently; root `go test ./...`
  plus the TUI module's tests cover everything the single-module suite did.
- Rendered TUI E2E runs against the TUI-module binary and stays green; fresh
  screenshot captured (not committed).
- `scripts/build-release.sh dist` produces working artifacts; smoke-run the
  TUI binary spawning the core.
- Docs updated: `README.md` structure section, `AGENTS.md` project map,
  architecture check rules.

## Out Of Scope

- Publishing modules or version tagging.
- Rewriting the TUI in another language/framework (this split is what makes
  that possible later).
- Desktop/Tauri packaging changes beyond path updates.
