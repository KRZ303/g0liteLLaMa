---
id: chat-thinking-request-payload
title: Chat thinking setting affects next request
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Chat Thinking Setting Affects Next Request

## Goal

Make the Chat Thinking setting change the next `/v1/chat/completions` request body, for streaming and non-streaming sends.

## Evidence

- User reports changing Thinking in the Chat window does not affect the next prompt.
- Current chat code captures thinking text from upstream responses, but request construction must prove it sends the setting.

## Grill Gate

- Question: What request field should Thinking use?
  Recommended answer: use the existing repo/backend-supported field if present; otherwise add the smallest local request option needed and cover it with an upstream-body test before implementation.
- Question: Should Thinking off be omitted or sent as false?
  Recommended answer: omit when off unless current backend docs/tests require explicit false.
- Question: Should this change API docs?
  Recommended answer: no if this is TUI-to-upstream request shaping only; update `API.md` and OpenAPI only if public native/API contract changes.

## Requirements

- WHEN Chat Thinking is off and the user sends a prompt, THE SYSTEM SHALL send a request body that represents thinking disabled according to the selected backend contract.
- WHEN Chat Thinking is on and the user sends the next prompt, THE SYSTEM SHALL send a request body that represents thinking enabled according to the selected backend contract.
- WHEN Chat uses streaming mode, THE SYSTEM SHALL apply the same Thinking request setting as non-streaming mode.
- WHEN the user toggles Thinking, THE SYSTEM SHALL save the setting to the active chat session/defaults using existing persistence.
- WHEN a request is sent, THE SYSTEM SHALL use the current Thinking setting at send time, not the prior prompt's value.
- WHEN response chunks include thinking/reasoning content, THE SYSTEM SHALL continue to capture and render that text as before.

## Acceptance Criteria

- Add Go tests with a local HTTP test server asserting request JSON differs for Thinking off vs on.
- Test both streaming and non-streaming request builders/paths.
- Test toggling Thinking immediately before send affects that send.
- Existing thinking stream rendering tests still pass.
- Rendered TUI E2E covers toggling Thinking then sending a prompt.

## Out Scope

- New provider-specific UI fields beyond the existing Thinking setting.
- Rich thinking transcript rendering redesign.
- Changing `/g0litellama/v1/*` or OpenAI-compatible proxy API unless required by the implementation.
