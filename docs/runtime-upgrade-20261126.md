# November 26 runtime and dependency upgrade

## Managed runtimes

| Component | Previous | Current |
| --- | --- | --- |
| LiteRT-LM CLI, API, and builder | 0.19.2 | 0.20.0 |
| llama.cpp | v1.0.0 (b12359) | v1.1.0 (b12774) |
| uv fallback | 0.13.9 | 0.13.10 |

The [stable llama.cpp release](https://github.com/ggml-org/llama.cpp/releases/tag/v1.1.0) designates b12774.
The installer pins the published digests for 24 runtime archives and six CUDA companion archives.
The four uv fallback archives use the digests from [Astral's release](https://github.com/astral-sh/uv/releases/tag/0.13.10).

The six files in the LiteRT integrity manifest match the official CLI and API wheels and upstream commit `95df4c2a932b4917ace66fcfef6c154e8d2a6699`.
Five hashes changed. The embedding engine module retained its hash.
The managed installation keeps Python 3.14.10, Core LiteRT 2.2.0, and SentencePiece 0.2.2.
The exact legacy seq512 model and tokenizer remain unavailable locally.

[LiteRT-LM release](https://github.com/google-ai-edge/LiteRT-LM/releases/tag/v0.20.0) · [Integrity manifest](../internal/runtimeinstaller/litert-integrity.json) · [llama.cpp assets](https://github.com/ggml-org/llama.cpp/releases/tag/b12774)

## Application dependencies

The core and desktop modules use SQLite driver 1.63.0 with its declared libc 1.80.1 and memory 1.12.1.
The embedded SQLite engine remains 3.54.1. [Driver requirements](https://proxy.golang.org/modernc.org/sqlite/@v/v1.63.0.mod)

Bun and its types use 1.4.5. Vite uses 8.4.0. The shadcn 4.23.1 update removes the affected minimatch 10.2.6 dependency.
The remaining minimatch version is 11.0.9. The exact Sonner 2.0.8 patch remains in effect.
The refreshed lockfile covers all ten direct upgrades and the compatible transitive updates identified in the audit.
[Bun release](https://bun.com/blog/release-notes/bun-v1.4.5) · [minimatch advisory](https://github.com/advisories/GHSA-g3hv-75wg-m249)

## macOS arm64 inference

An Apple M2 Pro on macOS 27.2.1 ran both runtimes from a disposable application home.
The core installed both candidates through its runtime install endpoints and reported both as selected and current.
The LiteRT installation bootstrapped the managed uv fallback. The tests verified the model copies against the catalog hashes.

| Runtime and backend | Real input and result |
| --- | --- |
| LiteRT-LM 0.20.0, CPU and GPU | Both managed probes returned `G0LITELLAMA_PROBE_OK`. Gemma chat passed on GPU and on a six-thread CPU configuration, including runner restarts. |
| LiteRT-LM 0.20.0, CPU and GPU | Native EmbeddingGemma 2 returned 768-dimensional vectors through the global and runner-specific routes. The runner-specific response remained stable after restart. |
| llama.cpp v1.1.0, Metal | Gemma chat returned `OK`. Qwen Embedding returned two finite 1,024-dimensional vectors. Qwen Reranker placed the relevant document first with a score of 0.997009. |
| LiteRT CPU and hybrid GPU, llama.cpp CPU and Metal | Image and speech embeddings ranked their matching descriptions above distractors. llama.cpp also passed the two-frame MP4 check. LiteRT returned its expected unsupported-video response. |

The NPU request returned the expected unavailable disposition on this host.
The media checks covered HTTP and WebSocket requests, cancellation recovery, invalid inputs, runner restarts, and listener cleanup.
The [Wails capture record](screenshots/current/README.md#november-26-runtime-versions) documents the native rendering of both candidate versions.

## Application checks

`scripts/validate.sh` passed, including race tests, the desktop production build, and the OpenAPI contract check.
All 272 web unit tests and all 100 headless Chromium tests passed. `bun audit` reported zero advisories.
The browser probe fixture now waits for the reported progress value before injecting failure.

## Installed macOS application

The verified arm64 bundle replaced `/Applications/g0liteLLaMa.app`. All four installed files matched the staged bundle by SHA-256.
The installed core reports `~/.g0liteLLaMa` as its default runtime folder.
Its install endpoints selected LiteRT-LM 0.20.0 and llama.cpp v1.1.0 (b12774) there.
The installer used its uv 0.13.10 fallback to create the LiteRT generation with Python 3.14.10.
After a restart, the installed core discovered both selections without runtime executable overrides.
LiteRT on CPU and llama.cpp on Metal each answered `42` through its authenticated chat route.
Each runner's process command matched the selected executable under the production runtime folder.
Both runtimes still passed their version checks after the disposable test home was removed.
The unmodified desktop executable in `/Applications` owned the loopback listener during the native check.
Its authenticated runtime inventory reported both production runtimes as installed, selected, and current.
The native check used a disposable account and database. The selection markers and existing application data retained their original bytes.
