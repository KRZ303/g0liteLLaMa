---
id: litert-performance-gpu-warning
title: Measure LiteRT performance and classify the GPU warning
status: archived
agent: codex
work-unit: WU-07
verification:
  - git diff --check
  - python3 -m unittest tests.test_loop_factory
---
# Measure LiteRT Performance And Classify The GPU Warning

## Goal

Produce repeatable LiteRT CPU and GPU performance evidence and classify the Artisan ring-buffer warning.

## Dependencies

- WU-05 and WU-06 must complete their physical acceptance.

## Scope

- Cold and warm runtime startup
- Time to first token
- Tokens per second
- Peak memory
- CPU and GPU utilization
- Cache benefit
- Long-context degradation
- `GpuArtisanConfig` ring-buffer warning
- `docs/litert-015-decision-log.md`

## Requirements

- WHEN measuring performance, THE SYSTEM SHALL record the exact host, runtime, model, backend, configuration, and revision.
- WHEN comparing cold and warm runs, THE SYSTEM SHALL use the same model and request contract.
- WHEN measuring cache benefit, THE SYSTEM SHALL distinguish cache creation from cache reuse.
- WHEN measuring long context, THE SYSTEM SHALL record context length and output length.
- WHEN the ring-buffer warning appears, THE SYSTEM SHALL classify its source, effect, and operator impact.
- THE SYSTEM SHALL NOT invent a pass threshold that the project has not approved.

## Acceptance Criteria

- Evidence reports every metric named in the goal.
- CPU and GPU measurements use comparable inputs.
- Each metric includes units and collection method.
- The warning is classified as benign, degraded, project defect, or upstream defect.
- Temporary logs and measurements remain outside Git unless included deliberately in the decision log.

## Out Of Scope

- Performance optimization without a measured defect.
- New benchmark frameworks.
- Cross-platform artifact builds.

# Grill Gate

- This work records evidence before proposing optimization.
- No performance target is assumed.
- No commit or push is authorized.
