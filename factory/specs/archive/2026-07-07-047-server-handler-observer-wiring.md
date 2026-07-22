---
id: server-handler-observer-wiring
title: Move proxy observer wiring out of Server.Handler side effects
status: archived
agent: codex
verification:
  - go test ./internal/server -run 'Test.*Handler|TestObserving|TestOpenAIProxy|TestWebSocketAPIRequestObservesOpenAIProxyResponse' -count=1
  - go test ./internal/server -count=1
  - go test ./...
  - git diff --check
---

# Move Proxy Observer Wiring Out Of Server.Handler Side Effects

## Review Source

The follow-up review for `fable-last-words.md` reports that `Server.Handler()`
mutates proxy transport state by wrapping the proxy transport with
`ObservingRoundTripper` when a command bus is present.

## Grill Gate

- Decision: keep proxy observation, but make handler construction/getter calls
  side-effect-free.
- Decision: wire the observer once during `New` or through a small explicit
  helper used before serving requests.
- Decision: preserve custom proxy transports and avoid double-wrapping an
  existing `ObservingRoundTripper`.
- Decision: do not add a broader dependency-injection framework for one wiring
  concern.

## Goal

Make `Server.Handler()` pure with respect to proxy transport state so repeated
or concurrent handler access cannot race with request serving or hide transport
mutation in a getter-style method.

## Scope

Relevant files:

- `internal/server/server.go`
- `internal/server/observe.go`
- `internal/server/observe*_test.go`
- `internal/server/server_websocket_api_test.go`
- `internal/proxy/proxy.go` only if a tiny helper is needed there

## Requirements

- WHEN a server is constructed with both proxy and command bus, THE SYSTEM SHALL
  wire proxy observation before requests are served without relying on
  `Server.Handler()` mutating transport state.
- WHEN the proxy transport is nil, THE SYSTEM SHALL preserve current behavior by
  observing `http.DefaultTransport`.
- WHEN a custom proxy transport is configured before observer wiring, THE SYSTEM
  SHALL wrap that transport and preserve its behavior.
- WHEN proxy transport is already an `ObservingRoundTripper`, THE SYSTEM SHALL
  not double-wrap it.
- WHEN `Server.Handler()` is called repeatedly or concurrently, THE SYSTEM SHALL
  not mutate proxy transport state.
- WHEN tests need to replace transport after server construction, THE SYSTEM
  SHALL use an explicit helper or construct the server in the correct order.

## Acceptance Criteria

- The observer-wiring block is removed from `Server.Handler()`.
- `Server.Handler()` only builds/registers the mux and CORS wrapper.
- Tests prove a proxied OpenAI request is still observed when server options
  include both proxy and command bus.
- Tests prove a custom transport installed before wiring is used by proxied HTTP
  and WebSocket API requests.
- Tests prove repeated `Handler()` calls do not change the proxy transport.
- Existing proxy observation, OpenAI proxy, and WebSocket proxy tests still pass.

## Out Of Scope

- Changing proxy routing, target resolution, or observed payload schemas.
- Replacing `httputil.ReverseProxy`.
- Adding a dependency-injection framework.
