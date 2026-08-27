---
id: litert-context-cache-acceptance
title: Validate LiteRT context and cache behavior
status: archived
agent: codex
work-unit: WU-05
verification:
  - go test ./internal/launch ./internal/supervisor ./internal/runtimeinstaller -count=1
  - G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Validate LiteRT Context And Cache Behavior

## Goal

Prove that configured context and cache settings reach LiteRT-LM and survive lifecycle operations.

## Dependencies

- WU-03 must not require a conflicting runtime architecture.

## Scope

- `internal/launch`
- `internal/supervisor`
- `internal/runtimeinstaller`
- `internal/runtimeconfig`
- `e2e/`
- `docs/litert-015-decision-log.md`
- API and OpenAPI documents only when behavior changes

## Requirements

- WHEN the operator requests a 16,384-token context, THE SYSTEM SHALL pass that exact value to LiteRT-LM.
- WHEN disk cache is enabled, THE SYSTEM SHALL create cache data at the effective cache path.
- WHEN the runner restarts, THE SYSTEM SHALL reuse the existing disk cache.
- WHEN a clean absolute custom cache path is configured, THE SYSTEM SHALL use that path.
- WHEN an external runtime is selected, THE SYSTEM SHALL preserve its documented cache behavior without patching it.
- WHEN CPU memory cache is selected, THE SYSTEM SHALL allow it when upstream supports it.
- WHEN GPU or NPU memory cache is selected, THE SYSTEM SHALL reject it before launch.
- WHEN any cache setting is unsupported, THE SYSTEM SHALL return a typed error without fallback.

## Acceptance Criteria

- Physical evidence proves the 16,384-token context reached the runtime.
- Physical evidence proves disk-cache creation and restart reuse.
- Default and custom disk-cache paths pass.
- External-runtime behavior is classified separately from managed-runtime behavior.
- CPU memory cache and GPU or NPU rejection pass.
- Skipped physical combinations do not count as acceptance.

## Out Of Scope

- General performance measurement.
- Production embedding graph work.
- Native artifact publication.

# Grill Gate

- Existing disk-cache implementation is not treated as physical reuse evidence.
- Managed and external runtimes require separate dispositions.
- No commit or push is authorized.
