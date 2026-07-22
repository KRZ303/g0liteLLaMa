---
id: websocket-native-api-single-route-map
title: WebSocket native API uses one route map
status: archived
agent: codex
verification:
  - go test ./internal/server -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# WebSocket Native API Uses One Route Map

## Review Gate

- Decision: treat this as `P3-1` from the deep code and architecture review.
- Decision: do the full-scope cleanup requested by the user: remove or
  restructure unreachable native WebSocket route branches instead of leaving a
  comment-only cleanup.
- Assumption: current behavior should remain stable, with the generic native
  tunnel as the single route source unless a route needs explicit special-case
  handling.

## Goal

Make native `/g0litellama/v1/*` WebSocket routing maintainable by eliminating
dead duplicate branches and proving the live route map still covers the native
API surface.

## Scope

This slice owns native WebSocket route dispatch, duplicate route removal, and
route-coverage tests.

Relevant files:

- `internal/server/websocket.go`
- `internal/server/server.go`
- `internal/server/*_test.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- Native WebSocket route dispatch has one authoritative route path for
  `/g0litellama/v1/*` routes, with only documented special cases kept outside
  that path.
- Unreachable duplicate branches for `status`, `models`, `models/download`,
  `runners`, and related native routes are removed or restructured until they
  are reachable by construction.
- Existing native WebSocket behavior for status, models, model download,
  runners, actions, and multimodal routes remains compatible with current API
  docs.
- Tests prove representative native WebSocket routes still return the expected
  statuses and response payload shapes.
- Tests prove native WebSocket requests do not emit proxy observation events.
- Request body limits, structured errors, and unsupported-route behavior remain
  covered after the route cleanup.
- If any route behavior or schema changes, update `API.md` and
  `docs/openapi/g0litellama.openapi.json` in the same change.

## Out Of Scope

- Changing native route schemas for product reasons.
- Removing the HTTP native API.
- Redesigning proxy observation.
