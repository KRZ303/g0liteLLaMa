# LiteRT-LM 0.15 decision log

## Current Disposition Index — 2026-09-06

This is a chronological evidence log. Runtime generations, model IDs, pending
statements, and queue locations inside older receipts describe their recorded candidates.
They do not describe the current machine or supersede later acceptance.

- WU-03 through WU-11 are archived with their recorded capability boundaries.
- WU-12 is accepted by the August 27 `[P12]` receipt, recorded in commit `fff899b`.
- `[P12]` binds candidate `1492083`; it does not claim a new run against later commits.
- WU-12 includes project-side Windows NPU preparation, not physical NPU acceptance.
- WU-13 remains inactive until every external prerequisite is verified.
- Production LiteRT embedding, dedicated reranking, audio, and target NPU acceptance remain unfulfilled in this repository's records.
- No fresh upstream availability or physical runtime check ran during the September 6 review.

Follow [the roadmap](roadmap.md) for current work. Preserve the historical receipts below.

## Initial Integration Summary

- Managed 0.15 installs apply one exact-hash, four-file compatibility transaction.
- It covers Artisan GPU decode synchronization and explicit disk cache directory plumbing.
- Source drift blocks activation.
- Managed runtimes use immutable, validated generations. One atomic selection marker activates a generation and preserves its predecessor.
- Authoritative probes require the exact `G0LITELLAMA_PROBE_OK` sentinel.
- Authoritative evidence binds the executable, model, backend, protocol, digests, and current platform wrapper.
- Real E2E uses an authoritative configured executable when the configuration provides one.
- Environment and managed-runtime discovery remain fallbacks for configurations that omit an executable.
- The native embedding bridge remains fixture-only. Its build pins the official 0.15 commit and records every overlay input digest.
- Production embedding requires a compatible model and tokenizer graph pair. No compatible published pair is available.
- No persistent Bazel or Bazelisk installation is part of this change.

## Physical evidence

- The managed generation is `generation-671235048` for `litert-macos-arm64`.
- LiteRT-LM, the API, and the builder reported `0.15.0`.
- GPU inference ran on an Apple M2 Pro through Metal.
- GPU text, sampling, JSON-object, reasoning, required-tool, image, and main-model rerank checks passed.
- CPU text inference passed with six threads and a 1,024-token context.
- The macOS NPU probe failed as unsupported and produced no authoritative evidence.
- GPU logs contained `Failed to get GpuArtisanConfig to set use_ringbuffers_local_attention`.
- The warning did not prevent the retained GPU checks, but it remains unresolved.

## First real E2E candidate

- Candidate diff SHA-256: `ce8eacaabd2b1d7ba0f230d0137d33b79a501192a07a5a60192c244b1cadde73`.
- Backend configuration SHA-256: `0b907f162759622c98719921c80c18b46d5410c644198e854bd73efffa2179dd`.
- Evidence key SHA-256: `18fcb062d0c770799b39f808cd4b5d10506ecdf2ba2a5bf8f48bd09bf43d7278`.
- The evidence key mode was `0600`.
- The gate ran this command once:

```bash
env \
  G0LITELLAMA_E2E_REAL=1 \
  RUNTIME_BACKEND_CONFIG=/tmp/g0litellama-physical-v015.o6retn/frozen-runtime-config/backends.json \
  scripts/runtime-backend-e2e.sh
```

- The command exited with status `1`.
- Supporting tests passed: `13`.
- Physical combinations passed: `0`.
- Physical combinations failed: `4`.
- No physical combination started.
- The planner ignored the sealed `runtimeExecutable` and required `LITERT_LM_BIN` or a repository-local selection.
- This was a repository defect, not an external infrastructure failure.
- The unchanged candidate was not retried.

## Native embedding evidence

- The macOS schema-v2 fixture artifact built and passed manifest, checksum, provenance, and deployment-target validation.
- The physical bridge started LiteRT-LM 0.15 `EmbeddingEngine` with the official schema-v2 fixture.
- The first request used `hello` and `world` and failed inside the upstream `GATHER` invocation.
- The tokenizer produced IDs outside the fixture's 100-row embedding table.
- Repaired inputs `a` and `the` produced valid native and HTTP embeddings.
- The fixture produced finite 768-dimensional vectors with correct optional L2 normalization.
- Official EmbeddingGemma artifacts are standalone TFLite models, not the required graph pair.
- Located community `.litertlm` artifacts do not provide both required embedding graphs.

## Second real E2E candidate

- Candidate diff SHA-256: `cd0c964522a2e88779eea41a99eb3601ac4d77a7ec4714d95c9f3e2944614941`.
- LiteRT-only configuration SHA-256: `14f7211d2e975c5548d2c3bd7a20836929c8b02aa2d1d2762169171213c48920`.
- Evidence key SHA-256: `2711fe97a4544eeecee6826b4965c99d942f45fd393d49f7a8b5fe32764851f5`.
- The evidence key mode was `0600`.
- The gate ran this command once:

```bash
env \
  G0LITELLAMA_E2E_REAL=1 \
  RUNTIME_BACKEND_CONFIG=/tmp/g0litellama-litert-gate-v2.OtVBmg/backends.json \
  scripts/runtime-backend-e2e.sh
```

- The command exited with status `1`.
- Supporting tests passed: `16`.
- The `litert/gpu/main` physical combination failed.
- The exact probe validator returned successfully before the application requests began.
- The failing terminal path discarded the validated sentinel receipt.
- Chat then reached the running LiteRT server through the proxy route.
- The immediate main-model rerank request returned HTTP `503` with `runner is not ready`.
- `StartRunner` returned after `/v1/models` readiness but left managed health as `unknown` until the first health timer tick.
- Targeted chat, embedding, rerank, and multimodal selection require `healthy` state.
- The lifecycle projection was inconsistent with the successful readiness probe.
- This was a repository lifecycle defect, not an external infrastructure failure.
- The unchanged candidate was not retried.
- The complete terminal artifact is `/tmp/g0litellama-litert-gate-v2.OtVBmg/runtime-backend-e2e-terminal.txt`.
- The terminal artifact SHA-256 is `1098d01654e610868219d557ecbc5863db4f507361895e54c283c8eced70835b`.

## Acceptance status

- Physical main-model text inference: **SATISFIED** for direct CPU and GPU checks.
- Physical image inference: **SATISFIED** for the retained GPU check.
- Physical audio inference: **NOT SATISFIED**.
- Physical main-model rerank: **SATISFIED** for the retained application-level check.
- Physical fixture embedding inference: **SATISFIED** on the native and HTTP paths.
- Physical production embedding inference: **NOT SATISFIED** because no compatible production graph pair exists.
- Artisan GPU inference: **SATISFIED WITH WARNING** because the ring-buffer configuration warning remains.
- Real backend E2E: **SATISFIED** for the final LiteRT GPU candidate.
- macOS native arm64 build and physical GPU inference: **SATISFIED**.
- Linux native arm64 build and CPU HTTP inference: **SATISFIED**.
- Windows native amd64 build, verification, and CPU HTTP inference: **SATISFIED**.
- Compatible graph pair: **NOT SATISFIED**.
- Published artifact URL: **NOT SATISFIED**.
- Published artifact SHA-256: **NOT SATISFIED**. Candidate hashes exist, but no release checksum is published.

## Final real E2E candidate

- Candidate diff SHA-256: `d5e502ea71d1996da2df93bd50c11b0bceb608b9312362e10f942ec2d1ad8843`.
- LiteRT-only configuration SHA-256: `59de0910faca730186173641bf3a9a50b84633521e8e025b22963932ba4446bf`.
- Evidence key SHA-256: `015f5acd556497facb933e2de546eae67f0c2884f0ee81f428749653b01838ee`.
- The evidence key mode was `0600`.
- The same reviewer accepted the resolver, sentinel receipt, and managed readiness repairs.
- The gate ran this command once:

```bash
env \
  G0LITELLAMA_E2E_REAL=1 \
  RUNTIME_BACKEND_CONFIG=/tmp/g0litellama-litert-gate-v3.ejQ4dQ/backends.json \
  scripts/runtime-backend-e2e.sh
```

- The command exited with status `0`.
- Top-level tests passed: `18`.
- Total pass records: `28`.
- Physical combinations passed: `1` of `1`.
- The GPU probe returned the exact `G0LITELLAMA_PROBE_OK` sentinel.
- Chat returned the non-empty response `OK.`.
- Main-model rerank returned three ranks with index `1` first.
- The package completed in `31.219s`.
- The planner preferred authoritative GPU evidence, so the gate did not repeat the retained CPU physical check.
- No gate process, isolated LiteRT home, or runtime listener remained.
- No retry or broad repository gate ran.
- The complete terminal artifact is `/tmp/g0litellama-litert-gate-v3.ejQ4dQ/runtime-backend-e2e-terminal.txt`.
- The terminal artifact SHA-256 is `586e1fa3637f4ed1c6d1c0680a4231b4c6cad39c468779e35c972e6fbb5f8121`.

## Residual managed CPU candidates

