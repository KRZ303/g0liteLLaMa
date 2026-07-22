---
id: headless-structured-logging
title: Deferred headless logging correlation
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Deferred Headless Logging Correlation

## Grill Gate

- Decision: this is operational polish, not a correctness blocker.
- Recommended default: use Go standard library logging facilities already in
  the repo; do not add a logging dependency.
- Assumption: TUI mode should not become noisier.

## Goal

Improve headless/runtime troubleshooting by adding minimal correlation or log
context where current plain logs make failures hard to connect.

## Scope

This slice owns only a small logging improvement around one high-value flow,
such as server startup/shutdown, runner lifecycle, or proxy observation errors.

## Acceptance Criteria

- Use stdlib logging only.
- Add correlation or structured key/value context to one concrete flow where it
  helps diagnose failures.
- Do not convert the whole repo to a new logger.
- Do not add log spam in hot streaming paths.
- Existing tests pass; add a test only if the changed behavior is observable
  without brittle log capture.
- If no high-value narrow flow is found, close this spec with a no-code
  rationale instead of adding decorative logs.

## Out Of Scope

- New logging dependencies.
- Full structured logging migration.
- Metrics, tracing, or telemetry.
