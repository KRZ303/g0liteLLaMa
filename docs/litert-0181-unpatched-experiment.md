# Unpatched LiteRT-LM 0.18.1 experiment

Date: October 26, 2026, Europe/Warsaw.
Source baseline: `b152242a42338da0136fe03a34ff319d656ef00e`.

## Decision

Prefer unmodified LiteRT-LM 0.18.1 for the next integration.
GPU chat and native text embeddings passed on the current Mac without either project compatibility patch.
Default disk caching also worked across an embedding-server restart.
These results do not establish application integration or release acceptance.

Do not retain upstream patches solely for a custom cache directory.
Treat GPU decode steps per synchronization as optional generation tuning.
This experiment does not measure the benefit of overriding that setting.

## Isolation and provenance

- Host: Apple M2 Pro, Mac14,9, 16 GiB RAM, macOS 27.0.1, build 26A434.
- Interpreter: CPython 3.13.14 in a task-local virtual environment.
- Packages: `litert-lm`, `litert-lm-api`, and `litert-lm-builder`, all exactly 0.18.1 from PyPI.
- Package RECORD verification: 41 CLI files, 17 API files, and 21 builder files matched their SHA-256 records.
- No upstream package source or native library was patched.
- The experiment used a separate registry through `LITERT_LM_DIR`.
- The installed application runtime selection was preserved.
- The existing Nextcloud model was cloned into the experiment directory before import.
- All servers bound to loopback on temporary ports.
- Model imports used hard links and completed in 0.28 and 0.25 seconds, respectively.

Chat model: the existing Gemma 4 E2B `.litertlm` file.
Its source and experiment copy both had SHA-256:

```text
181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c
```

Embedding model: `litert-community/embeddinggemma-2-740m-litert-lm`, generic `embeddinggemma-2-740m.litertlm`.
The public repository declared Apache-2.0 and required no authentication or terms acceptance.
Revision: `24d962e906c7d332c6428e71c9676855024569e2`.
Size: 484,622,336 bytes.
Downloaded SHA-256 matched the repository's LFS metadata:

```text
e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c
```

## Method

The experiment called the upstream CLI's HTTP server directly.
It did not use the application's custom embedding server or managed installer.
Each configuration used disk caching and four CPU threads.
Vision and audio backends were explicitly CPU; only text requests were tested.
Chat used a 2,048-token context, disabled thinking, and at most 32 output tokens per request.

The embedding batch contained six documents and five queries in English and Polish.
Inputs used the documented search-result and search-query prefixes.
Each request returned eleven vectors.
Warm measurements are medians of three subsequent HTTP requests after the first request.
The restarted GPU server ran one additional warm request.

## Results

| Check | Result |
| --- | --- |
| GPU chat | Exact responses `READY`, `42`, and `kot` for the three requested tasks |
| Chat first request | 8.885 seconds, including model initialization |
| Chat subsequent requests | 1.107 and 1.080 seconds |
| CPU embeddings | First batch 2.419 seconds; warm median 0.830 seconds |
| GPU embeddings | First batch 3.471 seconds; warm median 0.304 seconds |
| GPU warm improvement | Approximately 2.73 times faster for this eleven-text batch |
| GPU server restart | First batch 0.906 seconds; next batch 0.296 seconds |
| Vector validity | 768 dimensions; finite, nonzero vectors on CPU and GPU |
| Retrieval smoke | All five queries ranked an expected document first on both backends |
| CPU/GPU vector similarity | Cosine similarity ranged from 0.9953 to 0.9991 |
| Restart consistency | GPU vectors matched, with minimum cosine similarity 1.0 |
| Reduced output | 256-dimensional base64 vectors decoded correctly and had unit norm |
| Sampled process RSS | Chat GPU 1,345 MiB; embedding CPU 787 MiB; embedding GPU 457 MiB |
| Process cleanup | All four task-created servers exited; all four listeners disappeared |

RSS was sampled every 250 milliseconds.
It excludes a complete accounting of GPU allocations and must not be presented as total inference memory.
The five-query retrieval check is a smoke test, not a general quality benchmark.

## GPU and cache evidence

Native logs selected `Apple M2 Pro`, `backend=Metal`, and `adapterType=Integrated GPU`.
Chat logs delegated all 2,068 decode nodes and all 1,107 nodes in each tested prefill graph to `LITERT_WEBGPU`.
Embedding logs delegated all 1,011 nodes in the encoder signatures to `LITERT_WEBGPU`.
CPU tokenizer, preprocessing, and explicitly selected modality components remained present.
The result therefore proves GPU encoder execution, not an entirely GPU-only process.

The chat log reported a sampler fallback to the statically linked C API.
That message did not represent decoder fallback: the decoder graph used the GPU delegate.

