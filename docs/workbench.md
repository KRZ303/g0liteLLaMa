# Workbench and development guide

Use the [README](../README.md) to build the app and start your first runner.
Use this guide for release builds, configuration, and runtime workflows.

## Project layout

| Path | Purpose |
| --- | --- |
| `cmd/g0litellama/` | Headless core and setup commands |
| `internal/` | Server, API proxy, runner supervision, runtime management, and storage |
| `web/` | React UI, Playwright checks, and the Go embed |
| `desktop/wails/` | Wails shell, window and tray, and native commands |
| `pkg/desktopboot/` | Entry point for the desktop shell to boot the core in-process |
| `e2e/`, `scripts/` | Runtime integration checks and build scripts |
| `factory/specs/`, `bin/loop-factory` | Development specifications and their queue tool |

## Core release artifacts

`scripts/build-release.sh` and `scripts/build-release.ps1` build the core
with the embedded web UI for these targets:

| Target | Artifact directory | Binary |
| --- | --- | --- |
| `darwin/arm64` | `dist/g0litellama-darwin-arm64/` | `g0litellama` |
| `darwin/amd64` | `dist/g0litellama-darwin-amd64/` | `g0litellama` |
| `linux/amd64` | `dist/g0litellama-linux-amd64/` | `g0litellama` |
| `linux/arm64` | `dist/g0litellama-linux-arm64/` | `g0litellama` |
| `windows/amd64` | `dist/g0litellama-windows-amd64/` | `g0litellama.exe` |
| `windows/arm64` | `dist/g0litellama-windows-arm64/` | `g0litellama.exe` |

Every core target uses `CGO_ENABLED=0`, so one host can build the entire matrix.

Release builds stamp the version with `-ldflags "-X main.version=..."`.
The version comes from `G0LITELLAMA_VERSION`, then
`git describe --tags --always --dirty`, then `dev`.

```bash
./dist/g0litellama-linux-"$(go env GOARCH)"/g0litellama -version
```

Core builds produce raw directories. Desktop builds stage unsigned bundles on
macOS and Windows. Neither builder creates an archive, checksum manifest, or
installer package. Generated artifacts are ignored by Git.

## Build and development scripts

Run the scripts from the repository root. Use `.sh` on macOS and Linux.
Use `.ps1` in Windows PowerShell.

