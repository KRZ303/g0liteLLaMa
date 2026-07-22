---
id: chat-session-spawn-stability
title: Chat session spawn stability
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Chat Session Spawn Stability

## Goal

Stop Chat from creating unexpected new tabs/sessions after the first required blank session.

## Evidence

- User reports new chat tabs randomly appear apart from the first one.
- Existing chat persistence/session code may bootstrap sessions during view/update flows; this spec pins allowed creation paths.

## Grill Gate

- Question: What session creation is allowed?
  Recommended answer: only first bootstrap when no sessions exist, explicit New/+ command, `/new`, and close-last fallback.
- Question: Should send, error, tab switch, refresh, or runner selection create a new tab?
  Recommended answer: no.
- Question: Should close-last fallback create one blank session?
  Recommended answer: yes, to keep Chat usable.

## Requirements

- WHEN Chat state has no sessions, THE SYSTEM SHALL create exactly one initial blank session.
- WHEN Chat view renders repeatedly, THE SYSTEM SHALL not create additional sessions.
- WHEN the user sends a prompt, THE SYSTEM SHALL reuse the active session.
- WHEN a request errors, completes, streams, or is canceled, THE SYSTEM SHALL not create a new session.
- WHEN the user switches app tabs or chat session tabs, THE SYSTEM SHALL not create a new session.
- WHEN the user explicitly chooses New/+ or `/new`, THE SYSTEM SHALL create exactly one new session.
- WHEN the user closes the last session, THE SYSTEM SHALL create exactly one blank fallback session.

## Acceptance Criteria

- Add Go tests for repeated view/update/render cycles preserving session count.
- Add Go tests for send, stream done, error, cancel, tab switch, and runner selection preserving session count.
- Add Go tests for explicit new session and close-last fallback creating exactly one session.
- Add rendered TUI E2E test that common Chat interactions do not grow tab count unexpectedly.
- Existing session persistence tests still pass.

## Out Scope

- New session naming scheme.
- Multi-window chat.
- Store schema migration.