Caches appeared beside the imported models in the isolated registry.
After restart, logs loaded XNNPACK caches and restored WebGPU inference contexts from serialized data.
No custom cache-directory patch was necessary.

## Integration implications

1. Upgrade the managed runtime with unmodified packages as the preferred path.
2. Add native EmbeddingGemma 2 support with explicit model provenance and capability checks.
3. Preserve existing embedding model identities until migration behavior is decided.
4. Retire custom embedding code only after its supported use cases pass through the replacement.
5. Remove or clearly disable unsupported custom settings when removing compatibility patches.
6. Preserve immutable runtime generations, failed-install rollback, and model-integrity checks.
7. Complete application-level acceptance before reopening portable distribution.

Upstream embedding responses reported zero prompt and total tokens.
They must not be presented as accurate usage measurements.
Switching embedding models also changes vector semantics, even if dimensions match.
Existing search indexes need a deliberate re-embedding policy before such a switch.

## Evidence and limits

Raw commands, request/response files, logs, and results are retained under:

```text
runtime-config/experiments/litert-0181-unpatched-20261026/
```

The runner is `experiment.py`; the machine-readable receipt is `results.json`.
The isolated environment, registry, and models remain ignored local artifacts for reproducibility.
The new model and cloned chat model are under `models/experiments/litert-0181-unpatched-20261026/`.
No process remains running.

Installation command:

```bash
uv venv --python 3.13 runtime-config/experiments/litert-0181-unpatched-20261026/venv
uv pip install --python runtime-config/experiments/litert-0181-unpatched-20261026/venv/bin/python 'litert-lm==0.18.1'
runtime-config/experiments/litert-0181-unpatched-20261026/venv/bin/python runtime-config/experiments/litert-0181-unpatched-20261026/experiment.py
```

The runner records the exact server commands and configuration files for each run.
Reproduction requires the two model files and their recorded hashes.

Not tested: application routing, UI, streaming cancellation, concurrent traffic, long inputs, image/audio embeddings, Windows, Linux, or patched-versus-unpatched tuning performance.
Servers were terminated with SIGTERM after requests completed; this does not prove the application's lifecycle contract.
WU-13 and WU-17 remain blocked, and the historical WU-16 acceptance remains unchanged.

## Application integration after the experiment

The user authorized implementation, verification, commit, and push on October 26.
The installer now validates six official modules without modifying upstream source.
The new optional catalog ID is `embeddinggemma2-litert`.
Legacy `embeddinggemma-litert` retains its seq512 model and custom server.
Stored runner definitions and launch profiles migrate unsupported GPU decode settings to upstream defaults.
The application no longer writes `cache_dir` or `gpu_decode_steps_per_sync`.

The real HTTP installation action completed in an isolated application home.
The selected candidate reported version 0.18.1 and update state `current`.
The managed generation returned `READY` and `42` through targeted GPU chat requests.
The GPU decoder used Metal; the sampler fallback does not establish CPU decoder execution.
Native embeddings passed through the shipped supervisor and both global and targeted HTTP routes.
CPU and GPU responses contained finite nonzero 768-dimensional vectors.
Restarts changed process IDs and preserved identical vectors, with cosine similarity 1.0.
Five CPU cache files and seven GPU cache files survived runner close in the isolated registry.
The tests removed their listeners and temporary registries without changing the source model.
The native embedding check is reproducible with `TestRealNativeLiteRTEmbeddingLifecycle` in `e2e/native_embedding_e2e_test.go`.

Ignored raw evidence remains under `runtime-config/experiments/litert-0181-unpatched-20261026/`:

- `managed-install-result.json` and `managed-candidates.json` record the installation action and selection.
- `managed-chat-result.json` and `managed-chat.log` record application GPU chat and delegate execution.
- `integration-managed/native-embedding-lifecycle.json` records managed CPU/GPU embedding lifecycle evidence.
- `validate-final.log`, `web-test.log`, and `web-e2e.log` record automated checks.

Live Tauri captures and the deterministic TUI capture are indexed in `docs/screenshots/current/README.md`.
The independent source review accepted the changes after the stored-profile migration repair.
This local macOS evidence does not accept WU-13, WU-17, or a multi-platform release.

Final batch-one checks passed:

- `PYTHONDONTWRITEBYTECODE=1 scripts/validate.sh`, including Go tests, race checks, architecture, and OpenAPI contracts.
- `bun run web:check` with zero errors or warnings.
- `bun run web:test`: 64 tests.
- `bun run web:e2e`: 59 tests.
- `bun run e2e:tui`: 47 tests.
- `bun run desktop:prepare` and `bun run desktop:check`.
- Native debug compilation and live Tauri inspection.
- Managed native embedding lifecycle and application GPU chat checks described above.
