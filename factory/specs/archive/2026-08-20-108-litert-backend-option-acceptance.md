---
id: litert-backend-option-acceptance
title: Complete LiteRT backend and inference option acceptance
status: archived
agent: codex
work-unit: WU-06
verification:
  - go test ./internal/launch ./internal/supervisor ./internal/server ./internal/control -count=1
  - bun run web:test
  - bun run e2e:tui
  - G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Complete LiteRT Backend And Inference Option Acceptance

## Goal

Verify every remaining LiteRT backend and inference option from UI state through physical runtime behavior.

## Dependencies

- WU-05 must establish context and cache behavior.

## Scope

- Launch settings and persistence
- Generated LiteRT configuration
- Supervisor validation
- TUI and desktop controls
- Typed inference routes
- Physical runtime evidence

## Requirements

- WHEN CPU is selected, THE SYSTEM SHALL launch LiteRT-LM on CPU without fallback.
- WHEN GPU is selected, THE SYSTEM SHALL launch LiteRT-LM on GPU without fallback.
- WHEN NPU is unavailable, THE SYSTEM SHALL report platform unavailability without CPU fallback.
- WHEN CPU thread count is configured, THE SYSTEM SHALL pass the exact supported value.
- WHEN sampling options are configured, THE SYSTEM SHALL preserve them through persistence and launch.
- WHEN thinking is explicitly enabled or disabled, THE SYSTEM SHALL preserve that exact state.
- WHEN JSON object output is requested, THE SYSTEM SHALL enforce that response format.
- WHEN JSON Schema output is requested, THE SYSTEM SHALL enforce the supplied schema.
- WHEN tools are supplied, THE SYSTEM SHALL preserve the tool contract through inference.
- WHEN image input is supplied, THE SYSTEM SHALL preserve the image request through the selected backend.
- WHEN any option is unsupported, THE SYSTEM SHALL return a typed error without silent fallback.

## Acceptance Criteria

- Persisted settings, launch plans, generated configuration, UI controls, and runtime behavior agree.
- CPU and GPU pass with physical evidence.
- NPU receives a hardware-unavailable or supported disposition.
- Threads, sampling, thinking, structured output, tools, and image cases pass.
- Any visible UI repair includes fresh required screenshots and documentation.
- Skipped physical combinations do not count as acceptance.

## Out Of Scope

- Audio input.
- Performance characterization.
- Artifact publication.

# Grill Gate

- This spec verifies existing options and repairs only demonstrated defects.
- It adds no speculative backend abstraction.
- No commit or push is authorized.
