# EmbeddingGemma 2 Media Ingestion

## Scope

WU-19 follows maintenance commit `63933b9` on `main`.
The user authorized investigation, planning, and implementation after maintenance delivery.
WU-18 is accepted and archived.
WU-13 and WU-17 retain their explicit blocks.

## Decisions

- E01: Use official EmbeddingGemma 2, 740M, without replacing the original text-only 300M model.
- E02: Add the official Q8 GGUF model and projector through existing catalog companion handling.
- E03: Pin the GGUF repository revision and verify both artifact hashes.
- E04: Use mean pooling for EmbeddingGemma 2 and preserve other embedding launch defaults.
- E05: Use native runtime media decoding instead of adding a project decoder or Python service.
- E06: Support image, WAV audio, and MP4 video through llama.cpp b12110.
- E07: Support image and WAV audio through LiteRT-LM 0.19.1; reject its unsupported HTTP video input.
- E08: Keep LiteRT vision/audio encoders on CPU and preserve the selected text backend.
- E09: Use ordered content wrappers as the canonical request and map them into LiteRT nested lists.
- E10: Permit inline base64 media only; reject remote and filesystem URLs in canonical requests.
- E11: Bound direct JSON at 32 MiB and decoded input at 20 MiB.
- E12: Bound canonical batches and item parts at 16 each.
- E13: Preserve existing WebSocket frame and concrete response limits.
- E14: Keep vector output at 768 dimensions; add no dimension-selection UI.
- E15: Sample video at one frame per second and describe video output as visual embeddings.
- E16: Add one card inside Benchmarks; preserve its fixed retrieval suite and Chat contracts.
- E17: Keep selected files in memory; add no persistent media or search index.
- E18: Verify semantic ranking and actual media decoding through application routes.
- E19: Use isolated runtime homes, model copies, and registries; preserve live selections and source artifacts.
- E20: Leave WU-19 active during initial review; E32 records the later archival decision.
- E21: Limit images to PNG and JPEG; defer WebP because its llama.cpp decoder additionally requires FFmpeg.
- E22: Disable text and projector offload together for an explicit GGUF CPU plan.
- E23: Reject unsupported dimensions for all requests to the new GGUF model; preserve existing models' text contracts.
- E24: Require an explicit command for direct managed GGUF creation; use catalog plans instead of inventing projector paths.
- E25: Bind canonical requests to the selected model; fill an omitted model and reject mismatches or backend overrides.
- E26: Serialize the pinned source revision so catalog projections survive persistence without perpetual refresh events.
- E27: Validate media envelopes and signatures locally; let runtime decoders reject malformed media beyond those checks.
- E28: Remove the native shell's nonworking download action; retain Copy JSON and selectable output instead of adding a bridge.
- E29: Isolate smoke tests from bootstrap model configuration while preserving Go caches and existing timeout assertions.
- E30: Check shutdown through process evidence after Quit; avoid application inspection calls that can relaunch the bundle.
- E31: Remove only the closed disposable task root after retaining evidence; preserve shared caches and external original models.
- E32: Archive accepted WU-19 after the explicit follow-up request; preserve its source, evidence, and verification limits.
- E33: Commit and push all reviewed multimodal changes on the existing `main`; keep WU-13 and WU-17 blocked.

## Official Contracts

