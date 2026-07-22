---
id: runner-command-exec-trust-boundary
title: Document the runner command-execution trust boundary
status: archived
agent: codex
verification:
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Document The Runner Command-Execution Trust Boundary

## Grill Gate

- Decision: from the verified architecture review (`opusreview.md` §5b / H3),
  `RunnerSpec.Command` / `RunnerSpec.CommandLine` flow through
  `normalizedCommandOverride` into `exec.CommandContext` with no allow-listing, so
  any client that reaches the loopback port can launch arbitrary executables.
- Decision: this slice is **documentation only** — make the trust boundary explicit;
  do not add flags, allow-lists, or authentication in this slice.
- Assumption: the loopback bind + local-only use case is an accepted trade-off; the
  gap today is that it is undocumented, not that it is necessarily wrong.

## Goal

State plainly, in the canonical docs, that reaching the g0liteLLaMa port grants
arbitrary local command execution via the runner API, so operators make an informed
choice.

## Scope

This slice owns documentation of the runner control surface's trust model.

Relevant files:

- `README.md`
- `API.md`

## Acceptance Criteria

- `README.md` includes a short, clearly-labeled security/trust-boundary note stating
  that the runner API can execute arbitrary local commands and is protected only by
  the loopback bind and CORS.
- `API.md` cross-references the same trust boundary near the runner create/start
  routes and near the `command`/`commandLine` fields.
- The note names the concrete surface: `POST /g0litellama/v1/runners` +
  `.../start` with caller-supplied `command`/`commandLine`.
- No behavior, flag, route, or schema change is introduced.
- OpenAPI check still passes (no contract drift).

## Out Of Scope

- Adding an opt-in flag to gate raw command overrides.
- Adding a shared-secret header or any authentication mechanism.
- Changing the default bind address or CORS policy.