- Every candidate used clean HEAD `8985accb1a1b65186e6ac94d9858b0ba31b9fe1c` until the degraded-health repair.
- CPU candidate v1 failed before application launch because `tee` opened a missing artifact directory.
- The v1 failure record is `/tmp/g0litellama-residual-gates.Rp7oVT/cpu-managed-gate/terminal.txt`.
- The v1 record SHA-256 is `ddcfb57795fcd4e271b3263de46ecd05964bf967ad27a8b4628a36ee28a1ecda`.
- CPU candidate v2 failed because the harness treated asynchronous start metadata as a runner snapshot.
- Its cleanup interrupted the active task and produced the secondary `sqlite store is closed` diagnostic.
- The v2 artifact is `/tmp/g0litellama-residual-gates.Rp7oVT/cpu-managed-gate-v2/terminal.txt`.
- The v2 artifact SHA-256 is `6105e5b2e8c502050cb397cd2cea70cb9c2a66a981fd9718320d2bb335a80529`.
- CPU candidate v3 completed runner start but read an intentionally omitted public `configPath` field.
- The v3 artifact is `/tmp/g0litellama-residual-gates.Rp7oVT/cpu-managed-gate-v3/terminal.txt`.
- The v3 artifact SHA-256 is `2c1d7330f60feaef56adfdfbfbb55fc986107394eeb55aa8a2cb6d4ada104284`.
- CPU candidate v4 proved managed CPU configuration and returned exact `CPU_GATE_OK` in `18.386349s`.
- LiteRT logs proved six CPU threads, `CpuAccelerator`, and the XNNPACK CPU delegate.
- One overlapping health timeout marked the running runner `degraded` with one failure.
- The next targeted request returned `503 runner_unready` before dialing LiteRT-LM.
- This bypassed the configured three-failure supervisor threshold and was an application defect.
- The v4 artifact is `/tmp/g0litellama-residual-gates.Rp7oVT/cpu-managed-gate-v4/terminal.txt`.
- The v4 artifact SHA-256 is `8499a35e259ced55affa502462b713e4cd046f97d384ae284a02b9a19229ee0b`.
- The focused repair keeps running, transiently degraded runners eligible until the supervisor marks them unavailable.
- Focused control and server checks passed `485` tests after the repair.
- CPU candidate v5 used repaired source diff SHA-256 `9d12402383008c46dbeb409362720d8991cd2a369f167b831371819320067b0f`.
- Its first CPU chat returned exact `CPU_GATE_OK` in `13.601767s` while health remained `healthy`.
- Its forced engine reinitialization reached LiteRT-LM but returned upstream HTTP `500`, mapped to application HTTP `502`.
- The final v5 snapshot was running and `degraded` with one failure.
- macOS Bash 3.2 ignored failing standalone `[[ ... ]]` assertions under `set -e`.
- The v5 harness therefore printed `GATE_RESULT=PASS` incorrectly and exited `0`.
- CPU candidate v5 is rejected and was not retried.
- The v5 artifact is `/tmp/g0litellama-residual-gates.Rp7oVT/cpu-managed-gate-v5/terminal.txt`.
- The v5 artifact SHA-256 is `d70f2ecea47e71e8c31fae0467263c0fd0ff1c3556a2ba7c87c23b6e6c1578d6`.
- CPU candidate v6 used repaired source diff SHA-256 `dd1bb250a79f96b925f1863b7df758f243455ca8f010238080b7d5d6034304c5`.
- Its harness SHA-256 is `c33bb7824869d2a11a5bf8c36688e61ab44ad41c3b62083c9711a93e11d7c3d5`.
- Its first CPU chat returned HTTP `200` in `20.637336s` with `180` completion tokens.
- The harness then observed a running, `degraded` runner with one health failure.
- Its same-engine second chat returned HTTP `200` in `1.617869s` with exact `CPU_GATE_OK`.
- LiteRT logs proved six CPU threads, `CpuAccelerator`, and the XNNPACK CPU delegate.
- CPU candidate v6 passed on its only run.
- The v6 artifact is `/tmp/g0litellama-residual-gates.Rp7oVT/cpu-managed-gate-v6/terminal.txt`.
- The v6 artifact SHA-256 is `9af17480c4ac52741b773fa66dde721c81f222ff4a8e3788d5859f7a1eabb64b`.
- Cleanup left ports `9379` and `9381` clear and no relevant process running.
- No candidate left a listener, relevant process, changed HEAD, or unexpected repository path.

## NPU readiness decision

- This Mac is an arm64 MacBook Pro `Mac14,9` with an Apple M2 Pro on macOS `26.6.1` build `25G76`.
- LiteRT-LM 0.15 restricts NPU to Intel OpenVINO on Windows.
- Its NPU constructor rejects macOS before inference.
- The retained macOS managed probe failed with `NPU is supported only for Intel OpenVINO on Windows`.
- Retained configuration `$HOME/.g0liteLLaMa/runtime-config/backends.json` records NPU as not working.
- That configuration SHA-256 is `0b907f162759622c98719921c80c18b46d5410c644198e854bd73efffa2179dd`.
- Its sealed evidence contains only CPU and GPU results.
- Apple Neural Engine availability does not create a LiteRT-LM 0.15 NPU candidate.
- No physical NPU candidate can run on this Mac.
- Defer physical NPU acceptance to Windows x64 hardware exposing OpenVINO device `NPU`.
- A future gate requires pinned OpenVINO in the managed runtime.
- A future gate also requires a compatible NPU model with an immutable source and SHA-256.
- Pass only after managed `litert/npu` sentinel inference creates fresh sealed evidence.
- Application E2E must then confirm NPU execution.
- Repository vision and audio planner enums still expose unsupported `npu`; resolve them before a Windows gate.

## Residual GPU thinking and request-option candidates

- GPU options candidate v1 failed before application launch because it rejected the terminal file created by its required `tee` invocation.
- The v1 harness SHA-256 is `c226468867e233c00c85ccb34b36924771411b96ee20bea693584bc3afab17b5`.
- The v1 artifact SHA-256 is `4eacaf6ae86241680bc4258c59f5121d5727b3e37755bc0c04eb04e0c0691210`.
- GPU options candidate v2 reached application health and created its runner.
- It failed before runner start because the harness expected state `stopped` instead of `created`.
- The v2 harness SHA-256 is `95de4797234cc125854baa01b3f54c88db264b3730bb03fa95cf2cca71ed1ffe`.
- The v2 artifact SHA-256 is `24cb8eb65cb341713a9ea5af99e60de1c8b134bcd29cd0de36aa59cf9872f662`.
- GPU options candidate v3 started a healthy managed GPU runner but returned upstream HTTP `500` on first inference.
- LiteRT-LM converted `cache:memory` to `:memory`.
- Its GPU MLDrift path then tried to open `:memory/..._mldrift_weight_cache.bin`.
- The installed LiteRT-LM 0.15 CLI documents memory caching as CPU-only.
- The v3 harness SHA-256 is `266c8adff4dddd4e349721bb7ca3f1e28d5954d97f34333d55a6cd924cfbfd33`.
- The v3 artifact SHA-256 is `5b092e63bad90a18d6b68bad437a62e6364dac82bab42e293f11b9fe496177f8`.
- Shared launch-plan and supervisor validation now allows memory cache only for CPU.
- GPU and NPU plans reject memory cache before launch with an actionable error.
- Direct create, update, restore, and plan consumption retain the same validation backstop.
- GPU options candidate v4 used `cache:no` and confirmed the v3 root cause.
- All five physical requests returned HTTP `200`.
- Explicit thinking produced `125` reasoning tokens.
- Default and explicit-off requests produced zero reasoning tokens.
- JSON object and JSON schema constraints both returned valid shaped content.
- The candidate failed because its harness required two GPU Artisan-only log markers.
- This model uses generic GPU with WebGPU instead of GPU Artisan.
- Its log selected Apple M2 Pro through Metal and delegated the complete decode graph to `LITERT_WEBGPU`.
- The v4 harness SHA-256 is `711fc3c45a118d63bb69e14becb17533d75b5eef361b3d12506032374f128c3a`.
- The v4 artifact SHA-256 is `d208a83a217a65ea80a4bdbad1051d2ef36d66255beaf041d1ad080af6262647`.
- The ring-buffer `GpuArtisanConfig` warning remained nonfatal but unresolved.
- GPU options candidate v5 replaced the invalid Artisan-only markers with generic GPU execution markers.
- Its five concrete managed-runner requests returned HTTP `200`.
- Default and explicit-off thinking produced zero reasoning tokens.
- Explicit-on thinking produced `125` reasoning tokens.
- JSON object and JSON schema responses passed exact shape checks.
- The complete decode graph delegated `2068` of `2068` nodes to `LITERT_WEBGPU`.
- LiteRT selected the integrated Apple M2 Pro adapter through Metal.
- The v5 harness SHA-256 is `20722b64c96060f786cfc07a807f325c652b76f08298b79822424ee3027fee04`.
- The v5 artifact SHA-256 is `a0714bfc7ddda41bf265859f215817282ed77fa3832d88213df22c637b67840d`.
- GPU options candidate v5 passed on its only run.
- Its ring-buffer warning count remained one.
- Each failed candidate ran once and was not retried.
- Each candidate cleanup left its ports clear, processes stopped, and repository binding unchanged.

## Explicit disk cache path contract

- Upstream Engine accepts an explicit cache directory, but LiteRT-LM 0.15 CLI does not forward it.
- Managed installs now apply one exact-hash four-file compatibility transaction.
- The transaction retains the GPU decode patch and adds `cache_dir` schema, parsing, and Engine forwarding.
- All postimages are prepared before mutation.
- Any later file or receipt failure rolls back every file changed by that invocation.
- One schema-v2 receipt binds the contract and all four module hashes.
- External runtimes remain unpatched and retain upstream command and cache behavior.
- LiteRT-LM 0.15 `run` supports `--cache=disk` but exposes no custom `cache_dir` option.
- Launch planning defaults disk cache to `<model-directory>/.g0litellama-cache`.
- Direct managed runner requests may provide another clean absolute disk `cachePath`.
- Generated LiteRT configuration emits that value as `cache_dir` only for disk mode.
- The supervisor creates missing cache directories with mode `0700` and rejects symlink components.
- Create, update, registry restore, and restart preserve `cachePath` through the shared settings model.
- Restart rewrites identical configuration and preserves cache files.
- Runner close removes its private configuration but does not remove the disk cache.
- Managed physical receipts now require `16,384`, custom cache files, restart persistence, close retention, and cleanup evidence.
- Physical gate exited `0` with selected managed generation `1300992184` and the LiteRT GPU main model. It proved exact `16,384` context, a custom `0700` disk-cache path, unchanged config and cache paths across a changed-PID restart, a retained and expanded non-empty cache file, and cleanup.

## 2026-08-21 WU-06 backend and option acceptance

- Existing production and UI paths required no repair.
- The current Go, web, and rendered TUI gates passed.
- The final-state physical gate used managed generation `1300992184` and exited `0` in `90.844s`.
- The GPU main-model check passed without fallback.
- The CPU check used the same generation with backend `cpu` and exact `cpu_thread_count=6`.
- CPU inference, reranking, restart, and cache receipts passed without fallback.
- The NPU probe returned `RuntimeError: NPU is supported only for Intel OpenVINO on Windows` on `darwin`.
- The NPU result contained no success sentinel or `CpuAccelerator` fallback evidence.
- Retained physical evidence above covers sampling, thinking, JSON object, JSON Schema, required tools, and image input.
- Current route tests preserve sampling, thinking, structured output, tools, and image payloads.
- No API behavior changed.
- No visible UI changed, so no screenshot or UI documentation refresh was required.

## 2026-08-21 WU-07 performance and GPU warning evidence

### Candidate and method

- The candidate revision was `542f26bd3807d45d86eff7d7b32a6e9a16cf1b13`.
- The host was a `Mac14,9` MacBook Pro with an Apple M2 Pro and 16 GB of memory.
- The CPU had ten cores, and the integrated GPU had sixteen cores.
- The host ran macOS `26.6.2` build `25G83`.
- The managed runtime generation was `1300992184` with LiteRT-LM `0.15.0`.
- The runtime SHA-256 was `a40839699750db1ef16f58c3eb034f2a21f682b152b20099c08981b6419f005b`.
- The Gemma 4 E2B model SHA-256 was `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c`.
- Each case called the installed `litert_lm.Benchmark` API in a new process exactly once.
- Every short case used 256 prefill tokens, 128 decode tokens, 16,384 maximum tokens, and disabled speculative decoding.
- CPU and GPU used the same model and token contract.
- CPU used exactly six threads.
- GPU used the upstream decode synchronization default.
- The long-context case changed only the GPU prefill length to 8,192 tokens.
- `/usr/bin/time -l` measured wall time, CPU time, and peak resident memory.
- The table's benchmark wall time used Python `perf_counter` around `Benchmark.run()`.
- CPU utilization used `/usr/bin/time` user, system, and real seconds.
- CPU utilization equals combined user and system seconds divided by `/usr/bin/time` real seconds.
- `ioreg` sampled global GPU device utilization every 250 milliseconds during each GPU process.
- Cold runs started with empty `0700` cache directories.
- Warm runs used the same cache directories and files in new processes.
- The temporary JSON records, native logs, caches, and samples remained outside Git.

