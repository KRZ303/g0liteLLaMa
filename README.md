# g0liteLLaMa

Localhost-only Go TUI/API workbench for managing LiteRT-LM and llama.cpp
runners.

The repo root is the Go module. There is no nested project directory. Root
scripts install, configure, launch, clean, test, and build the native TUI/API
process directly.

The process listens on `127.0.0.1:9379` by default, exposes native control
routes under `/g0litellama/v1/*`, and proxies OpenAI-compatible `/v1/*`
requests to the selected runner. It is a local operator tool, not a LAN
service.

## Layout

- `cmd/` - Go entry points.
- `internal/` - runtime, proxy, server, supervisor, TUI, and store code.
- `e2e/` - Go runtime/backend and TUI fixture tests.
- `scripts/` - release and real-runtime smoke helpers.
- `API.md` - canonical HTTP, WebSocket, action bus, and proxy API map.
- `factory/specs/` - Loop Factory inbox, active, and archive specs.
- `bin/loop-factory` - repo-local spec queue CLI.
- `dist/` - ignored release artifacts; keep only `README.md`.
- `litert-runtimes/` - ignored repo-local LiteRT-LM installs.
- `llama-runtimes/` - ignored repo-local llama.cpp installs.
- `runtime-config/` - ignored backend probe results.
- `models/` - ignored external model files; keep only `README.md`.
- `skills/` - repo-local agent skills.

## Run

```bash
./launch-g0litellama.sh
```

Windows:

```powershell
.\launch-g0litellama.ps1
```

The launcher uses a built binary from `dist/` when present and falls back to:

```bash
go run ./cmd/g0litellama
```

Use `--headless` or `-Headless` for scripts, CI, or any process without a TTY.
Interactive TUI starts lazy: it does not start a default runtime runner until
one is launched from the wizard. Headless mode preserves default LiteRT runner
startup for automation.

Useful flags:

```text
-addr 127.0.0.1:9379
-app-root /path/to/g0litellama-home
-runtime-exe /path/to/litert-lm
-model-file /path/to/gemma-4-E2B-it.litertlm
-model-id gemma4-e2b
-launch-runtime=false
-import-model=false
-runtime-verbose
--headless
-allow-unsafe-bind  # unsafe: do not expose this project to LAN clients
```

## Install And Setup

Release users run the single `g0litellama` executable. Use Install for the
application home, runtime installs/updates, runtime selection, and model
downloads. Use Setup for hardware readiness, backend probes, and maintenance.
These flows are owned by the executable and do not call source-checkout scripts.

Application home defaults to `~/.g0liteLLaMa` on every platform and contains
`g0litellama.db`, `litert-runtimes/`, `llama-runtimes/`, runtime selection
markers, and `runtime-config/backends.json`. The model folder defaults to
`<application-home>/models` but can be selected independently. Resolution
precedence is
`-app-root`, `G0LITELLAMA_HOME`, the Install-page choice saved in
`~/.g0liteLLaMa/config.json`, then the default home. Relative flag/environment
paths resolve from the launch directory; `~` expands to the user home.

Install offers Home, App/repo, Next to repo, and Custom locations separately
for the application home and model folder. Custom opens an in-TUI path popup.
Changes apply after restart and never move existing files. A flag or
environment override remains active until removed, though Install can save the
future default. Specific
`G0LITELLAMA_DB_PATH`, `LLAMA_RUNTIME_ROOT`, and `RUNTIME_BACKEND_CONFIG`
overrides remain authoritative. Runtime selection changes made in Install apply
to subsequently created managed LiteRT runners unless `-runtime-exe` was
supplied explicitly.

For installed llama.cpp GPU runtimes, Launch Wizard runs that executable's
`--list-devices` command and offers the reported CUDA, SYCL, Vulkan, Metal, or
OpenVINO devices. OpenVINO targets are verified separately so an unavailable
GPU/NPU target that silently falls back to CPU is not shown as usable.

Each interactive launch starts with no live runner definitions or routes and
one empty chat; headless startup continues to restore its runner registry.
Wizard settings persist independently for each runtime/backend/device profile,
and `Reset Profile` resets only the selected combination. Setup lists devices
detected for every ready backend. Bracketed paste works in focused editors;
multiline editors keep newlines while single-line editors collapse them. Use
the terminal-native `Shift+drag` gesture to select TUI text for copying.

The Benchmark workspace runs any configured main, embedding, or reranking
runner against the built-in 24-document/12-query synthetic retrieval dataset.
It reports Hit@1, Recall@3, MRR, nDCG@10, throughput, p50/p95 latency, and every
query's relevant-document rank. Embedding runs use the documented asymmetric
retrieval prefixes; main runners use the `/v1/rerank` chat adapter.
The default embedding model is Qwen3 Embedding IQ4 on llama.cpp; LiteRT-LM's
OpenAI-compatible server does not expose `/v1/embeddings`.

