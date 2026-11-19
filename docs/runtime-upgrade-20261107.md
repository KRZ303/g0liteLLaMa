# Managed runtime maintenance receipt

Date: November 7, 2026, Europe/Warsaw.

## Decisions

- Advance LiteRT-LM CLI, API, and builder together to 0.19.1.
- Bind the six unchanged upstream modules to revision `7a03724cece417f1724c923b3d527b4319730841`.
- Advance llama.cpp to b12110 because stable v0.9.0 references that build.
- Preserve all 30 existing archive and companion asset names.
- Select Python 3.14.10 through the existing uv invocation.
- Retain Core LiteRT 2.2.0 and SentencePiece 0.2.2 pending the exact legacy model and tokenizer.

## Python selection evidence

Fresh uv 0.13.7 selected Python 3.15.2 without an existing managed interpreter.
Resolution failed because ai-edge-litert 2.2.0 has no cp315 wheel.
The supported installation selected Python 3.14.10.

```bash
UV_TOOL_DIR=/tmp/g0-maintenance-runtime-20261107/fresh-default/tool UV_TOOL_BIN_DIR=/tmp/g0-maintenance-runtime-20261107/fresh-default/bin UV_PYTHON_INSTALL_DIR=/tmp/g0-maintenance-runtime-20261107/fresh-default/python UV_PYTHON_PREFERENCE=only-managed uv tool install --force --with litert-lm-api==0.19.1 --with litert-lm-builder==0.19.1 --with ai-edge-litert==2.2.0 --with sentencepiece==0.2.2 litert-lm==0.19.1
```

Decisive failure: `ai-edge-litert==2.2.0 has no wheels with a matching Python ABI tag (e.g., cp315)`.

## Exact legacy embedding hold

Anonymous HEAD requests for both catalog artifacts returned HTTP 401 GatedRepo.
The local canonical model directory lacks both exact artifacts.
No credentials were obtained and no model terms were accepted.
The seq2048 model and native EmbeddingGemma 2 do not replace this gate.

## Official provenance

- LiteRT tag: https://api.github.com/repos/google-ai-edge/LiteRT-LM/git/ref/tags/v0.19.1
- llama stable: https://api.github.com/repos/ggml-org/llama.cpp/releases/tags/v0.9.0
- llama asset metadata: https://api.github.com/repos/ggml-org/llama.cpp/releases/tags/b12110

The stable nightly-tag.txt content is `b12110`.
Its SHA-256 is `5c107d5896dd23093844fd17ab089f39b1bdee73f94f95726f9c65c3d3e767aa`.

### Official wheel SHA-256 values

- `litert_lm-0.19.1-py3-none-any.whl`: `c5350bacf56339edaa499746e833143af60cf2b9704fb5771232bfc695c76dee`.
- `litert_lm_api-0.19.1-py3-none-android_23_arm64_v8a.whl`: `605bec7ed6391b7b5b4788d0587f7d3bf73ff6f6750bb3749c9bbed557af0254`.
- `litert_lm_api-0.19.1-py3-none-android_23_x86_64.whl`: `cdf7598707d6ea7fb27c6aa7f362058760cdec5628277e590638429b9d3cf95b`.
- `litert_lm_api-0.19.1-py3-none-macosx_12_0_arm64.whl`: `8b9aa8d37212268342d63eeb3ab3c84e6361ee4ee36b0046aae5ae261e4b2882`.
- `litert_lm_api-0.19.1-py3-none-manylinux_2_27_aarch64.whl`: `587816db495ae56c3705adfb096b834c50d51d64827deeea9bd4042d3f649508`.
- `litert_lm_api-0.19.1-py3-none-manylinux_2_27_x86_64.whl`: `93db43085401b208815a636150ae87576bb7e82adbada9f083ec16114dff8898`.
- `litert_lm_api-0.19.1-py3-none-win_amd64.whl`: `9c5856fbf6dc47fdd29d472b7e0b82e071671e95e02a8cb9fd651a8c8c156367`.
- `litert_lm_builder-0.19.1-py3-none-any.whl`: `869e7efb026c9639607ed17c2bc781b2987032feaedec59af8f20c5574d1c147`.

The downloaded macOS API, CLI, and builder wheels matched their published SHA-256 values.
All six modules matched the upstream revision byte-for-byte.

### Official module SHA-256 values

