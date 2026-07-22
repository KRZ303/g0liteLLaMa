---
id: supervisor-endpoint-collision-readiness
title: Supervisor rejects endpoint collisions before readiness
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Supervisor Rejects Endpoint Collisions Before Readiness

## Grill Gate

- Decision: treat this as `P1-1` from the verified process-management review.
- Decision: prefer early validation over trying to infer ownership from an
  already-listening endpoint.
- Assumption: two managed runners must not claim the same host/port tuple.

## Goal

Prevent false-ready launches where a new runner is marked ready because an
older process or unrelated service already answers on the configured endpoint.

## Scope

This slice owns runner endpoint validation and readiness ownership checks in
`internal/supervisor/supervisor.go`.

## Acceptance Criteria

- Creating or starting a managed runner with a host/port already owned by
  another managed runner fails before launch.
- Readiness success cannot be satisfied solely by any unrelated 2xx response on
  the target endpoint when the child process failed to bind.
- Error messages identify the conflicting endpoint and existing runner when the
  conflict is internal.
- Add tests for duplicate managed endpoints and for an endpoint occupied by a
  pre-existing test server.
- Existing external runner registration remains possible when it intentionally
  points to an already running service and does not request launch.

## Out Of Scope

- Dynamic port allocation.
- Network discovery outside the configured host/port.
- Changing OpenAI-compatible proxy routes.
