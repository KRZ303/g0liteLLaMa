---
id: status-path-backend-evidence-cache
title: Keep GET status off the blocking upstream fetch
status: archived
agent: codex
verification:
  - go test ./internal/server -run 'TestStatus' -count=1
  - go test ./cmd/g0litellama -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Keep GET /status Off The Blocking Upstream Fetch

## Grill Gate

- Decision: from the verified architecture review (`opusreview.md` §8 / M4), the
  `BackendReporter` wired in `cmd/g0litellama/main.go` calls the runner's
  `/v1/models` with a 2s timeout on the synchronous `GET /g0litellama/v1/status`
  path, so a polling dashboard makes status a network-dependent, up-to-2s operation.
- Decision: cache the backend evidence so `GET /status` returns quickly from the
  last known result instead of blocking on a fresh upstream call.
- Assumption: slightly stale backend evidence on the status endpoint is acceptable;
  freshness within a short TTL (e.g. a few seconds) is sufficient.

## Goal

Make `GET /g0litellama/v1/status` fast and non-blocking by serving cached backend
evidence rather than performing a synchronous upstream `/v1/models` fetch per
request.

## Scope

This slice owns backend-evidence retrieval on the status path.

Relevant files:

- `cmd/g0litellama/main.go`
- `internal/server/server.go`
- `internal/server/server_test.go`
- `internal/server/status_broadcaster.go`

## Acceptance Criteria

- `GET /g0litellama/v1/status` does not block on a fresh upstream HTTP call in the
  common case; it serves cached backend evidence.
- Backend evidence is refreshed on a bounded cadence (TTL or background refresh),
  not once per status request.
- A stale or unreachable upstream degrades gracefully (last-known or empty evidence
  with a clear state) instead of stalling the status response.
- The `/status` response schema is unchanged; OpenAPI check passes.
- A test asserts that repeated `GET /status` calls do not each trigger an upstream
  models fetch.

## Out Of Scope

- Changing the hardware or backend-readiness probe formats.
- Adding new status fields or routes.
- Reworking the multimodal or runner control paths.
