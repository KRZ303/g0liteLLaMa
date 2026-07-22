---
id: runner-health-model-integrity-action-validation
title: Phase 3 - Runner health, model integrity, and action validation
status: archived
agent: codex
verification:
  - go test ./internal/supervisor ./internal/catalog ./internal/server ./internal/store/... -count=1
  - go test -race ./internal/supervisor ./internal/catalog ./internal/server ./internal/store/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - scripts/runtime-backend-e2e.sh
  - scripts/validate.sh
  - git diff --check
---

# Phase 3 - Runner Health, Model Integrity, And Action Validation

## Review Source

The review found that `running` only proves a managed process has not exited,
there is no bounded restart policy, model downloads are accepted without a
catalog checksum, and the public generic action endpoint accepts unknown types
or malformed no-op payloads while still advancing persistent revisions.

## Grill Gate

- Decision: this is phase 3 of 4 and starts only after phase 2 is accepted and
  archived.
- Decision: keep `GET /g0litellama/v1/health` as cheap process liveness; runner
  health belongs in runner snapshots/status, not that endpoint.
- Decision: health checks reuse the OpenAI-compatible `/v1/models` readiness
  probe with bounded timeouts and lifecycle cancellation.
- Decision: require multiple consecutive failures before declaring a live
  process unavailable; one transient probe failure must not flap routes.
- Decision: restart policy is explicit and defaults to `never`. An opt-in
  `on-failure` policy applies only to managed runners and uses bounded attempts
  with backoff.
- Decision: downloaded catalog models must match a pinned expected SHA-256
  before atomic rename to the final path.
- Decision: the command bus may retain forward-compatible unknown-action
  behavior for trusted internal callers, but the public `/actions` API rejects
  unknown types and validates every documented public payload before dispatch.
- Decision: no CI work is part of this review batch.

## Goal

Detect runners that are alive but unusable, recover only when explicitly
configured, verify downloaded model bytes, and prevent invalid public actions
from polluting durable state.

## Scope

Relevant files:

- `internal/supervisor/readiness.go`
- `internal/supervisor/process.go`
- `internal/supervisor/supervisor.go`
- new focused `internal/supervisor/health*.go` files if needed
- `internal/supervisoradapter/`
- `internal/catalog/catalog.go`
- `internal/catalog/catalog_test.go`
- `internal/server/actions.go`
- `internal/server/server.go`
- `internal/server/*_test.go`
- `internal/store/`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`
- model/catalog documentation that records checksum provenance

## Requirements

- WHILE a runner is routeable, THE SYSTEM SHALL probe its OpenAI-compatible
  health with a bounded request and a server/supervisor lifecycle context.
- WHEN one health probe fails, THE SYSTEM SHALL record diagnostic evidence but
  SHALL NOT immediately remove the route.
- WHEN the configured consecutive-failure threshold is reached, THE SYSTEM
  SHALL mark the runner unavailable, remove automatic routeability, and expose
  the last health error and check time.
- WHEN an unavailable external or managed process becomes healthy again, THE
  SYSTEM SHALL restore its route only when it still owns or is explicitly
  selected for that role.
- IF a managed runner uses `on-failure`, WHEN its process exits unexpectedly or
  sustained health failure is confirmed, THE SYSTEM SHALL restart it with
  bounded backoff and a finite attempt limit.
- WHEN restart attempts are exhausted, THE SYSTEM SHALL leave the runner
  unavailable with actionable history and SHALL NOT loop forever.
- WHEN restart policy is absent or `never`, THE SYSTEM SHALL preserve current
  manual-restart behavior.
- WHEN a catalog model download completes, THE SYSTEM SHALL compare its SHA-256
  with the pinned catalog digest before final rename.
- WHEN a model checksum is missing or mismatched, THE SYSTEM SHALL fail closed,
  remove the partial file, preserve any previous valid final file, and report
  expected versus actual digest without exposing credentials.
- WHEN existing model files are integrity-checked, THE SYSTEM SHALL cache
  successful evidence by stable file metadata or an equivalent cheap key and
  SHALL NOT hash multi-gigabyte files on every one-second TUI refresh.
- WHEN `/g0litellama/v1/actions` receives an empty, unknown, internal-only, or
  malformed action, THE SYSTEM SHALL return a structured `400` without
  incrementing revision or appending an event.
- WHEN a documented public action is valid, THE SYSTEM SHALL preserve current
  command-bus and task behavior.

## Acceptance Criteria

- Runner snapshots/API docs expose health status, last check, consecutive
  failures, and restart policy/attempt evidence with stable JSON names.
- Health monitoring stops cleanly when the server/supervisor closes and does
  not leak goroutines or keep runners alive during shutdown.
- Tests use deterministic clocks/probers and cover transient failure, threshold
  failure, recovery, route ownership, opt-in restart success, exhausted restart,
  and default-never behavior.
- Real runtime E2E still proves LiteRT-LM and llama.cpp respond through the
  routed proxy after health monitoring is enabled.
- Every downloadable catalog entry has a pinned SHA-256 plus documented source
  provenance; implementation verifies current upstream bytes before choosing
  values rather than relying on remembered digests.
- Download tests cover success, mismatch, missing checksum, cancellation,
  partial cleanup, preservation of an existing valid file, and cached existing
  file verification.
- Public action validation covers all documented action types and their
  required IDs, enums, numeric bounds, and payload shapes.
- Unknown command-bus actions remain an internal compatibility choice and are
  not reachable through public HTTP/WebSocket API tunnelling.
- `API.md` and OpenAPI stay aligned for runner health/restart fields, checksum
  errors, and action validation errors.

## Out Of Scope

- Host-level service managers or reboot persistence.
- Unlimited automatic restart or crash-loop daemons.
- Authenticating catalog downloads beyond pinned digest verification.
- Authentication or LAN exposure changes.
- Broad application/TUI package refactoring; phase 4 owns it.
- CI configuration.
