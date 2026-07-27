---
id: apiclient-connection-robustness
title: Bound the streaming handshake and make the backoff reset mean something
status: archived
agent: claude
verification:
  - go test ./pkg/apiclient/... -count=1
  - go test -race -count=2 ./pkg/apiclient/...
  - go test ./...
  - (cd tui && go test ./...)
  - scripts/validate.sh
---

# Bound The Streaming Handshake And Fix The Backoff Reset

## Review Source

`opusreview.md` P2-1 and P2-2. Both partially undo work that F2 and F4 were
supposed to complete.

## Goal

A core that accepts connections but never makes progress is detected, surfaced,
and backed off from.

## Dependencies

- None.

## Scope

- `pkg/apiclient/sse.go` (`defaultStreamingHTTPClient`, the reset at `:196-200`)
- `pkg/apiclient/websocket.go` (the reset at `:168`, the handshake, the ctx
  watchdog)
- `pkg/apiclient/http.go` if the transport is shared
- `pkg/apiclient` tests

## Requirements

- WHEN a stream connection is established, THE SYSTEM SHALL NOT reset the
  reconnect attempt counter on response headers alone. Today `EventConnected`
  fires at headers for SSE and immediately after the upgrade for WebSocket, so
  a core that returns 200 and instantly EOFs reconnects at the 250 ms floor
  forever with no escalation. Reset only after the connection has stayed open
  past a threshold or has committed at least one event.
- WHEN the streaming client issues a request, THE SYSTEM SHALL bound the time
  spent waiting for response headers. `defaultStreamingHTTPClient` correctly
  omits a whole-response timeout, but inherits a transport with no
  `ResponseHeaderTimeout`, so a core that accepts and never writes headers
  parks `hc.Do` indefinitely: no reconnect, no state transition, no error.
- WHEN the WebSocket handshake runs, THE SYSTEM SHALL apply a deadline to the
  upgrade write and header reads on the raw `net.Conn`, and SHALL honour the
  caller's context. Today the ctx watchdog only starts after dial returns, so
  `Stop()` cannot interrupt a stalled handshake.
- WHEN a connect attempt fails, THE SYSTEM SHALL report it through the error
  hook rather than swallowing it into an empty `if` body.
- WHEN computing backoff, THE SYSTEM SHALL guard against duration overflow and
  SHALL apply jitter.

## Acceptance Criteria

- A test with a server that returns 200 then immediately EOFs proves the
  backoff escalates rather than pinning at the floor. Prove it fails against
  the current reset placement — the existing F4 test codifies exactly this
  shape as healthy, so that test's intent must be revisited, not just its
  assertions.
- A test with a server that accepts and never writes headers proves the SSE
  client gives up within the bound and transitions state. Prove it hangs
  pre-fix (use a short bound and a test timeout).
- A test proves `Stop()` interrupts a WebSocket handshake against a server that
  accepts the TCP connection and sends nothing.
- A test proves connect errors reach the error hook.
- `go test -race -count=2 ./pkg/apiclient/...` clean.

## Out Of Scope

- Changing the unary `DefaultRequestTimeout` (10s) set by F2.
- The action-bus or chat streaming client, which uses `http.DefaultClient`
  directly — note it, but do not change it here.
