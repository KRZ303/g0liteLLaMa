# Physical macOS runtime verification receipt

Date: November 7, 2026, Europe/Warsaw.
Host: macOS 27.2, arm64.
Status: the declared runtime combinations passed physical verification.
This receipt does not accept WU-13, Windows/Linux inference, distribution, or the complete maintenance candidate.

## Sources and isolation

- LiteRT-LM CLI, API, and builder: `0.19.1`.
- LiteRT-LM upstream revision: `7a03724cece417f1724c923b3d527b4319730841`.
- llama.cpp: stable `v0.9.0`, official build `b12110`.
- Interpreter: Python `3.14.10`.
- Retained legacy dependencies: Core LiteRT `2.2.0`; SentencePiece `0.2.2`.
- Selected candidate: `.generations/litert-macos-arm64/generation-428284265`.
- Candidate home: `/tmp/g0-maintenance-runtime-20261107/candidate`.
- Physical model copies: `/tmp/g0-maintenance-runtime-20261107/physical/models`.
- Resolved environment: `resolved-python-environment.json` in the retained evidence directory.

All runtime arguments, application homes, imported registries, and inference model paths used disposable task directories.
Existing source models were copied into distinct inodes before inference.
The copies matched their catalog hashes.
No command promoted the candidate into the live application home.
No command accessed credentials or accepted gated model terms.

The Go runtime suite recorded `af3c83ede12634ecc07b2480cbf1d5ced0589ba1+dirty.a453e3f639ed8ab87eef953fbedf79bc81916bb994fc657f892b9f7bdbbf824d`.
The native embedding test recorded `af3c83ede12634ecc07b2480cbf1d5ced0589ba1+dirty.2eee2fcb6c5429135bf8623efddde4562ae34347d3f7bdbc8dbf97e32859e956`.
The supplemental API checks identify the tested core binary by its SHA-256 below.
These observations precede the coordinator's final source acceptance.

## Artifact hashes

Executable SHA-256 values:

- `candidate/litert-runtimes/.generations/litert-macos-arm64/generation-428284265/bin/litert-lm`: `24fb972b07b23f3bf848d7df78d70cf372f7300948eefaa49665b8efeeaea872`.
- `candidate/llama-runtimes/llama-macos-arm64/llama-b12110/llama-server`: `e7e3c60a5e612460d095bfd219047040d6bb9d0b56466aae30a480980b676959`.
- `physical/g0litellama`: `ff271b032e8b23b59bbf54b7485c8933c85c29c8bf770367d190792669a4516c`.

Original model SHA-256 values:

- `litert/main/gemma-4-E2B-it.litertlm`: `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c`.
- `llamacpp/main/Qwen3.5-0.8B-UD-Q8_K_XL.gguf`: `167183aecc0735359970e977c21a88c7d69112be06aa5d2df27c0d2a23662805`.
- `llamacpp/embedding/Qwen3-Embedding-0.6B-iq4_nl.gguf`: `2cb2b1feb724fa6feb997133a5577fe9bdc9f1fbaad38f0bd8ac77652507cd7e`.
- `llamacpp/reranking/Qwen3-Reranker-0.6B-Q4_K_M.gguf`: `c04f5f5657c52e04538c455e8c62817db3d3b795b39e9f547f8581510445f075`.
- `llamacpp/main/gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf`: `cd4526493dccbfd6791bee8822e37e30340074d1d4d9aada52ce09afefd6a33a`.

Native EmbeddingGemma 2 SHA-256: `e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c`.
Its public, ungated repository is `litert-community/embeddinggemma-2-740m-litert-lm`.
Its fixed revision is `24d962e906c7d332c6428e71c9676855024569e2`.
The artifact was downloaded into the isolated physical model directory without credentials.

## Commands and results

Managed CPU and GPU probes ran through the isolated core's `/g0litellama/v1/backend-probes` route.
The request selected both backends in one managed probe task.
The task completed successfully in 21.94 seconds.
It produced sealed candidate evidence without using a live registry.

The final forced runtime command was:

```bash
G0LITELLAMA_E2E_REAL=1 \
G0LITELLAMA_E2E_TIMEOUT_SECONDS=600 \
G0LITELLAMA_E2E_MODEL_ROOT=/tmp/g0-maintenance-runtime-20261107/physical/models \
RUNTIME_BACKEND_CONFIG=/tmp/g0-maintenance-runtime-20261107/candidate/runtime-config/backends.json \
LITERT_RUNTIME_ROOT=/tmp/g0-maintenance-runtime-20261107/candidate/litert-runtimes \
LLAMA_RUNTIME_ROOT=/tmp/g0-maintenance-runtime-20261107/candidate/llama-runtimes \
LLAMA_SERVER_BIN=/tmp/g0-maintenance-runtime-20261107/candidate/llama-runtimes/llama-macos-arm64/llama-b12110/llama-server \
scripts/runtime-backend-e2e.sh \
  -run 'TestRealRuntimeBackendCombosAreResponsive|TestRealLiteRTCPUThreadsAndNPUDisposition' \
  -timeout 30m
```

