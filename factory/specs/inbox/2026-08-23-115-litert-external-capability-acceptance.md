---
id: litert-external-capability-acceptance
title: Accept externally gated LiteRT capabilities
status: inbox
dispatch: blocked
agent: codex
work-unit: WU-13
verification:
  - go test ./internal/launch ./internal/supervisor ./internal/server ./internal/runtimeinstaller ./e2e -count=1
  - G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - python3 -m unittest tests.test_loop_factory
  - git diff --check
---
# Accept Externally Gated LiteRT Capabilities

## Goal

Prove the remaining LiteRT capabilities after compatible upstream contracts and target NPU hardware become available.

## Dependencies

Dispatch remains blocked. Verify every prerequisite and remove the block only
when activation is explicitly authorized. WU-12 acceptance satisfies only the first prerequisite.
Follow `docs/roadmap.md`; this older filename must not preempt actionable work.

- WU-12 must be accepted before this work unit activates.
- Windows x64 Intel OpenVINO NPU hardware must be available.
- A pinned LiteRT runtime and immutable NPU-compatible model must be available.
- A licensed production embedding artifact must satisfy the pinned native LiteRT-LM contract.
- A pinned LiteRT runtime must expose `/v1/rerank` with a compatible model.
- A pinned LiteRT model contract must support valid audio inference.

The [October 26 integration receipt](../../../docs/litert-0181-unpatched-experiment.md#application-integration-after-the-experiment) records partial native EmbeddingGemma 2 evidence.
That evidence preserves the model identity, tokenizer contract, license, hashes, single/batch requests, restart, and application-level checks.
It does not satisfy the remaining NPU, dedicated reranking, and semantic audio prerequisites.
WU-13 remains blocked and unaccepted.

## Scope

- Physical Windows x64 Intel OpenVINO NPU acceptance
- Production LiteRT embedding acceptance
- Dedicated LiteRT reranking acceptance
- Valid LiteRT audio acceptance
- Exact upstream version, license, source, model, and artifact provenance
- Application-level physical evidence
- `docs/litert-015-decision-log.md`
- README, API, and OpenAPI support claims
- Focused source and tests only when physical evidence demonstrates a project defect

## Requirements

- WHILE any dependency is unavailable, THE SYSTEM SHALL keep this work unit inactive.
- WHILE this work unit is inactive, THE SYSTEM SHALL NOT add speculative adapters or polling infrastructure.
- WHEN NPU acceptance runs, THE SYSTEM SHALL use Windows x64 hardware exposing Intel OpenVINO device `NPU`.
- WHEN NPU inference runs, THE SYSTEM SHALL prove application-level NPU execution without CPU fallback.
- WHEN NPU evidence is captured, THE SYSTEM SHALL record runtime, model, hardware, backend, command, PID, response, sentinel, and cleanup.
- WHEN production embedding is evaluated, THE SYSTEM SHALL pin the exact runtime, model, tokenizer contract, license, source, and hashes.
- WHEN embedding inference runs, THE SYSTEM SHALL use the pinned native LiteRT-LM embedding contract instead of the core LiteRT fallback.
- WHEN embedding acceptance runs, THE SYSTEM SHALL prove single and batch requests through the application API.
- WHEN dedicated reranking is evaluated, THE SYSTEM SHALL pin an upstream `/v1/rerank` contract and compatible model.
- WHEN dedicated reranking runs, THE SYSTEM SHALL prove deterministic complete rankings without the main-model adapter.
- WHEN valid audio is evaluated, THE SYSTEM SHALL pin an audio-capable LiteRT model contract.
- WHEN valid audio runs, THE SYSTEM SHALL prove semantic processing without image, text-only, or CPU fallback substitution.
- WHEN any physical combination skips, THE SYSTEM SHALL NOT accept that capability.
- WHEN a project defect blocks physical evidence, THE SYSTEM SHALL return only that defect to focused repair.
- WHEN every capability passes, THE SYSTEM SHALL align the decision log, README, API, and OpenAPI support claims.
- THE SYSTEM SHALL NOT treat aliases, installation success, fixture output, or typed unavailability as physical capability evidence.

## Acceptance Criteria

- One Windows x64 Intel OpenVINO NPU run proves application-level execution with no fallback.
- One licensed production artifact proves native LiteRT embeddings beyond fixture inputs.
- One pinned dedicated `/v1/rerank` path proves deterministic complete rankings.
- One pinned audio-capable model proves valid semantic audio processing.
- Every physical receipt binds one exact candidate revision and immutable runtime and model hashes.
- No required physical combination skips.
- Invalid, oversized, timeout, cancellation, ordering, and typed-error behavior remains intact.
- Documentation states only physically proven capabilities and preserves all unsupported boundaries.
- Generated models, runtimes, caches, binaries, logs, and receipts remain outside Git.

## Out Of Scope

- Monitoring upstream releases
- Automatic dependency acquisition
- Hardware procurement
- Accepting licenses or model terms
- Credential storage
- Artifact publication or release upload
- Replacing the production llama.cpp embedding default before LiteRT production acceptance
- Rebuilding the retired WU-02 fixture

# Grill Gate

- This story bundles capabilities that share external activation dependencies and one physical evidence lifecycle.
- Do not activate it until every dependency is available.
- Do not archive partial capability evidence as complete acceptance.
- Add no speculative implementation while the required upstream contracts remain unavailable.
- The user supplies target hardware and any separately authorized model access.
- Commit and push authority must be confirmed again when this story activates.
