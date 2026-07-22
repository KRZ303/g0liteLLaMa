---
id: websocket-proxy-observation-parity
title: WebSocket v1 proxy observation parity
status: archived
agent: codex
verification:
  - go test ./...
  - scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---

# WebSocket V1 Proxy Observation Parity

## Grill Gate

- Decision: WebSocket `api.request` for `/v1/*` must honor the same proxy
  observation contract as direct HTTP `/v1/*`.
- Recommended default: route WebSocket proxy requests through the same observed
  transport path instead of duplicating observation emits.
- Assumption: response bytes and status behavior must remain compatible with
  current WebSocket tunnel clients.

## Goal

Ensure `/g0litellama/v1/ws` `api.request` calls to OpenAI-compatible `/v1/*`
paths produce the same `proxy:*` action observations as direct HTTP proxy
traffic.

## Scope

This slice owns `internal/server/websocket.go` proxy tunneling and the server
proxy wiring needed to reuse observation. Native `/g0litellama/v1/*`
WebSocket tunneling remains a separate path.

## Acceptance Criteria

- WebSocket `api.request` to `/v1/chat/completions` dispatches
  `proxy:request-start`, `proxy:response-chunk`, and `proxy:response-end` or
  `proxy:response-error` with the same role routing as direct HTTP proxy
  requests.
- WebSocket proxy responses preserve existing `api.response.*` message shape,
  status code, headers, and body delivery semantics.
- The implementation avoids a second hand-written proxy observation pipeline
  unless reusing the existing observed transport is not practical.
- Add tests that prove WebSocket `/v1/*` calls update the command bus while
  direct native WebSocket requests do not emit proxy observations.
- Update `API.md` and OpenAPI if the WebSocket proxy observation contract or
  limitations change.

## Out Of Scope

- Reworking the custom WebSocket framing implementation.
- Changing native action/state WebSocket route support.
- Changing OpenAI-compatible HTTP proxy behavior.