### Physical results

| Case | Init | TTFT | Prefill | Decode | Benchmark wall | Peak RSS | CPU utilization | GPU utilization |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| GPU cold, 256/128 | 4.7956 s | 0.2538 s | 1,087.10 tokens/s | 54.51 tokens/s | 5.0604 s | 1,524.8 MiB | 87.5% | 69.72% mean, 99% peak |
| GPU warm, 256/128 | 1.6770 s | 0.1919 s | 1,464.28 tokens/s | 58.63 tokens/s | 3.2664 s | 587.6 MiB | 106.0% | 73.58% mean, 99% peak |
| CPU cold, 256/128 | 4.7109 s | 1.2733 s | 208.85 tokens/s | 21.05 tokens/s | 9.9597 s | 3,745.9 MiB | 304.4% | not attributed |
| CPU warm, 256/128 | 0.4214 s | 1.2591 s | 211.48 tokens/s | 20.58 tokens/s | 7.7265 s | 3,698.2 MiB | 363.5% | not attributed |
| GPU warm, 8,192/128 | 0.7663 s | 4.7783 s | 1,721.78 tokens/s | 48.92 tokens/s | 7.8458 s | 1,279.1 MiB | 48.5% | 93.07% mean, 100% peak |

- The first GPU run created program and weight cache files totaling `806,275,192` bytes.
- The first CPU run created one XNNPACK cache file containing `788,412,736` bytes.
- GPU cache reuse reduced init time by `65.0%` and total wall time by `35.5%`.
- CPU cache reuse reduced init time by `91.1%` and total wall time by `22.4%`.
- The long GPU case increased TTFT by `24.9x` compared with the warm short case.
- The long GPU case reduced decode throughput by `16.6%`.
- The long GPU case increased peak resident memory by `117.7%`.
- These results are descriptive because the project has no approved performance threshold.

### `GpuArtisanConfig` warning classification

- The warning reproduced only when the hidden upstream ring-buffer option was explicitly enabled.
- The exact request used GPU, disk cache, 16,384 maximum tokens, and `--ringbuffers-local-attention=true`.
- LiteRT-LM logged `Failed get GpuArtisanConfig set use_ringbuffers_local_attention`.
- The diagnostic expected `GpuArtisanConfig` but received the generic `GpuConfig` type.
- The native `liblitert-lm.dylib` contains the warning and names the upstream executor settings boundary.
- The same process returned the exact `WU07_WARNING_OK` sentinel in `1.25` seconds.
- The warning is an upstream defect with a nonfatal observed effect.
- The rejected setter means the run cannot claim that local-attention ring buffers were enabled.
- The warning did not cause CPU fallback, backend change, inference failure, or measurable output corruption.
- Operators should omit the hidden option and treat the warning as an unavailable optional memory optimization.
- The native benchmark also warned about an unavailable optional TopK WebGPU profiler library.
- The installed benchmark still returned every required timing and throughput field.
- No optimization, API change, UI change, or new benchmark framework was added.

## 2026-08-21 WU-08 modality acceptance

- Initial all-GPU startup failed with `Audio backend constraint mismatch. Model requires one [cpu] but Audio backend GPU`.
- A direct vision GPU engine load succeeded.
- The final required `G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh` command exited `0`.
- Go reported `ok g0litellama/e2e 113.694s`.
- The GPU receipt recorded `main=gpu`, `vision=gpu`, and `audio=cpu`.
- The CPU receipt recorded `main=cpu`, `vision=cpu`, and `audio=cpu`.
- Both image requests described the attached 1x1 white PNG.
- Both one-second 16 kHz mono WAV requests returned explicit upstream limitations that the model could not process audio.
- These responses do not prove semantic audio understanding.
- Audio adapter and static audio encoder XNNPACK cache files prove that the explicit CPU audio path executed.
- No fallback was silent. The generated private configuration and receipts named every backend before inference.
- Restart and cache cleanup passed.
- macOS NPU remained explicitly unavailable without CPU fallback.
- Malformed base64, oversized audio, mixed ordering, HTTP timeout cancellation, and WebSocket cancellation have runnable dispositions.
- No production API or UI behavior changed.

## 2026-08-16 managed 0.15 CPU and GPU refresh

This section appends fresh evidence. Earlier evidence remains historical.

### Host and source state

- The repository started at `f862b4ad85ef59e7a887558dd08ee4a7d82c529a` on `main`.
- The host was `Mac14,9` with Apple M2 Pro and `arm64`.
- The host ran macOS `26.6.1` build `25G76`.
- The managed installer used `uv 0.12.5` from Homebrew.

### Managed runtime provenance

- The first managed install attempt failed during its shared three-second component validation window.
- The decisive error was `validate LiteRT-LM components: signal: killed`.
- The installer removed the failed generation and preserved the prior immutable selection.
- An isolated fresh 0.15 tool install passed both component checks.
- One classified retry ran from `2026-08-16T12:40:51.196646Z` through `2026-08-16T12:40:54.595394Z`.
- The retry installed and selected `.generations/litert-macos-arm64/generation-1300992184`.
- `SelectedLiteRT` validated runtime, API, and builder versions as `0.15.0`.
- The candidate source was `https://pypi.org/project/litert-lm/0.15.0/`.
- The candidate package was `litert-lm==0.15.0`.
- The compatibility source commit remained `2117fc4314670e00047bc8469783f02a68c33f0c`.
- The selected marker SHA-256 is `67964e354e04b29257a1b2ec14b3d46cc3e2956427e4b016c69648d6831f38eb`.
- The generation receipt SHA-256 is `2f0e4a4125375d91a9bdd215610adb817424ba6903f0cba5ad888a45e54a6926`.
- The compatibility receipt SHA-256 is `214ed959e408173d99da320c2c87ac8a0c83e88074666b724ebd7338ca678f1f`.
- The resolved runtime executable SHA-256 is `a40839699750db1ef16f58c3eb034f2a21f682b152b20099c08981b6419f005b`.

The managed install resolved these official PyPI artifacts:

- `litert_lm-0.15.0-py3-none-any.whl`
  - URL: `https://files.pythonhosted.org/packages/9c/21/8dba46f4b781293cf7f90adf32f69670e9d0f5a7481bd6692b00a494dec8/litert_lm-0.15.0-py3-none-any.whl`
  - SHA-256: `8366d2e57f90ea17a5c0bad592584c040efe91e86e684a42e76fe4bd2285c579`
- `litert_lm_api-0.15.0-py3-none-macosx_12_0_arm64.whl`
  - URL: `https://files.pythonhosted.org/packages/39/42/633fd88415d3a9c7d0765d7c1a2f76439177074803cbe22d329b6c577135/litert_lm_api-0.15.0-py3-none-macosx_12_0_arm64.whl`
  - SHA-256: `f238c7c85b16ca2311fae3b04f17981d6b160174f2f72f0177da7cf61ba01aa4`
- `litert_lm_builder-0.15.0-py3-none-any.whl`
  - URL: `https://files.pythonhosted.org/packages/ec/26/2052a765419d88e23a55bc1861c47b794d6bb6d852b7aa569cc6606e0922/litert_lm_builder-0.15.0-py3-none-any.whl`
  - SHA-256: `7b23c711dcbcfc3f26767937cf5250b565a74ee3cfcc6965bf4f797f4d356a7b`

The installed compatibility postimages matched the schema-v2 contract:

- `litert_lm/engine.py`: `5aa7866ae22f0bec226a12ec3d64d7a58bfc2486a2120826f616b0c2014893dd`.
- `litert_lm_cli/config_schema.json`: `93965261128afd7d22583ce16bd786865b6525aee2711c36a0fe75d41bba4f04`.
- `litert_lm_cli/config.py`: `24fa8cd330e6b7880d0bb9b569e5ec83937047a871de4f1b0913bcb0661fffe9`.
- `litert_lm_cli/commands/serve_util.py`: `1534f03cc8d04f6efe5562250a0ff45f74a13867ad056f05d637d4c6e793a87f`.

### Production chat model

- The model path was `$HOME/Models/litert/main/gemma-4-E2B-it.litertlm`.
- The file size was `2588147712` bytes.
- The SHA-256 was `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c`.
- The source revision was `6e5c4f1e395deb959c494953478fa5cec4b8008f`.
- The source URL was `https://huggingface.co/litert-community/gemma-4-E2B-it-litert-lm/resolve/6e5c4f1e395deb959c494953478fa5cec4b8008f/gemma-4-E2B-it.litertlm`.
- The intended accepted backends were LiteRT CPU through XNNPACK and GPU through Metal/WebGPU.

### Reproduction procedure

Run this host-specific procedure from the repository root with Bash, Go, `curl`, `jq`, `rg`, `lsof`, and `pgrep` available.
The selected managed runtime must already contain model ID `gemma4-e2b` for the final direct verbose commands.

All paths under `$evidence_root` are ephemeral templates. They do not refer to retained repository files.
The cleanup trap removes the generated configurations, private evidence keys, application logs, and verbose logs.
It never reads or prints either private `.evidence-key` file.
The installer retains its immutable generation under `$HOME/.g0liteLLaMa`.

