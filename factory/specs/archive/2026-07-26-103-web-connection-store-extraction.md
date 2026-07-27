---
id: web-connection-store-extraction
title: Coalesce web refreshes and keep chat alive across navigation
status: archived
agent: claude
verification:
  - bun run web:check
  - bun run web:test
  - bun run web:e2e
  - go test ./...
---

# Coalesce Web Refreshes And Keep Chat Alive Across Navigation

## Review Source

`opusreview.md` P2-9, plus the narrowed remainder of `fixes.md` appendix A4.

## Goal

The web UI does not fall arbitrarily far behind a chatty core, and navigating
away does not silently abort a generation.

## Dependencies

- `web-chat-send-guard` should land first; both touch the chat lifecycle.

## Scope

- `web/src/App.svelte` — the transport/refresh logic only, roughly 150 lines
- the connection store it moves into
- `web/src/features/chat/` mounting
- `web/e2e/`

## Requirements

- WHEN refreshes are requested faster than they complete, THE SYSTEM SHALL
  coalesce them. `workspaceRefreshQueue` chains every request with no
  coalescing, while a chatty WebSocket `status` push triggers a full snapshot
  load per frame, so the queue grows without bound and the UI drifts.
- WHEN the user navigates away from chat, THE SYSTEM SHALL NOT abort an
  in-flight generation without warning. `Chat` is mounted behind `{#if}` today,
  so the stream dies on navigation. Either keep the stream owned by the store
  rather than the component, or warn and require confirmation.
- WHEN the transport logic moves out of `App.svelte`, THE SYSTEM SHALL move
  only the connection/refresh concern. Do not perform the three-way split
  proposed in `fixes.md` A4 — the review's judgment, which the main thread
  agrees with, is that the remaining shell responsibilities are comprehensible
  and a full split buys churn.

## Acceptance Criteria

- A test drives N rapid refresh triggers and asserts the number of snapshot
  loads is bounded well below N, and that the final state is current. Prove the
  pre-fix queue issues N.
- A test asserts an in-flight generation survives a navigation away and back,
  or that the user is warned — whichever design is chosen, state it explicitly
  in the implementation report.
- An E2E spec covers navigate-away-mid-stream.
- `App.svelte` line count reported before and after; the reduction should be
  roughly the extracted transport block and no more.

## Out Of Scope

- Splitting `App.svelte` further. That deferral stands.
- Restyling or restructuring any view.
