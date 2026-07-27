---
id: e2e-fixture-real-sidecar
title: Make the rendered E2E fixture run the shipped two-process topology
status: archived
agent: claude
verification:
  - bun run e2e:tui
  - (cd tui && go test ./... -count=1)
  - go test ./...
  - python3 scripts/check-architecture.py
  - scripts/validate.sh
---

# Make The Rendered E2E Fixture Run The Shipped Topology

## Review Source

`opusreview.md` P2-7. This is the prerequisite that `fixes.md` appendix A2
(degraded-path rendered E2E) is blocked on.

## Goal

The rendered E2E harness exercises the process shape the product actually
ships, so failure injection is possible at all.

## Dependencies

- None. Must land before `degraded-path-rendered-e2e`.

## Scope

- `tui/cmd/g0litellama-tui-fixture/main.go`
- `tests/tui/g0litellama.tui.spec.ts`
- the Bun/tui-test harness config
- `scripts/check-architecture.py` fixture exemption if the shape changes

## Requirements

- WHEN the fixture starts, THE SYSTEM SHALL be able to run the core as a real
  separate process, either by re-execing `-headless` as the product does or by
  spawning a controllable stub core binary. Today the fixture runs the core
  in-process via `httptest`, so no spec can kill a sidecar, stall the core, or
  drop an attached connection — the degraded paths are structurally
  untestable.
- WHEN the fixture serves chat, THE SYSTEM SHALL route on the request path.
  `serveChat` currently ignores it, absorbing the exact routing decision the
  chat specs claim to cover.
- WHEN the fixture supports `--connect`, THE SYSTEM SHALL allow a spec to point
  the TUI at a core the harness controls independently.
- WHEN a spec finishes, THE SYSTEM SHALL leave no fixture process running. The
  current `go run` plus Ctrl-C teardown leaks processes between specs; the
  repo's own session notes record needing `pkill` between runs.
- WHEN the fixture is built, THE SYSTEM SHALL build a binary once rather than
  `go run` per spec, so teardown signals reach the actual process and not a
  `go run` wrapper.

## Acceptance Criteria

- A spec kills the core mid-session and asserts the rendered banner reaches
  `lost`.
- A spec attaches with `--connect` to a harness-controlled core and asserts the
  TUI never terminates it on exit.
- A chat spec proves the fixture distinguishes two different chat paths — prove
  it passes today against a fixture that ignores the path, and fails after the
  routing is real if the spec is wrong.
- `pgrep -f g0litellama-tui-fixture` is empty after a full `bun run e2e:tui`.
- All 36 existing specs stay green.

## Out Of Scope

- Writing the full degraded-path matrix — that is the next spec.
- Changing product code. If the fixture cannot spawn the real topology without
  a product change, stop and report rather than reshaping the product to suit
  the harness.