```bash
set -euo pipefail

app_root=$HOME/.g0liteLLaMa
model_file=$HOME/Models/litert/main/gemma-4-E2B-it.litertlm
model_id=gemma4-e2b
candidate=litert-macos-arm64
temp_parent="${TMPDIR:-/tmp}"
temp_parent="${temp_parent%/}"
evidence_root="$(mktemp -d "$temp_parent/g0litellama-wu01.XXXXXX")"
install_config="$evidence_root/install/backends.json"
cpu_config="$evidence_root/cpu/backends.json"
gpu_config="$evidence_root/gpu/backends.json"
app_pid=
app_port=
base_url=

stop_app() {
  local attempt
  local child_pid
  if [[ -z "${app_pid:-}" ]]; then
    return
  fi
  while IFS= read -r child_pid; do
    [[ -z "$child_pid" ]] || kill -TERM "$child_pid" 2>/dev/null || true
  done < <(pgrep -P "$app_pid" 2>/dev/null || true)
  kill -TERM "$app_pid" 2>/dev/null || true
  wait "$app_pid" 2>/dev/null || true
  app_pid=
  if [[ -n "${app_port:-}" ]]; then
    for attempt in {1..50}; do
      if ! lsof -nP -iTCP:"$app_port" -sTCP:LISTEN >/dev/null; then
        app_port=
        return
      fi
      sleep 0.1
    done
    printf 'Port %s still has a listener after shutdown.\n' "$app_port" >&2
    return 1
  fi
}

cleanup() {
  stop_app || true
  case "$evidence_root" in
    "$temp_parent"/g0litellama-wu01.*) rm -rf -- "$evidence_root" ;;
    *) printf 'Refusing to remove unexpected path: %s\n' "$evidence_root" >&2 ;;
  esac
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

start_app() {
  local config=$1
  local port=$2
  local log=$3
  local attempt
  if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null; then
    printf 'Port %s is already in use.\n' "$port" >&2
    return 1
  fi
  app_port=$port
  base_url="http://127.0.0.1:$port"
  RUNTIME_BACKEND_CONFIG="$config" \
    go run ./cmd/g0litellama \
      -headless \
      -addr "127.0.0.1:$port" \
      -app-root "$app_root" \
      -model-file "$model_file" \
      -model-id "$model_id" \
      -launch-runtime=false \
      -import-model=false \
      >"$log" 2>&1 &
  app_pid=$!
  for attempt in {1..300}; do
    if curl -fsS --max-time 1 "$base_url/g0litellama/v1/health" >/dev/null 2>&1; then
      return
    fi
    if ! kill -0 "$app_pid" 2>/dev/null; then
      wait "$app_pid" || true
      tail -n 50 "$log" >&2
      return 1
    fi
    sleep 0.2
  done
  printf 'Application did not become healthy on port %s.\n' "$port" >&2
  return 1
}

post_task() {
  local route=$1
  local body=${2:-}
  local response
  if [[ -n "$body" ]]; then
    response="$(curl -fsS -X POST "$base_url$route" \
      -H 'Content-Type: application/json' -d "$body")"
  else
    response="$(curl -fsS -X POST "$base_url$route")"
  fi
  jq -er '.taskId' <<<"$response"
}

wait_task() {
  local task_id=$1
  local timeout_seconds=$2
  local deadline=$((SECONDS + timeout_seconds))
  local task_json
  local status
  while (( SECONDS < deadline )); do
    task_json="$(curl -fsS "$base_url/g0litellama/v1/tasks/$task_id")"
    status="$(jq -er '.status' <<<"$task_json")"
    case "$status" in
      completed) return ;;
      failed|cancelled)
        jq . <<<"$task_json" >&2
        return 1
        ;;
      pending|running) sleep 1 ;;
      *) printf 'Unexpected task status: %s\n' "$status" >&2; return 1 ;;
    esac
  done
  printf 'Task %s did not finish within %s seconds.\n' "$task_id" "$timeout_seconds" >&2
  return 1
}

probe_backend() {
  local backend=$1
  local config=$2
  local port=$3
  local app_log="$evidence_root/$backend-app.log"
  start_app "$config" "$port" "$app_log"
  wait_task "$(post_task '/g0litellama/v1/backend-probes' \
    "{\"managed\":[{\"runtime\":\"litert\",\"backend\":\"$backend\"}]}")" 300
  stop_app
  jq -er ".runtimes.litert.$backend.output == \"G0LITELLAMA_PROBE_OK\"" "$config"
  test -f "$config.evidence-key"
  [[ "$(stat -f '%Lp' "$config.evidence-key")" == 600 ]]
}

mkdir -p "$(dirname "$install_config")" "$(dirname "$cpu_config")" "$(dirname "$gpu_config")"

start_app "$install_config" 19379 "$evidence_root/install-app.log"
wait_task "$(post_task "/g0litellama/v1/runtime-installs/$candidate/install")" 900
stop_app

probe_backend cpu "$cpu_config" 19380
probe_backend gpu "$gpu_config" 19381

G0LITELLAMA_E2E_REAL=1 \
  RUNTIME_BACKEND_CONFIG="$cpu_config" \
  scripts/runtime-backend-e2e.sh 2>&1 | tee "$evidence_root/cpu-e2e.log"

G0LITELLAMA_E2E_REAL=1 \
  RUNTIME_BACKEND_CONFIG="$gpu_config" \
  scripts/runtime-backend-e2e.sh 2>&1 | tee "$evidence_root/gpu-e2e.log"

litert_exe="$(jq -er '.runtimes.litert.cpu.runtimeExecutable' "$cpu_config")"
[[ "$litert_exe" == "$(jq -er '.runtimes.litert.gpu.runtimeExecutable' "$gpu_config")" ]]
"$litert_exe" list | rg -F "$model_id"

"$litert_exe" run gemma4-e2b \
  --backend=cpu \
  --cpu-thread-count=6 \
  --max-num-tokens=1024 \
  '--prompt=Reply with exactly G0LITELLAMA_PROBE_OK' \
  --verbose 2>&1 | tee "$evidence_root/cpu-verbose.log"

"$litert_exe" run gemma4-e2b \
  --backend=gpu \
  --max-num-tokens=1024 \
  '--prompt=Reply with exactly G0LITELLAMA_PROBE_OK' \
  --verbose 2>&1 | tee "$evidence_root/gpu-verbose.log"

rg -n 'CpuAccelerator|XNNPACK CPU accelerator|G0LITELLAMA_PROBE_OK' \
  "$evidence_root/cpu-verbose.log"
rg -n 'Apple M2 Pro|backend=Metal|default Metal device|2068/2068|1107/1107|2243/2243|G0LITELLAMA_PROBE_OK' \
  "$evidence_root/gpu-verbose.log"
if rg -ni 'fallback' "$evidence_root/gpu-verbose.log"; then
  printf 'Unexpected GPU fallback marker found.\n' >&2
  exit 1
fi

shasum -a 256 "$cpu_config" "$gpu_config" \
  "$evidence_root/cpu-verbose.log" "$evidence_root/gpu-verbose.log"
```

The installer task does not retry automatically.
Preserve its terminal task JSON before any classified retry.
The recorded first attempt failed with `validate LiteRT-LM components: signal: killed`.
Isolated component checks then passed, so one new install task produced the selected generation recorded above.

### CPU-only physical evidence

- The authoritative managed probe completed at `2026-08-16T12:42:32Z`.
- Its configuration contained only `litert/cpu` evidence.
- The configuration SHA-256 was `d0a4a653e4408b8f5bc1c9b836e852fd64bde6b3309fe42da2afa9f9e40e65b4`.
- Its evidence key had mode `0600` and SHA-256 `33c5aa3498a987435414fda29e269a13dad3333af4745b249386e9ae23bb5fcc`.
- The sealed runtime SHA-256 was `a40839699750db1ef16f58c3eb034f2a21f682b152b20099c08981b6419f005b`.
- The sealed model SHA-256 was `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c`.
- The probe returned exact output `G0LITELLAMA_PROBE_OK`.

- The CPU-only production E2E command exited `0`.
- The authoritative runtime command used `--backend=cpu --max-num-tokens=1024`.
- A separate verbose command used `--cpu-thread-count=6` and exited `0`.
- Its raw log was captured at `2026-08-16T12:43:37Z`.
- The raw log SHA-256 was `05022331c5f96fb362cddd0247401ba1852f4b385184c0c86a71428f7fd98051`.
- The log registered `CpuAccelerator` and `XNNPACK CPU accelerator`.
- The log returned `G0LITELLAMA_PROBE_OK`.

### GPU-only physical evidence

- The authoritative managed probe completed at `2026-08-16T12:44:07Z`.
- Its configuration contained only `litert/gpu` evidence.
- The configuration SHA-256 was `731a40808c2f95dcc9d48bdce608af4100ccad7f2446ad570cb1228a56033f37`.
- Its evidence key had mode `0600` and SHA-256 `0cc1e33464dd98daf20bf27e7acac34cc419827f25517007bfdab445073ed81b`.
- The sealed runtime SHA-256 was `a40839699750db1ef16f58c3eb034f2a21f682b152b20099c08981b6419f005b`.
- The sealed model SHA-256 was `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c`.
- The probe returned exact output `G0LITELLAMA_PROBE_OK`.

- The GPU-only production E2E command exited `0`.
- A separate verbose GPU command exited `0`.
- Its raw log was captured at `2026-08-16T12:44:49Z`.
- The raw log SHA-256 was `19ede8ba27f75963654d0914d0db1f0c5b9ff1945fde5d20fea457f762d2cd1b`.
- LiteRT selected Apple M2 Pro with `backend=Metal`.
- The GPU command created the default Metal device.
- `LITERT_WEBGPU` delegated `2068/2068` decode nodes.
- `LITERT_WEBGPU` delegated both `1107/1107` prefill graphs.
- `LITERT_WEBGPU` delegated `2243/2243` verify nodes.
- No fallback marker appeared in the raw log.
- Auxiliary model components still registered CPU delegates.
- Full text decode, prefill, and verify delegation proves no silent text inference fallback.
- The log returned `G0LITELLAMA_PROBE_OK`.

### Exact sentinel and failure classification

- A physical negative control requested `OK.` on CPU.
- LiteRT exited `0` and returned `OK`, not the required sentinel.
- The exact validator rejected both `OK` and `OK.`.
- Another negative control used missing model ID `wu01-missing-model`.
- Upstream LiteRT exited `0` and printed `Failed to find or convert model 'wu01-missing-model'.`.
- The exact validator rejected that output as a sentinel failure.
- The probe fixture forced a separate inference process exit `7`.
- The harness classified that result by `exit status 7`.
- The fixture also exited `0` with `OK.`.
- The harness classified that result as `inference did not return the exact success sentinel`.
- The production sentinel requirement was not weakened.

```bash
go test -count=1 -v ./e2e \
  -run 'TestLiteRTBackendProbe(OutputRequiresExactSentinel|ClassifiesFailuresAndPreservesProof)$'
```

- The classification tests passed.

### Fixture regression

The pre-repair command was:

```bash
go test -count=1 ./e2e \
  -run 'TestPlanRuntimeBackendCombos(DoesNotOverrideSelectedManagedLiteRTFromEnvironment|UsesSelectedImmutableLiteRTGeneration)$'
```

- It exited `1`.
- Both tests failed with `json: unknown field "afterSha256"`.
- The fixture emitted schema v1 and installed one module.
- The production parser requires schema v2 with four ordered patches.
- The repaired fixture now emits four ordered patches and installs four matching modules.
- The same command then exited `0` with `ok g0litellama/e2e`.

### Evidence cleanup boundary