| Script | What it does |
| --- | --- |
| `run` | Starts the headless debug core with the embedded UI. Builds it if missing. |
| `run-desktop` | Starts the debug desktop app with Vite. Builds it if missing. |
| `run-release` | Starts the headless release core with the embedded UI. Builds it if missing. |
| `run-release-desktop` | Opens the staged desktop release. Builds it if missing. |
| `build-debug` | Rebuilds the debug core in `dist/debug/`. |
| `build-debug-desktop` | Rebuilds the debug desktop executable in `dist/debug/`. |
| `build-release` | Builds the six core release targets under `dist/`. |
| `build-release-desktop` | Stages the unsigned desktop app for the host under `dist/desktop-<target>/`. |
| `build-all` | Builds the core release targets. Also stages the native desktop app on macOS and Windows. |
| `install-desktop` | Builds the desktop release and copies it to the platform's installed app location. |
| `install-and-run-desktop` | Installs the desktop release and opens it. |
| `configure` | Probes local inference runtimes for developer tests. See [Verification](#verification). |
| `clean` | Deletes ignored and untracked checkout files except `models/`. |

After changing Go code, use the matching debug build script to refresh the executable.
To verify the UI, run `bun run typecheck`, `bun run web:test`, and `bun run web:e2e`.

### Clean generated files

Cleanup deletes ignored and untracked checkout files except `models/`.
It also removes `desktop/wails/bin/`. Preview the Git cleanup with
`git clean -ndx -e models/` before running `./clean.sh` or `.\clean.ps1`.

## Headless configuration

### Core options

The headless core starts the default LiteRT runner unless you pass
`-launch-runtime=false`. Use that flag for setup before you have a runtime and
model. Stop the headless core with `Ctrl+C`.

Pass flags to `run`, `run-release`, or the core executable.
If you pass `-config`, set listener and runtime choices in the service file.

```text
-config /etc/g0litellama/config.json
-addr 127.0.0.1:9379
-app-root /path/to/g0litellama-home
-runtime-exe /path/to/litert-lm
-model-file /path/to/gemma-4-E2B-it.litertlm
-model-id gemma4-litert
-launch-runtime=false
-import-model=false
-runtime-verbose
-allow-unsafe-bind  # traffic is unencrypted without a TLS proxy or a tunnel
```

### Manage the account and API key

On macOS and Linux, run these commands with the same application home as the core.
Set `G0LITELLAMA_HOME` or pass `-app-root` before the command to select a different home.

| Command | Result |
| --- | --- |
| `g0litellama account` | Print the username. |
| `g0litellama set-password` | Set the username and password. Create the initial API key when needed. |
| `g0litellama api-key` | Print the current API key. |
| `g0litellama api-key --new` | Replace the API key and print the new value. |

Use at least eight characters for a new password. Existing shorter passwords still work for sign-in and as the current password.
The terminal prompts hide the password. With redirected input, supply the username on line one and the password on line two.
The commands work while the core is stopped. A running core applies changes without a restart.
Open Settings, Account and API key. The section shows the username and OpenAI
API address. Use it to change the password or manage the key.

A password change ends all browser login sessions. Key replacement invalidates the previous key immediately.
Use `Authorization: Bearer <api-key>` on the OpenAI-compatible `/v1` routes.
Only a session can use control routes. In a browser, sign out from the account menu or Settings.

The application home contains an owner-only `account.json`. Factory Reset keeps it.
To recover a lost account, stop the core and delete `account.json` from its application home.
Create a new account through the desktop app or `g0litellama set-password`. Update API clients with the new key.

Each core locks the resolved database before opening SQLite. A second core on that database exits with a lock error.

### Run the headless core as a Linux service

Provision the account and install the [sample service file and systemd unit](headless-service.md).
The service file defines the listener policy, installed artifacts, autostart,
and initial role routes. The binary starts it with one command.

```ini
ExecStart=/usr/local/bin/g0litellama -config /etc/g0litellama/config.json
```

Without a service file, the core uses the existing headless flags and defaults.
For access through a reverse proxy, terminate TLS there and preserve the
incoming Host header. Proxy WebSocket upgrades and stream SSE without buffering.

## Desktop and browser development

### Hot reload and embedded assets

Install the pinned frontend toolchain from the one root lockfile:

```bash
bun install --frozen-lockfile
```

For desktop development with hot reload, run `./run-desktop.sh` on macOS or
`.\run-desktop.ps1` on Windows.

The script builds the shell if missing, starts Vite with `VITE_G0LITELLAMA_ORIGIN` pointing at the
fixed development core port `127.0.0.1:9379`, and launches the shell with
`G0LITELLAMA_DESKTOP_DEV=1`. The page keeps the session token, the native
commands, and hot reload.

To run the pieces by hand:

```bash
VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:9379 bun run web:dev
(cd desktop/wails && GOWORK=off go build -o bin/g0litellama-desktop . && G0LITELLAMA_DESKTOP_DEV=1 ./bin/g0litellama-desktop)
```

Production builds omit the development session form and reject the development
origin sentinel. The desktop shell owns the token handoff.

The release builders run `web:build` to build React. The builders compile the core
with `webassets` and the Wails shell with `production,webassets`. Debug desktop
builds use Vite and omit `webassets`, so a fresh checkout needs no pre-existing
`web/dist`.
Plain `go test` and Go-only development builds use no
generated frontend, so stale `web/dist` output cannot enter them.

See [Desktop app](desktop.md) for native builds, installation, and lifecycle details.
See [Desktop debugging](desktop-debugging.md) for platform webview inspection.

## Runtime and model workflows

| Command | Result |
| --- | --- |
| `g0litellama setup` | Create the account if needed, choose folders, and print the checks and start command. |
| `g0litellama paths` | Print all five effective folders and their sources. |
| `g0litellama paths --home DIR --models DIR --runtimes DIR --litert-cache DIR --llama-cache DIR` | Save the named folders. Each option is optional. |
| `g0litellama check` | Print the `uv` state, hardware, runtime candidates, and default model suggestions for a new application home. |

Use Library to install and select runtimes or download models.
Open **Library → Models** to see the active model folder. Copy a model into that folder or any subfolder.
Inventory refreshes while open. Use **Rescan** to refresh immediately.
Inventory includes unfamiliar formats and models without an installed runtime.
Compatible models copied by hand or downloaded before ownership receipts remain available to New runner.
Manage those files in the displayed folder. Library offers Delete for unchanged files with a matching download receipt.
Open **Library → Suggestions** for the built-in downloads.
Select **Dismiss** to remove a suggestion from Library and recommended downloads across restarts.
Downloaded files stay in Models, and their runners remain available.
Choose **Download from Hugging Face** to paste a repository or file link and select files.
Downloads continue after navigation, reload, or window hide. Quitting the app cancels them.
Nextcloud public-share URLs remain renderer-memory/per-download values, and
Hugging Face credentials remain environment-only.

Open Library, Runtimes to inspect detected hardware, probe evidence, overrides, and effective backend states.
Open Settings, Maintenance for Factory Reset. Reset clears database state and probe configuration, then rebases event streams.

Runtime selection changes in Library apply to new managed LiteRT runners
unless you pass `-runtime-exe`.

Open **API explorer** for the current API address, callable models, authentication requirements, request examples, and live requests.

Open **New runner** to configure a runner on its own page.
You can install a GPU variant without installing the standalone llama.cpp CPU package.
An installed variant can also expose a verified CPU device, such as OpenVINO CPU.
For installed llama.cpp GPU runtimes, New runner runs that executable's
`--list-devices` command and offers the reported CUDA, SYCL, Vulkan, Metal, or
OpenVINO devices. OpenVINO targets are verified separately so an unavailable
GPU/NPU target that silently falls back to CPU is not shown as usable.

Starting the core clears transient live projections and tasks. Persisted
chat, settings, and runner configuration survive restart. Start restored
managed runners from the UI. Launch settings persist per runtime, backend, and
device. Reset default clears the selected launch profile.
LiteRT boolean launch controls preserve three states: upstream default, on,
and off. Explicit off values survive profile saves and enter the frozen plan.

The Benchmark workspace runs any configured main, embedding, or reranking
runner against the built-in 24-document/12-query synthetic retrieval dataset.
It reports Hit@1, Recall@3, MRR, nDCG@10, throughput, p50/p95 latency, and every
query's relevant-document rank. Embedding runs offer plain text and family-specific
retrieval formatting. Results record the format and model family. Main runners
use the `/v1/rerank` chat adapter.
The default embedding model remains Qwen3 Embedding IQ4 on llama.cpp.
Library → Suggestions also offers **Qwen3-VL-Embedding-2B** and **Qwen3-VL-Reranker-2B**.
Choose the embedding model to produce vectors or the reranker to score documents against a query.
Each download includes a Q4_K_M model and its matching vision projector, about 1.93 GB together.
Choose the corresponding Embedding or Reranking role in New runner.
Tools → Embeddings accepts text, PNG, JPEG, and MP4 for the Qwen embedder.
Tools → Rerank accepts text. The Qwen rerank API also accepts inline PNG and JPEG images.
[Reranking inputs](../API.md#qwen3-vl-reranking-inputs)
LiteRT-LM 0.20.0 serves three optional EmbeddingGemma 2 models.
Use 270M for text, 440M for text and images, or 740M for text, images, and WAV audio.
Each has a separate model ID. Re-embed existing indexes before switching models.
GPU embedding launches also use GPU for the media encoders included in the model.
Open Advanced options to keep either encoder on CPU if your GPU has trouble with it.
Save the launch profile to keep your choices.
CPU embedding launches run the backbone and media encoders on CPU.
Native embedding token usage is currently reported as zero by upstream.
Treat that value as unavailable, not a measurement.

The optional `embeddinggemma2-gguf` model uses llama.cpp b12774 with a verified Q8 projector and mean pooling.
The GGUF entry supports text, PNG/JPEG, WAV, and MP4 through installed FFmpeg and FFprobe for video.
The macOS bundle exposes standard Homebrew tool locations through its app-scoped PATH.
Video embeddings represent sampled visual frames; they do not automatically include the soundtrack.
Runtime context limits can reject files below the transport limit.

To embed local media in the desktop application:

1. In Library, download a media-capable embedding model and install its runtime.
2. Open New runner and launch the model with the Embedding role.
3. Open Tools, Embeddings.
4. Select the running Embedding runner.
5. Enter text or add a supported media file.
6. Select Create embedding.
7. Select Copy JSON.

The panel combines ordered files and optional text into one embedding.
It holds files in memory and supports request cancellation.
Combined text and files must fit within 20 MiB and 16 parts.
The API additionally supports ordered batches; see [the media contract](../API.md#media-embedding-inputs).
This workflow adds no persistent search index or media store.

The catalog retires the first-generation EmbeddingGemma 300M model.
Saved runners that reference its existing files can still use the legacy core LiteRT server.
Dedicated reranking uses llama.cpp.

Managed LiteRT-LM 0.20.0 installs select Python 3.14.10 and preserve official source bytes.
The installer verifies pinned module hashes and component versions before
atomically selecting an immutable generation. Failure preserves the previous
runtime and selection. No upstream files are patched.
LiteRT-LM keeps the registry and its default disk caches under the LiteRT-LM
cache folder. Cache modes remain available. GPU decode synchronization tuning
is no longer exposed because the unmodified runtime does not forward that override.
Benchmark results survive navigation, reload, and reconnect for the life of
the core. Restarting the core clears the results.

### Run local decisions

1. Download **Julia-1** in **Library → Suggestions**.
2. Open **New runner** and launch Julia-1 with the **Decision** role.
3. Open **Tools → Decisions** and select the running Decision runner.
4. Enter a text or JSON state.
5. Add Choice, Yes/No, or Score questions and run the request.

Julia-1 is an optional 168 MB Q8 GGUF for managed llama.cpp b12774.
The Decision slot runs independently of the Main, Embedding, and Reranking slots.
Use `POST /v1/systemone` to call the selected Decision slot from an API client.
Set `model` to `julia-1-gguf` to request Julia-1 by name.
[System One API](../API.md#system-one-decisions) · [Julia-1 weights](https://huggingface.co/ggml-org/Julia-1-GGUF/tree/main)

## Storage

The core checks the flag first, then the environment variable, saved choice, and default.
Save absolute, writable paths in Settings, Storage or with `g0litellama paths`.
The runtime folder must also allow file execution.
In Wails, **Choose** fills the field with the selected parent folder plus `.g0litellama`.
For example, choosing `/Volumes/Data` fills in `/Volumes/Data/.g0litellama`.
If you select the app folder itself, the picker keeps that path.
You can also type an exact path. First-run choices apply when you create the account.
In Settings, **Save** stores the displayed path for the next start. Existing files stay in place.

| Item | Default | Override |
| --- | --- | --- |
| Application home | `~/.g0liteLLaMa` | `-app-root`, `G0LITELLAMA_HOME`, Settings, or `paths --home` |
| Saved path choices | `~/.g0liteLLaMa/config.json` | None |
| Account | `<home>/account.json` | Follows the home |
| Database | `<home>/g0litellama.db` | `G0LITELLAMA_DB_PATH` |
| Probe results | `<home>/runtime-config/backends.json` | `RUNTIME_BACKEND_CONFIG` |
| Models | `<home>/models` | Settings or `paths --models` |
| Runtimes | `<runtime folder>/litert-runtimes`, `<runtime folder>/llama-runtimes`. The runtime folder defaults to `<home>`. | Settings or `paths --runtimes`. `LLAMA_RUNTIME_ROOT` overrides llama.cpp discovery and launch. |
| Managed `uv` | `<runtime folder>/uv/<version>/` | Follows the runtime folder |
| LiteRT-LM registry and model caches | `~/.litert-lm` | `LITERT_LM_DIR`, Settings, or `paths --litert-cache` |
| llama.cpp draft model download cache | `~/.cache/huggingface/hub` | `LLAMA_CACHE`, Settings, or `paths --llama-cache` |
| Runtime install cache and Python | [uv defaults](https://docs.astral.sh/uv/reference/storage/), such as `~/.cache/uv` and `~/.local/share/uv/python` | uv settings, including `UV_CACHE_DIR` and `UV_PYTHON_INSTALL_DIR` |
| Runner work files | `<home>/runtime/runners` | Follows the home |
| UI preferences | Browser or webview local storage | None |

The uv cache, uv-managed Python, and UI preferences lie outside the five selectable folders.
The saved path choices stay at the default application home path when you change the application home.

The two cache settings apply to runtimes that g0liteLLaMa starts. Your shell and other applications keep their own environment.
An inherited `LITERT_LM_DIR` or `LLAMA_CACHE` takes precedence over the corresponding saved path.
Other tools can share the cached files if they use the same directory.

The app loads compatible GGUF models from their inventory paths. Launch uses the download cache for `--spec-draft-hf`.
Hugging Face downloads from the model library go to the model folder.
With neither an app setting nor `LLAMA_CACHE`, llama.cpp checks `HF_HUB_CACHE`,
`HUGGINGFACE_HUB_CACHE`, `HF_HOME/hub`, and `XDG_CACHE_HOME/huggingface/hub` in order.
[llama.cpp cache resolution](https://github.com/ggml-org/llama.cpp/blob/b12774/common/hf-cache.cpp#L31-L55)

## Verification

Run the developer probes to prepare results for the real-runtime E2E suite.

```bash
./configure.sh
```

Windows:

```powershell
.\configure.ps1
```

The scripts write `runtime-config/backends.json` in the checkout by default.
The app uses its own probe results unless `RUNTIME_BACKEND_CONFIG` points to another file.
Only the application-managed probe writes sealed capability evidence.
LiteRT commands launched by `configure.ps1` default to 180 seconds; set
`LITERT_TEST_COMMAND_TIMEOUT_SECONDS` to override them.

```bash
scripts/validate.sh
go test ./...
scripts/runtime-backend-e2e.sh
bun run typecheck
bun run web:test
bun run web:build
bun run web:e2e
scripts/build-release.sh dist
scripts/desktop-lifecycle-e2e.sh
(cd desktop/wails && GOWORK=off go vet ./...)
```

The first run of `bun run web:e2e` after a Playwright update downloads Chromium.

Run `scripts/validate.sh` before archiving or committing non-trivial server,
supervisor, store, API, or architecture changes. It runs full Go tests,
targeted race tests, OpenAPI drift checks, the server architecture guard, and
whitespace checks.

`bun run typecheck` uses TypeScript 7.0.2 and runs the React lint rules.
`bun run tooling:check` checks Vite and Playwright configuration, browser tests, scripts, and the existing JavaScript unit tests.
The JavaScript test configuration permits implicit types and nulls in existing partial test doubles.
Use `@/` for imports from `web/src`. Run `bun run web:test` to execute the unit tests.

Windows release build:

```powershell
.\scripts\build-release.ps1 -OutDir dist
```

Root script syntax check:

```bash
(for script in ./*.sh; do bash -n "$script" || exit; done)
```

Playwright checks browser mode against a release-built headless core and
disposable data. Use native Wails inspection for macOS and Windows app behavior.
Follow [the debugging guide](desktop-debugging.md).

## Chat sessions

Chat uses one versioned session schema. Legacy sessions and API-observed
history migrate without dropping messages.
Mutations use per-session revisions so stale writes return `409` instead of
silently replacing newer messages. Partial assistant output survives cancel,
disconnect, or restart as `interrupted` and is not reused as completed model
context.

Chat offers managed main runners with Chat capability.
Legacy embedding or reranking sessions retain their history and draft until
the user explicitly selects a main runner. Embedding and reranking remain in
their dedicated workflows.
The web UI sends Chat through the typed concrete-runner route.
A selected session runner does not change global role routes,
and the renderer cannot supply an upstream URL or arbitrary path. Streaming
chat remains renderer-owned: fetch carries OpenAI-compatible SSE tokens,
AbortController cancels the request, and durable events invalidate the shared
session projection.
Invalid Top K and Seed edits stay local and show field errors. Clear a valid
field to request the persisted default.

## Security and trust boundary

The control API is a single-operator surface. A session can run caller-supplied commands with the core user's privileges.
The OpenAI API key grants access to inference routes only.

The core binds to `127.0.0.1:9379` by default. For direct LAN access, set an explicit peer policy in the [service configuration](headless-service.md#direct-lan-access). The legacy `-allow-unsafe-bind` flag permits a non-loopback address without a service file.
Traffic is unencrypted without a TLS proxy or a tunnel.
Keep passwords, API keys, and session tokens out of logs, URLs, and test artifacts.

## Models

Model binaries are external artifacts. Put them under `models/`, for example:

```text
models/litert/main/gemma-4-E2B-it.litertlm
models/llamacpp/main/gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf
models/llamacpp/embedding/Qwen3-Embedding-0.6B-q8_0.gguf
models/llamacpp/reranking/Qwen3-Reranker-0.6B-Q4_K_M.gguf
models/llamacpp/decision/Julia-1-Q8_0.gguf
```

Install can download catalog models from Hugging Face or a configured Nextcloud
public share. The default set is Gemma 4 LiteRT-LM for main chat, Qwen3
Embedding IQ4 on llama.cpp, and Qwen3 Reranker Q4_K_M on llama.cpp.
