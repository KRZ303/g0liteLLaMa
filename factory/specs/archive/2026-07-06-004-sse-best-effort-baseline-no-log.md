---
id: sse-best-effort-baseline-no-log
title: Best-effort SSE no-log streams start from current live baseline
status: accepted
agent: codex
verification:
  - go test ./internal/server -run 'Test.*(SSE|Action.*Stream|BestEffort|Gap)' -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Best-Effort SSE No-Log Streams Start From Current Live Baseline

## Review Gate

- Decision: treat this as `P2-2` from the deep code and architecture review.
- Decision: keep no-log streams best-effort, but baseline new subscriptions at
  the current command bus revision so old in-memory history does not look like a
  live gap.
- Assumption: `API.md` describes best-effort gap detection while connected, so a
  fresh no-log stream should not immediately fail because earlier revisions
  already exist.

## Goal

Prevent fresh best-effort SSE subscriptions without an event log from closing
immediately when the command bus already has higher in-memory revisions.

## Scope

This slice owns native action SSE streaming when persistent event-log replay is
unavailable.

Relevant files:

- `internal/server/actions.go`
- `internal/server/actions_test.go`
- `internal/tui/store/command_bus.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- A new no-log best-effort SSE subscription starts from the current live command
  bus revision and streams future actions without emitting an immediate gap.
- In best-effort mode, `after` still does not replay history; it must not force
  a fresh no-log stream to compare against stale pre-subscription revisions.
- Connected clients still receive deterministic gap errors if they miss live
  revisions after subscription.
- Tests cover pre-existing in-memory revisions before connect, then a new action
  after connect.
- Existing event-log replay behavior remains unchanged.
- If stream semantics or error payloads change, update `API.md`,
  `docs/openapi/g0litellama.openapi.json`, and run
  `python3 scripts/check-openapi.py`.

## Out Of Scope

- Adding durable event-log replay where no event log is configured.
- Changing SSE event envelope fields.
- Replacing SSE with WebSocket streaming.
