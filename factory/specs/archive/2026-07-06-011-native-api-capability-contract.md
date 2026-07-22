---
id: native-api-capability-contract
title: Native API capability contract and clean WebSocket tunnel surface
status: archived
agent: codex
verification:
  - go test ./internal/server -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Native API Capability Contract And Clean WebSocket Tunnel Surface

## Grill Gate

- Decision: user selected the full hotspot architecture pass (`C3`).
- Decision: optimize risk-first: fix contract bugs and lock behavior before
  broad file splits.
- Decision: backward compatibility is not required; use a clean API surface
  when it reduces ambiguity or code.
- Assumption: direct native HTTP remains supported, but WebSocket `api.request`
  should expose only routes that can behave correctly through HTTP-like response
  envelopes.

## Goal

Replace the broad "`/g0litellama/v1/*` works through WebSocket" claim with a
tested native route capability contract covering direct HTTP, WebSocket tunnel
support, streaming support, body caps, and error shape.

## Scope

This slice owns the route capability contract and the clean-break behavior for
native routes tunneled through WebSocket.

Relevant files:

- `internal/server/server.go`
- `internal/server/websocket.go`
- `internal/server/actions.go`
- `internal/server/*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- Add a table-driven native route capability test covering representative
  `/g0litellama/v1/*` routes.
- The table records, per route, whether direct HTTP is supported, whether
  WebSocket `api.request` is supported, whether the response is streaming, the
  body cap class, and the public error shape.
- `GET /g0litellama/v1/events/stream` is not advertised as a WebSocket
  `api.request` target unless the implementation translates SSE into WebSocket
  envelopes without requiring `http.Flusher`.
- If the clean break rejects SSE through `api.request`, the rejection is
  deterministic, tested, and documented with a stable status/body.
- Remove or rewrite docs/OpenAPI text that says native `/g0litellama/v1/*`
  targets work generically through `api.request`.
- Keep `GET /g0litellama/v1/ws` explicitly unsupported as an `api.request`
  target.
- Preserve proxy `/v1` and `/v1/*` WebSocket tunnel behavior except where the
  capability table exposes a real bug.

## Out Of Scope

- Changing OpenAI-compatible `/v1/*` proxy schemas.
- Replacing the WebSocket protocol.
- Refactoring large files beyond the minimum needed to land the contract.
