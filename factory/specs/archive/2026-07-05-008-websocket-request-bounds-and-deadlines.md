---
id: websocket-request-bounds-and-deadlines
title: WebSocket request path has bounds and deadlines
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# WebSocket Request Path Has Bounds And Deadlines

## Grill Gate

- Decision: treat this as `P2-1` from the verified proxy/service review.
- Decision: add focused bounds to the existing WebSocket API instead of
  redesigning the protocol.
- Assumption: concurrent WebSocket `api.request` work should be bounded per
  server or connection to avoid easy local DoS.

## Goal

Prevent a WebSocket client from creating unbounded request goroutines,
unbounded long-lived reads, or avoidable large allocations.

## Scope

This slice owns `internal/server/websocket.go` request handling and tests.

## Acceptance Criteria

- WebSocket connections use read deadlines or equivalent liveness handling for
  control/request frames without breaking valid long-lived response streaming.
- Concurrent `api.request` handling is bounded with a small semaphore or
  equivalent backpressure path.
- Oversized text frames are rejected before allocating an 80MB buffer per
  request.
- Error responses for rejected WebSocket requests are deterministic and covered
  by tests.
- Existing successful native and `/v1/*` WebSocket request behavior remains
  compatible.

## Out Of Scope

- Replacing WebSocket with SSE.
- Authentication/rate limiting.
- Changing the message envelope except for documented error responses.
