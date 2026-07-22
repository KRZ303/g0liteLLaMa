---
id: multimodal-size-error-contract
title: Multimodal size limits and errors match the public contract
status: archived
agent: codex
verification:
  - go test ./internal/server -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Multimodal Size Limits And Errors Match The Public Contract

## Grill Gate

- Decision: fix confirmed correctness and API contract issues before broad
  architecture splits.
- Decision: backward compatibility is not required; prefer one clear limit set
  over shims.
- Assumption: users should be able to send the largest attachment the API docs
  promise, including base64 and JSON overhead.

## Goal

Make native multimodal request limits internally consistent and make oversized
request failures deterministic across direct HTTP and WebSocket `api.request`.

## Scope

This slice owns `/g0litellama/v1/multimodal` request size policy, direct HTTP
errors, WebSocket tunneled errors, and docs/OpenAPI alignment.

Relevant files:

- `internal/server/server.go`
- `internal/server/websocket.go`
- `internal/server/multimodal_test.go`
- `internal/server/server_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- A documented maximum decoded attachment size can fit inside the documented
  maximum JSON request body after base64 expansion and normal JSON overhead.
- Direct HTTP tests cover:
  - a request just inside the supported maximum succeeds or reaches the runner;
  - a decoded attachment above the maximum returns a deterministic client error;
  - a JSON body above the request cap returns `413`.
- WebSocket `api.request` tests prove multimodal uses the same effective limits
  and error statuses as direct HTTP.
- `http.MaxBytesError` from multimodal decoding is not collapsed into the legacy
  `"decode multimodal request"` `400` path.
- `API.md` and OpenAPI document the final body cap, attachment cap, and error
  statuses for multimodal.
- Do not add streaming upload, multipart upload, or new dependencies.

## Out Of Scope

- Changing LiteRT-LM CLI attachment semantics.
- Adding authentication or upload storage.
- Reworking unrelated native route body caps.
