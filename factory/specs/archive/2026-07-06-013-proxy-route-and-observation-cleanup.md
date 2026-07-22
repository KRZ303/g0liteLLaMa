---
id: proxy-route-and-observation-cleanup
title: Proxy route helpers and observation IDs have one safe implementation
status: archived
agent: codex
verification:
  - go test ./internal/proxy ./internal/proxyroute ./internal/server -count=1
  - go test ./...
  - git diff --check
---

# Proxy Route Helpers And Observation IDs Have One Safe Implementation

## Grill Gate

- Decision: apply ponytail cleanup where deletion reduces future routing bugs.
- Decision: fix low-risk robustness issues before splitting files.
- Assumption: `internal/proxyroute` is the right existing package for shared
  proxy path semantics.

## Goal

Remove duplicated proxy URL path joining between HTTP proxy and WebSocket proxy,
delete unused WebSocket response helper code, and make proxy observation
correlation IDs use checked randomness.

## Scope

This slice owns small cleanup shared by proxy and WebSocket paths.

Relevant files:

- `internal/proxy/proxy.go`
- `internal/proxy/proxy_test.go`
- `internal/proxyroute/route.go`
- `internal/proxyroute/route_test.go`
- `internal/server/websocket.go`
- `internal/server/server_test.go`
- `internal/server/observe.go`
- `internal/server/observe_test.go`

## Acceptance Criteria

- HTTP proxy and WebSocket proxy use one shared helper for joining target base
  paths with incoming request paths, including escaped path cases.
- Existing path-prefix and redirect parity tests still pass for HTTP and
  WebSocket proxy requests.
- The unused `sendAPIJSONResponse` helper is removed.
- Proxy observation correlation ID generation checks random byte read errors
  and short reads, matching the existing checked action ID style.
- Tests cover the error path by injecting or otherwise forcing a failed random
  read without relying on OS entropy failure.
- No new dependency, routing abstraction, or compatibility shim is added.

## Out Of Scope

- Changing proxy role routing.
- Changing observation payload schemas.
- Redesigning the command bus.