- `python/litert_lm/engine.py`: `292e8744faf15deb7fb318599238c02d82390bd0d8836a66b6094b14ecee9289`.
- `python/litert_lm_cli/config_schema.json`: `4ccf7f213831fef4c37bbf33ff62d9020435d18790a0fd01fae8219b05509672`.
- `python/litert_lm_cli/config.py`: `8b8c48086e173a3b29fca68d794a432e886bcf37ed6e168d87d04db577d8b107`.
- `python/litert_lm_cli/commands/serve/util.py`: `6b54b5ee275072e4b14f6b4c84e51ab0b05dded29991f2663ec78e4258b5d04c`.
- `python/litert_lm/embedding_engine.py`: `cb4b44ead86686987e94525fff25a14c9c357e7a1a970ad76bb19613dcd54563`.
- `python/litert_lm_cli/commands/serve/openai_embeddings.py`: `3a7c49133df6cba0e5eeda92774a3f6bb5798eb487693cd610affc862776f33c`.

### Selected llama assets

- `llama-b12110-bin-macos-arm64.tar.gz`: `4f5b8de12e0b9516658ca6a5764c6ffb3d7c659c3dd538556b1413c7b4050662`.
- `llama-b12110-bin-macos-x64.tar.gz`: `c8094268b6bf62f4998f0e45656fd9f5e2d4afb6b1cd0044d761db64be1dd47d`.
- `llama-b12110-bin-win-cpu-x64.zip`: `98901e327c252875accaf2d1bf364e10e868843b0b63468baad1aa945cdc5da2`.
- `llama-b12110-bin-win-cpu-arm64.zip`: `f8d20fb07d0b499988ced8963afcd5ded2d2cdd9983b757fbc7e51c4abd722e8`.
- `llama-b12110-bin-win-cuda-13.4-x64.zip`: `dc910a969190b5d42e189afd73117f6bbdd8dd8ed6586342c5e0b82cab62c673`.
- `cudart-llama-bin-win-cuda-13.4-x64.zip`: `738f8c251ac22b70c3ae6f83a10cf222725df0395246a2cf58f32bdb85fbe668`.
- `llama-b12110-bin-win-cuda-13.4-arm64.zip`: `b981f7b4d73d61459e3a4f9785f15f573277587aaa98ffc4b03c055c4f64135f`.
- `cudart-llama-bin-win-cuda-13.4-arm64.zip`: `642dcde8805b3e3165ca710a5443b3b4044b27d96bd3ee3132473988c9bcb774`.
- `llama-b12110-bin-win-cuda-12.4-x64.zip`: `1ce755bc3a061889234048f88e33328e17971eaad73c4666cfeb26026b317fee`.
- `cudart-llama-bin-win-cuda-12.4-x64.zip`: `8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6`.
- `llama-b12110-bin-win-vulkan-x64.zip`: `9732a5e48887ca54d0bfe4af4324dc85fd56cd8cda19b52df3542fa6ebe6874f`.
- `llama-b12110-bin-win-openvino-2026.4.1-x64.zip`: `cfc453a35b1662572fb3e15983d1df429701abada1f8ecd72fceb7d4210bf4ba`.
- `llama-b12110-bin-win-sycl-x64.zip`: `6c0ac4e6c69c990cc326e04f272e2f953f8ae3d38405b30fe5c9cffb22c520e6`.
- `llama-b12110-bin-win-rocm-10.0-x64.zip`: `097f408356dbaaa318c1b4be75f5d524bdab01541203adf16bf6e486b75deae4`.
- `llama-b12110-bin-win-opencl-adreno-arm64.zip`: `fac3826972eeb5f0efa30dbda0bad62c559f91e3c69916d2c1bf599621bd5659`.
- `llama-b12110-bin-ubuntu-x64.tar.gz`: `368227edcc229be5f9bed16a2223d79b5e41d0ac2e19bcf5825e82291c060e55`.
- `llama-b12110-bin-ubuntu-arm64.tar.gz`: `4758b51335e37b4346251f2687d64841ff1c07ecb27fc46323945bb2ec9c44d2`.
- `llama-b12110-bin-ubuntu-vulkan-x64.tar.gz`: `a5d741940956ec62e8783aee7e5a4c7c761af867d6f027c3277a51e1a3ac59b0`.
- `llama-b12110-bin-ubuntu-vulkan-arm64.tar.gz`: `1c68bf23d35230cc607e3d30f8d447d21fef500d9fa8d65e15520dfa3619ad73`.
- `llama-b12110-bin-ubuntu-cuda-13.4-x64.tar.gz`: `2afd2ca540da119570b1dac36b5a2c862bb03a3b789c46661dfa55e600f5b19b`.
- `cudart-llama-b12110-bin-ubuntu-cuda-13.4-x64.tar.gz`: `9b1110161943882ec85c8e9ae641075ee8c962a50f8f1e36534ee65ea1e56ed9`.
- `llama-b12110-bin-ubuntu-cuda-13.4-arm64.tar.gz`: `77b300bfc55955e5b6ae82cdb44fe4af8306f82d06309364b1e4e4a5c33242d6`.
- `cudart-llama-b12110-bin-ubuntu-cuda-13.4-arm64.tar.gz`: `75aae17d1e44a7516ea1e593141acde379cdd287c58b93015b37d254df05c78a`.
- `llama-b12110-bin-ubuntu-cuda-12.8-x64.tar.gz`: `4af1e1da23661db4a5b84b29aae16ebc053df689c5b8b1427c4670f2c6406d8c`.
- `cudart-llama-b12110-bin-ubuntu-cuda-12.8-x64.tar.gz`: `6f1d562086d84ae85df880d3711079ec225602b51d530608e5001600625067dd`.
- `llama-b12110-bin-ubuntu-rocm-10.0-x64.tar.gz`: `664b5c218ec9a38d1e7b543bae7407dc62a4051ba09ddc51bd29f68ee77da674`.
- `llama-b12110-bin-ubuntu-sycl-fp16-x64.tar.gz`: `9324031c630da233d07bd9e5ced0c3bd3afd20de3a3b00a02182861b10c4df7d`.
- `llama-b12110-bin-ubuntu-sycl-fp32-x64.tar.gz`: `6a3aec09669d4bc17269838d064762411019d42585fd953c3fc51603db082343`.
- `llama-b12110-bin-ubuntu-openvino-2026.4.1-x64.tar.gz`: `24452bedfc5a0e0ebcc33e8acdefd0e89140e399d712780e1c8c49f15eac74e8`.
- `llama-b12110-bin-linux-arm64-snapdragon.tar.gz`: `fdfba6bf17e8345621271bd2d0e0be1412d02c15344fb20fb706b50258f06211`.

