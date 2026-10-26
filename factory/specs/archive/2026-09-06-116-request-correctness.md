---
id: request-correctness
title: Repair request correctness across routing, cancellation, and ranking
status: accepted
agent: codex
work-unit: WU-14
verification:
  - go test ./internal/server ./internal/proxy ./internal/control ./internal/benchmark -count=1
  - scripts/validate.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Request Correctness

## Goal And State

Complete the first correctness milestone in `docs/roadmap.md`.
The September 26 request authorized implementation, review, archival, and one cohesive commit.
Independent review and required verification accepted this unit on September 26, 2026.

## Scope And Current Evidence

- `internal/server/server.go`: global proxy handling resolves mutable routing more than once.
- `internal/proxy/proxy.go`: forwarding resolves the target again.
- `runRunnerOperation`: the HTTP handler waits directly on `op.Done` despite request cancellation.
- Server and benchmark main-model ranking consumers decode only JSON integer arrays.
- Earlier chat evidence contained quoted numeric indexes; the September review confirmed the parser restriction statically.
- Existing API partial rankings append omitted indexes; benchmark rankings must be complete.

## Requirements

- WHEN a proxy request starts, THE SYSTEM SHALL resolve one target for validation and forwarding.
- WHEN routing changes concurrently, THE SYSTEM SHALL preserve that request's resolved target.
- WHEN the selected route is unavailable, THE SYSTEM SHALL preserve documented error behavior without silently choosing another runner.
- WHEN an HTTP request is cancelled, THE SYSTEM SHALL stop waiting for its synchronous runner operation promptly.
- WHEN an operation outlives its request, THE SYSTEM SHALL preserve cancellation, completion publication, and cleanup ownership.
- WHEN ranking output contains integer indexes or digit-only decimal strings, THE SYSTEM SHALL decode equivalent index values.
- WHEN ranking output contains fractional, negative, overflowing, duplicate, or out-of-range indexes, THE SYSTEM SHALL reject those values.
- THE SYSTEM SHALL preserve the API's partial-ranking completion and the benchmark's complete-ranking requirement.
- THE SYSTEM SHALL preserve streaming, query paths, response envelopes, and concrete-runner routing contracts.

## Design Decisions

Use the existing proxy target context and request flow where possible.
Trace every caller before changing shared behavior.
Share only the ranking token decoder; keep caller-specific completion policy explicit.
Use standard JSON and integer parsing; add no dependency or general inference abstraction.
Preserve `fff899b` registration release before `Done` publication.
Update `API.md` and OpenAPI when the supported response or error contract changes.

## Acceptance Criteria

- A deterministic local test changes a resolver between two benign test runners and proves one resolution per forwarded request.
- Unavailable routing retains its expected error and does not fall back to another runner.
- A cancelled handler returns even when the controlled test operation has not completed.
- Normal completion, cancellation, and shutdown tests prove no leaked task ownership or blocked publisher.
- Both ranking consumers accept integer, quoted-integer, and mixed valid arrays.
- Focused cases reject malformed values and preserve both existing missing-index policies.
- Required verification passes and an independent reviewer accepts the final diff.
- No physical LiteRT acceptance or new external capability is claimed from these tests.

## Out Of Scope

UI changes, retention, runtime upgrades, WU-13, publication, and broad proxy or command-bus rewrites.

# Grill Gate

The September 6 roadmap approval supplies the scope and smallest-fix direction.
No new product choice is required for the preserved ranking completion policies.
Stop at a material API compatibility choice that the existing contract cannot resolve.
When later implementation is explicitly authorized, reuse that scope; ask only for missing authority.

## September 26 Acceptance Receipt

Source baseline: `2122db5d9c92e28cb993529d14ad8fe5ce3061b9` on `main`.
The containing commit records the tested WU-14 source changes and this receipt.
The final source diff was frozen at 16:44:52 UTC before the final broad gate.

- HTTP and WebSocket forwarding reuse one validated target per request.
- Unavailable routes retain `501`; empty selected targets fail with `502` without fallback.
- Cancelled HTTP waits return promptly while operations retain completion and cleanup ownership.
- Shared token decoding accepts integer and digit-only string indexes.
- API partial completion and benchmark complete-ranking requirements remain distinct.

Verification passed:

- `go test ./internal/server ./internal/proxy ./internal/control ./internal/benchmark ./internal/ranking -count=1`
- `go test -race ./internal/server ./internal/proxy ./internal/benchmark ./internal/ranking -run 'TestOpenAIProxyResolvesOneTargetPerRequest|TestOpenAIProxyEmptySelectedTargetFailsClosed|TestCancelledRunnerHTTPWaitLeavesOperationOwned|TestParseRerankRankingQuotedIndexesAndPolicy|TestBenchmarkRankingQuotedIndexesAndCompleteness|TestDecodeTokens' -count=1`
- `PYTHONDONTWRITEBYTECODE=1 scripts/validate.sh`
- `python3 scripts/check-openapi.py`
- `git diff --check`

The targeted race command exercises the new server, benchmark, and decoder cases.
Its proxy package contains no matching test names; the focused suite exercises that package.
The final validator passed after all source edits, including full Go, TUI, race, OpenAPI, and architecture checks.
Independent non-mutating review accepted the final diff with no blocking findings.

These checks use controlled local test runners and fixtures.
They establish no physical LiteRT capability or native desktop acceptance.
Existing supervisor tests left helper processes after completion.
The operator verified and stopped only this run's orphaned helpers.
No application data, runtime, model, or unrelated process was changed.
