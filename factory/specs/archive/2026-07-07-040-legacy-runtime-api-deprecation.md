---
id: legacy-runtime-api-deprecation
title: Deprecate legacy runtime control in favor of runner control
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/tui/... ./cmd/g0litellama -count=1
  - go test ./...
  - bun run e2e:tui
  - python3 scripts/check-openapi.py
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Deprecate Legacy Runtime Control In Favor Of Runner Control

## Review Source

`fable-last-words.md` reports that `RuntimeController`, `LegacyStatus`, and
WebSocket `runtime.*` messages still coexist with the generic runner API.

## Grill Gate

- Decision: deprecate first; do not break existing clients without a documented
  compatibility window.
- Decision: route TUI behavior through runner control for `main-litert` where it
  can be done without changing visible behavior.
- Decision: update `API.md` and OpenAPI in the same change because this is API
  surface work.

## Goal

Make the generic runner API the primary control path and mark the older runtime
surface as compatibility-only.

## Scope

Relevant files:

- `API.md`
- `docs/openapi/g0litellama.openapi.json`
- `internal/server/server.go`
- `internal/server/websocket.go`
- `internal/server/*websocket*_test.go`
- `internal/tui/**`
- `cmd/g0litellama/main.go`
- `internal/supervisor/**`

## Requirements

- WHEN docs mention `RuntimeController`, `LegacyStatus`, or WebSocket
  `runtime.*`, THE SYSTEM SHALL mark them deprecated or compatibility-only.
- WHEN TUI starts, stops, or restarts the default runtime, THE SYSTEM SHALL use
  the runner API where the same behavior can be preserved.
- WHEN a WebSocket client sends legacy `runtime.*` messages, THE SYSTEM SHALL
  keep compatibility or return a documented deprecation response.
- WHEN `/g0litellama/v1/models` has a command bus and runner controller, THE
  SYSTEM SHALL avoid unnecessary catalog-only fallback branches where runner
  state is the source of truth.

## Acceptance Criteria

- `API.md` and OpenAPI identify the preferred runner routes/actions and the
  compatibility status of legacy runtime messages.
- TUI controls for the default LiteRT runner keep existing keyboard/mouse
  behavior.
- Tests prove legacy WebSocket runtime messages still work or fail with the
  documented deprecation response.
- Tests prove runner API behavior covers the default main LiteRT path.
- Tests or focused assertions prove `handleModels` no longer takes a
  catalog-only fallback branch when command bus state is the configured source
  of truth; any remaining catalog fallback is limited to documented
  no-command-bus startup.
- Rendered TUI E2E passes; if visible control text changes, fresh screenshots
  are captured in the implementation response and not committed.

## Out Of Scope

- Removing compatibility routes in this slice unless the docs already say they
  are unsupported.
- Changing runner command defaults.
- Adding authentication or multi-user behavior.
