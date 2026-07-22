---
id: cors-preflight-origin-tightening
title: Tighten CORS preflight behavior for disallowed origins
status: archived
agent: codex
verification:
  - go test ./internal/server -run 'Test.*CORS|TestNativeCORS' -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Tighten CORS Preflight Behavior For Disallowed Origins

## Review Source

`fable-last-words.md` reports that CORS allow headers/methods are sent
unconditionally, OPTIONS returns 204 for disallowed origins, and configured
origins are not normalized the same way as request origins.

## Grill Gate

- Decision: keep the localhost-only trust boundary and default allowlist.
- Decision: do the smallest CORS cleanup; do not add a CORS middleware
  dependency.
- Decision: update docs and OpenAPI if visible CORS/preflight behavior changes.

## Goal

Make CORS behavior internally consistent and avoid advertising allowed methods
to disallowed origins.

## Scope

Relevant files:

- `internal/server/server.go`
- `internal/server/server_test.go`
- `internal/server/native_contract_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN an allowed origin sends a preflight request, THE SYSTEM SHALL return the
  documented CORS allow headers and 204.
- WHEN a disallowed origin sends a preflight request, THE SYSTEM SHALL reject it
  with a documented status and without allow headers.
- WHEN no Origin header is present, THE SYSTEM SHALL not add CORS allow headers.
- WHEN configured origins include trailing slashes, THE SYSTEM SHALL normalize
  them consistently with request origins.

## Acceptance Criteria

- `withCORS` sets allow headers only for allowed origins.
- OPTIONS from a disallowed origin returns the documented rejection status.
- Configured and request origins are normalized consistently.
- Tests cover allowed origin, disallowed origin, no origin, trailing-slash
  configured origin, and WebSocket origin check parity.
- `API.md` and OpenAPI describe the final behavior if the public contract text
  changes.

## Out Of Scope

- Supporting wildcard origins.
- Adding authentication.
- Exposing the service beyond loopback.
