---
id: multimodal-embeddings
title: Ingest media with EmbeddingGemma 2
status: accepted
dispatch: ready
agent: codex
work-unit: WU-19
depends-on:
  - review-remediation
verification:
  - scripts/validate.sh
  - bun run typecheck
  - bun run web:test
  - bun run web:build
  - bun run web:e2e
  - bun run e2e:tui
  - python3 -m unittest tests.test_loop_factory
  - git diff --check
---
# Multimodal Embeddings

## Goal And Authority

Ingest supported image, audio, and video inputs through existing embedding routes and the desktop application.
Use EmbeddingGemma 2 with llama.cpp and the supported LiteRT subset.
The follow-up request authorizes investigation, planning, and implementation after the maintenance push.
Maintenance commit `63933b9` is the source baseline.
Keep WU-13 and WU-17 blocked.
The later follow-up request authorizes archival after independent acceptance, followed by committing and pushing the complete change.

## Requirements

- WHEN an operator installs the GGUF model, THE SYSTEM SHALL download and verify its required projector.
- WHEN an EmbeddingGemma 2 GGUF runner starts, THE SYSTEM SHALL use mean pooling and its verified projector.
- WHEN supported media arrives, THE SYSTEM SHALL preserve ordered parts and batch boundaries.
- WHEN LiteRT receives canonical content wrappers, THE SYSTEM SHALL convert them into its native nested-list input.
- WHEN LiteRT receives video, THE SYSTEM SHALL return an explicit unsupported-input error.
- WHEN a media envelope, encoding, signature, or type is invalid, THE SYSTEM SHALL reject it before runtime forwarding.
- WHEN media exceeds transport limits, THE SYSTEM SHALL reject it before runtime forwarding.
- WHEN a global route changes during a request, THE SYSTEM SHALL retain the selected target and its model identity.
- WHEN existing text embedding requests arrive, THE SYSTEM SHALL preserve their established behavior.
- WHEN an operator selects local media, THE SYSTEM SHALL submit it to the selected concrete embedding runner.
- WHEN an operator cancels submission, THE SYSTEM SHALL cancel its request and retain usable controls.
- THE SYSTEM SHALL keep selected files in memory without adding persistent media or index storage.
- THE SYSTEM SHALL preserve current default models and the original EmbeddingGemma 300M identity.

## Design

Reuse catalog companions for the official Q8 GGUF projector.
Declare model input modalities in optional catalog metadata.
Keep model weights, runtimes, caches, and physical evidence outside Git.
Reuse the native LiteRT engine and its CPU vision/audio encoders.
Use llama.cpp's native video decoder with one frame per second.
Require installed FFmpeg and FFprobe for video inference.
Treat EmbeddingGemma 2 video as visual frames; do not claim automatic soundtrack embedding.

Use `input: [{"content": [typedPart, ...]}, ...]` as the canonical media request.
Each wrapper produces one joint embedding.
Support PNG and JPEG images, WAV audio, and MP4 video.
Accept inline base64 media only.
Reject remote URLs and local filesystem URLs in this contract.
Delegate full media decoding to the runtime and preserve explicit inference failures.
Limit direct embedding JSON to 32 MiB and aggregate decoded input to 20 MiB.
Limit a canonical batch to 16 wrappers and each wrapper to 16 parts.
Preserve the existing 16 MiB WebSocket frame limit, including tunnel overhead.
Keep the existing 1 MiB concrete response limit.
Return 768-dimensional vectors without adding a dimension-selection feature.
Reject unsupported dimension requests where llama.cpp would silently ignore them.

Add a separate media embedding card inside Benchmarks.
Preserve the fixed retrieval benchmark and Chat history contracts.
Use native file selection, inline errors, cancellation, and vector JSON output.
Verify desktop landscape behavior through the live Wails development shell.

## Tasks

- [x] Investigate official model and pinned runtime contracts.
- [x] Record requirements, design, boundaries, and decisions.
- [x] Add catalog artifacts, metadata, launch flags, and regression checks.
- [x] Normalize and validate requests across HTTP and WebSocket paths.
- [x] Add the desktop input panel and focused browser checks.
- [x] Verify real image/audio inference on both runtimes and video on llama.cpp.
- [x] Verify semantic ranking, grouping, cancellation, and existing text behavior.
- [x] Update API, OpenAPI, roadmap, UI report, and capture provenance.
- [x] Complete broad checks and independent non-mutating review.
- [x] Clean task-created runtime processes and disposable data.

## Acceptance Criteria

- The official GGUF model and projector retain exact source revision and SHA-256 provenance.
- Both runtimes process real images and WAV audio through application routes.
- llama.cpp processes real MP4 input through an application route.
- Returned vectors contain 768 finite values and preserve batch order.
- Semantic media queries rank their matching text above unrelated distractors.
- Invalid media, unsupported models, LiteRT video, and oversized requests fail explicitly.
- Global and concrete routes preserve target selection, credentials, cancellation, and text behavior.
- The desktop panel passes focused browser checks and fresh native Wails inspection.
- Documentation describes actual runtime limits and distinguishes fixture evidence from physical acceptance.
- Required checks and independent review pass without unresolved blocking findings.

## Out Of Scope

Persistent indexing, RAG, document parsing, remote media retrieval, media editing, and a new navigation destination.
LiteRT video conversion, dimension selection, GPU media encoder controls, NPU acceptance, distribution, and publication.

## Evidence And Decisions

Record decisions and results in [the execution receipt](../../../docs/multimodal-embeddings-20261107.md).
Do not accept skipped physical combinations or browser screenshots as native Wails evidence.

## November 7 Independent Acceptance

Independent non-mutating review accepted the recorded criteria for the declared macOS arm64 scope.
No unresolved blocking findings remain.
The final source manifest binds 565 non-Markdown files with SHA-256 `035db08468634052dbe2d67bff4b111f95eaa1ae8b94fa396f86da17b86c5c59`.
The final evidence manifest binds 48 files with SHA-256 `e4867c756cc142ebc0a161dabac6971a1d45942c9820f585210ce33f3fff4e42`.
The reviewer verified both manifests and recomputed all 52 primary vectors.
The execution receipt records commands, repairs, native observations, cleanup, and the post-Quit database audit.
Required checks passed, including 65 browser tests, 86 web unit tests, and 47 rendered TUI tests.
Native Wails captures are inline evidence; no new exported native PNG is claimed.
The supplemental CPU inventory and two-frame video retain their declared evidence limits.
The exact disposable task root is removed.
The follow-up request authorizes archival after this acceptance.
WU-19 is accepted and archived on November 7.
WU-13 and WU-17 remain blocked.

## Archival Receipt

The follow-up request authorizes archival, the roadmap update, and committing and pushing all multimodal embedding changes.
The accepted 565-file source manifest and 48-file evidence manifest remained unchanged before archival.
This lifecycle update preserves the declared macOS arm64 acceptance scope and every recorded evidence limitation.
The spec moved from `factory/specs/active/` to `factory/specs/archive/` with `status: accepted`.
No successor was activated.
WU-13 and WU-17 retain their explicit dispatch blocks.
All 18 queue tests, OpenAPI validation, and whitespace checks passed after the lifecycle update.
Non-staging dispatch reports no eligible inbox specs.
