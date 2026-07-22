---
id: proxy-invalid-upstream-fails-closed
title: Proxy invalid external upstreams fail closed
status: archived
agent: codex
verification:
  - go test ./internal/proxy ./internal/supervisor ./internal/server -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Proxy Invalid External Upstreams Fail Closed

## Review Gate

- Decision: treat this as `P1-1` from the deep code and architecture review.
- Decision: reject malformed external runner upstreams before they can affect
  proxy routing, and fail closed if a resolver ever returns an invalid URL.
- Assumption: an invalid configured runner target must not silently fall through
  to a different proxy target or fallback route.

## Goal

Prevent malformed external runner upstreams from stealing, hiding, or rerouting
OpenAI-compatible `/v1/*` traffic.

## Scope

This slice owns external runner upstream validation and proxy resolver failure
handling.

Relevant files:

- `internal/proxy/proxy.go`
- `internal/supervisor/supervisor.go`
- `internal/server/*`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- External runner create/update paths validate upstream URLs before storing them.
- Validation rejects malformed URLs, missing schemes, missing hosts, unsupported
  schemes, and values that cannot become valid proxy targets.
- If proxy target resolution returns an invalid URL, the request fails with a
  deterministic upstream-target error instead of falling back to another target.
- HTTP `/v1/*` and WebSocket `/v1/*` proxy paths share the same fail-closed
  behavior.
- Tests prove an invalid external runner target cannot cause traffic to route
  to the proxy fallback target.
- Tests cover both stored-runner validation and resolver parse-error behavior.
- If client-visible API error behavior changes, update `API.md` and
  `docs/openapi/g0litellama.openapi.json` in the same change.

## Out Of Scope

- Target health checks.
- Load balancing or retry policy.
- Changing model catalog or installer behavior.
