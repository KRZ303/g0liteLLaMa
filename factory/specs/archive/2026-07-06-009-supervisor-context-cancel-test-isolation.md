---
id: supervisor-context-cancel-test-isolation
title: Supervisor context-cancel test is stable under full-suite load
status: archived
agent: codex
verification:
  - go test ./cmd/g0litellama -run TestSupervisorRunnerControllerStartHonorsOperationContextCancel -count=1 -v
  - go test ./cmd/g0litellama -count=1
  - go test ./... -count=1
  - git diff --check
---

# Supervisor Context-Cancel Test Is Stable Under Full-Suite Load

## Review Gate

- Decision: treat this as `P2-2` from the deep code and architecture review.
- Decision: fix the test harness isolation and diagnostics instead of weakening
  operation-context cancellation behavior.
- Assumption: the observed full-suite failure is a test timing/isolation flake,
  because the isolated test and package reruns pass.

## Goal

Make `TestSupervisorRunnerControllerStartHonorsOperationContextCancel` reliable
under uncached full-suite execution.

## Scope

This slice owns the `cmd/g0litellama` supervisor-controller test harness and
helper process readiness waits.

Relevant files:

- `cmd/g0litellama/main_test.go`
- `cmd/g0litellama/*`

## Acceptance Criteria

- Each subtest uses isolated listener ports or another deterministic isolation
  mechanism that avoids cross-subtest port contention.
- Marker waits stop as soon as helper startup fails and include the startup
  error in the failure output.
- Failure messages include marker path, deadline, helper stdout/stderr, and any
  early startup error needed to diagnose real regressions.
- The fix does not replace deterministic readiness with large blind sleeps.
- The targeted context-cancel test passes by itself with `-count=1 -v`.
- The full `cmd/g0litellama` package passes uncached.
- The full repo test suite passes uncached.

## Out Of Scope

- Changing supervisor cancellation semantics.
- Removing context-cancel coverage.
- Rewriting unrelated CLI startup tests.
