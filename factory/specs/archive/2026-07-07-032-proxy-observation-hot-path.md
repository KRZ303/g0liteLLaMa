---
id: proxy-observation-hot-path
title: Decouple proxy observation from streaming hot path
status: archived
agent: codex
verification:
  - go test ./internal/server -run 'TestObserving|TestProxyObservation|TestOpenAIProxy' -count=1
  - go test ./internal/tui/store/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Decouple Proxy Observation From Streaming Hot Path

## Review Source

`fable-last-words.md` reports that `ObservingRoundTripper` dispatches one
command-bus action per response `Read`, while each dispatch clones app state,
can synchronously append SQLite events, and grows `CommandBus.log` without a
bound.

## Grill Gate

- Decision: keep proxy observation, but do not put one synchronous bus dispatch
  on every token-stream chunk.
- Decision: preserve request-start, response-end, and response-error
  observability; record aggregate response totals instead of per-read chunks.
- Decision: keep `ActionTypeProxyResponseChunk` and replay compatibility for
  old persisted data unless removal is proven safe by migration tests.
- Decision: cap the in-memory command-bus log with the smallest ring/drop-oldest
  implementation that preserves subscriber delivery and current public reads.
- Decision: update `API.md` and OpenAPI if persisted `/events`, WebSocket, or
  action payload behavior changes.

## Goal

Remove proxy streaming from the command-bus/SQLite hot path and keep long
sessions from growing in-memory action history without bound.

## Scope

Relevant files:

- `internal/server/observe.go`
- `internal/server/observe*_test.go`
- `internal/server/server_websocket_api_test.go`
- `internal/tui/store/command_bus.go`
- `internal/tui/store/command_bus_persistence.go`
- `internal/tui/store/store.go`
- `internal/tui/store/*_test.go`
- `internal/tui/store/sqlite/*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN a proxied streaming response is read, THE SYSTEM SHALL NOT dispatch one
  command-bus action per successful `Read`.
- WHEN a proxied response closes, THE SYSTEM SHALL dispatch one response-end
  observation with status, content type, total bytes, and chunk/read count.
- WHEN response-end observations are serialized, THE SYSTEM SHALL include
  `totalBytes` and `chunkCount` fields on the `ProxyResponseEndPayload` schema.
- WHEN a proxied request fails before a response is returned, THE SYSTEM SHALL
  still dispatch a response-error observation.
- WHEN proxy observation actions are accepted, THE SYSTEM SHALL NOT synchronously
  append one SQLite event per response body chunk.
- WHEN `CommandBus.Log()` is read after many actions, THE SYSTEM SHALL return a
  bounded recent history or another documented bounded view, not all actions
  since process start.
- WHEN older persisted `proxy:response-chunk` events are replayed, THE SYSTEM
  SHALL keep replay compatible or document and test the migration behavior.

## Acceptance Criteria

- `observingBody.Read` only accumulates counters in memory and does not call
  `CommandBus.Dispatch`.
- `observingBody.Close` emits one terminal observation for successful responses,
  including total response bytes and read/chunk count.
- `store.ProxyResponseEndPayload` has `TotalBytes int` and `ChunkCount int`
  fields with JSON keys `totalBytes` and `chunkCount`.
- `proxy:response-chunk` is not emitted for new streamed responses; if the type
  remains, tests prove old chunk events still replay safely.
- Existing observe tests that assert per-read `proxy:response-chunk` dispatch are
  rewritten or removed to match the aggregate response-end contract.
- The hardcoded streamed-response `Truncated: true` path is not used for new
  response observations after chunk emission is removed.
- Proxy observation event persistence behavior is deliberate and documented:
  either proxy observations are excluded from the durable event log, or only
  start/end/error aggregate events are durably appended.
- `CommandBus.log` has a bounded maximum size with drop-oldest behavior or a
  similarly small bounded implementation.
- Tests cover a multi-chunk response and prove the bus/log/event count is
  aggregate, not per chunk.
- Tests cover that sensitive response body data is still not stored.
- A benchmark or focused long-stream test measures the previous hot path shape:
  many chunks must not create one bus log entry and one event append per chunk.
- `API.md` and OpenAPI describe the final proxy observation event contract.

## Out Of Scope

- Adding metrics, tracing, or external telemetry.
- Replacing the command bus.
- Changing proxied OpenAI request or response bytes.
- Introducing a background event bus unless aggregate dispatch still proves too
  slow in the focused benchmark.
