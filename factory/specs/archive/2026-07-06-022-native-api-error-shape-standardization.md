---
id: native-api-error-shape-standardization
title: Standardize native API error response shapes
status: archived
agent: codex
verification:
  - go test ./internal/server -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Standardize Native API Error Response Shapes

## Grill Gate

- Decision: standardize direct native `/g0litellama/v1/*` errors where the
  server owns the response body.
- Decision: preserve transparent `/v1/*` proxy behavior and WebSocket handshake
  text errors unless a later compatibility spec says otherwise.
- Decision: update the public contract in `API.md` and OpenAPI in the same
  change because this is an API behavior change.
- Assumption: API consumers benefit more from one native error shape than from
  preserving legacy `http.Error` text on native model/runner/admin endpoints.

## Goal

Make native API error handling predictable by returning structured JSON errors
from native routes the server owns.

## Scope

Relevant files:

- `internal/server/errors.go`
- `internal/server/server.go`
- `internal/server/multimodal.go`
- `internal/server/websocket_api.go`
- `internal/server/native_contract_test.go`
- `internal/server/*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- Direct native routes for status-adjacent admin/control surfaces return
  structured JSON errors in the existing shape:
  `{"error":"...","code":"..."}`.
- At minimum, `models`, `models/download`, `runners`, runner action routes, and
  `multimodal` use `WriteActionAPIError` or an equivalent shared helper for
  server-owned error responses.
- `api.request` over WebSocket returns the same native route error body and
  status code as direct HTTP for supported native targets.
- Existing action/state/settings/task/event structured errors keep their current
  messages and codes unless a test documents the intended change.
- Transparent `/v1/*` proxy responses preserve upstream/plain compatibility and
  are not converted to native JSON errors.
- WebSocket upgrade/handshake failures remain plain HTTP text unless explicitly
  documented otherwise.
- `API.md` error behavior section no longer lists standardized native routes as
  legacy text responses.
- OpenAPI describes the standardized native error response where applicable.

## Out Of Scope

- Changing successful response schemas.
- Changing OpenAI-compatible `/v1/*` proxy error bodies.
- Adding new error-code taxonomy beyond the existing codes unless unavoidable.
- CI/CD pipeline changes.
