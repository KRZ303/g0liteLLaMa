---
id: proxy-observation-no-panic-marshal
title: Proxy observation marshal errors do not panic
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Proxy Observation Marshal Errors Do Not Panic

## Grill Gate

- Decision: proxy observation must never panic on JSON encoding failure.
- Recommended default: replace `mustMarshal` with a small helper that returns
  `(json.RawMessage, bool)` or error and skips the observation action.
- Assumption: proxied HTTP responses must continue even if observation fails.

## Goal

Remove panic-based JSON encoding from proxy observation while preserving the
transparent proxy response contract.

## Scope

This slice owns `internal/server/observe.go` marshal handling and tests around
observation failure behavior.

## Acceptance Criteria

- `observe.go` no longer panics from `json.Marshal` failures.
- When observation payload encoding fails, the proxied request/response flow
  still proceeds and the failed observation is logged or skipped.
- Normal observation dispatch behavior remains unchanged.
- Add a focused test that forces an observation marshal failure or exercises the
  helper directly, proving it does not panic.
- Do not change action payload shapes.

## Out Of Scope

- Structured logging migration.
- WebSocket proxy observation parity.
- Command bus error propagation changes.
