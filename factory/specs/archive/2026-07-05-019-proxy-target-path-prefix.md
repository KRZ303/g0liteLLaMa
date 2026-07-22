---
id: proxy-target-path-prefix
title: Proxy preserves configured target path prefixes
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Proxy Preserves Configured Target Path Prefixes

## Grill Gate

- Decision: treat this as `P3-5` from the verified proxy/service review.
- Decision: fix URL joining in the existing reverse proxy director.
- Assumption: upstream base URLs may include a path prefix and the proxy should
  preserve it.

## Goal

Make proxy forwarding honor configured target URL path prefixes instead of
dropping them when rewriting incoming request paths.

## Scope

This slice owns `internal/proxy` request URL rewriting and tests.

## Acceptance Criteria

- A proxy target such as `http://host/base` forwards `/v1/chat/completions` to
  `/base/v1/chat/completions`.
- Duplicate slashes are avoided when target prefix or incoming path contains a
  leading/trailing slash.
- Query strings are preserved.
- Add tests for empty prefix, single prefix segment, multi-segment prefix, and
  query parameters.
- Existing no-prefix proxy behavior remains unchanged.

## Out Of Scope

- Proxy route selection.
- Load balancing.
- Upstream auth injection.