[Google's model card](https://ai.google.dev/gemma/docs/embeddinggemma/model_card_2) describes text, image, audio, and video embeddings.
Its unified output has 768 dimensions.
Its model-level context limits do not establish the installed runtime package limits.

[llama.cpp b12110](https://github.com/ggml-org/llama.cpp/blob/b12110/tools/server/README.md) accepts content wrappers through `/v1/embeddings`.
The projector provides vision and audio encoders.
Its video implementation requires FFmpeg and FFprobe.
EmbeddingGemma 2 video processing embeds sampled visual frames without automatic soundtrack extraction.

[LiteRT-LM 0.19.1](https://github.com/google-ai-edge/LiteRT-LM/blob/v0.19.1/python/litert_lm_cli/commands/serve/openai_embeddings.py) accepts nested content lists.
Its HTTP parser supports images and audio but has no video input type.
The packaged context and overflow policy can reject inputs below the model card's theoretical maximum.

The [official GGUF revision](https://huggingface.co/ggml-org/embeddinggemma-2-GGUF/tree/6ea3e3a309d12a4779cfda98b8c19800d2d5da71) provides both Q8 artifacts.

| Artifact | Bytes | SHA-256 |
| --- | ---: | --- |
| `embeddinggemma-2-Q8_0.gguf` | 309855456 | `2188ac1deca4b77dffefd603c2776a9d76d9d74ec01841392982ebb840b09135` |
| `mmproj-embeddinggemma-2-Q8_0.gguf` | 554821056 | `0531309472a6bc6f4b146c3736eee7795ec9db1903c25490d3c937490cef6dd8` |

The existing LiteRT artifact retains SHA-256 `e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c`.
Its size is 484622336 bytes.

## Verification

The primary physical matrix passed in 39.46 seconds with zero skips.
It used actual launch plans, managed runtimes, and application inference routes.
The generated receipt at `dist/multimodal-embedding-evidence-20261107/physical-receipt.md` was stored outside Git.
It records exact commands, hashes, vectors, logs, and fixture provenance.
Its source manifest covers 149 connected paths.

| Combination | Real inputs | Matching image score | Matching audio score |
| --- | --- | ---: | ---: |
| LiteRT CPU | PNG, WAV | 0.7252 | 0.8333 |
| llama.cpp Metal | PNG, WAV, MP4 | 0.6928 | 0.8231 |
| LiteRT GPU text with CPU media encoders | PNG, WAV | 0.7300 | 0.8260 |

Each matching description ranked above unrelated distractors.
All returned vectors contained 768 finite values.
Squared L2 norms ranged from 0.999997654 to 1.000000332.
Reordered batches and restarted runners preserved corresponding vectors above cosine 0.9999.
Mixed text/image content produced one joint vector.
Global and concrete HTTP routes passed.
Both WebSocket routes passed real image inference.
Cancellation closed the application request, and a subsequent valid inference succeeded.
This does not establish interruption of an already-running inference kernel.

Invalid signatures, remote media URLs, oversized JSON, unsupported dimensions, and LiteRT video failed explicitly.
Truncated PNG data with a valid signature reached the runtime and returned a safe concrete `502` without a vector.

The MP4 fixture contains two identical Golden Gate frames at one frame per second.
It proves visual ingestion and matching scene ranking.
It does not prove temporal understanding or soundtrack embedding.

A supplemental CPU run passed in 20.07 seconds.
It used the production planner with a labeled CPU fixture inventory for the installed macOS executable.
Its logs proved zero text layers offloaded and CPU projector backends.
It does not establish a CPU option in normal macOS discovery or the UI.

## Review Repairs

Independent source review found two P1 defects and one P2 defect.
All three received focused repair and recheck.

- Desktop requests now include the selected model ID required by LiteRT.
- Catalog revisions now survive JSON persistence without generating repeated projection events.
- The new GGUF model rejects unsupported dimensions for text and token requests as well as canonical media.

The canonical model check also prevents LiteRT model/backend overrides.
Snapshot copies own modality and companion slices.
Global requests retain atomic target and model identity.
Proxy observations persist counters and metadata without request media or vectors.

The final broad validator passes after the smoke fixture isolation repair.
The original smoke failure and deterministic red/green regression logs remain retained.
The repair changes test environments only; production startup and timeouts remain unchanged.
Three repetitions of each smoke case and the complete scripts package passed.

The first full browser run lost trace files when another Playwright invocation cleared its output directory.
The exclusive rerun passed all 65 tests.
Later focused checks cover native-driven UI refinements.
The final complete browser result is recorded with the final acceptance receipt.

Completed checks:

- `PYTHONDONTWRITEBYTECODE=1 scripts/validate.sh`: passed root, TUI, desktop, architecture, API, race, and contract checks.
- Catalog, launch, proxy, appboot, server, supervisor, and store focused checks passed, including relevant race checks.
- `bun run typecheck`: passed with zero errors and warnings.
- `bun run web:test`: passed all 86 tests.
- `bun run web:build`: passed.
- `bun run web:e2e`: passed all 65 tests on the final UI source.
- `bun run e2e:tui`: passed all 47 tests.
- `python3 -m unittest tests.test_loop_factory`: passed all 18 tests.
- `python3 scripts/check-openapi.py`: passed.
- The final production desktop build passed with `production,webassets` tags.
- `git diff --check`: passed.

The ignored evidence directory retains exact command outputs.
Linker warnings about macOS deployment targets remain environment diagnostics, not cross-platform acceptance.

## Native Wails Verification

The shell ran in development mode against Vite on `127.0.0.1:5173` and core port `9379`.
It used the disposable application home, model folder, and LiteRT registry from the physical run.
The logical display measured 2560×1440 at 2× scale.
The usable area began at (81,30) and measured 2479×1410 logical pixels.
The content viewport measured 1280×820 without horizontal overflow.

Native controls launched a CPU LiteRT embedding runner through the normal launch dialog.
Native file selection submitted the actual Golden Gate PNG and normalized poem WAV separately.
Each submission returned one 768-dimensional vector.
Copy JSON announced successful completion.
An empty submission showed an inline validation error.
Authenticated reload reconnected and restored the unchanged retrieval tool as the default.
The platform console showed no errors after reload.
Quit stopped the verification instance and its inference runner.

Computer Use captured the empty panel, image result, audio result, and validation error inline.
The WebKit inspector did not produce a retained PNG export during this run.
These observations are inline native evidence, not browser screenshots or exported PNG claims.
The retained browser PNGs show an earlier development state with the subsequently removed download link.
The final native inline captures show the completed copy-only output controls.
The screenshot manifest records reproduction steps and the separate deterministic TUI artifact.

## Native Relaunch Audit

A post-Quit inspection call automatically relaunched the task-created bundle without its disposable environment.
That process opened the normal application database.
The coordinator stopped it and audited the database through an immutable read-only connection.
The latest event remains revision 382 from October 29.
The latest snapshot and database modification time also remain October 29.
No November 7 durable actions or events exist.
No model or runtime process remained after cleanup.
The audit performed no rollback or database mutation.
The ignored `native-relaunch-audit.json` records metadata without private payloads.

## Remaining Boundaries

Windows/Linux physical inference, full duration limits, temporal video understanding, and native PNG export remain unverified.
LiteRT video, persistent indexing, distribution, and publication remain outside this implementation.
WU-13 and WU-17 retain their explicit blocks.
The follow-up request authorizes delivery of the accepted feature after maintenance commit `63933b9`.

## Final Independent Acceptance

Independent non-mutating review accepted the recorded WU-19 criteria for macOS arm64.
No unresolved blocking findings remain.
The reviewer verified 565 source/configuration/test/asset files and 48 retained evidence files.
The source manifest SHA-256 is `035db08468634052dbe2d67bff4b111f95eaa1ae8b94fa396f86da17b86c5c59`.
The evidence manifest SHA-256 is `e4867c756cc142ebc0a161dabac6971a1d45942c9820f585210ce33f3fff4e42`.
The reviewer recomputed all 52 primary vectors and verified the recorded rankings and restart comparisons.

The exact task root was removed after confirming that no process held its files open.
It contained 3,684 files, 554 directories, 40 symlinks, and 2,643,992,729 logical file bytes.
Logical bytes do not establish physical reclaimed space.
Retained evidence, shared caches, live runtime selections, and external original models were excluded from cleanup.
The separate normal-database access remains disclosed above.

The initial acceptance left WU-19 active under the repository's archival rule.
That acceptance covered an uncommitted working tree based on maintenance commit `63933b975e1996a61b7dfd2cb5bd8eff7068de14`.
The execution records 31 implementation decisions and two delivery decisions, alongside the maintenance receipt's 34 decisions.

## Authorized Archival And Delivery

The follow-up request authorizes WU-19 archival, the roadmap update, and committing and pushing all multimodal embedding changes.
The spec moved to `factory/specs/archive/2026-11-07-121-multimodal-embeddings.md` with `status: accepted`.
The accepted 565-file source manifest and 48-file evidence manifest remained unchanged before archival.
The lifecycle update preserves physical, native, fixture, and platform evidence boundaries.
The recorded post-Quit database audit remains part of this acceptance.
No successor was activated.
WU-13 and WU-17 remain blocked.
All 18 queue tests, OpenAPI validation, and whitespace checks passed after the lifecycle update.
The queue reports no active units and two explicitly blocked inbox units.
Non-staging dispatch returns `No eligible inbox specs.`
The original source and evidence manifests remain the acceptance identities.
Separate before/after queue logs preserve this archival verification.