- The CPU and GPU configurations, evidence keys, verbose logs, and diagnostic helper files were temporary ignored artifacts.
- Their decisive values and SHA-256 hashes are recorded above.
- They were removed after focused verification.
- The selected immutable runtime and production model remain external retained artifacts.
- Existing application-home backend evidence was preserved without modification.
- It still names retired `generation-671235048` and is not current evidence for the selected generation.

## 2026-08-16 native embedding fixture closure

### Pinned official sources and licenses

- LiteRT-LM source is `https://github.com/google-ai-edge/LiteRT-LM`.
- The source tag is `v0.15.0` at commit `2117fc4314670e00047bc8469783f02a68c33f0c`.
- LiteRT-LM uses the Apache License 2.0.
- The official fixture URL is `https://raw.githubusercontent.com/google-ai-edge/LiteRT-LM/v0.15.0/runtime/testdata/test_embedding.litertlm`.
- The fixture is 2,163,984 bytes.
- Its SHA-256 is `a4bfc9758cbfa02009de6589f6918cecb50f233923a62f70c915a134231ef441`.
- The official exporter source is `https://github.com/google-ai-edge/litert-torch`.
- The exporter commit is `d3d1c3ab00e76acc8ddf0f688da899f54f2a6cfc`.
- LiteRT Torch uses the Apache License 2.0.
- The official exporter path is `litert_torch/generative/examples/embedding_gemma/convert_to_tflite.py`.
- The TensorFlow schema commit is `9e1afa4e5cfd8818518183211b77f2976c7dc450`.
- The schema path is `tensorflow/compiler/mlir/lite/schema/schema.fbs`.
- The schema SHA-256 is `38a5b591c0ed70a37d808fdb6de6b6b758b15da444d7a3a542f64cf980847e1a`.
- FlatBuffers tag `v25.9.23` resolves to commit `187240970746d00bbd26b0f5873ed54d2477f9f3`.
- The retained `flatc` SHA-256 is `96a7beab93faa60421f2fff414ffd61b400d6fad045305a469faa457107a93e0`.
- Bazelisk tag `v1.29.0` produced SHA-256 `cee851f726789227d5561004e9904a52be45c3efb56f8b38b6993d6adbaa0409`.
- The pinned checkout requires Bazel `7.6.1` through `.bazelversion` and its official build guide.

### Official fixture graph contract

- `litert-lm-builder==0.15.0` found generic embedding metadata, a tokenizer, and two TFLite graph sections.
- `TF_LITE_EMBEDDER` is 205,940 bytes.
- Its SHA-256 is `23d937d519af1163a36d726d22c2da51955a2bdbe5940d0ddba9c5dfb85e186a`.
- Its signature is `serving_default`.
- Its input is `token` with type `INT32` and shape `[1]`.
- Its output has type `FLOAT32` and shape `[1,1,512]`.
- Its operators are `GATHER` and `RESHAPE`.
- Its lookup table has type `FLOAT32` and shape `[100,512]`.
- `TF_LITE_TEXT_ENCODER` is 1,574,160 bytes.
- Its SHA-256 is `ed3f9e5414ea2c6bf072d4f4312db880c94018eeb933ee6a78da34b53bfe9839`.
- Its signature is `encoder_1x128`.
- Its `embeddings` input has type `FLOAT32` and shape `[1,128,512]`.
- Its `input_mask` input has type `FLOAT32` and shape `[1,128]`.
- Its output has type `FLOAT32` and shape `[1,768]`.
- Its operators are `MEAN` and `FULLY_CONNECTED`.
- The SentencePiece tokenizer version is `0.2.0`.
- The tokenizer vocabulary contains 4,000 entries.
- Its BOS, EOS, and UNK IDs are `1`, `2`, and `0`.
- The tokenizer has no PAD ID.

### Fixture failure and repair

- The original verifier submitted `hello` and `world`.
- `hello` tokenized to `[33,547,58]`.
- `world` tokenized to `[359]`.
- IDs `547` and `359` exceeded the 100-row lookup table.
- Native initialization succeeded before inference failed with `Failed invoke compiled model`.
- The decisive upstream location was `runtime/components/embedding_lookup/embedding_lookup_text.cc:70`.
- The repaired verifier submits `a` and `the`.
- `a` tokenizes to `[14]`.
- `the` tokenizes to `[3]`.
- Both token IDs address valid lookup rows.
- `TestLiteRTEmbeddingFixtureUsesTokensWithinLookupTable` protects this fixture-specific contract.

### Native build and retained artifact

- The source contract check passed against the pinned commit.
- The overlay SHA-256 is `ee1df70bed28a68f8edf22d2e97f3972dd9dfaab7a0dccd8e5422e31a7fff418`.
- The exact build completed 4,860 actions in 557.922 seconds.
- The build used the macOS 12.0 deployment target.
- The retained artifact is `$HOME/Library/Caches/g0litellama-wu02/artifact-fixture`.
- `bin/g0litellama-litert-embedding` is 8,663,474 bytes.
- Its SHA-256 is `56cb2e92644d226684b17a02c880c6de6d380a76d642920dea4dd1909d5f4632`.
- `bin/litert-embedding-engine` is 14,641,064 bytes.
- Its SHA-256 is `d9ac7d24f0432cb507319207b641dc3e9b182c03b831d88ed88b9411fcbc8f1a`.
- `PROVENANCE.json` has SHA-256 `f8fa332fe9627f9a2258b090dc8f16f156beea735cc73e86df921f952ab40838`.
- `THIRD_PARTY_NOTICES.txt` is 15,395,596 bytes.
- Its SHA-256 is `5085e419123453ccd2ea516c88ab21fcf7f151377f6dc9c0669a079f7c116c22`.
- The copied LiteRT-LM license has SHA-256 `c71d239df91726fc519c6eb72d318ec65820627232b2f796219e87dcf35d0ab4`.
- The artifact validator passed its manifest, checksums, modes, closure, license, and deployment-target checks.
- This evidence reused the retained artifact and did not repeat the 4,860-action build.

### Provenance version discrepancy

- The artifact records the Bazelisk binary path and correct SHA-256.
- Its `PROVENANCE.json` incorrectly records `bazel 9.2.0`.
- The capture step invokes Bazelisk from the g0liteLLaMa repository before entering the pinned source checkout.
- Bazelisk therefore selected its unpinned default while recording the version.
- The native build itself enters the pinned source checkout before invoking Bazelisk.
- The build therefore selected Bazel `7.6.1` from the upstream `.bazelversion` file.
- The retained artifact was not rebuilt because this work unit forbids repeating the completed native build.
- Future publication requires a provenance capture repair and a new artifact build.

### Physical native execution

- Normalized single input `a` returned one vector with dimension 768.
- Every value was finite.
- Its L2 norm was `1.00000014`.
- Token usage was one prompt token.
- Normalized batch inputs `a` and `the` returned two 768-dimensional vectors.
- Every batch value was finite.
- Their L2 norms were `1.00000014` and `0.99999977`.
- Batch usage was two prompt tokens.
- Unnormalized input `a` returned one finite 768-dimensional vector.
- Its L2 norm was `19417.10239843`.
- This proves `EmbeddingEngine` applies L2 normalization only when requested.
- Missing request IDs or empty inputs returned `invalid_request_error`.
- The native error message was `id and non-empty inputs are required`.

### Physical HTTP bridge execution

- `GET /v1/models` returned HTTP 200 and model `fixture-embedding`.
- A single embedding request returned HTTP 200 and one 768-dimensional vector.
- Single usage reported one prompt token and one total token.
- A batch request returned HTTP 200 and two 768-dimensional vectors.
- Batch usage reported two prompt tokens and two total tokens.
- Empty input returned HTTP 400 with parameter `input`.
- A wrong model returned HTTP 400 with parameter `model`.
- Eight concurrent HTTP requests all returned HTTP 200 and 768-dimensional vectors.
- `Process.mu` serializes native requests and remains a documented throughput ceiling.
- The first bridge stopped with exit status zero.
- A restarted bridge returned HTTP 200 and a 768-dimensional vector.
- The listener port closed after final shutdown.
- A missing model exited status one with `embedding engine unavailable: NOT_FOUND`.
- The missing-model path did not fall back to another model or runtime.

### Backend and loader-path evidence

- CPU inference passed without an accelerator loader path.
- GPU initialization failed without an explicit accelerator-library path.
- The native response reported `ready: false` and `initialization_error`.
- The decisive message was `GPU accelerator could not be loaded and registered`.
- This failure proves that the artifact does not silently fall back to CPU.
- The artifact does not package accelerator libraries.
- GPU inference passed with the pinned upstream `prebuilt/macos_arm64` directory in `DYLD_LIBRARY_PATH`.
- Logs registered `GPU WebGPU` and created a WebGPU environment.
- The GPU vector had dimension 768 and L2 norm `0.99999997`.
- Upstream keeps the token lookup on CPU and delegates the text encoder through WebGPU.
- Publication requires a supported accelerator-library packaging or discovery contract.

### Production model and exporter boundary

- LiteRT-LM releases through `v0.16.0` publish no production embedding graph pair for `EmbeddingEngine`.
- `https://huggingface.co/google/embeddinggemma-300m` resolves to revision `57c266a740f537b4dc058e1b0cda161fd15afa75`.
- Its metadata declares the `gemma` license and manual gating.
- Its `model.safetensors` is 1,211,486,072 bytes.
- `https://huggingface.co/litert-community/embeddinggemma-300m` resolves to revision `870cbe05ef460385363c6b574c851ae5d8989ce3`.
- Its metadata declares the `gemma` license and gating.
- Its sequence-256 graph is 179,131,736 bytes.
- That graph's SHA-256 is `37115ef7bff76cd37dd86abe503ff511b1032bf85fc624a85c49c84899e92bc5`.
- Its SentencePiece model is 4,683,319 bytes.
- The tokenizer SHA-256 is `d6daa52d93d7aad10e8388bd526c4e501d914b47177398d1d9621f1fe48438c7`.
- The unauthenticated model resolver returned HTTP 401 with `X-Error-Code: GatedRepo`.
- Hugging Face and Kaggle authentication material was absent.
- No authentication, model-term acceptance, or gated download occurred.
- Kaggle advertises the model at `https://www.kaggle.com/models/google/embeddinggemma`.
- The unauthenticated Kaggle API path returned HTTP 404.

### Official exporter contract and failure

- The official exporter loads the Hugging Face checkpoint and accepts token IDs plus an attention mask.
- The authored model includes its token embedding table.
- The model performs mean pooling, two dense projections, and final L2 normalization.
- The exporter writes one standalone file named `<prefix>_<quantization>.tflite`.
- The exporter calls `edge_model.export(output_path)` directly.
- It never creates `TF_LITE_EMBEDDER` or `TF_LITE_TEXT_ENCODER` sections.
- The generic LiteRT-LM packager labels one graph as `PREFILL_DECODE`.
- That packager also cannot create the separate embedding graph pair.
- Model access and missing two-graph export capability are independent blockers.

