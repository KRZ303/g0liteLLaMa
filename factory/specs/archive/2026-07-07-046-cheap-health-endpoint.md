---
id: cheap-health-endpoint
title: Add cheap local health endpoint without upstream probes
status: archived
agent: codex
verification:
  - go test ./internal/server -run 'Test.*Health|TestNativeContract' -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Add Cheap Local Health Endpoint Without Upstream Probes

## Review Source

`fable-last-words.md` notes that `/g0litellama/v1/status` is too heavy for
cheap polling and recommends a lightweight health endpoint.

## Grill Gate

- Decision: add only local process health; do not probe upstream runners,
  hardware, files, or model catalogs.
- Decision: update `API.md` and OpenAPI because this is a new route.
- Decision: keep response shape small and stable.

## Goal

Provide a cheap liveness endpoint for local scripts and launch checks without
triggering expensive status collection.

## Scope

Relevant files:

- `internal/server/routes.go`
- `internal/server/server.go`
- `internal/server/*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN `GET /g0litellama/v1/health` is called, THE SYSTEM SHALL return quickly
  without upstream runner probes, hardware collection, filesystem scans, or
  model catalog reads.
- WHEN the process is serving requests, THE SYSTEM SHALL return a small JSON
  liveness response and HTTP 200.
- WHEN the method is unsupported, THE SYSTEM SHALL return the standard native
  structured error shape.
- WHEN docs list routes, THE SYSTEM SHALL include the health endpoint and its
  limits.

## Acceptance Criteria

- `GET /g0litellama/v1/health` returns a JSON body such as `{"ok":true}` or an
  equally small documented shape.
- The handler does not call `statusResponse`, backend readiness, hardware
  collector, proxy, runner controller, runtime controller, or model catalog.
- Tests prove the endpoint works without any optional controllers configured.
- Tests prove unsupported methods use the standard native structured error.
- `API.md` and OpenAPI document the route.

## Out Of Scope

- Readiness checks for upstream runtimes.
- Metrics, tracing, or authentication.
- Replacing `/g0litellama/v1/status`.
