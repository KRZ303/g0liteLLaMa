---
id: web-chat-send-guard
title: Prevent duplicate concurrent chat sends in the web UI
status: archived
agent: claude
verification:
  - bun run web:check
  - bun run web:test
  - bun run web:e2e
  - go test ./...
---

# Prevent Duplicate Concurrent Chat Sends

## Review Source

`opusreview.md` P1-5.

## Goal

Pressing Enter twice quickly sends one message, not two.

## Dependencies

- None.

## Scope

- `web/src/features/chat/Chat.svelte`
- the chat store / transport module it calls
- `web/e2e/` spec coverage

## Requirements

- WHEN a send begins, THE SYSTEM SHALL set the sending guard synchronously as
  the first statement of `sendMessage`, before any `await`. Today the guard is
  set only after an awaited network round trip, so a second Enter inside that
  window starts a second completion against the same session.
- WHEN a send is already in flight, THE SYSTEM SHALL ignore further send
  requests for that session rather than starting a second stream.
- WHEN a send completes, fails, or is aborted, THE SYSTEM SHALL clear the guard
  on every path.
- WHEN a stream is superseded, THE SYSTEM SHALL abort the previous
  `AbortController` rather than overwriting the reference and leaking it.
- WHEN two sends do race, THE SYSTEM SHALL NOT produce conflicting
  `expectedRevision` values against the same session.

## Acceptance Criteria

- A test fires two send requests within the same tick and asserts exactly one
  request reaches the transport. Prove it fails against the current code.
- A test asserts the guard clears after an error response and after an abort.
- A test asserts no `AbortController` is replaced without being aborted.
- An E2E spec covers the double-Enter case against the mocked transport.

## Out Of Scope

- `App.svelte` restructuring.
- The refresh-queue coalescing work — separate spec.
