---
id: go-api-client-foundation
title: TUI-lift phase 1 - Public Go API client foundation
status: archived
agent: codex
verification:
  - go test ./pkg/... ./internal/server/... -count=1
  - go test -race ./pkg/...
  - go test ./...
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 1 - Public Go API Client Foundation

## Review Source

The TUI must become a pure API consumer so it can be extracted into its own
Go module (and possibly replaced by non-Go front-ends later). The Svelte web
client already consumes the core over three transports in `web/src/lib/api/`:
HTTP request/response (`client.ts`), a replayable committed-event SSE stream
with revision semantics (`sse.ts`), and a WebSocket logs/status subscription
(`websocket.ts`). The Go TUI needs an equivalent client so both front-ends
exercise one contract.

## Grill Gate

- Decision: core and cmd remain one Go module; the TUI is extracted to its own
  module in the final phase of this series.
- Decision: the TUI is always an API consumer; no dual in-process/HTTP wiring
  survives this series.
- Decision: transports mirror the web client exactly - HTTP for
  request/response, replayable SSE for committed events, WebSocket for
  logs/status. No everything-over-WebSocket dialect.
- Decision: the client lives in a public package (`pkg/apiclient`) so a future
  external TUI module can import it; `internal/` stays off-limits to it.
- Decision: one commit per accepted spec; push the branch after each commit.

## Goal

Provide a public, transport-complete Go client for the native API that the TUI
can adopt in later phases, with contract tests proving parity with the web
client's transport semantics.

## Dependencies

- None.

## Scope

Relevant files:

- new `pkg/apiclient/` package
- `internal/server/` only for contract tests (httptest wiring); no server
  behavior changes
- `API.md` only if a contract ambiguity is discovered and must be documented

## Requirements

- WHEN a caller issues a JSON request, THE CLIENT SHALL resolve paths against a
  configured base origin, enforce a max-response-bytes cap, and decode the
  standardized native API error envelope into a typed error.
- WHEN a caller subscribes to committed events, THE CLIENT SHALL replay from a
  supplied revision, advance its revision only after the caller's handler
  succeeds, surface gaps/invalidation distinctly from events, and reconnect
  with the last confirmed revision.
- WHEN a caller subscribes to logs and status, THE CLIENT SHALL maintain
  connection state (connecting/open/reconnecting/stopped), deliver status
  snapshots and log entries, and enforce a max-message-bytes cap.
- WHEN the server closes or errors any stream, THE CLIENT SHALL reconnect with
  bounded backoff and report state transitions to the caller.
- THE CLIENT SHALL import only stdlib and public packages; importing
  `g0litellama/internal/...` from `pkg/apiclient` production code is forbidden.

## Acceptance Criteria

- `pkg/apiclient` exposes the three transports with contexts and clean
  shutdown; no goroutine leaks under `-race` tests.
- Contract tests run the real `internal/server` handler via httptest and cover:
  error envelope decoding, response byte cap, SSE replay from revision,
  handler-failure not advancing revision, gap surfacing, reconnect resume,
  WS status+log delivery, and WS message cap.
- An import-boundary test (or `scripts/check-architecture.py` rule) rejects
  `internal/` imports inside `pkg/apiclient`.
- No TUI or server production behavior changes in this spec.

## Out Of Scope

- Any TUI adoption of the client.
- New server endpoints or projections.
- OpenAPI-generated clients.
