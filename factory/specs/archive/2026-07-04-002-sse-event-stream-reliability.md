---
id: sse-event-stream-reliability
title: SSE event stream reliability contract
status: archived
agent: codex
verification:
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# SSE Event Stream Reliability Contract

## Grill Gate

- Decision: `/events/stream` should not silently pretend to be reliable if it
  can drop committed actions.
- Recommended default: make the stream revision-backed using the existing event
  log when available, and document best-effort behavior only for no-log mode.
- Assumption: API docs and OpenAPI must stay aligned with the final contract.

## Goal

Bring `GET /g0litellama/v1/events/stream` into alignment with its documented
stored-action/event semantics so clients can detect or avoid missed revisions.

## Scope

This slice owns native SSE event stream behavior, the command bus subscriber
contract needed by that stream, and API documentation for replay or best-effort
behavior.

## Acceptance Criteria

- A slow SSE client must not silently miss committed persisted events without a
  detectable gap or documented best-effort mode.
- Prefer using `EventsSince` and state revisions to provide replay or catch-up
  for clients that reconnect with an `after` revision.
- If no event log backend is configured, the API must clearly document that the
  live stream is best-effort and cannot replay missed events.
- Add handler tests covering:
  - initial replay from an `after` revision when event log data exists,
  - live delivery of new events,
  - slow-client or overflow behavior with no silent success claim.
- Update `API.md` and `docs/openapi/g0litellama.openapi.json` for any request
  parameters, event fields, or best-effort caveats.

## Out Of Scope

- Replacing SSE with WebSocket events.
- Changing action payload schemas except where needed to expose revision/gap
  information.
- Adding external message queue dependencies.
