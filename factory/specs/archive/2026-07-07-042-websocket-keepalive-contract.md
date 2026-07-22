---
id: websocket-keepalive-contract
title: Add WebSocket ping-pong keepalive to the hand-rolled protocol
status: archived
agent: codex
verification:
  - go test ./internal/server -run 'TestWebSocket|TestNativeContractWebSocket' -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Add WebSocket Ping-Pong Keepalive To The Hand-Rolled Protocol

## Review Source

`fable-last-words.md` accepts the no-dependency WebSocket implementation but
reports missing ping/pong keepalive and asks for the hand-rolled RFC 6455 scope
to be documented.

## Grill Gate

- Decision: keep the hand-rolled WebSocket implementation; do not add a
  WebSocket dependency for this slice.
- Decision: add only the RFC control-frame handling needed for ping/pong
  liveness and graceful close.
- Decision: make writer and timer changes explicit; this is not just a
  `readClientTextFrame` parser tweak.
- Decision: document the supported protocol scope in `API.md` and OpenAPI.

## Goal

Detect dead WebSocket clients and document the intentionally limited
hand-rolled protocol behavior.

## Scope

Relevant files:

- `internal/server/websocket.go`
- `internal/server/websocket_frame.go`
- `internal/server/websocket_subscriptions.go`
- `internal/server/websocket*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN a WebSocket connection is idle, THE SYSTEM SHALL send periodic ping
  frames.
- WHEN a client responds with pong, THE SYSTEM SHALL keep the connection alive.
- WHEN a client misses the configured pong deadline, THE SYSTEM SHALL close the
  connection and cancel active work for that connection.
- WHEN the server writes keepalive frames, THE SYSTEM SHALL use the same
  serialized writer path as text frames so control frames do not race JSON
  responses, status, or log messages.
- WHEN keepalive timing is configured, THE SYSTEM SHALL keep interval/deadline
  values injectable or otherwise testable without sleeping for production
  durations.
- WHEN a client sends a ping, THE SYSTEM SHALL respond with pong or document why
  client-initiated pings are unsupported.
- WHEN docs describe the WebSocket endpoint, THE SYSTEM SHALL state the
  supported frame types, limits, and keepalive behavior.

## Acceptance Criteria

- `wsWriter` or adjacent frame-writing code can emit ping and pong control
  frames while reusing the existing write lock.
- `serveWebSocket` or an adjacent helper owns a keepalive loop that sends server
  pings, observes pongs, and closes/cancels on missed-pong deadline.
- `readClientTextFrame` or adjacent frame code can handle pong and close control
  frames without treating them as unknown text-message errors; close frames still
  terminate the connection cleanly.
- Server ping interval and missed-pong deadline are covered by deterministic
  tests using short test intervals or injectable timeouts.
- Active `api.request` and runtime work is canceled when keepalive closes the
  connection.
- Existing text-message, frame-size, API tunnel, status, and log subscription
  tests still pass.
- No WebSocket library is added.
- API docs and OpenAPI describe keepalive behavior and protocol limits.

## Out Of Scope

- Migrating to a third-party WebSocket package.
- Supporting every RFC 6455 extension.
- Changing the JSON message contract.
