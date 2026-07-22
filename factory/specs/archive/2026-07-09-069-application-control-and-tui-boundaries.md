---
id: application-control-and-tui-boundaries
title: Phase 4 - Application control and TUI architecture boundaries
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/supervisor ./internal/supervisoradapter ./internal/store/... ./internal/tui/... -count=1
  - go test -race ./internal/server ./internal/supervisor ./internal/store/... ./internal/tui/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - python3 scripts/check-architecture.py
  - python3 -m unittest tests.test_architecture_contract
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - scripts/validate.sh
  - git diff --check
---

# Phase 4 - Application Control And TUI Architecture Boundaries

## Review Source

The review found that `internal/server` owns application controller interfaces
and shared runner JSON types, the TUI imports the HTTP/server and SQLite
packages directly, lifecycle/setup behavior has parallel TUI and HTTP paths,
and live supervisor state, persisted projections, settings, and workspace state
have overlapping ownership. The TUI remains concentrated in several very large
files and retains unreachable legacy settings/runtime control branches after
the five-workspace migration.

## Grill Gate

- Decision: this is phase 4 of 4 and starts only after phases 1-3 are accepted
  and archived; architecture movement must preserve their tested behavior.
- Decision: introduce at most one small application/control package when it
  removes current server-owned contracts and duplicated use-case logic.
- Decision: `internal/server` becomes an HTTP/WebSocket/SSE transport adapter;
  it does not remain the owner of runner/setup application interfaces.
- Decision: the TUI consumes application services and the shared command bus,
  but does not open SQLite or import HTTP handler types directly.
- Decision: preserve the current five-workspace UI and visible behavior. Split
  ownership, not styling.
- Decision: remove dead compatibility code only after repo-wide caller and API
  checks; deprecated public runtime routes remain until a separate removal
  decision.
- Decision: use local architecture guardrails, but add no CI configuration.

## Goal

Give runner/setup operations, persistence, HTTP transports, and TUI workspaces
clear owners so future features do not require parallel edits across transport,
domain, persistence, and presentation code for the same behavior.

## Scope

Relevant files:

- `cmd/g0litellama/main.go`
- new or existing focused application/control package
- `internal/server/`
- `internal/supervisor/`
- `internal/supervisoradapter/`
- `internal/store/`
- `internal/tui/model.go`
- `internal/tui/commands.go`
- `internal/tui/signals.go`
- `internal/tui/chat_*.go`
- `internal/tui/page_*.go`
- `internal/tui/runtime_discovery.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`
- `scripts/check-architecture.py`
- `tests/test_architecture_contract.py`
- `API.md` and OpenAPI only if a public contract must move without changing shape

## Requirements

- WHEN runner, runtime installer, backend probe, maintenance, or task operations
  are invoked, THE SYSTEM SHALL route them through one application-owned use-case
  boundary shared by TUI and server transports.
- WHEN HTTP or WebSocket handlers translate requests, THE SYSTEM SHALL depend on
  application contracts rather than owning the contracts themselves.
- WHEN the TUI invokes application behavior, THE SYSTEM SHALL NOT require
  imports from `internal/server` for controller interfaces or public transport
  response types.
- WHEN persistence is constructed, THE SYSTEM SHALL keep SQLite ownership in
  the composition root or store package and SHALL NOT let the TUI open a second
  persistence lifecycle.
- WHEN live runner state changes, THE SYSTEM SHALL have one authoritative
  supervisor source and one explicit projection/persistence path; state reads
  SHALL NOT create competing desired-state ownership.
- WHEN a workspace updates, THE SYSTEM SHALL keep its local state inside the
  existing Chat, Launch, Setup, Runners, or Dashboard workspace model and use
  explicit root commands for cross-workspace navigation.
- WHEN unreachable legacy settings/runtime control branches have no production
  caller, THE SYSTEM SHALL remove them and their direct-only tests rather than
  preserving speculative compatibility inside the TUI.
- WHEN public deprecated runtime API routes still have callers or documented
  compatibility obligations, THE SYSTEM SHALL keep them as thin adapters over
  the shared application service.
- WHEN architecture boundaries are changed, THE SYSTEM SHALL preserve public
  HTTP, WebSocket, SSE, proxy, task, persistence, keyboard, mouse, and rendered
  TUI behavior established by phases 1-3.

## Acceptance Criteria

- Runner/controller and setup-operation interfaces are no longer declared in
  `internal/server`; server request/response DTOs remain transport-owned only
  where their JSON contract requires it.
- `internal/tui` no longer imports `internal/store/sqlite` and no longer depends
  on `internal/server` for application controller interfaces.
- TUI and native API runner start, cancellation, setup task, maintenance, and
  persisted-registry flows share one tested application path rather than
  parallel implementations.
- Composition root owns construction and close ordering for supervisor,
  application services, server, TUI, command bus, and SQLite.
- Root TUI `Model` retains shell, viewport, active workspace, shared services,
  and cross-workspace commands; workspace-specific mutable state remains behind
  the workspace structs already introduced by spec 065.
- Remove the unreachable old `settings` tab input branch and any legacy TUI
  runtime-control helpers proven callerless; keep documented public compatibility
  adapters where required.
- Large files are split only along proven ownership seams; no arbitrary line
  limit, dependency injection container, router framework, or second event bus
  is introduced.
- Extend the local architecture check to prevent server/TUI contract ownership
  from drifting back and to prevent TUI-owned SQLite lifecycle wiring.
- Existing behavior tests are moved with their owner and not deleted or weakened
  to make the refactor pass.
- Rendered TUI E2E passes with unchanged five-workspace navigation and visible
  controls. Screenshots are required only if implementation changes visible
  output and are not committed.

## Out Of Scope

- New user-visible features or redesign.
- Removing deprecated public runtime routes without a separate explicit
  compatibility decision.
- Replacing Bubble Tea, SQLite, `net/http`, or the command bus.
- Adding a dependency injection framework, router framework, or generated
  application layer.
- Authentication, remote administration, or LAN support.
- CI configuration.
