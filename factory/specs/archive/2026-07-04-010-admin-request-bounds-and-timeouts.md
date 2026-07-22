---
id: admin-request-bounds-and-timeouts
title: Admin request bounds and timeout hardening
status: archived
agent: codex
verification:
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Admin Request Bounds And Timeout Hardening

## Grill Gate

- Decision: do not wrap streaming proxy, SSE, or WebSocket routes in a generic
  timeout.
- Recommended default: add focused body-size limits and handler timeouts only
  to bounded native JSON/admin routes where tests show value.
- Assumption: existing `ReadHeaderTimeout` stays as-is.

## Goal

Harden bounded native admin/API routes against oversized or hung requests
without breaking intentionally long-lived proxy streams.

## Scope

This slice owns request body limits and targeted timeouts for native
`/g0litellama/v1/*` JSON/admin routes where the response is not a stream.

## Acceptance Criteria

- Identify native routes that read JSON or multipart request bodies and apply
  small, documented limits using standard library primitives.
- Do not apply generic `http.TimeoutHandler` to `/v1/*`, SSE, WebSocket, or
  other streaming routes.
- Existing direct proxy streaming and WebSocket behavior remains unchanged.
- Add tests for at least one oversized JSON request and any timeout wrapper or
  limit helper introduced.
- Update `API.md` and OpenAPI if request size limits become part of the public
  contract.

## Out Of Scope

- CI/CD.
- Reverse proxy deployment guidance.
- Rate limiting or authentication.
