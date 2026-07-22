---
id: websocket-native-body-cap-scope
title: WebSocket native re-entry keeps route body caps scoped
status: archived
agent: codex
verification:
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# WebSocket Native Re-entry Keeps Route Body Caps Scoped

## Grill Gate

- Decision: treat this as `P2-2` from the verified proxy/service review.
- Decision: preserve WebSocket native route re-entry, but do not disable body
  caps globally for every native route.
- Assumption: only routes that truly need larger WebSocket-borne bodies should
  opt in.

## Goal

Ensure WebSocket requests to native routes cannot bypass normal native request
body limits just because they are internally re-entered through the HTTP
handler.

## Scope

This slice owns body-limit handling across:

- `internal/server/websocket.go`
- `internal/server/native_body.go`
- `internal/server/server.go`
- `internal/server/*_test.go`

## Acceptance Criteria

- WebSocket native re-entry applies the same default request body cap as direct
  native HTTP routes.
- Any route that needs a larger cap opts in explicitly by route or helper, not
  by disabling limits for all native WebSocket requests.
- Tests cover an oversized WebSocket native request that previously bypassed
  the native cap.
- Document any public request-size behavior changes in `API.md` and OpenAPI.
- Existing legitimate native WebSocket requests still pass.

## Out Of Scope

- Generic rate limiting.
- Changing `/v1/*` proxy streaming behavior.
- Removing native WebSocket support.
