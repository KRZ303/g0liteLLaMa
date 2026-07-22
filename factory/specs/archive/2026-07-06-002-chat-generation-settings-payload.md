---
id: chat-generation-settings-payload
title: Chat generation settings affect completion request payloads
status: archived
agent: codex
verification:
  - go test ./internal/tui -run 'Test.*Chat.*(Setting|Temperature|TopP|MaxTokens|Completion|Request)' -count=1
  - go test ./...
  - bun run e2e:tui
  - git diff --check
---

# Chat Generation Settings Affect Completion Request Payloads

## Review Gate

- Decision: treat this as `P1-2` from the deep code and architecture review.
- Decision: wire the existing TUI controls into the existing chat request
  structs; do not redesign the chat settings UI.
- Assumption: temperature, top_p, and max token controls are intended to affect
  the next request because the TUI exposes and persists active values.

## Goal

Make the Chat tab's generation settings actually change streamed and non-streamed
OpenAI-compatible completion request payloads.

## Scope

This slice owns the TUI chat request payload construction path.

Relevant files:

- `internal/tui/page_chat.go`
- `internal/tui/chat_api.go`
- `internal/tui/model.go`
- `internal/tui/model_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Acceptance Criteria

- Active TUI values for temperature, top_p, and max tokens are serialized into
  both streaming and non-streaming chat completion requests as `temperature`,
  `top_p`, and `max_tokens`.
- The existing `default` sentinel omits the matching request field instead of
  sending the literal string `default`.
- Invalid or empty UI values are handled deterministically with either a visible
  notice or a documented fallback to the existing defaults.
- Tests assert the request JSON contains the selected values for streaming and
  non-streaming completion paths.
- Existing thinking, runner selection, session, and cancellation behavior remain
  unchanged.
- Rendered TUI E2E still passes because visible chat controls are involved.

## Out Of Scope

- New generation parameters beyond temperature, top_p, and max tokens.
- Redesigning the chat settings toolbar.
- Provider-specific parameter mapping.
