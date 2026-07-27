---
id: tui-projection-state-mirror
title: TUI-lift phase 2 - Client-side projection state mirror
status: archived
agent: codex
verification:
  - go test ./pkg/... ./internal/tui/... -count=1
  - go test -race ./internal/tui/...
  - go test ./...
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 2 - Client-Side Projection State Mirror

## Review Source

Roughly 20 TUI files read `(*store.CommandBus).State()` synchronously and
dispatch actions into the shared in-process bus (`internal/tui/model.go`).
To render over the API instead, the TUI needs a local read model kept fresh by
the server's projections and event stream - the same way the Svelte UI works.
Store reducers stay server-only.

## Grill Gate

- Decision: the TUI renders from server projections plus the committed-event
  stream; Go `store` reducers are never replayed client-side.
- Decision: the mirror is fed exclusively through `pkg/apiclient` transports
  (HTTP snapshot fetch, SSE events, WS status), never by importing
  `internal/store` state directly.
- Decision: adoption is incremental - this spec builds and proves the mirror;
  workspace pages flip to it in later specs.

## Goal

Introduce a TUI-side state mirror that materializes the projections the TUI
workspaces render from, with parity tests against the current in-process bus
state so later page migrations are mechanical.

## Dependencies

- `go-api-client-foundation`

## Scope

Relevant files:

- new mirror package under `internal/tui/` (e.g. `internal/tui/clientstate`)
- `pkg/apiclient` consumption only; no server behavior changes expected
- an inventory doc section listing every TUI read of `bus.State()` and the
  projection/endpoint that will replace it, recorded in the spec directory or
  `noTui.md` follow-up notes

## Requirements

- WHEN the mirror starts, THE SYSTEM SHALL fetch the initial status/projection
  snapshot over HTTP, then apply committed events in revision order.
- WHEN the event stream reports a gap or invalidation, THE SYSTEM SHALL
  refetch the affected snapshot before resuming event application.
- WHEN the mirror updates, THE SYSTEM SHALL notify the Bubble Tea loop via a
  message (no shared-memory reads from render code paths).
- THE MIRROR SHALL cover at minimum: runner snapshots and health, task
  projections, model catalog/download state, runtime install state, settings,
  and chat session projections - the state families the workspaces render.
- WHEN any covered projection lacks a server-side source, THE SYSTEM SHALL
  record it in the inventory as a gap for the owning migration spec instead of
  reaching into `internal/store`.

## Acceptance Criteria

- Mirror package compiles and is exercised only by tests in this spec; no
  workspace rendering flips yet.
- Parity tests drive the real server (httptest) with representative action
  sequences and assert the mirror's materialized state matches the
  bus-derived state the TUI currently renders from, for every covered family.
- Gap inventory exists and names the owning later spec for each gap.
- Reconnect/gap tests prove the mirror converges after a dropped stream.
- `go test -race` passes for the mirror under concurrent event delivery.

## Out Of Scope

- Flipping any TUI page to the mirror.
- New server endpoints (gaps are inventoried, not filled here).
- Removing `store.CommandBus` from the TUI.
