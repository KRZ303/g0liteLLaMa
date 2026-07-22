---
id: supervisor-backend-port-validation
title: Supervisor validates backend names and ports
status: active
agent: codex
verification:
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Supervisor Validates Backend Names And Ports

## Grill Gate

- Decision: treat this as `P3-2` from the verified supervisor/runtime review.
- Decision: add small boundary validation where runner specs enter the
  supervisor.
- Assumption: free-form backend names and invalid port values should fail
  before launch.

## Goal

Reject invalid runner backend and port values early with clear errors.

## Scope

This slice owns runner spec validation in `internal/supervisor` and the native
API paths that pass runner specs into it.

Relevant files:

- `internal/supervisor/supervisor.go`
- `internal/server/server.go`
- `internal/supervisor/*_test.go`
- `internal/server/*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- Ports outside valid TCP user input range are rejected before runner creation
  or launch.
- Backend names are validated against supported backend values or a documented
  explicit external/custom mode.
- Native API errors for invalid runner specs are deterministic and covered by
  tests.
- Update `API.md` and OpenAPI if validation changes public request or error
  behavior.
- Existing valid LiteRT, llama.cpp, and external runner specs still work.

## Out Of Scope

- Runtime installation.
- Dynamic port allocation.
- Authentication.
