---
id: desktop-benchmark-parity
title: Desktop phase 7 - Shared benchmark service and Benchmarks parity
status: archived
agent: codex
verification:
  - go test ./internal/benchmark/... ./internal/control ./internal/server ./internal/store/... ./internal/tui/... -count=1
  - go test -race ./internal/benchmark/... ./internal/server ./internal/store/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - python3 scripts/check-architecture.py
  - bun run web:check
  - bun run web:test
  - bun run web:e2e
  - bun run e2e:tui
  - scripts/runtime-backend-e2e.sh
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 7 - Shared Benchmark Service And Benchmarks Parity

## Review Source

The 24-document/12-query synthetic retrieval dataset, concrete-runner adapters,
metric formulas, and execution currently live under `internal/tui`. Desktop
Benchmarks needs the same results, runner-ID targeting, progress, cancellation,
and reconnect behavior without porting the algorithm to TypeScript.

## Grill Gate

- Decision: phase 6 must be accepted first.
- Decision: one Go benchmark package owns the existing dataset, role adapters,
  ranking, and metrics; TUI and API use it.
- Decision: execution uses the existing task engine and concrete-runner
  inference from phase 5. No second job/task system is added.
- Decision: typed results survive renderer hide/reload/reconnect for the life
  of the Go service; benchmark history across application restarts is not
  required.
- Decision: preserve the current dataset and metrics. Do not create a generic
  benchmark framework, user dataset format, or cloud leaderboard.
- Decision: the UI uses CSS/SVG and semantic tables; add no chart dependency.

## Goal

Deliver reliable benchmark execution by runner ID and a polished, accessible
Benchmarks workspace with complete TUI metric parity.

## Dependencies

- `desktop-launch-runner-parity`

## Scope

Relevant files:

- extraction from `internal/tui/benchmark.go`
- new focused `internal/benchmark/`
- `internal/control/`, task projection/result storage, and server routes
- small TUI adapter/tests
- `web/src/features/benchmarks/`
- `API.md` and OpenAPI

## Requirements

- WHEN a run starts, THE SYSTEM SHALL validate concrete runner ID/role, create
  one cancellable task, and execute the complete built-in dataset through the
  shared inference boundary.
- Embedding runs SHALL preserve asymmetric retrieval prefixes; main runs SHALL
  preserve the chat rerank adapter; reranking runs use the native rerank path.
- Progress SHALL expose completed query count and bounded messages without
  publishing partial values as final metrics.
- A completed typed result SHALL include runner/role, duration, throughput,
  p50/p95, Hit@1, Recall@3, MRR, nDCG@10, and every query's relevant rank.
- Reconnect SHALL recover active/terminal task state and the service-lifetime
  result. Cancellation, runner stop, upstream error, and shutdown produce
  exactly one terminal state and no leaked request/goroutine.
- THE UI SHALL provide role/runner selection, clear dataset explanation,
  Run/Cancel, progress, numeric metric summaries, compact accessible metric
  bars only where meaningful, and sortable/filterable per-query ranks.

## Acceptance Criteria

- Benchmark production logic is removed from `internal/tui`; TUI and HTTP call
  the same package and fixtures.
- Deterministic perfect/imperfect/tied/missed ranking tests preserve dataset
  cardinality, formulas, latency ordering, and throughput units for each role.
- API tests cover start, duplicate policy, progress, reconnect/read,
  cancellation, runner stop, upstream failure, result bounds, service restart
  loss, and origin/session enforcement.
- Browser E2E covers all roles, runner changes, empty/unready states, run,
  cancel, reconnect, failure recovery, metric explanations, table sorting, and
  keyboard-reachable exact values independent of color/hover.
- No chart package enters the dependency graph; every visual metric has visible
  text and a semantic table/result alternative.
- API/OpenAPI document start/read/result lifecycle and honestly state that
  history does not persist across a full service restart.
- Rendered TUI Benchmark E2E remains green. Fresh wide/narrow running/result
  screenshots are captured and not committed.

## Out Of Scope

- User-imported datasets, historical comparisons across restarts, CSV export,
  GPU profilers, cloud results, or benchmark scheduling.
- Replacing runtime/backend real E2E fixtures.
- A general charting or data-grid framework.
