---
id: websocket-proxy-transport-parity
title: WebSocket v1 proxy transport parity
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# WebSocket V1 Proxy Transport Parity

## Grill Gate

- Decision: treat this as a P2 architecture/behavior parity fix.
- Decision: preserve the current WebSocket request/response envelope.
- Assumption: the smallest acceptable fix reuses the same proxy transport path
  as HTTP `/v1/*` requests instead of constructing a separate default client.

## Goal

Make WebSocket `/v1/*` proxy calls use the same configured proxy transport and
observation path as ordinary HTTP `/v1/*` proxy calls.

## Scope

This slice owns WebSocket proxy forwarding internals and the shared proxy
transport hook. It must not redesign the native WebSocket protocol.

Relevant files:

- `internal/server/websocket.go`
- `internal/server/server.go`
- `internal/proxy/*`
- `internal/server/*_test.go`

## Acceptance Criteria

- WebSocket `/v1/*` calls no longer create an isolated `http.Client` with
  `http.DefaultTransport` when the server proxy has a configured transport.
- HTTP and WebSocket `/v1/*` proxy paths both preserve observation behavior.
- Tests prove a custom proxy transport is used for WebSocket proxy calls.
- Tests prove WebSocket proxy observation still records the expected request and
  response action events.
- Streaming response delivery over WebSocket remains chunked as before.

## Out Of Scope

- Changing WebSocket message schemas.
- Removing the HTTP reverse proxy.
- Adding a second proxy abstraction when a small shared hook is enough.
