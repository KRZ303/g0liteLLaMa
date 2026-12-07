# g0liteLLaMa

g0liteLLaMa is a single-account workbench for managing LiteRT-LM and llama.cpp
runners. One React web UI runs in the Wails app on macOS and Windows or in a
browser against the headless core on Linux and macOS.

The repo root is the Go module. Use the root scripts to build or run the core
and desktop app.

## Current Status And Next Work

The approved work order is in [docs/roadmap.md](docs/roadmap.md).
Resume its active Loop Factory spec before selecting later work.
The Git history groups development into milestones. Older verification receipts
cite the original revisions from the private history and use generic paths.
The September 6 review confirmed a clean baseline at `757df33` and no published
GitHub release, tag, or Actions workflow. These are dated observations.

WU-12 is accepted. Its real default-cache receipt is recorded in
[the LiteRT decision log](docs/litert-015-decision-log.md#2026-08-27-physical-default-cache-acceptance).
WU-13 remains blocked by external capability prerequisites.
WU-14 request correctness and WU-15 desktop contracts are accepted.
WU-16 accepted source candidate `a1be33b` for the declared native macOS scope.
WU-17 distribution remains blocked pending target access and distribution authority.
The October 29 [Wails migration milestone](https://github.com/KRZ303/g0liteLLaMa/commit/e82515fe2abf0906260f9c15c69baaf1d4fc7888) includes the WU-18 remediation.
Independent review accepted WU-18's recorded criteria on November 7.
WU-18 is accepted and archived after the explicit November 7 follow-up request.
The [maintenance receipt](docs/maintenance-execution-20261107.md) records the current execution and decisions.
WU-19 implements EmbeddingGemma 2 media ingestion after maintenance commit `63933b9`.
Independent review accepted its recorded macOS arm64 scope after physical and native verification.
WU-19 is accepted and archived after the explicit November 7 follow-up request.
The [media ingestion receipt](docs/multimodal-embeddings-20261107.md) records its design, decisions, and verification status.
The [installed runtime upgrade](docs/desktop-runtime-upgrade-20261107.md) records the November 7 LiteRT-LM upgrade, dependency updates, and preservation checks.
The [November 26 runtime receipt](docs/runtime-upgrade-20261126.md) records the current managed pins and macOS verification.
[WU-20](factory/specs/archive/2026-11-18-122-single-web-ui.md) is accepted and archived.
[WU-21](factory/specs/archive/2026-11-18-123-account-and-api-key.md) is accepted and archived after independent security review.

The process listens on `127.0.0.1:9379` by default, exposes native control
routes under `/g0litellama/v1/*`, and proxies OpenAI-compatible `/v1/*`
requests to the selected runner. Control routes require an operator session.
OpenAI-compatible clients use a separate API key.

## Layout

- `cmd/` - Go entry points.
- `desktop/wails/` - Wails v3 shell module: window, tray, in-process core, and native commands.
- `internal/` - runtime, proxy, server, supervisor, and store code.
- `web/` - React, TypeScript 7, Vite, Tailwind, and the Go embed.
- `e2e/` - Go runtime/backend end-to-end tests.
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

## Platform Support

| Platform | Application | Interface |
| --- | --- | --- |
| macOS | Wails app or headless core | App window and tray, or browser |
| Windows | Wails app | App window and tray |
| Linux | Headless core | Browser |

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

Every core target uses `CGO_ENABLED=0`, so one host can build the entire
matrix. The Windows core artifacts retain their cross-compile targets. Use the
Wails app on Windows.

Release builds stamp the version with `-ldflags "-X main.version=..."`.
The version comes from `G0LITELLAMA_VERSION`, then
`git describe --tags --always --dirty`, then `dev`.

```bash
./dist/g0litellama-linux-"$(go env GOARCH)"/g0litellama -version
```

Core builds produce raw directories. Desktop builds stage unsigned bundles on
macOS and Windows. Neither builder creates an archive, checksum manifest, or
installer package. Generated artifacts are ignored by Git.

## Fresh Checkout

No binary release is currently published in
[GitHub Releases](https://github.com/KRZ303/g0liteLLaMa/releases). Build from
a source checkout, or copy a trusted host artifact from another
builder. A local `dist/` directory does not prove remote publication.

Source builds need Git, Go 1.27.4 or newer, and Bun 1.4.5. For platform
dependencies, see [Developer Quickstart](#developer-quickstart).
Clone the repository and enter it.

```bash
git clone https://github.com/KRZ303/g0liteLLaMa.git
cd g0liteLLaMa
```

On Linux, set up and run the headless core. Use the same commands for the
browser workflow on macOS.

```bash
./run.sh setup
./run.sh -launch-runtime=false
```

Open the address that the core prints. The default is `http://127.0.0.1:9379/`.

On macOS, run the desktop app from the checkout.

```bash
./run-desktop.sh
```

On Windows, run the desktop app from the checkout in PowerShell.

```powershell
.\run-desktop.ps1
```

The run scripts build missing debug binaries. The desktop script starts Vite.
Stop either run script with `Ctrl+C`. On first start, the desktop app asks for account credentials and an application home.

The application ships without models or inference runtimes.
The LiteRT-LM installer uses `uv` from `PATH` first, then reuses or downloads a pinned copy.

Runtime availability differs by host:

| Host | Managed LiteRT-LM 0.20.0 | Managed llama.cpp | First main-model choice |
| --- | --- | --- | --- |
| Linux amd64 or arm64 with glibc 2.27+ | Yes | Yes | Use LiteRT or a GGUF model with llama.cpp. |
| Windows amd64 | Yes | Yes | Use LiteRT or a GGUF model with llama.cpp. |
| Windows arm64 | No | Yes | Use a GGUF model with the Windows arm64 llama.cpp runtime. |

The default embedding and reranking models use llama.cpp. Managed llama.cpp
pins build `b12774` from stable llama.cpp v1.1.0 on every host.
The official Ubuntu builds need compatible glibc and GPU drivers.
LiteRT can also serve the optional EmbeddingGemma model on every managed LiteRT
platform; see the Benchmark section.

The LiteRT-LM 0.20.0 API publishes `manylinux_2_27` wheels, but no musl wheel.
Managed LiteRT therefore does not support Alpine or another musl-based Linux.
The pure-Go core can run independently of that runtime. See the
[0.20.0 release files](https://pypi.org/project/litert-lm-api/0.20.0/#files).

Open Setup to install the recommended runtimes and models. Open System to run
the application-managed backend probe before you launch a runner.

## Developer Quickstart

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

### Linux (Debian or Ubuntu)

Install the tools and dependencies.

```bash
sudo apt update
sudo apt install -y curl file git unzip

# Install the current stable Go toolchain from the official distribution.
GO_VERSION="$(curl -fsSL 'https://go.dev/VERSION?m=text' | sed -n '1p')"
GO_ARCH="$(dpkg --print-architecture)"
curl -fLO "https://go.dev/dl/${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf "${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
rm "${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
export PATH="/usr/local/go/bin:$PATH"

curl -fsSL https://bun.com/install |
  bash -s "bun-v1.4.5"
export PATH="$HOME/.bun/bin:$PATH"

bun install --frozen-lockfile
```

Persist `/usr/local/go/bin` and `$HOME/.bun/bin` in your shell `PATH`.

Run verification.

```bash
scripts/validate.sh
bun run web:e2e
```

### Windows (PowerShell)

Install the tools.

```powershell
winget install --exact --id GoLang.Go
iex "& {$(irm https://bun.com/install.ps1)} -Version 1.4.5"
```

Restart PowerShell so the new tools are on `PATH`. Install frontend dependencies.

```powershell
bun install --frozen-lockfile
```

Windows 10 1803 and newer normally include WebView2, which the Wails shell
requires. No Rust toolchain and no Visual Studio build tools are needed.

Run verification.

```powershell
go version
bun --version
go test ./...
bun run web:check
Push-Location desktop\wails; $env:GOWORK = "off"; go vet ./...; Pop-Location
```

### macOS

Install the tools and dependencies.

```bash
xcode-select --install
brew install go

curl -fsSL https://bun.com/install |
  bash -s "bun-v1.4.5"
export PATH="$HOME/.bun/bin:$PATH"

bun install --frozen-lockfile
```

The commands assume [Homebrew](https://brew.sh/) is installed. Persist
`$HOME/.bun/bin` in your shell `PATH`. Xcode command line tools provide the C
toolchain and the Cocoa/WebKit frameworks the Wails shell links; no Rust
toolchain is needed.

Run verification.

```bash
go version
bun --version
scripts/validate.sh
bun run web:check
(cd desktop/wails && GOWORK=off go vet ./...)
```

### Clean generated files

Cleanup deletes ignored and untracked checkout files except `models/`.
It also removes `desktop/wails/bin/`. Preview the Git cleanup with
`git clean -ndx -e models/` before running `./clean.sh` or `.\clean.ps1`.

## Run

The [fresh checkout commands](#fresh-checkout) run debug builds. The release
run scripts use artifacts in `dist/` and build them if missing.

### Core release

On Linux or macOS, run `setup` before the first headless start.

```bash
./run-release.sh setup
./run-release.sh -launch-runtime=false
```

Open the address that the core prints and sign in. The default is
`http://127.0.0.1:9379/`. You can also pass the same arguments to the executable
for your [platform](#platform-support).

### Desktop release

Quit the running desktop app before switching between debug and release.

On macOS, open the staged app.

```bash
./run-release-desktop.sh
```

On Windows, open the staged app in PowerShell.

```powershell
.\run-release-desktop.ps1
```

The macOS bundle is `dist/desktop-<target>/g0liteLLaMa.app`. The Windows
executable is `dist/desktop-x86_64-pc-windows-msvc/g0liteLLaMa/g0litellama-desktop.exe`.
To stage the desktop release without opening it, run `build-release-desktop`.
To build and copy it to `/Applications` on macOS or `%LOCALAPPDATA%\g0liteLLaMa`
on Windows, run `install-desktop`. To also open the installed copy, run
`install-and-run-desktop`. The desktop bundles are unsigned.

### Core options

The headless core starts the default LiteRT runner unless you pass
`-launch-runtime=false`. Use that flag for setup before you have a runtime and
model. Stop the headless core with `Ctrl+C`.

Pass flags to `run`, `run-release`, or the core executable.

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

The desktop shell mints one session token in-process. It hands the token to the
page as `#g0token=<token>`, and the page strips the fragment before its first
request. The page exchanges that bearer token through
`POST /g0litellama/v1/desktop/session` for an `HttpOnly`, `SameSite=Strict`
session cookie. The desktop webview stores its core origin in session storage
to keep native controls visible after reload. HTTP accepts the bearer token or
session cookie. WebSocket accepts `g0session.<token>` as a subprotocol or the
session cookie. Keep the token out of logs, query strings, and browser storage.

The embedded web UI uses the same origin as the API. After `bun run web:build`,
build the headless core with `-tags webassets`. A build without that tag keeps
the API available and returns `503` with an explanation at the root path.
Native production shells use `-tags production,webassets`.

A core with embedded UI assets accepts an Origin matching the request Host or an explicitly configured origin.
The default Vite origins on port 5173 apply only to headless builds without embedded UI assets and without explicit origins.
With `G0LITELLAMA_DESKTOP_DEV=1`, the desktop shell explicitly allows and loads `http://127.0.0.1:5173`.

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

Provision the account and install the [sample service file and systemd unit](docs/headless-service.md).
The service file defines the listener policy, installed artifacts, autostart,
and initial role routes. The binary starts it with one command.

```ini
ExecStart=/usr/local/bin/g0litellama -config /etc/g0litellama/config.json
```

Without a service file, the core uses the existing headless flags and defaults.
For access through a reverse proxy, terminate TLS there and preserve the
incoming Host header. Proxy WebSocket upgrades and stream SSE without buffering.

### Web command-shell foundation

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

The September 26 Tauri candidate `a1be33b` emitted 454,984 JS/CSS bytes, or 114,028 bytes with gzip-9 (111.4 KiB).
Bundled fonts are separate assets.
Its three unlocked native macOS arm64 starts measured a 5,910.25 ms median to the owned Go listener.
Its median controller-plus-sidecar RSS was 110.3 MiB after five seconds.
Those figures describe the removed two-process Tauri shell.
The October 29 Wails candidate measured a 4,881.94 ms median to the listener
and 111,888 KiB median shell/core RSS after five seconds. RSS excludes WebKit
helpers, so it does not establish a memory improvement over the historical
controller-plus-sidecar measurement.
See `docs/desktop-acceptance.md` for the historical receipts and their limits.

The shell has two independent appearance axes. The Theme control selects
`system`, `dark`, or `light` and writes `data-theme` on the root element. The
Accent control selects `bone`, `iris`, or `peony` and writes `data-accent`. Only
the accent, its hover/selection washes, and its ambient bloom change with the
accent; the ground, role, and status colours stay fixed. Both choices persist in
`localStorage`. The shell also steps its type, rail width, control height, and workspace padding up at 1700, 2100, 2600, and 3200 CSS pixels, so a larger desktop panel shows a larger interface instead of the same interface further away.

### Desktop shell (Wails v3)

The desktop shell is `desktop/wails`, a separate Go module. It links Wails v3
and boots the core in its own process, so it needs no sidecar build step and no
Rust toolchain:

```bash
bun run web:build
(cd desktop/wails && GOWORK=off go build -tags production,webassets -o bin/g0litellama-desktop .)
(cd desktop/wails && GOWORK=off go run -tags production,webassets .)
```

`-tags webassets` embeds `web/dist` in the shell, which serves the page from its
own process. A shell built without it returns `503` on UI routes.

Use [the desktop debugging guide](docs/desktop-debugging.md) for development
mode, the loopback origin, and the webview inspector.

The shell creates the tray before the platform event loop starts. It boots the
core asynchronously after the event loop starts. Once the core reports
readiness, the shell creates the main window with its final URL and session
fragment. Cold model verification has no arbitrary shell deadline, and tray Quit
remains available. Closing the window hides it; the tray exposes Show, Hide,
and Quit. Quit cancels the core, waits at most twenty seconds, and exits.
macOS Cmd+Q uses the same path. A second launch focuses the existing window
instead of booting a second core.

The macOS and Windows apps draw their own full-width title bar and outer border. Drag the title area to move the window.
The system title bar stays available until the app has drawn its controls.
Close hides the window and keeps the core running. Use Quit to stop the application.
The workbench shows slim scrollbars while scrolling and hides them at rest.
Folder selection and application quit use authenticated core routes.

Run the desktop checks with:

```bash
bun run web:check
scripts/check-desktop.sh
python3 scripts/check-rust-free.py
scripts/desktop-lifecycle-e2e.sh
python3 scripts/check-openapi.py
```

The lifecycle script builds the shell, launches it headless with a temporary
application home, and asserts one process, one loopback listener, no child core
process, and a clean SIGTERM exit with no residue. It skips when the platform
libraries are missing and does not cover window, tray, dialog, or Cmd+Q
behaviour.

Native UI inspection and capture use Codex Computer Use with the Wails window
and platform webview inspector. Follow [the debugging guide](docs/desktop-debugging.md).
The headless lifecycle gate does not replace these native checks. Current
receipts and screenshot provenance are recorded in
[desktop acceptance](docs/desktop-acceptance.md).

No first-party Rust source, Cargo project, Tauri dependency, or Rust compiler
requirement remains. Frontend build dependencies include tools written in Rust;
removing Tauri does not remove those packaged tools.

See [docs/desktop.md](docs/desktop.md) for prerequisites, build, session
token handling, installation and CLI access, and the lifecycle contract.
Historical Tauri evidence is in
[docs/desktop-acceptance.md](docs/desktop-acceptance.md); it does not describe
this shell.

## Install And Setup

On the desktop **Create account** screen, keep the suggested application home or choose its parent folder.
To set separate locations for models, runtimes, the LiteRT-LM cache, or the llama.cpp cache, select **Override the other storage folders**.
Change only the folders you want to override. Select **Create account** to open the workspace with those paths immediately.

Setup opens after sign-in or account creation while any setup step is open.
Check the current application home and use **Change folders** to open Storage.
Select **Install recommended** on Setup to start each missing runtime and model task.
Retry any failed item on its own. Select **Launch** to start the first Main runner.
When the runner is ready, select **Open Chat** to send the first message.
After Setup completes, the app opens Runners. Open Setup again from Settings, Maintenance.

| Command | Result |
| --- | --- |
| `g0litellama setup` | Create the account if needed, choose folders, and print the checks and start command. |
| `g0litellama paths` | Print all five effective folders and their sources. |
| `g0litellama paths --home DIR --models DIR --runtimes DIR --litert-cache DIR --llama-cache DIR` | Save the named folders. Each option is optional. |
| `g0litellama check` | Print the `uv` state, hardware, runtime candidates, and recommended set. |

Use Library to install and select runtimes or download models.
Open **Library → Models** to see the active model folder. Copy a model into that folder or any subfolder.
Inventory refreshes while open. Use **Rescan** to refresh immediately.
Inventory includes unfamiliar formats and models without an installed runtime.
Compatible models copied by hand or downloaded before ownership receipts remain available to New runner.
Manage those files in the displayed folder. Library offers Delete for unchanged files with a matching download receipt.
Open **Library → Suggestions** for the built-in downloads.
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

1. In Library, download an EmbeddingGemma 2 model and install its runtime.
2. Open New runner and launch the model with the Embedding role.
3. Open Tools, Embeddings.
4. Select the running Embedding runner.
5. Enter text or add a supported media file.
6. Select Create embedding.
7. Select Copy JSON.

The panel combines ordered files and optional text into one embedding.
It holds files in memory and supports request cancellation.
Combined text and files must fit within 20 MiB and 16 parts.
The API additionally supports ordered batches; see [the media contract](API.md#embeddinggemma-2-media-inputs).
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
[System One API](API.md#system-one-decisions) · [Julia-1 weights](https://huggingface.co/ggml-org/Julia-1-GGUF/tree/main)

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
Follow [the debugging guide](docs/desktop-debugging.md).

## API

See `API.md`. API changes must update `API.md` in the same change, including
HTTP routes, WebSocket messages, action types, proxy routing, request/response
schemas, and API error behavior.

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

## Security / Trust Boundary

The control API is a single-operator surface. A session can run caller-supplied commands with the core user's privileges.
The OpenAI API key grants access to inference routes only.

The core binds to `127.0.0.1:9379` by default. For direct LAN access, set an explicit peer policy in the [service configuration](docs/headless-service.md#direct-lan-access). The legacy `-allow-unsafe-bind` flag permits a non-loopback address without a service file.
Traffic is unencrypted without a TLS proxy or a tunnel.
Keep passwords, API keys, and session tokens out of logs, URLs, and test artifacts.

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
models/llamacpp/decision/Julia-1-Q8_0.gguf
```

Install can download catalog models from Hugging Face or a configured Nextcloud
public share. The default set is Gemma 4 LiteRT-LM for main chat, Qwen3
Embedding IQ4 on llama.cpp, and Qwen3 Reranker Q4_K_M on llama.cpp.

## License

g0liteLLaMa is licensed under the GNU General Public License, version 3 or any
later version (GPL-3.0-or-later). See [LICENSE](LICENSE).
Third-party code retains its upstream license terms. See
[Third-party notices](THIRD_PARTY_NOTICES.md).