The pinned exporter command was:

```bash
$HOME/Library/Caches/g0litellama-wu02/tools/litert-torch-venv/bin/python \
  -m litert_torch.generative.examples.embedding_gemma.convert_to_tflite \
  --checkpoint_path=$HOME/Library/Caches/g0litellama-wu02/embeddinggemma-checkpoint \
  --output_path=$HOME/Library/Caches/g0litellama-wu02/embeddinggemma-export \
  --output_name_prefix=embeddinggemma_seq256 \
  --prefill_seq_lens=256 \
  --quantize=fp16
```

- The first run failed because TensorFlow was absent.
- The pinned checkout declares `tf-nightly` in `dev-requirements.txt`.
- The task-local environment then installed `tf-nightly==2.22.0.dev20260809`.
- The unchanged exporter next exited status 134 before loading the checkpoint.
- The decisive error was `Option 'info-output-file' registered more than once`.
- LLVM then reported `inconsistency in registered CommandLine options`.
- A minimal probe reproduced the abort after importing `litert_converter.mlir` and then TensorFlow.
- No TFLite or LiteRT-LM output was generated.

### llama.cpp comparison limit

- The production default remains Qwen3 Embedding IQ4 through llama.cpp.
- That path uses a production 1024-dimensional Qwen3 embedding model.
- Benchmark documents use the prefix `title: none | text: `.
- Benchmark queries use the prefix `task: search result | query: `.
- The official LiteRT fixture is generic, 768-dimensional, and mean-pooled.
- It is not semantically equivalent to the Qwen3 production path.
- Numerical path comparison is invalid until both paths use the same model and pooling contract.

### Final embedding disposition

- Native fixture correctness is satisfied on CPU and WebGPU-backed GPU execution.
- The OpenAI-compatible HTTP bridge is satisfied for fixture-only testing.
- The retained WU-02 artifact remains non-publishable and distinct because its provenance is incomplete.
- WU-09 produced three validated fixture archives that are ready but unpublished.
- Production embedding remains blocked by model access and the absent two-graph exporter capability.
- No API behavior changed during this repair.

## 2026-08-21 WU-09 native artifact handoff

### Shared package contract

- Every archive packages the LiteRT-LM license and complete generated notices.
- Every archive packages `SHA256SUMS`, `PROVENANCE.json`, the wrapper, the engine, and exact accelerator libraries.
- Every native build used Bazel 7.6.1 from the pinned LiteRT-LM workspace.
- No upload or publication occurred.
- Publication destination and authority remain open.
- Every release URL remains empty.
- The WU-02 retained fixture artifact remains separate and non-publishable.

### macOS arm64

- Archive: `$HOME/Library/Caches/g0litellama-wu09/g0litellama-litert-embedding-darwin-arm64.tar.gz`.
- Size: `36,004,137` bytes.
- Archive SHA-256: `719513b95cab1938d712fb75f2c4a2336e3495ca1ae33cdc4196761219a3c259`.
- `PROVENANCE.json` SHA-256: `5dfa45dc56ce064cbcc992e9e5e5f6ee5313e7befee12f5fd1eb1a393b10c6fa`.
- `THIRD_PARTY_NOTICES.txt` SHA-256: `fe0eb56eacd0011f7b4f6b305a38f6d55f385b88cfbdc40d78a760fc85151ceb`.
- Configured closure SHA-256: `7d20f09ede66d9201c5d7c95b4de774fffb45c7854959005da91b47e3e7da139`.
- Physical GPU inference returned one finite 768-dimensional vector.
- Final metadata refresh did not repeat the build.
- Payload binaries and libraries remained unchanged during the refresh.

### Linux arm64

- Archive: `$HOME/Library/Caches/g0litellama-wu09/g0litellama-litert-embedding-linux-arm64.tar.gz`.
- Size: `12,258,650` bytes.
- Archive SHA-256: `15ef6a19f0a11f7fdc95ebd6e181550f613563916398218bc5906fa66ba62bb2`.
- `PROVENANCE.json` SHA-256: `78b9976f1750b271e5fac19460f6c90a95d97cc901db9c1acba30f630f92a1b5`.
- `THIRD_PARTY_NOTICES.txt` SHA-256: `3999dd115779f88ea2f9913e7d35cb80dfa0a6f238e28ab20842c27c709da695`.
- Configured closure SHA-256: `0b9f2cbc922940e838ed92c8fb369d1b6cb4f03787d426e690bf3555c0e6a11f`.
- Native CPU HTTP inference returned two finite 768-dimensional vectors.
- Final native `cquery` contained `14,508` labels.
- Payload files remained unchanged during the metadata refresh.

### Windows amd64

- Archive: `$HOME/Library/Caches/g0litellama-wu09/g0litellama-litert-embedding-windows-amd64.zip`.
- Size: `33,125,404` bytes.
- Archive SHA-256: `01bc11ce1c27696a6119954a5a3e251aa40256698be319635c2d56212891aabf`.
- `PROVENANCE.json` SHA-256: `fa10a07e330630403bdd17ecbe471c90c6d340aa6e70365a3cd1145cae20ce27`.
- `THIRD_PARTY_NOTICES.txt` SHA-256: `2103bbeeab1cc49d4f178b78be15d7302325e8ceed3ac26b5b420033bcc4e300`.
- Configured closure SHA-256: `94bef1d664a0e67ff49ba97051ec0f843363808339cb8a5bdf497c1526dcddec`.
- Native build and artifact verification passed.
- Both executables and all five accelerator DLLs are PE `0x8664`.
- Native CPU HTTP inference returned two finite 768-dimensional vectors.
- The caller `PATH` omitted the artifact library directory.
- The bridge prepended that directory to the child `PATH` automatically.
- The Windows VM has an ARM64 host and validated the x64 artifact.

## Production embedding architecture decision

### Route 1: Obtain an upstream two-graph artifact

- Graph contract: the bundle must contain compatible `TF_LITE_EMBEDDER` and `TF_LITE_TEXT_ENCODER` sections plus tokenizer metadata.
- License: the model license must authorize the intended use and distribution.
- Provenance: pin the LiteRT-LM source release, commit, model revision, artifact URL, and SHA-256.
- Runtime behavior: the existing `EmbeddingEngine` bridge can consume this contract without an architecture change.
- Maintenance cost: low because upstream owns the graph split and compatibility.
- Disposition: reject now because LiteRT-LM releases through `v0.16.0` publish no compatible production pair.

### Route 2: Build an authorized two-graph artifact

- Graph contract: export the same two sections and tokenizer metadata from one authorized production model revision.
- License: require explicit authorization before accepting model terms, using credentials, or distributing the result.
- Provenance: record every source, model, exporter, toolchain, platform, and output digest.
- Runtime behavior: the existing bridge remains usable after native and HTTP production validation.
- Maintenance cost: high because this project would own the exporter, graph split, packaging, and compatibility.
- Disposition: reject now because access is gated and the official exporter produces one standalone graph.

### Route 3: Support the official standalone graph

- Graph contract: consume the exported standalone TFLite graph and its tokenizer instead of the `EmbeddingEngine` pair.
- License: require the same explicit model authorization and distribution review.
- Provenance: pin the model revision, exporter source, standalone graph, tokenizer, platform artifacts, and digests.
- Runtime behavior: this requires a new native execution path because `EmbeddingEngine` cannot load the standalone graph.
- Maintenance cost: high because this project would own a second embedding runtime architecture.
- Disposition: defer unless separate implementation authority approves the architecture change.

### Route 4: Keep production LiteRT embeddings unavailable

- Graph contract: load no production graph; keep the existing two-graph artifact fixture-only.
- License: accept no new model terms and claim no distributable production model artifact.
- Provenance: retain the pinned fixture evidence and the recorded upstream production blockers without conflating them.
- Runtime behavior: keep LiteRT production embedding unavailable and leave llama.cpp as the production default.
- Maintenance cost: low because the current catalog, bridge, and API behavior remain unchanged.
- Disposition: **selected as the explicit unsupported-upstream disposition**.

### Revisit gate

Revisit the selected disposition only when one candidate provides all of this evidence:

- A pinned LiteRT-LM source release and commit that consume the candidate artifact.
- A pinned compatible artifact with both `TF_LITE_EMBEDDER` and `TF_LITE_TEXT_ENCODER` sections.
- Tokenizer metadata bound to the same model revision and graph contract.
- Recorded authorization for the model and its license.
- An immutable artifact URL and SHA-256 for each supported platform.
- Validated `PROVENANCE.json`, `THIRD_PARTY_NOTICES.txt`, and complete `SHA256SUMS` files.
- Native and HTTP real-production inference receipts from the same artifact and model revision.

Fixture receipts, one standalone graph, or partial packaging evidence do not satisfy this gate. WU-04 through WU-11 remain separate inbox work. This decision changes no API behavior.

## Dedicated LiteRT reranking disposition

- LiteRT-LM 0.15 exposes no `/v1/rerank` endpoint.
- Managed dedicated LiteRT rerankers remain rejected by the supervisor.
- The rejection directs callers to the selected main-runner adapter.
- Main-model reranking must preserve the complete order across a runner restart.
- Named unavailable or incompatible runners return typed errors without fallback.
- Arbitrary externally managed reranking runners remain outside this work unit.
- This disposition changes no API or OpenAPI behavior.

The real-runtime receipt now records the runtime, executable, model ID, model
path, backend, exact rerank request, exact response, PID, command, state, and
health. The managed LiteRT main-model combination also restarts the runner,
requires a new PID, repeats reranking, rejects any complete-order change, and
records the post-restart evidence.
A fresh physical gate must produce this receipt before WU-04 physical
acceptance can complete. Historical receipts do not satisfy the new contract.

## 2026-08-22 WU-11 final requirement audit

This section is an immutable 2026-08-22 audit snapshot. The later `[P12]`
receipt supersedes only its default-cache disposition.

### Candidate and evidence basis

- WU-10 ran against HEAD `8e36da9a4ecf01f5cc99997d07dbb7fd5da3ae7d` plus one two-file implementation diff.
- The diff SHA-256 was `0bfad58182ebfdd3a8a07c29f355ef7a6b882c91c749dab97c7bd1fcc6d94b23`.
- Commit `b4c4d065771b32ddeed1337feaabd799259e4df5` later materialized that implementation diff unchanged.
- The commit is provenance only. This audit does not claim that WU-10 ran against `b4c4d065771b32ddeed1337feaabd799259e4df5`.

The inventory uses these evidence keys:

