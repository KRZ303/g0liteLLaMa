---
id: tui-chat-stream-long-sse-lines
title: TUI chat streaming handles long SSE data lines
status: accepted
agent: codex
verification:
  - go test ./internal/tui -run 'Test.*(Chat.*Stream|SSE|Long.*Line)' -count=1
  - go test ./...
  - git diff --check
---

# TUI Chat Streaming Handles Long SSE Data Lines

## Review Gate

- Decision: treat this as `P3-1` from the deep code and architecture review.
- Decision: remove the default `bufio.Scanner` token-size failure from chat
  streaming with the smallest local parser or buffer change.
- Assumption: large OpenAI-compatible SSE `data:` lines are possible when a
  backend emits long content or metadata in one event.

## Goal

Prevent TUI chat streaming from failing on valid SSE response lines larger than
the default scanner token limit.

## Scope

This slice owns the TUI chat streaming response parser.

Relevant files:

- `internal/tui/chat_api.go`
- `internal/tui/model_test.go`

## Acceptance Criteria

- Streaming chat handles a single valid SSE `data:` line larger than 64 KiB
  without returning `bufio.Scanner: token too long`.
- Normal chunk parsing, `[DONE]` handling, and error reporting remain unchanged.
- HTTP status/error handling remains unchanged.
- Tests cover at least one long `data:` line and one normal streaming response.
- The implementation does not introduce a new dependency for SSE parsing.

## Out Of Scope

- Replacing the OpenAI-compatible chat client.
- Adding provider-specific stream protocols.
- Changing visible chat layout.