Result: passed, with zero skipped combinations.
The main matrix took 95.48 seconds.
The CPU option and NPU disposition test took 80.71 seconds.

Completed combinations:

- LiteRT GPU main: chat, main-model rerank, image, audio, restart, cache reuse, cache retention, and cleanup.
- LiteRT CPU main: six-thread configuration, chat, main-model rerank, image, audio, restart, cache reuse, cache retention, and cleanup.
- llama Metal main: canonical Gemma 4 GGUF chat and the main-model rerank adapter.
- llama Metal embedding: two vectors, each containing 1024 dimensions.
- llama Metal reranking: three documents, with the relevant document ranked first.
- macOS NPU: the required typed-unavailable response, without a CPU fallback claim.

The llama backend configuration enumerated the physical target through an isolated `working: true` entry.
The runtime tests then established the inference results.
The manually enumerated entry does not claim sealed llama probe evidence.

The native embedding command was:

```bash
G0LITELLAMA_E2E_NATIVE_EMBEDDING=1 \
LITERT_LM_BIN=/tmp/g0-maintenance-runtime-20261107/candidate/litert-runtimes/.generations/litert-macos-arm64/generation-428284265/bin/litert-lm \
LITERT_EMBEDDING_MODEL=/tmp/g0-maintenance-runtime-20261107/physical/models/litert/embedding/embeddinggemma-2-740m.litertlm \
G0LITELLAMA_E2E_RECEIPT_DIR=/tmp/g0-maintenance-runtime-20261107/physical \
go test -count=1 -v ./e2e -run '^TestRealNativeLiteRTEmbeddingLifecycle$' -timeout 12m
```

Result: passed in 12.01 seconds, with zero skips.
Both CPU and GPU produced two finite, nonzero vectors containing 768 dimensions.
Both global and concrete embedding routes passed.
Both backends restarted with different process IDs.
Each pre/post-restart vector cosine was exactly `1`.
The test preserved five CPU cache files and seven GPU cache files.
Both listeners disappeared after close.
The test's temporary root disappeared after completion.
GPU logs recorded the Metal adapter and `LITERT_WEBGPU` delegate.

Supplemental API commands were:

```bash
PYTHONDONTWRITEBYTECODE=1 python3 /tmp/g0-maintenance-runtime-20261107/physical/api_physical.py
PYTHONDONTWRITEBYTECODE=1 python3 /tmp/g0-maintenance-runtime-20261107/physical/api_extra_physical.py
PYTHONDONTWRITEBYTECODE=1 python3 /tmp/g0-maintenance-runtime-20261107/physical/api_failure_physical.py
```

The temporary assertion harnesses added no repository source files.
Their request payloads, responses, timings, and outcomes remain in the retained JSON receipts.
Their temporary source files were removed during final cleanup.

Supplemental results:

- CPU and GPU chat passed through global and concrete routes.
- Each streamed request was closed after the first generated content token.
- Subsequent concrete chat requests succeeded in 1.36085 seconds on CPU and 1.08079 seconds on GPU.
- Native CPU and GPU embedding accepted a single string through both global and concrete routes.
- Each single response contained one finite, nonzero vector with 768 dimensions.
- llama Metal main, embedding, and reranking passed their concrete routes.
- Seven completed runners removed their listeners.
- The core exited with status zero and removed its listener.
- A second llama-only run enabled upstream `-lv 5` logging.
- That run captured actual Metal/offload evidence for all three llama roles.

## Failure preservation

A task-local `uv` wrapper ran the real installer first.
It then atomically replaced only the new generation's `engine.py` with an intentionally altered copy.
Atomic replacement avoided modifying shared uv cache files or the prior generation.
The replacement had one filesystem link.

The application rejected the new source SHA-256 during its normal integrity validation.
The expected engine SHA-256 remained `292e8744faf15deb7fb318599238c02d82390bd0d8836a66b6094b14ecee9289`.
The intentionally altered copy had SHA-256 `7cee0c1e823bb2f2181e70e9252ca7e647cab8ecaf6b34d26a3dadcb77db775f`.

The prior selection marker remained byte-identical.
Its SHA-256 remained `98d0929ef5da22fc954189355b6af7c4456e83ff5ecc47704a0e77849485073e`.
The prior selected engine remained byte-identical.
Its executable still reported `litert-lm, version 0.19.1`.
The failed generation disappeared.
Only the original candidate generation remained afterward.

The first temporary assertion expected the word `hash` rather than upstream's `SHA-256` wording.
The application had already rejected the injected source correctly.
The assertion was corrected, and the isolated failure branch passed on repetition.
The corrected check also compared the actual generation directory inventory before and after failure.

## Decisions and observed failures

The first matrix selected optional Qwen 3.5 0.8B for llama main.
Its main-model rerank response did not contain the required JSON ranking.
The matrix failed that combination.
The rerank assertion remained unchanged.
The final matrix used the canonical Gemma 4 GGUF and passed.
This receipt does not claim Qwen 3.5 0.8B rerank-adapter acceptance.
The initial failure log remains available.

