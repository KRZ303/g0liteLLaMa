---
id: loopback-bind-enforcement
title: Enforce trusted loopback bind by default
status: archived
agent: codex
verification:
  - go test ./cmd/g0litellama ./internal/server -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Enforce Trusted Loopback Bind By Default

## Grill Gate

- Decision: do not add authentication or rate limiting until there is a real
  remote-access product requirement.
- Decision: make the documented trust boundary executable: default launches must
  bind only to loopback addresses unless the operator explicitly opts into an
  unsafe bind.
- Decision: keep CORS as a browser affordance, not as the security boundary.
- Assumption: existing local workflows use `127.0.0.1:9379` or `localhost`, so
  rejecting accidental wildcard/LAN binds should not break normal use.

## Goal

Prevent accidental exposure of the unauthenticated command-execution control API
outside the local machine.

## Scope

Relevant files:

- `cmd/g0litellama/main.go`
- `cmd/g0litellama/main_test.go`
- `internal/platform/*`
- `README.md`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- Default startup accepts loopback listen addresses including `127.0.0.1`,
  `localhost`, and `[::1]`.
- Default startup rejects wildcard and non-loopback listen addresses including
  `:9379`, `0.0.0.0:9379`, `[::]:9379`, and representative LAN addresses.
- A deliberately named override flag, for example `-allow-unsafe-bind`, permits
  non-loopback binds after making the trust-boundary risk explicit in help/docs.
- Tests cover address parsing for IPv4, IPv6, hostnames, empty hosts, and bad
  address strings without starting a real server.
- README and API trust-boundary sections describe the enforced default and the
  explicit override.
- OpenAPI/docs remain aligned if any native API security note changes.

## Out Of Scope

- Authentication, API keys, OAuth, CSRF tokens, or user accounts.
- Rate limiting runner lifecycle endpoints.
- Changing default CORS origins except where tests require wording alignment.
- CI/CD pipeline changes.
