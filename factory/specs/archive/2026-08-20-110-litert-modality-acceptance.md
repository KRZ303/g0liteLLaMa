---
id: litert-modality-acceptance
title: Complete LiteRT audio and image modality acceptance
status: archived
agent: codex
work-unit: WU-08
verification:
  - go test ./internal/server ./internal/control -count=1
  - G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Complete LiteRT Audio And Image Modality Acceptance

## Goal

Verify audio and image requests, error bounds, cancellation, and backend evidence through physical LiteRT paths.

## Dependencies

- WU-06 must establish backend and inference option behavior.

## Scope

- `internal/server/multimodal.go`
- Typed inference routes
- Request bounds and cancellation
- `e2e/`
- API and OpenAPI documents
- `docs/litert-015-decision-log.md`

## Requirements

- WHEN valid audio input is supplied, THE SYSTEM SHALL process it on a supported LiteRT backend.
- WHEN invalid audio input is supplied, THE SYSTEM SHALL return a bounded typed error.
- WHEN oversized audio input is supplied, THE SYSTEM SHALL reject it before unbounded buffering.
- WHEN mixed text and audio are supplied, THE SYSTEM SHALL preserve their documented ordering and roles.
- WHEN the client cancels or times out, THE SYSTEM SHALL terminate the in-flight request cleanly.
- WHEN valid image input is supplied, THE SYSTEM SHALL preserve the image request through the selected backend.
- WHEN a modality is unsupported, THE SYSTEM SHALL report that limitation without fallback.
- WHEN physical evidence runs, THE SYSTEM SHALL record the actual backend used.

## Acceptance Criteria

- Valid, invalid, oversized, mixed-input, timeout, and cancellation audio cases receive dispositions.
- Image behavior is revalidated on CPU and GPU where supported.
- Backend evidence proves no silent fallback.
- API and OpenAPI documents match any behavior change.
- Skipped physical combinations do not count as acceptance.

## Out Of Scope

- New media formats without upstream support.
- Performance tuning.
- Artifact publication.

# Grill Gate

- Physical backend evidence is required.
- Unsupported modality behavior receives an explicit upstream or platform disposition.
- No commit or push is authorized.

## Review Repair Evidence

- `go test ./internal/server ./internal/control -count=1` exited `0`.
  Both packages reported `ok`.
- `python3 scripts/check-openapi.py` exited `0`.
  It reported `ok: docs/openapi/g0litellama.openapi.json`.
- `git diff --check` exited `0` with no output.
- Existing physical E2E evidence remains in
  `docs/litert-015-decision-log.md` under `2026-08-21 WU-08 modality acceptance`.