The default llama log level omitted GPU allocation details.
The three llama roles were repeated with upstream verbosity enabled to capture hardware evidence.
No application logging behavior changed.

The exact legacy seq512 graph and tokenizer were unavailable locally.
Core LiteRT and SentencePiece pins remain on hold.
Native EmbeddingGemma 2 evidence does not replace legacy artifact validation.
Synthetic silent audio establishes execution only, without WU-13 semantic audio acceptance.

## Preservation and cleanup

Five original model files retained their SHA-256, size, and modification timestamp.
The candidate selection marker, selected engine, completion receipt, integrity receipt, and resolved Python graph retained their recorded hashes.
The retained source-model receipts prove the copied files used different inodes.

No pre-run snapshot covered every byte of the live application home or model cache.
Preservation of those complete directories is supported by path isolation, rather than an invented before/after digest.

All task-owned core and inference processes exited.
Per-runner listeners disappeared.
The runtime suite removed its temporary cache roots.
The native embedding test removed its temporary root.
The coordinator authorized scratch cleanup after final review.
The task scratch root was removed after confirming that no task process remained.
The retained evidence directory preserves the receipts and raw diagnostic logs.

Native desktop acceptance, packaged lifecycle, Windows/Linux inference, and the coordinator's final source gate remain outside this receipt.

## Final core follow-up after shared HTTP cancellation repair

The shared HTTP server now inherits the application context through `http.Server.BaseContext`.
The coordinator's native Quit check discovered the missing propagation.
The source writer added the repair and an embedded active-stream regression.

The final core was rebuilt with:

```bash
go build -o /tmp/g0-maintenance-runtime-20261107/physical/g0litellama-final ./cmd/g0litellama
```

Final core SHA-256: `0d1a2b64a85a4aadd6abd72148a1096b2400dd1b9cc20c026b02a7f228428ab0`.
Connected source/module manifest SHA-256: `b5f01faa4bcb255fc147ed54a20b1b7412532100734d0b354e286d85a5c464de`.
The manifest records 128 paths and remained unchanged throughout these checks.
The identity receipt records the binary's complete Go build information.
Previously recorded external runtime, selection, engine, and Python graph hashes remained unchanged.

The final core repeated all seven supplemental runner checks.
Global/concrete CPU/GPU chat, single native embeddings, concrete llama inference, and listener removal passed.
Stream cancellation followups succeeded in 1.55935 seconds on CPU and 1.03322 seconds on GPU.

The combined temporary harness then opened an SSE replay without reading its body.
Its three-second shutdown assertion failed and killed that task-owned process during cleanup.
The failure log remains retained.
That assertion did not match a stalled client's existing five-second shutdown contract.

Diagnostic commands were:

```bash
PYTHONDONTWRITEBYTECODE=1 python3 /tmp/g0-maintenance-runtime-20261107/physical/api_final_physical.py
PYTHONDONTWRITEBYTECODE=1 python3 /tmp/g0-maintenance-runtime-20261107/physical/shutdown_isolation.py
PYTHONDONTWRITEBYTECODE=1 python3 /tmp/g0-maintenance-runtime-20261107/physical/shutdown_drain_comparison.py
```

The first command completed inference checks but exited with the documented shutdown assertion failure.
The two focused diagnostic commands passed their assertions.
They established these dispositions:

- Fresh homes exited with status zero in 10–13 milliseconds, including active SSE and WebSocket subscriptions.
- A populated home with a non-reading SSE client reached the configured five-second shutdown deadline.
- The core force-closed that connection and exited with status one.
- The client's body ended with a truncated-read error.
- A diagnostic stack showed `netFD.Write` through `writeSSE` while the main goroutine waited in `http.Server.Shutdown`.
- The same populated home with a draining SSE reader exited with status zero in 0.08105 seconds.
- Adding a WebSocket log subscription still exited with status zero in 0.08160 seconds.
- Both draining cases read 842789 bytes to clean EOF without client cancellation.

The non-reading replay result remains an explicit bounded-force-close disposition.
It does not replace clean shutdown verification for a normal consuming client.
The coordinator and independent reviewer received the stack and comparison results.
No additional source change was made for the stalled client.

The earlier forced runtime and native embedding harnesses import supervisor/server directly.
They do not enter the repaired appboot/coreboot lifecycle.
Their runtime combinations were retained without repetition for this appboot-only repair.

## Completed task scratch cleanup

The coordinator authorized removal of `/tmp/g0-maintenance-runtime-20261107` after review.
No task process referenced that root before removal.
All five original model hashes, sizes, and timestamps were verified again before cleanup.

Removed scratch comprised 4001 files, 492 directories, and 32 symlinks.
The removed logical size was 17943809506 bytes (16.711 GiB).
Allocated space before removal was 12047468 KiB.
Shared hardlinks and concurrent work prevent an exact physical reclaim claim.

The removal included candidate runtimes, copied models, registries, test homes, and temporary harnesses.
It did not follow symlinks into shared caches, host Python installations, live application homes, or source models.
The ignored evidence directory retained the complete audit receipts and selected raw logs.
`cleanup-receipt.json` records the completed removal.
