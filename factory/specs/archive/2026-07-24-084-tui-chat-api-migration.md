---
id: tui-chat-api-migration
title: TUI-lift phase 4 - Chat workspace over the API
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 4 - Chat Workspace Over The API

## Review Source

TUI chat already sends completion requests over HTTP with SSE streaming
(`internal/tui/chat_api.go`), but session state, chat settings, and transcript
persistence flow through the in-process command bus
(`chat_sessions.go`, `chat_model.go`). The web Chat feature proved the
API-side session contract in the desktop parity phases.

## Grill Gate

- Decision: chat sessions, transcripts, settings, and runner selection render
  from the projection mirror; session mutations dispatch through the HTTP
  action/session routes the web client uses.
- Decision: completion streaming keeps its current direct HTTP+SSE path to the
  runner routes; only state management migrates.
- Decision: any session projection gap is filled server-side in this spec
  with `API.md`/OpenAPI updated in the same change.

## Goal

The Chat workspace holds no authoritative state in-process: sessions,
settings, and transcripts are server state observed through the mirror, and
the TUI behaves identically before and after.

## Dependencies

- `tui-runners-dashboard-api-migration`

## Scope

Relevant files:

- `internal/tui/chat_sessions.go`, `chat_model.go`, `page_chat.go`,
  `chat_api.go`, `chat_request.go`
- `internal/server/` + `API.md` + OpenAPI for gap-filling only
- rendered TUI E2E chat coverage

## Requirements

- WHEN a session is created, renamed, cleared, or deleted, THE SYSTEM SHALL
  perform it via the HTTP session contract and render the outcome from the
  mirror, not from locally mutated state.
- WHEN a completion streams, THE SYSTEM SHALL append locally only for live
  rendering; the committed transcript SHALL converge to the server projection.
- WHEN chat generation settings change, THE SYSTEM SHALL persist them through
  the settings API and read effective values from the mirror.
- Streaming cancel, thinking-stream rendering, session tabs, and runner
  targeting SHALL keep current behavior, mouse and keyboard alike.

## Acceptance Criteria

- No `store.CommandBus` reads/dispatches remain in chat files.
- A restart-shaped test proves a TUI reconnecting mid-conversation renders the
  same transcript the server holds.
- Rendered TUI chat E2E stays green; fresh Chat workspace screenshot captured
  (not committed).
- Any new/changed session routes documented in `API.md` and OpenAPI with
  server tests.

## Out Of Scope

- Launch, Setup, Benchmark pages.
- Changing the completion request/stream wire format.
- Multi-client conflict resolution beyond last-write-wins already provided by
  the server.