Source checkouts can use the helper installer:

```bash
./install.sh
```

Windows:

```powershell
.\install.ps1
```

The helper installs Go when needed and builds release artifacts. Runtime/model
downloads, backend probes, and tests remain separate application or developer
actions.

Source-checkout backend probes can still be run directly:

```bash
./configure.sh
```

Windows:

```powershell
.\configure.ps1
```

Probe results are written to `runtime-config/backends.json` and ignored by Git.
LiteRT commands launched by `configure.ps1` default to 180 seconds; set
`LITERT_TEST_COMMAND_TIMEOUT_SECONDS` to override them.

## Build And Test

Root build and launch commands:

```bash
# Fast development cycle: rebuild current source, then launch.
./g0litellama.sh

./build-release.sh
./launch-g0litellama.sh
./build-debug.sh
./debug-g0litellama.sh
./clean.sh
```

Windows:

```powershell
# Fast development cycle: rebuild current source, then launch.
.\g0litellama.ps1

.\build-release.ps1
.\launch-g0litellama.ps1
.\build-debug.ps1
.\debug-g0litellama.ps1
.\clean.ps1
```

Successful build scripts print the binary folder and matching launch command.

```bash
scripts/validate.sh
go test ./...
scripts/runtime-backend-e2e.sh
bun run e2e:tui
scripts/build-release.sh dist
```

Run `scripts/validate.sh` before archiving or committing non-trivial server,
supervisor, store, TUI, API, or architecture changes. It runs full Go tests,
targeted race tests, OpenAPI drift checks, the server architecture guard, and
whitespace checks.

Windows release build:

```powershell
.\scripts\build-release.ps1 -OutDir dist
```

Root script syntax check:

```bash
bash -n configure.sh install.sh build-release.sh build-debug.sh g0litellama.sh launch-g0litellama.sh debug-g0litellama.sh clean.sh
```

Rendered terminal E2E uses Bun and `@microsoft/tui-test`:

```bash
bun install
bun run e2e:tui
```

## API

See `API.md`. API changes must update `API.md` in the same change, including
HTTP routes, WebSocket messages, action types, proxy routing, request/response
schemas, and API error behavior.

## Security / Trust Boundary

g0liteLLaMa is a localhost-only project. Do not expose it to your LAN, a
reverse proxy, a VPN, or the public internet. The API is intentionally a
trusted local operator surface, not a multi-user or remotely administered
service.

The runner control API executes caller-supplied commands directly. `POST
/g0litellama/v1/runners` and the `.../start` / `.../restart` actions take
`executable`, `command`, and `commandLine` fields and run them as-is — there is
no allow-list and no authentication. Any client that can reach the g0liteLLaMa
port can launch arbitrary local commands with the privileges of the server
process.

The default startup enforces a loopback bind (`127.0.0.1:9379`, `localhost`, or
`[::1]`) plus CORS. Treat the port as a fully trusted, operator-only surface:
do not bind it to a non-loopback address and do not expose it through a proxy.
If you intentionally accept that risk for local testing, pass
`-allow-unsafe-bind` with the non-loopback `-addr`. That is outside the normal
project safety model. See `API.md` for the per-route note.

## Loop Factory

Spec-driven work is queued under `factory/specs/`:

```bash
python3 bin/loop-factory scan
python3 bin/loop-factory dispatch --agent codex --limit 1
python3 bin/loop-factory dispatch --agent codex --limit 1 --stage
```

See `docs/loop-factory.md` for the full workflow.

## Models

Model binaries are external artifacts. Put them under `models/`, for example:

```text
models/litert/main/gemma-4-E2B-it.litertlm
models/llamacpp/main/gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf
models/llamacpp/embedding/Qwen3-Embedding-0.6B-q8_0.gguf
models/llamacpp/reranking/Qwen3-Reranker-0.6B-Q4_K_M.gguf
```

Install can download catalog models from Hugging Face or a configured Nextcloud
public share. The default set is Gemma 4 LiteRT-LM for main chat, Qwen3
Embedding IQ4 on llama.cpp, and Qwen3 Reranker Q4_K_M on llama.cpp.

## License

g0liteLLaMa is licensed under the GNU General Public License, version 3 or any
later version (GPL-3.0-or-later). See [LICENSE](LICENSE).
Third-party code retains its upstream license terms. See
[Third-party notices](THIRD_PARTY_NOTICES.md).
