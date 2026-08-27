---
id: litert-production-embedding-architecture
title: Decide the supported production LiteRT embedding architecture
status: archived
agent: codex
work-unit: WU-03
verification:
  - git diff --check
  - python3 -m unittest tests.test_loop_factory
---
# Decide The Supported Production LiteRT Embedding Architecture

## Goal

Choose one supportable production embedding route before implementation starts.

## Context

WU-02 proved fixture-only CPU, GPU, native, and HTTP embedding behavior.
Production EmbeddingGemma remains unavailable because LiteRT-LM requires two graph sections.
The official exporter produces one standalone TFLite graph.
The production model repositories also require accepted terms and authentication.

## Scope

- `docs/litert-015-decision-log.md`
- `native/litert-embedding/README.md`
- `native/litert-embedding/source-contract.json`
- Official LiteRT-LM and LiteRT Torch sources
- Production EmbeddingGemma artifact contracts

## Requirements

- WHEN evaluating production embedding support, THE SYSTEM SHALL compare these routes:
  - Obtain an upstream LiteRT-LM two-graph production artifact.
  - Build an authorized two-graph production artifact.
  - Add support for the official standalone embedding graph.
  - Keep production LiteRT embeddings unavailable and document the upstream limit.
- WHEN comparing a route, THE SYSTEM SHALL record its graph contract, license, provenance, runtime behavior, and maintenance cost.
- WHEN a route needs gated model access, THE SYSTEM SHALL NOT accept terms or use credentials without explicit authorization.
- WHEN standalone graph support changes architecture, THE SYSTEM SHALL stop after the decision and request implementation authority.
- WHEN no route is currently supportable, THE SYSTEM SHALL record the exact upstream blocker and a measurable revisit condition.
- THE SYSTEM SHALL NOT treat fixture-only inference as production acceptance.

## Acceptance Criteria

- The decision log records every considered route and its evidence.
- The decision log records one selected route or an explicit unsupported-upstream disposition.
- Rejected routes include concrete reasons.
- The selected route defines required source, artifact, license, and verification evidence.
- No production implementation, gated download, artifact publication, commit, or push occurs in this spec.

## Out Of Scope

- Dedicated reranking acceptance.
- Context and cache acceptance.
- Backend option acceptance.
- Platform artifact publication.
- The final broad gate.

# Grill Gate

- The user selected WU-03 as the current active work unit.
- The user selected separate inbox specs for WU-04 through WU-11.
- WU-02 fixture closure remains complete and is not reopened.
- The production architecture choice remains open and is this spec's output.
- No credential use, model-term acceptance, external publication, commit, or push is authorized.
