---
id: proxy-route-role-single-source
title: Single source for proxy path role routing
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Single Source For Proxy Path Role Routing

## Grill Gate

- Decision: `/v1/*` path-to-role routing should not be duplicated in server
  observation and supervisor routing.
- Recommended default: move the mapping to the smallest shared internal helper
  without introducing a broad types package.
- Assumption: current behavior for chat, embeddings, rerank, and unknown
  `/v1/*` paths must remain byte-for-byte equivalent.

## Goal

Eliminate duplicated role routing logic so adding or changing a proxied role
does not require synchronized edits in multiple packages.

## Scope

This slice owns the helper used by `internal/server/observe.go` and
`internal/supervisor/supervisor.go` for `/v1/*` path role classification.

## Acceptance Criteria

- There is one authoritative implementation for mapping proxy paths to
  `main`, `embedding`, or `reranking`.
- Existing route behavior remains:
  - `/v1/embeddings` and children map to embedding,
  - `/v1/rerank` and children map to reranking,
  - all other paths map to main.
- Existing tests are updated or moved so both server observation and supervisor
  route selection rely on the shared helper.
- Do not create a speculative routing registry or role plugin system.

## Out Of Scope

- Adding new runner roles.
- Changing route pinning semantics.
- Shared runner snapshot type refactor.
