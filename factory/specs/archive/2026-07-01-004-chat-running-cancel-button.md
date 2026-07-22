---
id: chat-running-cancel-button
title: Chat in-progress cancel button
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Chat In-Progress Cancel Button

## Goal

Show and wire a visible cancel control while a chat request is running.

## Evidence

- User requests a cancel button in Chat while a prompt is in progress.
- Archived specs mention abort controls, but user reports the visible running-state affordance is still missing or not usable.

## Grill Gate

- Question: Should the button text be `Cancel` or `X`?
  Recommended answer: use `Cancel` if it fits; fall back to `X` only in tight width.
- Question: What happens to partial assistant text after cancel?
  Recommended answer: keep partial assistant text and mark request idle/canceled.
- Question: Should cancel call upstream abort or only stop local streaming?
  Recommended answer: call the existing request context cancel path so upstream work is canceled where possible.

## Requirements

- WHEN a Chat request is idle, THE SYSTEM SHALL show the send control and not show Cancel.
- WHEN a Chat request is running, THE SYSTEM SHALL show a visible Cancel control in the composer/status area.
- WHEN the user clicks Cancel, THE SYSTEM SHALL cancel the active request through the existing chat cancel context.
- WHEN cancel succeeds, THE SYSTEM SHALL set Chat back to idle, clear busy state, and keep any partial assistant text.
- WHEN cancel occurs before any assistant text, THE SYSTEM SHALL not create an empty extra assistant message.
- WHEN the canceled stream later emits stale chunks, THE SYSTEM SHALL ignore them for the canceled request/session.

## Acceptance Criteria

- Add Go tests for idle send vs busy Cancel rendering and hit targets.
- Add Go test for click Cancel clearing busy state and preserving partial assistant text.
- Add Go test that stale chunks after cancel do not append new output.
- Add rendered TUI E2E test for a slow response: send, observe Cancel, click Cancel, return to idle.
- Existing `/stop` command behavior still works.

## Out Scope

- Multi-request queueing.
- Server-side runner process kill.
- Chat transcript redesign.
