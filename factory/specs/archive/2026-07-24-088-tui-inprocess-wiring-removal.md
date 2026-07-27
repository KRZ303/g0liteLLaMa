---
id: tui-inprocess-wiring-removal
title: TUI-lift phase 8 - Remove in-process wiring from tui.Run
status: archived
agent: codex
verification:
  - go test ./internal/tui/... ./cmd/... -count=1
  - go test ./...
  - python3 scripts/check-architecture.py
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 8 - Remove In-Process Wiring From tui.Run

## Review Source

After the workspace migrations, `tui.Run` still accepts in-process
dependencies (`cmd/g0litellama/main.go:422`): controllers, command bus, log
source, catalog, installer, operations, overrides, launch service/recovery,
discovery paths, and application home. The TUI now consumes none of them for
rendering or actions - the wiring itself is the remaining coupling.

## Grill Gate

- Decision: `tui.Run` takes a client configuration (base origin plus session
  credentials as required by the server) and TUI-local options only.
- Decision: during this spec the combined process keeps its current shape -
  main starts the server and the TUI connects to its own loopback listener
  over real HTTP. The child-process sidecar flip is the next spec.
- Decision: the TUI's allowed import surface becomes `pkg/apiclient`,
  TUI-local packages, and UI libraries; `scripts/check-architecture.py`
  enforces it so regressions fail CI.

## Goal

`internal/tui` production code imports no core internals; the TUI is wired to
the core exclusively through a client configuration.

## Dependencies

- `tui-chat-api-migration`
- `tui-launch-api-migration`
- `tui-setup-api-migration`
- `tui-benchmark-api-migration`

## Scope

Relevant files:

- `internal/tui/model.go`, `shell.go`, run options, messages/commands plumbing
- `cmd/g0litellama/main.go` TUI-mode wiring
- `scripts/check-architecture.py` rules
- test fixtures currently built on `store.CommandBus`

## Requirements

- WHEN TUI mode starts, THE SYSTEM SHALL start the server, wait for readiness,
  and hand the TUI only the connection configuration.
- THE `tui.Run` SIGNATURE SHALL no longer accept controllers, command bus,
  log sources, catalogs, installers, operations, overrides, launch services,
  recovery, discovery paths, or application home.
- WHEN `internal/tui` production code imports any `g0litellama/internal/...`
  package outside the allowed TUI-local list, THE ARCHITECTURE CHECK SHALL
  fail.
- TUI tests SHALL drive behavior through httptest-backed servers or client
  fakes, not bus fixtures.

## Acceptance Criteria

- `grep` of `internal/tui` production code shows no imports of
  `internal/store`, `internal/control`, `internal/catalog`,
  `internal/runtimeinstaller`, `internal/launch`, `internal/launchrecovery`,
  `internal/backendprobe`, `internal/backendreadiness`, `internal/hardware`,
  `internal/runtimeconfig`, or `internal/server`.
- Architecture check enforces the boundary and passes.
- Full test suite and rendered TUI E2E stay green; fresh screenshot of the
  shell/taskbar captured (not committed).
- `API.md` untouched unless a wiring gap forced a contract change.

## Out Of Scope

- Child-process spawn / `--connect` (next spec).
- Module split (final spec).
- Deleting server-side code that other transports still use.
