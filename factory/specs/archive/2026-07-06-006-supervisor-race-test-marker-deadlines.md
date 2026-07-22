---
id: supervisor-race-test-marker-deadlines
title: Supervisor slow-import tests are stable under race instrumentation
status: accepted
agent: codex
verification:
  - go test -race ./internal/supervisor -count=1
  - go test -race ./internal/server ./internal/tui/store ./internal/tui/store/sqlite ./internal/supervisor -count=1
  - go test ./...
  - git diff --check
---

# Supervisor Slow-Import Tests Are Stable Under Race Instrumentation

## Review Gate

- Decision: treat this as `P3-2` from the deep code and architecture review.
- Decision: fix the test harness deadline rather than weakening supervisor
  behavior or dropping the race gate.
- Assumption: the current two-second marker wait is too tight under
  `go test -race`, causing slow-import readiness tests to flake while the helper
  process is still behaving correctly.

## Goal

Make supervisor slow-import/readiness tests pass reliably under Go race
instrumentation.

## Scope

This slice owns the supervisor tests and helper wait logic used by slow import
marker assertions.

Relevant files:

- `internal/supervisor/supervisor_test.go`

## Acceptance Criteria

- Slow-import marker waits use a race-aware deadline, the test deadline, or a
  similarly deterministic timeout that remains stable under `go test -race`.
- Failure messages preserve enough helper stdout/stderr or marker-path context
  to diagnose real regressions.
- The targeted supervisor race suite passes without changing production
  supervisor semantics.
- The broader race command from the review remains in frontmatter verification;
  if it exposes unrelated flakes, record the narrower justified gate in the
  implementation notes instead of weakening this spec.

## Out Of Scope

- Rewriting supervisor startup.
- Removing slow-import coverage.
- Changing runtime import behavior.