## Application-managed installation

A temporary gated test invoked `runtimeinstaller.New` and `Installer.Install` for both macOS arm64 candidates.
The test used the real default command runner, downloader, validation, generation activation, and archive extraction.
Both candidates reported `current`, installed, and selected.
The test passed in 8.04 seconds.
The temporary test was removed after installation.

```bash
G0_MAINTENANCE_RUNTIME_ROOT=/tmp/g0-maintenance-runtime-20261107/candidate UV_PYTHON_INSTALL_DIR=/tmp/g0-maintenance-runtime-20261107/supported-python go test -count=1 -v ./internal/runtimeinstaller -run "^TestMaintenanceIsolatedInstall$"
```

Retained selected runtime evidence: `dist/maintenance-evidence-20261107/runtime/selected-litert.json`.
Retained Python environment: `dist/maintenance-evidence-20261107/runtime/resolved-python-environment.json`.

## Focused checks

- `go test ./internal/runtimeinstaller ./internal/runtimeconfig ./e2e ./scripts`: passed.
- `go test ./internal/appboot ./internal/backendprobe ./internal/platform ./internal/server`: passed.
- `go test -race ./internal/runtimeinstaller ./internal/runtimeconfig ./e2e`: passed.
- `git diff --check`: passed.

These fixture and race suites retain cancellation, generation selection, failed validation, source integrity, and rollback coverage.
The version acceptance test explicitly rejects the previous 0.18.1 release.
Physical inference and final source acceptance remain separate checks.

## Resolved Python graph

```json
[["absl-py", "2.5.1"], ["ai-edge-litert", "2.2.0"], ["backports.strenum", "1.3.1"], ["click", "8.5.1"], ["flatbuffers", "25.12.19"], ["litert-lm", "0.19.1"], ["litert-lm-api", "0.19.1"], ["litert-lm-builder", "0.19.1"], ["ml_dtypes", "0.6.0"], ["numpy", "2.5.4"], ["prompt_toolkit", "3.0.53"], ["protobuf", "7.36.2"], ["questionary", "2.1.1"], ["sentencepiece", "0.2.2"], ["tomli", "2.5.0"], ["tqdm", "4.70.1"], ["typing_extensions", "4.16.0"], ["wcwidth", "0.9.4"]]
```
