---
id: server-runtime-state-and-rerank-bounds
title: Report runtime readiness honestly and bound the rerank route
status: archived
agent: claude
verification:
  - go test ./internal/server/... -count=1
  - go test ./...
  - scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - scripts/validate.sh
---

# Report Runtime Readiness Honestly And Bound The Rerank Route

## Review Source

`opusreview.md` P2-3 and P2-6. Two contained server fixes; keep them in one
change because both touch the same package and neither is large.

## Goal

`/g0litellama/v1/status` distinguishes "ready" from "starting", and no route
buffers an unbounded request body.

## Dependencies

- None, though the status change is most valuable after
  `process-tree-ownership` and F1, because the starting window is now real.

## Scope

- `internal/server/capabilities.go` (`isUnavailableRuntimeState` at `:119`)
- `internal/server/rerank.go` (`:58`, `:125`)
- `internal/platform` if `BackendEvidenceForRuntime` needs to agree
- `API.md` and `docs/openapi/g0litellama.openapi.json` if the status enum gains
  a value — it almost certainly will
- `internal/server` tests

## Requirements

- WHEN mapping a runner state to availability, THE SYSTEM SHALL use an explicit
  ready-state allowlist. Today only `unavailable` and `exited` are treated as
  unavailable, so `created`, `starting`, `stopped`, and `external` all report
  the core as `available`. This also disagrees with
  `platform.BackendEvidenceForRuntime`, which does treat `stopped` as
  unavailable.
- WHEN a runner is starting, THE SYSTEM SHALL report a distinct `starting`
  state rather than `available`. Post-F1 the window between readiness and first
  successful runner start is real: the TUI paints a ready core, and a chat send
  in that window fails with an upstream error instead of a clear
  runtime-starting state.
- WHEN the status enum changes, THE SYSTEM SHALL update `API.md` and
  `docs/openapi/g0litellama.openapi.json` in the same commit and pass
  `python3 scripts/check-openapi.py`, per the `AGENTS.md` contract.
- WHEN `/v1/rerank` reads a request body, THE SYSTEM SHALL wrap it in
  `http.MaxBytesReader` with the same bound the other OpenAI-surface routes
  use. It is the only one doing an unbounded `io.ReadAll`.
- WHEN `/v1/rerank` calls upstream on the main-model path, THE SYSTEM SHALL use
  a client with a timeout and a bounded response read, as the targeted path
  already does. It currently uses `http.DefaultClient` with neither.

## Acceptance Criteria

- A test per runner state asserts the reported availability, including the new
  `starting` value. Prove `created`/`stopped`/`external` report `available`
  pre-fix.
- A test asserts `platform.BackendEvidenceForRuntime` and the server agree for
  every state.
- `scripts/real-runtime-smoke.sh` still passes — it polls for `available`, so
  confirm its expectations still hold or update it deliberately.
- A test posts an oversized body to `/v1/rerank` and asserts a 413-class
  response without the server buffering it. Prove the pre-fix server buffers.
- A test asserts the main-model upstream call times out.

## Out Of Scope

- Reworking the status response shape beyond adding the state.
- Proxy routing changes.
