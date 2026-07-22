---
id: openai-proxy-observation
title: OpenAI proxy observation into action store
status: archive
agent: codex
verification:
  - go test ./...
  - scripts/runtime-backend-e2e.sh
  - git diff --check
---

# OpenAI Proxy Observation Into Action Store

## Goal

Keep `/v1/*` as a transparent OpenAI-compatible proxy while mirroring observed
traffic into the store, task log, and event stream for TUI/API debugging.

## Scope

Observe requests and responses for pinned runner slots: main, embedding, and
reranking. Secondary runners are not important in this slice.

## Acceptance Criteria

- `/v1/*` request and response semantics remain OpenAI-compatible.
- `/v1/chat/completions` streaming still returns OpenAI-style SSE chunks.
- The proxy dispatches observed actions for request start, response chunks,
  completion, and errors.
- Observed chat sessions are auto-created with `source=api`.
- Observed API sessions do not replace the TUI active local session by default.
- Observed events include correlation IDs tying request, task, stream chunks,
  and completion/error together.
- Store observation must not delay or mutate the proxied response beyond
  minimal bookkeeping.
- Add tests that compare proxied response compatibility and observed store
  events.
- Preserve the current pinned slot behavior for main, embedding, and reranking.

## Notes

The proxy response is the contract for `/v1/*`. Store observation is internal
debugging and state tracking.

## Implementation

### Files changed
- `internal/tui/store/store.go` — proxy action types, payloads, ChatSession
- `internal/tui/store/reducers.go` — ReduceProxy, ReduceChat session creation
- `internal/proxy/proxy.go` — SetTransport method
- `internal/server/server.go` — wire ObservingRoundTripper in Handler()

### Files created
- `internal/server/observe.go` — ObservingRoundTripper, observingBody
- `internal/server/observe_test.go` — 14 integration and unit tests

### Key decisions
- Async dispatch via goroutines — never blocks the proxy response
- Wraps body at the RoundTrip level for transparent SSE streaming support
- API sessions created with SourceOpenAI, ActiveSessionID never changed
- Observing transport is nil-safe — no-op when command bus absent