- `[G]`: WU-10 archived spec, `Gate Evidence`, records the candidate, commands, results, fingerprints, and cleanup.
- `[R]`: WU-10 `Verification` attempt 2 exited zero, ran every physical combination, and skipped none.
- `[P03]`: `[G]` plus this log's `Production embedding architecture decision` and `Revisit gate`.
- `[P04]`: `[R]` plus this log's `Dedicated LiteRT reranking disposition` and `e2e/runtime_backend.go`.
- `[P05]`: `[R]` plus this log's `Explicit disk cache path contract` and `e2e/runtime_backend.go`.
- `[P06]`: `[R]` plus this log's `WU-06 backend and option acceptance` and request-option evidence.
- `[P07]`: `[G]` plus this log's `WU-07 performance and GPU warning evidence`.
- `[P08]`: `[R]` plus this log's `WU-08 modality acceptance` and the server modality tests.
- `[P09]`: `[G]` plus this log's `WU-09 native artifact handoff` and native platform receipts.
- `[P10]`: `[G]` plus WU-10 `Verification`, `Physical Evidence Fingerprints`, and `Evidence And Cleanup`.

Every `Proven` row cites WU-10 runnable evidence through its `[Pxx]` key.

### WU-03 production embedding architecture

| Requirement | Disposition | Evidence, blocker, and next action |
| --- | --- | --- |
| R1: compare all four production routes | Proven | `[P03]`; Routes 1 through 4 record separate outcomes. |
| R2: record each route's contract and costs | Proven | `[P03]`; every route records contract, license, provenance, runtime, and maintenance. |
| R3: protect gated model access | Proven | `[P03]`; Routes 2 through 4 require authority and use no credentials. |
| R4: stop before a standalone-graph architecture change | Proven | `[P03]`; Route 3 defers pending separate implementation authority. |
| R5: record the blocker and revisit condition | Proven | `[P03]`; Route 1 and `Revisit gate` give measurable conditions. |
| R6: keep fixture inference outside production acceptance | Proven | `[P03]`; the selected route and revisit gate reject fixture receipts. |
| Outcome: production LiteRT embedding | Unsupported upstream | Blocker: LiteRT-LM through `v0.16.0` publishes no production `TF_LITE_EMBEDDER` and `TF_LITE_TEXT_ENCODER` pair. Next: revisit only when one pinned, licensed pair satisfies the recorded gate. |

### WU-04 dedicated reranking

| Requirement | Disposition | Evidence, blocker, and next action |
| --- | --- | --- |
| R1: return a complete deterministic main-model ranking | Proven | `[P04]`; the physical receipt repeats the ranking after a changed-PID restart. |
| R2: route a dedicated managed LiteRT reranker | Unsupported upstream | Blocker: LiteRT-LM `v0.15.0` exposes no `/v1/rerank` endpoint. Next: retest a pinned release that provides the endpoint and a compatible model. |
| R3: reject unavailable rerankers without fallback | Proven | `[P04]`; the supervisor rejects managed dedicated rerankers with a typed error. |
| R4: preserve prompt-like document boundaries | Proven | `[P04]`; the runnable rerank tests preserve each document as data. |
| R5: reject invalid and oversized input | Proven | `[P04]`; the runnable server rerank bounds tests pass under `[G]`. |
| R6: record complete physical process evidence | Proven | `[P04]`; the receipt records runtime, model, backend, request, response, PID, command, state, and health. |

### WU-05 context and cache

| Requirement | Disposition | Evidence, blocker, and next action |
| --- | --- | --- |
| R1: pass an exact 16,384-token context | Proven | `[P05]`; the physical receipt records exact `16,384`. |
| R2: create disk-cache data at the effective path | Proven | `[P05]`; the custom `0700` path gained a non-empty cache file. |
| R3: reuse disk cache after restart | Proven | `[P05]`; a changed-PID restart retained and expanded the cache file. |
| R4: use a clean absolute custom cache path | Proven | `[P05]`; configuration and receipt paths remained identical. |
| R5: leave external runtime cache behavior unpatched | Proven | `[P05]`; the managed transaction excludes external runtimes. |
| R6: allow CPU memory cache when supported | Proven | `[P05]`; validation and runnable tests retain the CPU-only upstream contract. |
| R7: reject GPU and NPU memory cache before launch | Proven | `[P05]`; shared planning and supervisor validation reject both. |
| R8: return a typed cache error without fallback | Proven | `[P05]`; the validation backstop covers create, update, restore, and launch. |
| AC3: prove the default disk-cache path physically | Unverified | Blocker: physical evidence covers only a custom `cachePath`. Next: omit `cachePath`, then prove default-path creation and changed-PID reuse. |

### WU-06 backend and request options

| Requirement | Disposition | Evidence, blocker, and next action |
| --- | --- | --- |
| R1: launch CPU without fallback | Proven | `[P06]`; the CPU receipt records backend `cpu`. |
| R2: launch GPU without fallback | Proven | `[P06]`; the GPU receipt and `G0LITELLAMA_PROBE_OK` prove GPU execution. |
| R3: report NPU unavailability without fallback | Platform unavailable | Blocker: this macOS host has no Windows Intel OpenVINO NPU. Next: run native evidence on Windows x64 with Intel OpenVINO NPU hardware. |
| R4: pass the exact CPU thread count | Proven | `[P06]`; the receipt records `cpu_thread_count=6` before and after restart. |
| R5: preserve sampling options | Proven | `[P06]`; persisted settings, launch plans, configuration, and physical requests agree. |
| R6: preserve explicit thinking state | Proven | `[P06]`; explicit-on returned 125 reasoning tokens, while default and off returned zero. |
| R7: enforce JSON object output | Proven | `[P06]`; physical output passed the exact shape check. |
| R8: enforce JSON Schema output | Proven | `[P06]`; physical output passed the supplied schema check. |
| R9: preserve the tool contract | Proven | `[P06]`; the physical request-option evidence includes required tools. |
| R10: preserve image input | Proven | `[P06]`; the physical request-option evidence includes image input. |
| R11: reject unsupported options without fallback | Proven | `[P06]`; typed validation and backend receipts show no silent fallback. |

### WU-07 performance and warning classification

| Requirement | Disposition | Evidence, blocker, and next action |
| --- | --- | --- |
| R1: record host, runtime, model, configuration, and revision | Proven | `[P07]`; `Candidate method` records every required identifier and hash. |
| R2: compare cold and warm runs with one contract | Proven | `[P07]`; both use the same model and 256/128 request. |
| R3: distinguish cache creation from reuse | Proven | `[P07]`; cold and warm results record separate cache and timing effects. |
| R4: record long-context input and output lengths | Proven | `[P07]`; the GPU long-context case records 8,192/128. |
| R5: classify the ring-buffer warning | Proven | `[P07]`; the warning is an upstream, nonfatal, unavailable optimization. |
| R6: avoid an invented pass threshold | Proven | `[P07]`; the log reports measured values without adding an acceptance threshold. |

### WU-08 modality acceptance

| Requirement | Disposition | Evidence, blocker, and next action |
| --- | --- | --- |
| R1: process valid audio | Unsupported upstream | Blocker: Gemma 4 E2B on LiteRT-LM `v0.15.0` reports that it cannot process audio. Next: pin an audio-capable upstream model contract and rerun physical audio evidence. |
| R2: reject malformed audio with a bounded typed error | Proven | `[P08]`; malformed base64 has a runnable disposition. |
| R3: reject oversized audio before unbounded buffering | Proven | `[P08]`; oversized audio has a runnable bounded disposition. |
| R4: preserve mixed text and audio ordering | Proven | `[P08]`; mixed ordering has a runnable disposition. |
| R5: terminate timeout and cancellation cleanly | Proven | `[P08]`; HTTP timeout and WebSocket cancellation have runnable dispositions. |
| R6: preserve valid image input | Proven | `[P08]`; CPU and GPU receipts describe the supplied white PNG. |
| R7: report unsupported modalities without fallback | Proven | `[P08]`; both audio responses report the upstream limit explicitly. |
| R8: record the actual modality backends | Proven | `[P08]`; receipts record main, vision, and audio backends. |

### WU-09 artifact provenance and platforms

| Requirement | Disposition | Evidence, blocker, and next action |
| --- | --- | --- |
| R1: record the pinned Bazel version | Proven | `[P09]`; every new native archive records Bazel `7.6.1`. |
| R2: bind every macOS artifact input and output | Proven | `[P09]`; the macOS receipt records archive, provenance, notices, closure, and inference hashes. |
| R3: package or discover accelerator libraries | Proven | `[P09]`; archives contain exact libraries and Windows prepends its private library path. |
| R4: validate Linux and Windows natively | Proven | `[P09]`; Linux arm64 and Windows amd64 receipts record native HTTP inference. |
| R5: include licenses and complete notices | Proven | `[P09]`; every archive contains the LiteRT-LM license and generated notices. |
| R6: publish immutable URLs only with authority | Proven | `[P09]`; no authority existed, no upload occurred, and all URLs remain empty. |
| R7: stop and report the publication handoff | Proven | `[P09]`; the log preserves archive paths, sizes, hashes, and the open authority boundary. |
| R8: never publish the defective retained fixture | Proven | `[P09]`; the WU-02 fixture remains separate and non-publishable. |
| Fixture provenance | Project defect | Owner: WU-09 native artifact provenance. Path: `$HOME/Library/Caches/g0litellama-wu02/artifact-fixture/PROVENANCE.json`. Blocker: it records Bazel `9.2.0`; the build used `7.6.1`. Next: rebuild and revalidate the retained fixture before publication. |

### WU-10 final broad gate

| Requirement | Disposition | Evidence, blocker, and next action |
| --- | --- | --- |
| R1: record the exact revision and worktree | Proven | `[P10]`; the candidate and two-file diff fingerprint are exact. |
| R2: require configured physical combinations | Proven | `[P10]`; attempt 2 ran every configured combination. |
| R3: reject skipped combinations as acceptance | Proven | `[P10]`; attempt 2 recorded zero skipped combinations. |
| R4: preserve the first decisive failure | Proven | `[P10]`; the expired-evidence failure and retry log remain preserved. |
| R5: keep generated artifacts outside Git | Proven | `[P10]`; evidence paths are external and repository cleanup passed. |
| R6: run every command against one candidate | Proven | `[P10]`; all command receipts bind the recorded candidate snapshot. |

### Boundary, document alignment, and goal

- WU-02 and WU-09 embedding artifacts prove fixture behavior only. They do not prove production LiteRT embedding.
- Runtime aliases, installation success, and skipped checks are not physical readiness evidence.
- README keeps LiteRT production embedding unavailable and llama.cpp as the production embedding default.
- WU-04 and WU-08 changed no API behavior. API and OpenAPI therefore require no WU-11 edits.
- WU-10 OpenAPI validation passed at the recorded candidate snapshot.
- The LiteRT goal remains open because the default disk-cache physical behavior is `Unverified`.

## 2026-08-23 WU-12 project-controlled gap closure

### WU-02 retirement inventory

