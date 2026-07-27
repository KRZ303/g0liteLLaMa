---
id: degraded-path-rendered-e2e
title: Rendered E2E coverage for the degraded connection paths
status: archived
agent: claude
verification:
  - bun run e2e:tui
  - (cd tui && go test ./... -count=1)
  - go test ./...
  - scripts/validate.sh
---

# Degraded-Path Rendered E2E

## Review Source

`fixes.md` appendix A2, unblocked by `e2e-fixture-real-sidecar`.

## Goal

Every connection state F3 introduced is proven in the rendered terminal, not
only in `Model.Update` tests.

## Dependencies

- `e2e-fixture-real-sidecar` — mandatory. Do not start this spec first.
- `tui-update-path-nonblocking` for the error surface assertions.

## Scope

- `tests/tui/` specs
- fixture failure-injection controls added by the prior spec

## Requirements

- WHEN the core stops responding mid-session, THE RENDERED TUI SHALL show
  `reconnecting` and then `lost`, and SHALL recover to `connected` when the
  core returns.
- WHEN the owned core dies, THE RENDERED TUI SHALL exit and print the child's
  exit diagnostics after the alt-screen tears down. Assert the diagnostics are
  visible in the terminal after exit, which is the specific thing `Model.Update`
  tests cannot check.
- WHEN attached via `--connect` and the remote drops, THE RENDERED TUI SHALL
  NOT quit and SHALL NOT terminate the remote.
- WHEN the core returns an API error while the connection is healthy, THE
  RENDERED TUI SHALL show the error without escalating the connection banner.
- WHEN the notice occupies the full header width, THE RENDERED TUI SHALL keep
  it on one row and SHALL NOT shift the panels below it. This regressed once
  already during F3.

## Acceptance Criteria

- One spec per requirement above, all green.
- Each spec asserts on rendered terminal content, not on model internals.
- The suite stays deterministic across three consecutive runs — run it three
  times and report.
- No leaked processes after the run.
- Fresh screenshot of at least the `lost` state, per `AGENTS.md`. Do not commit
  it.

## Out Of Scope

- Non-connection TUI behaviour.
- Changing the connection state machine; this spec only observes it.
