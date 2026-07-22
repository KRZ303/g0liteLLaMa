---
id: proxy-last-error-clearing
title: Proxy status clears stale last_error after success
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Proxy Status Clears Stale Last_Error After Success

## Grill Gate

- Decision: treat this as `P3-4` from the verified proxy/service review.
- Decision: keep a single last-error field, but make it represent current
  health instead of stale history.
- Assumption: historical error tracking belongs in logs or events, not the
  status field.

## Goal

Make proxy status stop reporting an old upstream error after later successful
proxy traffic proves the route is healthy again.

## Scope

This slice owns proxy error tracking and status projection.

Relevant files:

- `internal/proxy/proxy.go`
- `internal/server/server.go`
- `internal/proxy/*_test.go`
- `internal/server/*_test.go`

## Acceptance Criteria

- A successful proxied request clears or supersedes `last_error` for the proxy
  status path.
- Failed requests still record useful error text.
- Concurrent success/failure updates are race-safe.
- Add a test that triggers one upstream failure, then one success, then asserts
  status no longer exposes the stale error.
- Do not remove existing logs or observation events for failures.

## Out Of Scope

- Full error history.
- Metrics dashboards.
- Retrying failed upstream requests.