- The retained fixture path was `$HOME/Library/Caches/g0litellama-wu02/artifact-fixture` before retirement.
- Its `SHA256SUMS` SHA-256 was `de18a3dfa7f53367abadd1dba2f063f48866b093428388104722c3d218db2fb4`.
- Its `PROVENANCE.json` SHA-256 was `f8fa332fe9627f9a2258b090dc8f16f156beea735cc73e86df921f952ab40838`.
- The retained provenance incorrectly named Bazel `9.2.0`; the 4,860-action build used Bazel `7.6.1`.
- WU-09 supplied replacement fixture archives with corrected Bazel `7.6.1` provenance.
- The macOS archive SHA-256 is `719513b95cab1938d712fb75f2c4a2336e3495ca1ae33cdc4196761219a3c259`.
- The Linux arm64 archive SHA-256 is `15ef6a19f0a11f7fdc95ebd6e181550f613563916398218bc5906fa66ba62bb2`.
- The Windows amd64 archive SHA-256 is `01bc11ce1c27696a6119954a5a3e251aa40256698be319635c2d56212891aabf`.
- These archives remain unpublished fixture evidence and do not establish production embedding acceptance.
- The stale fixture was quarantined at `$HOME/.Trash/g0litellama-wu02-artifact-fixture-20260823T013256Z`.
- The original fixture path is absent, and the quarantine copy retains both recorded hashes.
- Restore it by moving that exact Trash directory back to the recorded retained path.

### Default managed disk cache implementation

- Managed disk cache requests without `cachePath` now derive `<model-directory>/.g0litellama-cache` before validation.
- Explicit clean absolute `cachePath` values remain unchanged.
- The supervisor creates missing cache components with mode `0700`.
- The supervisor rejects symlink components and secures an existing final cache directory to mode `0700`.
- Focused tests preserve the cache through a changed-PID restart and registry restore.
- Runner close removes the private configuration and retains cache files.
- The real-runtime harness now omits `cachePath` and uses a test-owned model-adjacent cache directory.
- Receipts record the managed runtime candidate and generation.
- Physical default-cache acceptance remained pending at the implementation archive.
- The 2026-08-27 physical receipt below closes that acceptance gap.

### Windows NPU implementation readiness

- Launch planning returns `launch.ErrLiteRTNPUUnavailable` within `launch.ErrInvalid` without authoritative NPU evidence.
- Authoritative NPU readiness preserves `npu` for the main, vision, and audio settings.
- Generated LiteRT configuration therefore cannot omit an attachment backend and silently select CPU.
- Direct managed NPU creation is unavailable outside Windows amd64.
- The physical E2E path uses the application supervisor and HTTP API when an authoritative NPU combination exists.
- The NPU evidence probe adds `--verbose` to expose supported LiteRT dispatch `INFO` logs.
- LiteRT-LM v0.15.0 commit `2117fc4314670e00047bc8469783f02a68c33f0c` exposes no NPU debug switch through its Python CLI or public C engine API.
- Pinned LiteRT commit `3cb830ad9c94f9922f0a88dd431b005413628919` logs `INFO: [invocation_context.cc:<line>] Using Intel OpenVINO device: NPU` after dispatch validates the selected device.
- Runtime proof binds that dispatch log to the same receipt's present Windows PCI `VEN_8086` identity.
- The exact sentinel then proves the selected OpenVINO invocation completed without CPU or XNNPACK fallback.
- Its receipt requires NPU main, vision, and audio backends, changed PIDs, responses, retained cache, and cleanup.
- Physical Windows Intel OpenVINO NPU acceptance remains assigned to WU-13.
- WU-12 makes no physical NPU support claim.

### Contract assessment

- Existing HTTP errors and API schemas are unchanged.
- `API.md` and OpenAPI need no WU-12 edits.

### 2026-08-27 physical default-cache acceptance

#### Candidate and provenance

- `[P12]` used clean `main` commit `14920833389099b0886452dcdfe854d4e3f02d16`.
- The acceptance binary reported that commit and had SHA-256 `aedbde17154dac0c6d294ea3771f5fc4255946071c108bc30ca5bfdb8cc9db1f`.
- The binary ran from `/tmp/g0litellama-wu12.fUr9Dp/g0litellama`; final cleanup removed that path.
- Selected candidate `litert-macos-arm64` used generation `.generations/litert-macos-arm64/generation-3598837983`.
- The selected runtime was LiteRT-LM `0.15.0` with executable SHA-256 `0f0e4efd540f96ff99f8cc5c27dc942d073da96d1b3703d6175682341c561005`.
- The managed generation receipt SHA-256 was `2f0e4a4125375d91a9bdd215610adb817424ba6903f0cba5ad888a45e54a6926`.
- The compatibility receipt SHA-256 was `214ed959e408173d99da320c2c87ac8a0c83e88074666b724ebd7338ca678f1f`.
- Patched engine `tool/litert-lm/lib/python3.13/site-packages/litert_lm/engine.py` had SHA-256 `5aa7866ae22f0bec226a12ec3d64d7a58bfc2486a2120826f616b0c2014893dd`.
- Catalog model `gemma4-litert` resolved to `$HOME/Models/litert/main/gemma-4-E2B-it.litertlm`.
- The model SHA-256 was `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c`.
- Registry link `$HOME/.litert-lm/models/gemma4-litert/model.litertlm` targeted that exact canonical model.
- A fresh managed GPU probe returned `G0LITELLAMA_PROBE_OK` at `2026-08-27T18:38:54Z`.

#### Evidence method

- `[P12]` was a direct application/API managed-runner check against an isolated database copy.
- `[P12]` did not use `scripts/runtime-backend-e2e.sh` or its temporary hard-linked model root.
- The application started with this exact command:

```text
G0LITELLAMA_DB_PATH=/tmp/g0litellama-wu12.fUr9Dp/g0litellama.db RUNTIME_BACKEND_CONFIG=/tmp/g0litellama-wu12.fUr9Dp/backends.json /tmp/g0litellama-wu12.fUr9Dp/g0litellama -addr 127.0.0.1:19379 -launch-runtime=false --headless
```

- `POST /g0litellama/v1/backend-probes` completed task `3189a3424012810b80042e5a4f8aedbc`.
- `POST /g0litellama/v1/launch/plans` returned plan `TpFDhrn1REdJjhQBk3xqAfyO_8vJPUBhDFz2NkOjWGs`.
- The plan used `runtime=litert`, `backend=gpu`, `role=main`, and `modelId=gemma4-litert`.
- It used `offloadMode=fit-to-memory`, `cache=disk`, `max-num-tokens=16384`, and `verbose=on`.
- Its `customArgs` and `removedDefaults` were empty, and automatic port selection was enabled.
- `POST /g0litellama/v1/launches` invoked the application's combined create-and-start path.
- That operation completed task `1eaa5191f5ced31082ff98a327334550` for runner `LR-M-1`.
- `POST /g0litellama/v1/runners/LR-M-1/chat/completions` produced the initial response.
- `POST /g0litellama/v1/runners/LR-M-1/restart` produced the changed-PID restart.
- A second `POST /g0litellama/v1/runners/LR-M-1/chat/completions` produced the reuse response.
- `POST /g0litellama/v1/runners/LR-M-1/close` removed the runner and private configuration.
- No raw command transcript remains. This `[P12]` section is the retained durable receipt.

#### Managed cache receipt

- The launch selection requested LiteRT GPU, model `gemma4-litert`, disk cache, and `16,384` tokens.
- The selection omitted `cachePath`; the accepted plan reported no warnings or blockers.
- The plan derived `$HOME/Models/litert/main/.g0litellama-cache`.
- A pre-start `lstat` confirmed that the derived cache path did not exist.
- Private config `$HOME/.g0liteLLaMa/runtime/runners/4f0a85bfe8798fbdc79afd7f9ff09938/config.json` had mode `0600`.
- Its model entry recorded `backend=gpu`, `cache=disk`, the derived `cache_dir`, and `max_num_tokens=16384`.
- The plan used this exact supervisor-owned command:

```text
$HOME/.g0liteLLaMa/litert-runtimes/.generations/litert-macos-arm64/generation-3598837983/tool/litert-lm/bin/litert-lm serve --host 127.0.0.1 --port 9482 --config $HOME/.g0liteLLaMa/runtime/runners/4f0a85bfe8798fbdc79afd7f9ff09938/config.json --verbose
```

- Initial PID `17896` returned HTTP `200` with exact content `WU12_CACHE_OK`.
- The new cache directory had mode `0700` and six non-empty runtime files.
- The initial program cache measured `14,830,376` bytes.
- Restart PID `18074` returned HTTP `200` with exact content `WU12_CACHE_RESTART_OK`.
- The same program cache grew to `29,641,512` bytes after restart.
- Restart logs loaded serialized WebGPU and XNNPACK cache data from the same directory.
- LiteRT selected Apple M2 Pro through Metal after restart.
- `LITERT_WEBGPU` delegated `2068/2068` decode, both `1107/1107` prefill graphs, and `2243/2243` verify nodes.
- No skip, typed-unavailable substitute, fixture, or main-model CPU fallback counted toward acceptance.
- Runner close removed PID `18074`, port `9482`, and the private configuration.
- The retained cache remained mode `0700` with six files totaling `1,129,468,216` bytes.
- The retained final manifest was:
  - `model.litertlm_1781908101_2588147712.audio_adapter.xnnpack_cache`: `9,443,576` bytes.
  - `model.litertlm_1781908101_2588147712.static_audio_encoder.xnnpack_cache`: `91,462,280` bytes.
  - `model.litertlm_1781908101_2588147712.vision_adapter.xnnpack_cache`: `4,724,984` bytes.
  - `model.litertlm_1781908101_2588147712.vision_encoder.xnnpack_cache`: `217,562,184` bytes.
  - `model.litertlm_1781908101_2588147712_mldrift_program_cache.bin`: `29,641,512` bytes.
  - `model.litertlm_1781908101_2588147712_mldrift_weight_cache.bin`: `776,633,680` bytes.
- Auxiliary cache filenames do not establish audio, image, or modality acceptance.
- Final cleanup stopped the acceptance application, cleared port `19379`, and removed its isolated temporary state.
- The canonical cache is deliberately retained as the physical acceptance artifact.
- Final cleanup changed neither the live application DB nor its backend evidence file.

#### Disposition

- WU-12 default managed disk-cache acceptance is **Proven** by `[P12]`.
- WU-12 is **accepted** at candidate commit `14920833389099b0886452dcdfe854d4e3f02d16`.
- The WU-05 `Unverified` row in the historical WU-11 audit remains a chronological record superseded by `[P12]`.
- The historical WU-12 pending statement remains a chronological record superseded by `[P12]`.
- WU-13 remains in the inbox and unactivated until its external prerequisites exist.
