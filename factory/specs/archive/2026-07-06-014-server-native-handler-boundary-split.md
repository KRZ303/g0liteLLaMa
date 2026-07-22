---
id: server-native-handler-boundary-split
title: Split native server handlers by responsibility
status: archived
agent: codex
verification:
  - go test ./internal/server -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Split Native Server Handlers By Responsibility

## Grill Gate

- Decision: full hotspot pass is allowed, but only after contract fixes are
  locked by tests.
- Decision: backward compatibility is not required, but this slice should avoid
  behavior changes unless tests/docs require a clean API correction.
- Assumption: same-package file splits are enough; new packages are not needed.

## Goal

Reduce `internal/server/server.go` maintenance risk by moving cohesive native
handler concerns into focused same-package files after the route and body-limit
contracts are fixed.

## Scope

This slice owns server-side native handler boundaries, not product behavior.

Relevant files:

- `internal/server/server.go`
- new `internal/server/routes.go` or equivalent
- new `internal/server/multimodal.go` or equivalent
- new `internal/server/capabilities.go` or equivalent
- `internal/server/*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- Move native route registration into a focused file or function that exposes
  the route list used by tests from `native-api-capability-contract`.
- Move multimodal request handling and helper functions out of `server.go`
  without changing the public contract from `multimodal-size-error-contract`.
- Move capability/backend-status helpers out of `server.go` if they can move as
  one cohesive block with no extra abstraction.
- Keep the `Server` type and `Options` construction stable unless a clean API
  change is explicitly covered by docs and tests.
- No new package, dependency, generated route table, or reflection-based router.
- Avoid whitespace churn in unrelated handlers.

## Out Of Scope

- Splitting WebSocket code.
- Splitting supervisor or TUI code.
- Redesigning the action bus.
