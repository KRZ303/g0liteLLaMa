---
id: tui-submodel-framework
title: Introduce composed TUI sub-model framework without behavior change
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Introduce Composed TUI Sub-Model Framework Without Behavior Change

## Grill Gate

- Decision: from the verified architecture review (`opusreview.md` §4), the
  9,936-line `internal/tui/model.go` is the single largest maintainability liability;
  decomposition continues the earlier `large-file-boundary-split` work.
- Decision: this slice lands the **framework only** — a composed sub-model seam and
  root wiring with **no domain logic moved and no visible behavior change**. Actual
  per-tab extraction (chat, wizard, runners) happens in later specs.
- Assumption: a thin sub-model interface embedded in the root `Model` lets future
  slices move one domain at a time behind the existing rendered-E2E harness.

## Goal

Establish the composition pattern (a sub-model interface plus root delegation
points) that later slices use to carve `model.go` into per-tab sub-models, proving
it out with zero behavior change.

## Scope

This slice owns the introduction of the sub-model abstraction and its wiring into
the root `Model.Update`/`Model.View`, without relocating existing domain state.

Relevant files:

- `internal/tui/model.go`
- `internal/tui/component.go`
- new `internal/tui/submodel.go` (or similar)
- `internal/tui/*_test.go`

## Acceptance Criteria

- A documented sub-model interface exists (Update/View or equivalent) that the root
  `Model` can delegate to.
- Root `Model.Update` and `Model.View` route through the new seam for at least one
  trivial, already-behaving path to prove the wiring, with identical output.
- No chat, wizard, runner, dashboard, or setup domain state is moved in this slice.
- All existing `go test ./internal/tui/...` and rendered `bun run e2e:tui` checks
  pass unchanged.
- A short comment or doc block explains how future slices should extract a domain
  into a sub-model behind this seam.
- No new dependencies; Charm imports stay on v2.

## Out Of Scope

- Moving chat/wizard/runner/dashboard logic out of `model.go`.
- Any visible layout, palette, keyboard, or mouse behavior change.
- Reworking the store or action contract.
