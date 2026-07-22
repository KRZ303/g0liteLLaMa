---
id: chat-thinking-stream
title: Chat show thinking stream
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Chat Show Thinking Stream

## Grill Gate

- Decision: build after shell and chat runner selection are stable.
- Decision: Chat needs an explicit `show thinking` action.
- Decision: thinking output should be live scrolling model thinking output, not only a final static blob.
- Decision: display thinking in Chat without breaking transcript, composer, or footer viewport bounds.
- Open question: none.

## Execution Protocol

- The supervisor MUST stage and execute this spec through Loop Factory.
- The supervisor MUST delegate implementation to a scoped implementer subagent.
- The implementer subagent prompt MUST require using `caveman` and `ponytail` skills.
- The supervisor MUST delegate review/validation to an independent reviewer-validator subagent after implementation.
- The reviewer-validator subagent prompt MUST require using `caveman` and `ponytail` skills.
- The supervisor owns scope control, verification commands, git staging/commit/push decisions, and final reporting.
- Subagents MUST NOT widen scope beyond this spec or edit unrelated files.

## Goal

Expose model thinking/reasoning output in Chat as a live scrolling view controlled by a visible `show thinking` action.

## Scope

This slice owns Chat UI state for showing/hiding thinking, stream capture of reasoning/thinking deltas where available, and bounded rendering of the thinking pane. It may touch proxy/stream parsing only as needed to preserve thinking deltas already emitted by supported backends.

## Requirements

- WHEN Chat is active, THE SYSTEM SHALL expose a `show thinking` action.
- WHEN the user activates `show thinking`, THE SYSTEM SHALL show a live scrolling thinking output pane.
- WHEN thinking output streams during a response, THE SYSTEM SHALL append it to the thinking pane in real time.
- WHEN no thinking output is available, THE SYSTEM SHALL show a compact empty state rather than a blank broken pane.
- WHEN `show thinking` is disabled, THE SYSTEM SHALL preserve normal Chat transcript/composer layout.
- WHEN thinking output is long, THE SYSTEM SHALL keep it inside a bounded scroll area and preserve composer/footer visibility.
- WHEN a chat session changes, THE SYSTEM SHALL show that session's thinking output or empty state.

## Acceptance Criteria

- Add Chat state for `showThinking` and per-session thinking transcript.
- Add visible Chat action in the bottom bar or settings row to toggle thinking visibility.
- Capture reasoning/thinking stream deltas from supported response events without corrupting normal assistant content.
- Thinking pane is live-updated while response streams.
- Thinking pane uses existing `ScrollBox` or equivalent bounded rendering.
- Composer and bottom action bar remain pinned with thinking pane visible.
- Go tests cover toggle state, per-session thinking persistence, streaming append, and viewport bounds with long thinking output.
- Rendered TUI E2E covers enabling `show thinking` and seeing streaming thinking text in a bounded pane.
- If HTTP/WebSocket/API action schemas change, update `API.md`, OpenAPI, and run `python3 scripts/check-openapi.py`.
- Capture fresh screenshot evidence and remove temporary screenshot tests before finishing.

## Out Scope

- Fabricating thinking output for backends that do not provide it.
- Rich markdown formatting for thinking text.
- Long-term thinking archive/export.
- Full palette migration.
