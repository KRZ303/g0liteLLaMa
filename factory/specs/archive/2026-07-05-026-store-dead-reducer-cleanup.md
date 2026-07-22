---
id: store-dead-reducer-cleanup
title: Prune unused store reducers and empty EffectSpec plumbing
status: archived
agent: codex
verification:
  - go test ./internal/tui/store/... -count=1
  - go vet ./internal/tui/store/...
  - go test ./...
  - git diff --check
---

# Prune Unused Store Reducers And Empty EffectSpec Plumbing

## Grill Gate

- Decision: from the verified architecture review (`opusreview.md` §8 / L1-L2),
  `ReduceUI`, `ReduceViewport`, `ReduceRunners`, `ReduceModels`, and `ReduceRuntime`
  have zero non-test callers because `RootReduce` dispatches directly to concrete
  reducers, and every reducer returns a `[]EffectSpec` that all callers discard.
- Decision: **prune** the dead pass-through reducers rather than keep them as
  speculative extension points; the store shape is already stable via `AppState`.
- Assumption: no external package imports these exported reducers (verify with a
  repo-wide search before deleting); if any is a genuine intended hook, document it
  instead of removing it.

## Goal

Remove dead reducer scaffolding and reduce `EffectSpec` signature noise so the store
package reflects what is actually wired.

## Scope

This slice owns dead code in the store reducer layer.

Relevant files:

- `internal/tui/store/reducers.go`
- `internal/tui/store/command_bus.go`
- `internal/tui/store/*_test.go`

## Acceptance Criteria

- Confirm (repo-wide search) that the targeted reducers have no non-test callers,
  then remove those with no callers; document any deliberately retained as an
  extension point.
- The `EffectSpec` return value is either wired into a real effect path or removed
  from reducer signatures and dispatch to cut `_ = effects` noise — pick one and
  apply it consistently.
- `RootReduce` behavior and all existing reduce/dispatch/replay tests pass unchanged.
- `go vet ./internal/tui/store/...` is clean; no unused-symbol regressions.
- No change to the public action contract or `AppState` JSON shape.

## Out Of Scope

- Adding a new effect execution system beyond wiring or removing the existing stub.
- Renaming action types or restructuring `AppState`.
- Touching non-store packages.
