---
id: tui-chat-stream-throttle
title: TUI chat stream UI and persistence throttle
status: archived
agent: codex
verification:
  - go test ./internal/tui -run 'Test.*Chat.*Stream' -count=1
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - git diff --check
---

# TUI Chat Stream UI And Persistence Throttle

## Review Source

The review reports that chat streaming likely over-renders and over-persists.
Current stream chunk handling appends content, recomputes message lines, and
calls `saveActiveChatSessionOrReload()` on content and thinking chunks. A fast
stream can therefore produce many Tea messages, full line-wrapping passes, and
store writes.

## Grill Gate

- Decision: throttle UI and persistence in the TUI stream path only; do not
  replace the OpenAI-compatible client.
- Decision: keep final/error/cancel persistence immediate.
- Decision: use timers and small buffers in the existing chat model rather than
  adding a dependency.
- Decision: tests should use an injected clock or flush scheduler instead of
  wall-clock sleeps.

## Goal

Keep chat streaming responsive under high chunk rates by batching UI updates
and store persistence.

## Scope

Relevant files:

- `internal/tui/chat_api.go`
- `internal/tui/chat_model.go`
- `internal/tui/chat_sessions.go`
- `internal/tui/page_chat.go`
- `internal/tui/model.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN raw stream chunks arrive faster than the UI flush interval, THE SYSTEM
  SHALL buffer text/thinking content and flush visible model state at roughly
  20-30 FPS maximum.
- WHEN raw stream chunks arrive faster than the UI flush interval, THE SYSTEM
  SHALL avoid producing one visible Tea/model update per provider chunk.
- WHEN stream chunks arrive faster than the persistence interval, THE SYSTEM
  SHALL persist the active or background session no more than about once per
  500-1000 ms.
- WHEN a stream finishes, fails, or is cancelled, THE SYSTEM SHALL flush pending
  text/thinking content and persist final session state immediately.
- WHEN a background session streams, THE SYSTEM SHALL apply the same persistence
  throttle without losing chunks.
- WHEN the user switches sessions during streaming, THE SYSTEM SHALL preserve
  active request IDs, pending chunks, scroll state, and final saved content.

## Acceptance Criteria

- Add a small stream buffer state for pending content/thinking, last UI flush,
  and last persistence flush.
- Add an injected clock, timer, or flush scheduler so throttle tests avoid
  wall-clock sleeps.
- High-frequency chunk tests prove many content chunks produce fewer visible
  Tea/model update flushes than chunks while final content is complete.
- High-frequency chunk tests prove many content chunks produce fewer store
  writes than chunks while final content is complete.
- Tests cover active-session streaming, background-session streaming, done,
  error, and cancel flushes.
- Existing streaming request payload behavior, thinking visibility, token-rate
  display, and cancel behavior remain covered.
- No new dependency is introduced.
- Rendered TUI E2E chat streaming scenarios still pass.

## Out Of Scope

- Full transcript virtualization.
- Provider-specific streaming protocols.
- Changing chat request schema.
- Visual chat redesign.
