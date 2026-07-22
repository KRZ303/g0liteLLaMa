---
id: release-root-shutdown-persistence-reliability
title: Phase 1 - Release root, shutdown, and persistence reliability
status: archived
agent: codex
verification:
  - go test ./cmd/g0litellama ./internal/server ./internal/store/... ./internal/catalog ./internal/runtimeconfig ./internal/runtimeinstaller -count=1
  - go test -race ./internal/server ./internal/store/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - scripts/validate.sh
  - git diff --check
---

# Phase 1 - Release Root, Shutdown, And Persistence Reliability

## Review Source

The July 9 review found four related baseline failures: release-owned artifacts
resolve from inconsistent current-working-directory roots, production discards
the `Server` lifecycle owner, fatal startup paths can skip cleanup after a
managed runner starts, and SQLite background/final flush errors are discarded.
The committed tree also fails its own gofmt gate, and `API.md` documents the
wrong default macOS database path.

## Grill Gate

- Decision: this is phase 1 of 4 and must complete before phase 2 starts.
- Decision: release Setup remains owned by the single executable; source
  checkout scripts remain development-only.
- Decision: resolve one application artifact root once at startup and inject it
  into model, runtime, backend-probe, and TUI discovery paths.
- Decision: an explicit root override wins; a source checkout root is used when
  the current directory is a real repo root; otherwise release mode uses the
  executable directory instead of an arbitrary current directory.
- Decision: the platform app-data SQLite path remains separate from the
  repo-local artifact root.
- Decision: normal SQLite writes may remain buffered, but flush failure must
  become sticky and observable; graceful shutdown must return the final drain
  error instead of silently reporting success.
- Decision: all managed runners and server-owned tasks are cleaned up on every
  exit path, in TUI and headless modes.
- Decision: no CI work is part of this review batch.

## Goal

Make release setup paths deterministic and make every startup/shutdown path
close server tasks, managed processes, command-bus state, and SQLite storage in
a defined order with observable failures.

## Scope

Relevant files:

- `cmd/g0litellama/main.go`
- `cmd/g0litellama/main_test.go`
- `internal/platform/`
- `internal/catalog/catalog.go`
- `internal/runtimeinstaller/`
- `internal/runtimeconfig/`
- `internal/backendprobe/`
- `internal/server/server.go`
- `internal/server/*_test.go`
- `internal/store/`
- `internal/store/sqlite/`
- `internal/tui/runtime_discovery.go`
- `README.md`
- `API.md`
- `docs/openapi/g0litellama.openapi.json` only if the public status/error contract changes

## Requirements

- WHEN the executable starts with an explicit application-root override, THE
  SYSTEM SHALL use that normalized root for models, LiteRT runtimes, llama.cpp
  runtimes, runtime selection markers, and backend probe evidence.
- WHEN a source checkout is launched from its repository root, THE SYSTEM SHALL
  preserve the existing repo-local artifact layout.
- WHEN a release executable is launched from another current directory, THE
  SYSTEM SHALL resolve release-owned artifacts relative to the executable and
  SHALL NOT create them under the unrelated current directory.
- WHEN the listen address cannot be bound, THE SYSTEM SHALL fail before leaving
  any newly launched managed runner behind.
- WHEN the process exits after server construction, THE SYSTEM SHALL cancel
  server-owned tasks, stop every managed runner, shut down HTTP serving, flush
  the command bus, and close SQLite in one defined cleanup path.
- WHEN a background SQLite flush fails, THE SYSTEM SHALL retain a sticky error
  and SHALL surface it through later persistence operations, status/logging, or
  both.
- WHEN the final SQLite drain fails, THE SYSTEM SHALL return and log the error
  and SHALL NOT silently report a clean shutdown.
- WHEN persistence cannot be opened and the app falls back to memory, THE
  SYSTEM SHALL expose that degraded persistence mode to the operator instead of
  relying only on an early terminal log line.
- WHEN default database paths are documented, THE SYSTEM SHALL match the paths
  returned by `internal/store/sqlite` on macOS, Windows, and Linux.

## Acceptance Criteria

- Add one tested application-root resolver with explicit precedence and no
  duplicated root discovery in `main`, catalog, installer, backend probe, or
  TUI runtime discovery wiring.
- Tests change CWD away from the executable/source root and prove models,
  runtimes, selection markers, and backend evidence still use the intended
  root.
- Production retains the `*server.Server`, calls `Close`, and does not reduce it
  to a handler before lifecycle ownership is established.
- Startup uses a pre-bound listener or an equivalent tested sequence that
  cannot orphan a child when the requested port is already occupied.
- Shutdown covers API-created managed runners in headless mode, not only the
  default LiteRT runner and not only TUI-created runners.
- Server task cancellation happens before the command bus/store closes; tests
  prove a blocking runner-start or setup task observes cancellation without
  dispatching into an already-closed persistence backend.
- SQLite `Close` returns final flush failure, is safe against duplicate cleanup
  calls, and preserves buffered data for retry where retry remains possible.
- A test injects a flush failure and proves the failure is observable from the
  store and top-level shutdown path.
- The persistence section in `API.md` documents the actual default DB paths and
  distinguishes persistent and in-memory fallback modes.
- The existing import-order drift in `internal/server/server.go` is gofmt-clean,
  and the full repository passes `scripts/validate.sh`.

## Out Of Scope

- Runner registry restoration; phase 2 owns it.
- Runner health monitoring or restart policy; phase 3 owns it.
- Moving public/controller types between packages; phase 4 owns it.
- Authentication, remote exposure, or LAN support.
- CI configuration.
