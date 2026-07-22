---
id: architecture-boundary-refactor
title: Refactor architecture boundaries after correctness fixes
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/proxy ./internal/supervisor ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Refactor Architecture Boundaries After Correctness Fixes

## Grill Gate

- Decision: run this only after the focused correctness, safety, API-contract,
  trust-boundary, and executable-resolution specs in this review batch are
  complete and archived; behavior fixes must not be mixed with broad refactor
  work.
- Decision: same-package boundary splits are preferred over new abstractions,
  new packages, generated routing, or new dependencies.
- Decision: reduce coupling around the current architecture hotspots:
  supervisor route/lifecycle ownership, command bus persistence ownership, and
  TUI page state/hit target ownership.
- Decision: production TUI hit targets should come from layout/component-owned
  rectangles where practical; do not add a second TUI composition framework.
- Decision: treat TUI push-vs-poll as an evidence-based refactor candidate, not
  a mandatory rewrite; keep the one-second tick if it remains the smallest
  reliable path.
- Assumption: the refactor should preserve public HTTP, WebSocket, proxy, TUI,
  and persistence behavior unless an already-completed correctness spec changed
  that contract.

## Goal

Make future changes cheaper by clarifying architecture boundaries without
changing product behavior.

## Scope

This slice owns architecture cleanup after the correctness contract is locked.

Relevant files:

- `internal/supervisor/supervisor.go`
- `internal/supervisor/validation.go`
- `internal/supervisor/readiness.go`
- new same-package `internal/supervisor/*.go` files as needed
- `internal/tui/store/command_bus.go`
- `internal/tui/store/sqlite/store.go`
- new same-package `internal/tui/store/*.go` files as needed
- `internal/tui/model.go`
- `internal/tui/component.go`
- `internal/tui/submodel.go`
- `internal/tui/hits.go`
- `internal/tui/page_common.go`
- `internal/tui/chat_model.go`
- `internal/tui/page_chat.go`
- `internal/tui/page_wizard.go`
- `internal/tui/chat_sessions.go`
- new same-package `internal/tui/*` files as needed
- `internal/server/routes.go`
- `internal/server/observe.go`
- `API.md`

## Acceptance Criteria

- Supervisor route ownership and lifecycle state transitions are expressed in a
  small focused helper or file, so create/start/route/close paths no longer
  duplicate route mutation rules.
- Supervisor behavior remains covered by existing tests plus focused tests for
  the route/lifecycle helper.
- Command bus persistence ordering is easier to inspect: event-log append,
  snapshot save, state commit, subscriber publish, and close-time snapshot logic
  have clear ownership boundaries.
- No new persistence abstraction is added unless it removes existing conditional
  logic or a concrete duplicated test helper.
- TUI chat page state is moved further behind the existing submodel/page seams
  where it reduces `Model` coupling without changing keyboard, mouse, rendered
  layout, or persistence behavior.
- Chat session state gets a clearer single-owner path: reduce direct
  store-to-model copying and manual rollback snapshots where a small store-first
  helper can preserve the same behavior with less drift risk.
- Common chat mutations such as send, stop, clear, settings updates, and stream
  completion should either commit through one tested helper or reload from the
  store on failure; avoid per-call handwritten rollback blocks when practical.
- The existing `tuiSubmodel` seam either owns a meaningful page/domain path
  after the refactor or is simplified/retired if it remains pass-through; do not
  keep thin abstractions only for future promise.
- TUI mouse hit targets for moved page/domain code are owned by the layout or
  component that renders the control, not rediscovered by scanning rendered text
  labels each frame.
- Production rendered-text hit discovery is removed or boxed behind a precise
  compatibility shim with a guard test that prevents new page control callers;
  rendered-text helpers may remain in `_test.go` files.
- Duplicate visible labels in chat/wizard/runner controls do not route clicks to
  the wrong action after the hit target cleanup.
- TUI state refresh is evaluated against existing `CommandBus` subscriptions,
  `StatusBroadcaster`, and controller snapshots. If push wiring is adopted, it
  must use existing lifecycle contexts and no new event bus/dependency; if the
  one-second tick remains, record the reason in the implementation note.
- Proxy observation dispatch context semantics are made explicit in one helper:
  if observation dispatch remains intentionally detached from request
  cancellation, the helper comment/test says why; if request cancellation
  metadata is recorded, API docs/OpenAPI are updated in the same change.
- Supervisor update helpers document or enforce the `opMu` requirement around
  pointer-returning record mutation paths so future callers cannot bypass the
  serialization contract accidentally.
- Avoid a rewrite of the whole TUI model; move one cohesive page/domain block at
  a time and keep diffs reviewable.
- Rendered TUI E2E passes after any visible or input-path movement.
- API docs and OpenAPI remain unchanged unless a public contract touched by the
  completed correctness spec already required a matching update.
- No behavior assertions are removed or weakened.

## Out Of Scope

- Fixing new product bugs discovered during refactor; queue those separately.
- Introducing a router framework, event bus framework, or dependency injection
  container.
- Rewriting the TUI into multiple packages.
- Changing database schema for cosmetic reasons.
- Standardizing documented legacy text errors for runner, model, proxy,
  multimodal, or WebSocket handshake routes.
- Adding benchmarks without a measured hotspot or regression budget.
- Expanding Windows-specific process tests beyond behavior already covered by
  platform-safe tests.
- Refreshing Go dependencies unless a focused implementation needs a newer API
  or fixes a verified dependency bug.
