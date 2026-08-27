---
id: litert-dedicated-reranking-acceptance
title: Complete dedicated LiteRT reranking acceptance
status: archived
agent: codex
work-unit: WU-04
verification:
  - go test ./internal/server ./internal/supervisor ./internal/control -count=1
  - G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Complete Dedicated LiteRT Reranking Acceptance

## Goal

Prove both main-model reranking and dedicated LiteRT reranking through physical runtime paths.

## Dependencies

- WU-03 must define any production artifact required by the dedicated reranker.

## Scope

- `internal/server/rerank.go`
- `internal/control`
- `internal/supervisor`
- `e2e/`
- `scripts/runtime-backend-e2e.sh`
- `API.md` and OpenAPI only when behavior changes
- `docs/litert-015-decision-log.md`

## Requirements

- WHEN a main LiteRT runner handles reranking, THE SYSTEM SHALL return a complete deterministic ranking.
- WHEN a dedicated LiteRT reranker is routed, THE SYSTEM SHALL use that runner rather than the main-model adapter.
- WHEN a dedicated reranker is unavailable, THE SYSTEM SHALL return a typed error without silent fallback.
- WHEN documents contain prompt-like content, THE SYSTEM SHALL preserve the ranking request boundary.
- WHEN invalid or oversized input arrives, THE SYSTEM SHALL reject it within documented bounds.
- WHEN physical acceptance runs, THE SYSTEM SHALL record the runtime, model, backend, request, response, and process evidence.

## Acceptance Criteria

- Physical main-model reranking passes.
- Physical dedicated-reranker behavior passes or receives a documented unsupported-upstream disposition.
- Invalid, oversized, unavailable-model, restart, and no-fallback cases pass.
- API and OpenAPI documents match any behavior change.
- Skipped real-runtime combinations do not count as acceptance.

## Out Of Scope

- Embedding architecture changes.
- Performance benchmarking beyond evidence needed for correctness.
- Audio acceptance.

# Grill Gate

- WU-04 remains separate from the embedding architecture decision.
- Physical evidence is required for acceptance.
- Unsupported upstream behavior must name the exact upstream boundary.
- No external publication, commit, or push is authorized.
