---
id: websocket-proxy-redirect-parity
title: WebSocket proxy preserves upstream redirects
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/proxy -count=1
  - go test ./...
  - git diff --check
---

# WebSocket Proxy Preserves Upstream Redirects

## Review Gate

- Decision: treat this as `P2-1` from the deep code and architecture review.
- Decision: make WebSocket `/v1/*` forwarding preserve redirect responses like
  the HTTP `/v1/*` reverse proxy path.
- Assumption: the proxy contract is transparent status/header/body forwarding,
  not client-side redirect following inside the server.

## Goal

Make WebSocket proxy calls return upstream `3xx` responses directly instead of
following redirects before packaging the response envelope.

## Scope

This slice owns WebSocket `/v1/*` forwarding behavior and redirect parity tests.

Relevant files:

- `internal/server/websocket.go`
- `internal/server/*_test.go`
- `internal/proxy/*`
- `API.md`

## Acceptance Criteria

- WebSocket `/v1/*` forwarding uses an HTTP client that does not follow
  upstream redirects automatically.
- Upstream `301`, `302`, `307`, and `308` responses preserve status, headers
  including `Location`, and response body in the WebSocket response envelope.
- Tests prove the WebSocket proxy does not issue a second request to the
  redirect destination.
- Tests compare HTTP and WebSocket `/v1/*` redirect handling against the same
  redirect fixture or equivalent assertions.
- Existing WebSocket proxy transport hooks, observation events, and streaming
  behavior remain intact.
- If `API.md` needs clarification, update it without changing the WebSocket
  message schema.

## Out Of Scope

- Redesigning the WebSocket request/response envelope.
- Changing native `/g0litellama/v1/*` WebSocket behavior.
- Adding redirect rewrite or allowlist policy.
