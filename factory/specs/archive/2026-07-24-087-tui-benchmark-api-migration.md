---
id: tui-benchmark-api-migration
title: TUI-lift phase 7 - Benchmark workspace over the API
status: archived
agent: codex
verification:
  - go test ./internal/tui/... ./internal/benchmark/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 7 - Benchmark Workspace Over The API

## Review Source

The Benchmark page (`internal/tui/page_benchmark.go`, `benchmark.go`) starts
and observes benchmarks through in-process services and bus state.
`/g0litellama/v1/benchmarks` routes exist and the web Benchmarks feature
(desktop phase 7) already consumes them.

## Grill Gate

- Decision: benchmark start/cancel/results go through the benchmarks routes;
  progress renders from task projections and committed events.
- Decision: result rows render the server payload verbatim (the exact 12-case
  contract stays server-owned).

## Goal

The Benchmark workspace is a pure API consumer with unchanged behavior. This
also completes the last workspace flip, leaving the TUI with no page-level
in-process service usage.

## Dependencies

- `tui-runners-dashboard-api-migration`

## Scope

Relevant files:

- `internal/tui/page_benchmark.go`, `benchmark.go`
- `API.md` + OpenAPI only if a contract gap surfaces
- rendered TUI E2E benchmark coverage

## Requirements

- WHEN a benchmark starts, THE SYSTEM SHALL POST to the benchmarks route and
  track the returned identity via the mirror.
- WHEN a benchmark is cancelled or fails, THE SYSTEM SHALL render the
  server-reported terminal state, including the existing
  benchmark-already-running conflict error.
- Results tables SHALL render from the server response with current layout.

## Acceptance Criteria

- No `store.CommandBus` reads and no in-process benchmark service calls remain
  in benchmark files.
- After this spec, a repo-wide check confirms no TUI page file calls
  `control.*` interfaces or reads `bus.State()`; remaining bus usage is
  confined to shell/model plumbing slated for removal in the next spec.
- Rendered TUI benchmark E2E stays green; fresh Benchmark workspace screenshot
  captured (not committed).

## Out Of Scope

- Changing benchmark case definitions or result schema.
- Removing `tui.Run` wiring (next spec).
