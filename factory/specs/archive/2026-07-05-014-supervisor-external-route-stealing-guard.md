---
id: supervisor-external-route-stealing-guard
title: Supervisor launch cannot steal existing external routes
status: active
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Supervisor Launch Cannot Steal Existing External Routes

## Grill Gate

- Decision: treat this as `P2-8` from the verified supervisor/runtime review.
- Decision: keep explicit external runner registration, but block accidental
  route replacement when launch is requested.
- Assumption: route replacement is only acceptable for intentional external
  registration flows.

## Goal

Prevent a launched managed runner from silently stealing a path or route already
owned by an external runner.

## Scope

This slice owns supervisor runner creation, route registration, and upstream
lookup behavior.

Relevant files:

- `internal/supervisor/supervisor.go`
- `internal/server/server.go`
- `internal/supervisor/*_test.go`

## Acceptance Criteria

- Creating a managed runner with `launch=true` fails if its target route/path is
  already registered by an external runner.
- Explicit external runner registration can still attach to an existing
  upstream when that is the requested mode.
- Error messages identify the conflicting route/path and runner.
- Add tests for managed launch conflict and intentional external registration.
- Existing non-conflicting route registration remains unchanged.

## Out Of Scope

- Redesigning proxy routing.
- Multiple upstreams per route.
- API schema changes unless required for clearer errors.
