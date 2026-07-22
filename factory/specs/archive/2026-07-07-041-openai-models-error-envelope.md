---
id: openai-models-error-envelope
title: Return OpenAI-shaped errors for local /v1/models failures
status: archived
agent: codex
verification:
  - go test ./internal/server -run 'TestOpenAI|TestWebSocketAPIRequest.*Models|Test.*Models' -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Return OpenAI-Shaped Errors For Local /v1/models Failures

## Review Source

`fable-last-words.md` reports that local `/v1/models` failure paths return
`text/plain`, while OpenAI-compatible clients expect JSON error envelopes.

## Grill Gate

- Decision: change only g0liteLLaMa-owned `/v1/models` local aggregation
  errors; proxied upstream `/v1/*` errors must still preserve upstream bytes.
- Decision: use the smallest local helper for OpenAI-shaped errors.
- Decision: update docs and OpenAPI because this is public API behavior.

## Goal

Make local `/v1/models` errors look like OpenAI-compatible JSON errors while
preserving successful model list behavior.

## Scope

Relevant files:

- `internal/server/server.go`
- `internal/server/openai_v1_compat_test.go`
- `internal/server/server_test.go`
- `internal/server/server_websocket_api_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN local `/v1/models` rejects a method, THE SYSTEM SHALL return a JSON
  OpenAI-style error envelope.
- WHEN local `/v1/models` cannot serve because no runner controller is
  configured, THE SYSTEM SHALL return a JSON OpenAI-style error envelope.
- WHEN `/v1/models` is proxied to an upstream runner, THE SYSTEM SHALL preserve
  upstream status, headers, and body.
- WHEN `/v1/models` is tunneled through WebSocket `api.request`, THE SYSTEM
  SHALL preserve the same status, content type, and JSON envelope as direct HTTP.

## Acceptance Criteria

- `openAIModelsAPIResponse` no longer returns `text/plain` for local error
  paths.
- Tests cover direct HTTP method-not-allowed and unavailable local
  `/v1/models` errors.
- Tests cover WebSocket `api.request` parity for those errors.
- Successful local OpenAI-shaped model list output is unchanged.
- API docs and OpenAPI document the error envelope.

## Out Of Scope

- Rewriting proxied upstream errors.
- Standardizing every native route error in this slice.
- Changing model selection or route ownership.
