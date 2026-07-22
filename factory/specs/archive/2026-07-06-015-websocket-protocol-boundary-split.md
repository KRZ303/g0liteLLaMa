---
id: websocket-protocol-boundary-split
title: Split WebSocket protocol code into focused same-package files
status: archived
agent: codex
verification:
  - go test ./internal/server -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Split WebSocket Protocol Code Into Focused Same-Package Files

## Grill Gate

- Decision: full hotspot pass includes `internal/server/websocket.go`.
- Decision: risk-first means protocol behavior must already be covered by route
  capability, request bound, redirect, and proxy parity tests before splitting.
- Assumption: this is a file split, not a WebSocket library migration.

## Goal

Cut `internal/server/websocket.go` into smaller same-package files organized by
handshake/frame parsing, API request tunneling, and subscriptions while keeping
the tested protocol behavior intact.

## Scope

This slice owns WebSocket code layout and nearby test placement.

Relevant files:

- `internal/server/websocket.go`
- new `internal/server/websocket_frame.go` or equivalent
- new `internal/server/websocket_api.go` or equivalent
- new `internal/server/websocket_subscriptions.go` or equivalent
- `internal/server/server_websocket_test.go`
- `internal/server/server_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- WebSocket handshake and raw frame parsing live apart from native/proxy
  `api.request` handling.
- Status/log subscription code lives apart from request tunneling code.
- The `api.request` path keeps the clean native capability behavior from
  `native-api-capability-contract`.
- Tests still cover oversized frames, concurrent request limits, cancellation,
  proxy redirects, invalid upstream targets, native route errors, and
  multimodal tunneling.
- No new WebSocket dependency is introduced.
- No compatibility shim is added for behavior intentionally removed by the clean
  native API contract.

## Out Of Scope

- Replacing the WebSocket protocol with SSE or gRPC.
- Redesigning action bus events.
- Splitting non-WebSocket server handlers.
