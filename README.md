# g0liteLLaMa

Localhost-only Go TUI/API workbench for managing LiteRT-LM and llama.cpp
runners. The repo also contains a Svelte command shell and a single-process Go
desktop shell built on Wails v3. Workspace parity remains incremental; the
desktop shell does not replace the TUI.

The repo root is the Go module. There is no nested project directory. Root
scripts install, configure, launch, clean, test, and build the native TUI/API
process directly.

## Current Status And Next Work

The approved work order is in [docs/roadmap.md](docs/roadmap.md).
Resume its active Loop Factory spec before selecting later work.
The September 6 review confirmed a clean baseline at `757df33` and no published
GitHub release, tag, or Actions workflow. These are dated observations.

WU-12 is accepted. Its real default-cache receipt is recorded in
[the LiteRT decision log](docs/litert-015-decision-log.md#2026-08-27-physical-default-cache-acceptance).
WU-13 remains blocked by external capability prerequisites.
WU-14 request correctness and WU-15 desktop contracts are accepted.
WU-16 accepted source candidate `a1be33b` for the declared native macOS scope.
WU-17 distribution remains blocked pending target access and distribution authority.

The process listens on `127.0.0.1:9379` by default, exposes native control
routes under `/g0litellama/v1/*`, and proxies OpenAI-compatible `/v1/*`
requests to the selected runner. It is a local operator tool, not a LAN
service.

## Layout

- `cmd/` - Go entry points.
- `desktop/wails/` - Wails v3 shell module: window, tray, in-process core, and native commands.
- `internal/` - runtime, proxy, server, supervisor, TUI, and store code.
- `web/` - Svelte 5, strict TypeScript, Vite, and Tailwind desktop/web shell.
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

## Platform Support

`scripts/build-release.sh` (and its PowerShell twin `scripts/build-release.ps1`)
builds exactly these CLI/TUI release targets:

| Target | Artifact directory | Binaries |
| --- | --- | --- |
| `darwin/arm64` | `dist/g0litellama-darwin-arm64/` | `g0litellama`, `g0litellama-tui` |
| `darwin/amd64` | `dist/g0litellama-darwin-amd64/` | `g0litellama`, `g0litellama-tui` |
| `linux/amd64` | `dist/g0litellama-linux-amd64/` | `g0litellama`, `g0litellama-tui` |
| `linux/arm64` | `dist/g0litellama-linux-arm64/` | `g0litellama`, `g0litellama-tui` |
| `windows/amd64` | `dist/g0litellama-windows-amd64/` | `g0litellama.exe`, `g0litellama-tui.exe` |
| `windows/arm64` | `dist/g0litellama-windows-arm64/` | `g0litellama.exe`, `g0litellama-tui.exe` |

Every target is a pure `CGO_ENABLED=0` cross-compile, so any one host builds
the whole matrix. `install.sh` refuses immediately, with a non-zero exit, on a
host outside this list instead of running to a clean exit with no binary.

Release binaries are version-stamped with `-ldflags "-X main.version=..."`.
The version is `G0LITELLAMA_VERSION` when set, otherwise
`git describe --tags --always --dirty`, otherwise `dev`. Both binaries report
it:

```bash
./dist/g0litellama-linux-"$(go env GOARCH)"/g0litellama -version
./dist/g0litellama-linux-"$(go env GOARCH)"/g0litellama-tui -version
```

CLI/TUI builders create raw directories, not archives or system packages. They
do not create checksum manifests or signatures. The desktop shell ships as one
Go binary beside the core binary; the desktop builders stage an unsigned app
bundle and no installer package. The previous Tauri AppImage, deb, rpm, NSIS,
and MSI outputs were removed with the Rust shell. AUR packaging, signing, an
updater, and store publication are not configured. Generated artifacts are
ignored and are not part of a checkout.

## Fresh Windows or Linux Checkout

No binary release is currently published in
[GitHub Releases](https://github.com/KRZ303/g0liteLLaMa/releases). Build from
an authenticated source checkout, or copy a trusted host artifact from another
builder. A local `dist/` directory does not prove remote publication.

The CLI/TUI path needs Git and Go 1.27.3 or newer. It does not need Bun or the
desktop shell prerequisites. The helpers build all six raw target directories
under `dist/`. They do not install g0liteLLaMa into `PATH` or download a runtime
or model.

Linux:

```bash
git clone https://github.com/KRZ303/g0liteLLaMa.git
cd g0liteLLaMa
./install.sh
./dist/g0litellama-linux-"$(go env GOARCH)"/g0litellama-tui
```

Windows PowerShell:

```powershell
git clone https://github.com/KRZ303/g0liteLLaMa.git
Set-Location .\g0liteLLaMa
.\install.ps1
.\launch-g0litellama.ps1
```

The application ships without models or inference runtimes. Managed LiteRT-LM
installation also requires
[`uv`](https://docs.astral.sh/uv/getting-started/installation/). Install it
before opening the application-managed Install flow:

```bash
# Linux
curl -LsSf https://astral.sh/uv/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
uv --version
```

```powershell
# Windows PowerShell
winget install --exact --id astral-sh.uv
uv --version
```

Runtime availability differs by host:

| Host | Managed LiteRT-LM 0.18.1 | Managed llama.cpp | First main-model choice |
| --- | --- | --- | --- |
| Linux amd64 or arm64 with glibc 2.27+ | Yes | Yes | Use LiteRT or a GGUF model with llama.cpp. |
| Windows amd64 | Yes | Yes | Use LiteRT or a GGUF model with llama.cpp. |
| Windows arm64 | No | Yes | Use a GGUF model with the Windows arm64 llama.cpp runtime. |

The default embedding and reranking models use llama.cpp. Managed llama.cpp
pins release `b11669` on every host; Linux uses the official Ubuntu builds,
which need a compatible glibc and the driver stack for the chosen GPU backend.
LiteRT can also serve the optional EmbeddingGemma model on every managed LiteRT
platform; see the Benchmark section.

The LiteRT-LM 0.18.1 API publishes `manylinux_2_27` wheels, but no musl wheel.
Managed LiteRT therefore does not support Alpine or another musl-based Linux.
This boundary does not restrict the pure-Go CLI/TUI binaries. See the
[0.18.1 release files](https://pypi.org/project/litert-lm-api/0.18.1/#files).

Complete the first inference setup inside the application:

1. Open Install.
2. Choose the application home and model folder.
3. Install one compatible runtime.
4. Download one compatible main model.
5. Open Setup and run the application-managed backend probe.
6. Open Launch and start the runner.

Desktop builds use the shell toolchain described below. There are no current
desktop installers: the Tauri packaging outputs were removed with the Rust
shell, and native Linux and Windows shell builds have not been produced for the
Wails port yet. A desktop installation today is a directory containing
`g0litellama-desktop` and `g0litellama`.

## Developer Quickstart

Run these commands from the repository root. The CLI/TUI needs Go 1.27.3 or
newer. The desktop shell additionally needs Bun 1.4.4 for the frontend build,
Xcode command line tools on macOS, GTK4 and WebKitGTK 6 development packages on
Linux, and the WebView2 runtime on Windows. No Rust toolchain is required.

### Linux (Debian or Ubuntu)

1. Install dependencies:

```bash
sudo apt update
sudo apt install -y \
  build-essential curl wget file unzip \
  libgtk-4-dev libwebkitgtk-6.0-dev

# Install the current stable Go toolchain from the official distribution.
GO_VERSION="$(curl -fsSL 'https://go.dev/VERSION?m=text' | sed -n '1p')"
GO_ARCH="$(dpkg --print-architecture)"
curl -fLO "https://go.dev/dl/${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf "${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
rm "${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
export PATH="/usr/local/go/bin:$PATH"

curl -fsSL https://bun.com/install |
  bash -s "bun-v1.4.4"
export PATH="$HOME/.bun/bin:$PATH"

bun install --frozen-lockfile
```

Persist `/usr/local/go/bin` and `$HOME/.bun/bin` in your shell `PATH`. Wails
links GTK 4 and WebKitGTK 6 through cgo, so the development packages and a C
toolchain are required. Other distributions use their own package names for the
same libraries.

2. Build debug:

```bash
# CLI/TUI
./build-debug.sh

# Desktop shell: builds from source and runs against Vite
./desktop.sh
```

`desktop.sh` stays attached. Stop it with `Ctrl+C`.

3. Build release:

```bash
# Thin CLI/TUI release artifacts
./build-release.sh

# Unsigned desktop bundle for this Linux host
./desktop-build.sh
```

The desktop bundle is under `dist/desktop-<target>/g0liteLLaMa/` and holds
`g0litellama-desktop` plus `g0litellama`. There is no package, archive, or
checksum manifest.

4. Clean:

```bash
# Preview first. The real clean deletes every ignored and untracked file
# except models/.
git clean -ndx -e models/
./clean.sh
```

5. Run:

```bash
# Debug CLI/TUI
./debug-g0litellama.sh

# Rebuild and run debug CLI/TUI
./g0litellama.sh

# Release CLI/TUI
./launch-g0litellama.sh

# Desktop shell
(cd desktop/wails && GOWORK=off go run -tags production,webassets .)
```

6. Useful checks:

```bash
go version
bun --version
scripts/validate.sh
bun run web:check
(cd desktop/wails && GOWORK=off go vet ./...)
```

### Windows (PowerShell)

1. Install dependencies:

```powershell
winget install --exact --id GoLang.Go
iex "& {$(irm https://bun.com/install.ps1)} -Version 1.4.4"
```

Restart PowerShell so the new tools are on `PATH`, then run:

```powershell
bun install --frozen-lockfile
```

Windows 10 1803 and newer normally include WebView2, which the Wails shell
requires. No Rust toolchain and no Visual Studio build tools are needed.

2. Build debug:

```powershell
# CLI/TUI
.\build-debug.ps1

# Desktop shell: builds from source and runs against Vite
.\desktop.ps1
```

`desktop.ps1` stays attached. Stop it with `Ctrl+C`.

3. Build release:

```powershell
# Thin CLI/TUI release artifacts
.\build-release.ps1

# Unsigned desktop bundle for this host
.\desktop-build.ps1
```

The desktop bundle is under `dist\desktop-x86_64-pc-windows-msvc\g0liteLLaMa\`
and holds `g0litellama-desktop.exe` plus `g0litellama.exe`. There is no NSIS
installer, MSI package, or checksum manifest.

4. Clean:

```powershell
# Preview first. The real clean deletes every ignored and untracked file
# except models/.
git clean -ndx -e models/
.\clean.ps1
```

5. Run:

```powershell
# Debug CLI/TUI
.\debug-g0litellama.ps1

# Rebuild and run debug CLI/TUI
.\g0litellama.ps1

# Release CLI/TUI
.\launch-g0litellama.ps1

# Desktop shell
Push-Location desktop\wails
$env:GOWORK = "off"
go run -tags production,webassets .
Pop-Location
```

6. Useful checks:

```powershell
go version
bun --version
go test ./...
bun run web:check
Push-Location desktop\wails; $env:GOWORK = "off"; go vet ./...; Pop-Location
```

There is no Windows installer package. `desktop-install.ps1` copies the staged
bundle into `%LOCALAPPDATA%\g0liteLLaMa`; it does not create a system
installation or add the CLI to `PATH`.

### macOS

1. Install dependencies:

```bash
xcode-select --install
brew install go

curl -fsSL https://bun.com/install |
  bash -s "bun-v1.4.4"
export PATH="$HOME/.bun/bin:$PATH"

bun install --frozen-lockfile
```

The commands assume [Homebrew](https://brew.sh/) is installed. Persist
`$HOME/.bun/bin` in your shell `PATH`. Xcode command line tools provide the C
toolchain and the Cocoa/WebKit frameworks the Wails shell links; no Rust
toolchain is needed.

2. Build debug:

```bash
# CLI/TUI
./build-debug.sh

# Desktop shell: builds from source and runs against Vite
./desktop.sh
```

`desktop.sh` stays attached. Stop it with `Ctrl+C`.

3. Build release:

```bash
# Thin CLI/TUI release artifacts
./build-release.sh

# Unsigned macOS app bundle
./desktop-build.sh

# Copy the bundle to /Applications
./desktop-install.sh

# Install, then open it
./desktop-release.sh
```

The bundle is `dist/desktop-<target>/g0liteLLaMa.app`. It contains
`g0litellama-desktop`, `g0litellama`, an icon, and `Info.plist`. There is no
DMG, notarization, or updater.

4. Clean:

```bash
# Preview first. The real clean deletes every ignored and untracked file
# except models/.
git clean -ndx -e models/
./clean.sh
```

5. Run:

```bash
# Debug CLI/TUI
./debug-g0litellama.sh

# Rebuild and run debug CLI/TUI
./g0litellama.sh

# Release CLI/TUI
./launch-g0litellama.sh

# Desktop shell
(cd desktop/wails && GOWORK=off go run -tags production,webassets .)
```

6. Useful checks:

```bash
go version
bun --version
scripts/validate.sh
bun run web:check
(cd desktop/wails && GOWORK=off go vet ./...)
```

Desktop builds are unsigned. Signing, notarization, updater, and store
publication are separate release-operator work.

## Run

```bash
./launch-g0litellama.sh
```

Windows:

```powershell
.\launch-g0litellama.ps1
```

The launcher uses the interactive TUI binary from `dist/` when present. It
falls back to the TUI source module:

```bash
cd tui
go run ./cmd/g0litellama-tui
```

Use `--headless` or `-Headless` for scripts, CI, or any process without a TTY.
These modes select the standalone core binary. `--desktop` starts the companion
binary and exits.
Interactive TUI starts lazy: it does not start a default runtime runner until
one is launched from the wizard. Headless mode preserves default LiteRT runner
startup for automation.

Useful flags:

```text
-addr 127.0.0.1:9379
-app-root /path/to/g0litellama-home
-runtime-exe /path/to/litert-lm
-model-file /path/to/gemma-4-E2B-it.litertlm
-model-id gemma4-litert
-launch-runtime=false
-import-model=false
-runtime-verbose
--headless
--desktop           # launch the installed desktop companion and exit
-allow-unsafe-bind  # unsafe: do not expose this project to LAN clients
```

The `g0litellama-tui` binary starts the interactive TUI without a mode flag.
Its `--headless` mode runs the embedded core. The standalone `g0litellama`
binary runs headless by default and preserves default-runner startup for
automation. `--desktop` finds `g0litellama-desktop` beside the core executable,
in its release directory, in the macOS bundle, or on `PATH`, starts it, and
exits. The companion then boots the core in its own process; there is no
internal service mode, no child executable, and no readiness record.

The desktop shell mints one session token in-process. It hands the token to the
page as `#g0token=<token>`, and the page strips the fragment before its first
request. The page exchanges that bearer token through
`POST /g0litellama/v1/desktop/session` for an `HttpOnly`, `SameSite=Strict`
session cookie. A separate `g0litellama_desktop=1` cookie selects native controls
after reload; it contains no secret and grants no access. HTTP accepts the
bearer token or the session cookie. WebSocket accepts `g0session.<token>` as a
subprotocol or the session cookie. Reload preserves authentication and native
controls. TUI/headless API compatibility is unchanged. Never log the token or
place it in a query string or browser storage.

Registered production UI assets are served from the same Go listener. A Go-only
build has no compiled SPA and returns a clear `503` for UI routes while API
routes remain available, so production shells use `-tags production,webassets`.
Vite access is development-only: `G0LITELLAMA_DESKTOP_DEV=1` loads
`http://127.0.0.1:5173` and boots the core with that exact loopback origin
allowed. HTTPS, wildcards, remote hosts, and arbitrary origins are rejected.

### Web command-shell foundation

Install the pinned frontend toolchain from the one root lockfile:

```bash
bun install --frozen-lockfile
```

For desktop development with hot reload, run one command:

```bash
bun run desktop:dev
```

It builds the shell, starts Vite with `VITE_G0LITELLAMA_ORIGIN` pointing at the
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

The release builders run a fresh `web:build` and compile Go with the
`production,webassets` build tags for the shell. Development uses Vite and
omits `webassets`, so a fresh checkout needs no pre-existing `web/dist`.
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

The page has exactly two native commands: folder selection and application
quit. Both are authenticated core routes. The renderer cannot choose
executables or invoke generic shell, filesystem, process, or HTTP operations.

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

CLI release users run `g0litellama-tui` for the interactive application or
`g0litellama` for the headless API. A desktop bundle contains the Wails shell
plus the core binary. Use Install for the application home, runtime
installs/updates, runtime selection, and model downloads. Use Setup for hardware
readiness, backend probes, and maintenance. These flows do not call
source-checkout scripts.

Application home defaults to `~/.g0liteLLaMa` on every platform and contains
`g0litellama.db`, `litert-runtimes/`, `llama-runtimes/`, runtime selection
markers, and `runtime-config/backends.json`. The model folder defaults to
`<application-home>/models` but can be selected independently. Resolution
precedence is
`-app-root`, `G0LITELLAMA_HOME`, the Install-page choice saved in
`~/.g0liteLLaMa/config.json`, then the default home. Relative flag/environment
paths resolve from the launch directory; `~` expands to the user home.

The desktop Resources workspace uses the same Go services as Install. It shows
effective and saved-next-start storage paths, active overrides, derived
database/runtime paths, platform runtime candidates, catalog integrity, and
shared task progress. Browser users enter absolute writable directories; the
desktop shell adds only its folder picker and submits the selected path to the
same typed host-configuration API. Saving paths never moves existing data.
Runtime/model downloads continue across renderer navigation, reload, and window
hide, then converge from task/SSE state; full application Quit cancels them.
Nextcloud public-share URLs remain renderer-memory/per-download values, and
Hugging Face credentials remain environment-only.

The desktop System workspace uses the same hardware inventory, backend probe,
Launch recovery, maintenance, and backend-override services as Setup. Its
readiness matrix keeps detected hardware, probe evidence, operator override,
and effective Launch state separate. Manual enable is always warned and is not
proof that a backend works. Factory Reset clears database state and backend
probe configuration only, then rebases browser event streams after the reset.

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

Each interactive launch clears transient live runner/model/runtime projections
and tasks, but preserves persisted chat, settings, and durable runner intent.
Managed runners still require an explicit start after restore.
Wizard settings persist independently for each runtime/backend/device profile,
and `Reset Profile` resets only the selected combination. Setup lists devices
detected for every ready backend. Bracketed paste works in focused editors;
multiline editors keep newlines while single-line editors collapse them. Use
the terminal-native `Shift+drag` gesture to select TUI text for copying.
LiteRT boolean launch controls preserve three states: upstream default, on,
and off. Explicit off values survive profile saves and enter the frozen plan.

The Benchmark workspace runs any configured main, embedding, or reranking
runner against the built-in 24-document/12-query synthetic retrieval dataset.
It reports Hit@1, Recall@3, MRR, nDCG@10, throughput, p50/p95 latency, and every
query's relevant-document rank. Embedding runs use the documented asymmetric
retrieval prefixes; main runners use the `/v1/rerank` chat adapter.
The default embedding model remains Qwen3 Embedding IQ4 on llama.cpp.
The optional `embeddinggemma2-litert` model runs EmbeddingGemma 2 through
unmodified LiteRT-LM 0.18.1 on CPU or GPU. It uses a distinct model ID;
existing embedding indexes require re-embedding before switching models.
Native embedding token usage is currently reported as zero by upstream.
Treat that value as unavailable, not a measurement.

The existing `embeddinggemma-litert` model retains its EmbeddingGemma 300M
seq512 path through core LiteRT and the project's server script.
Its gated model download still requires accepted terms and `HF_TOKEN`.
Neither model enables dedicated LiteRT reranking.

Managed LiteRT-LM 0.18.1 installs preserve official source bytes.
The installer verifies pinned module hashes and component versions before
atomically selecting an immutable generation. Failure preserves the previous
runtime and selection. No upstream files are patched.
Disk caches use upstream locations beside imported models; cache modes remain
available. GPU decode synchronization tuning is no longer exposed because
the unmodified runtime does not forward that override.
The desktop Benchmarks workspace uses the same Go benchmark service and task
engine as the TUI. Results survive renderer hide, reload, and reconnect for the
life of the Go service, but are intentionally cleared by a full service restart.

Source checkouts can use the [fresh-checkout helpers](#fresh-windows-or-linux-checkout):

```bash
./install.sh
```

Windows:

```powershell
.\install.ps1
```

The helper offers Go installation when needed and builds release artifacts.
Install `uv` separately before installing a managed LiteRT-LM runtime.
Runtime/model downloads, backend probes, and tests remain separate application
or developer actions.

Source-checkout backend probes can still be run directly:

```bash
./configure.sh
```

Windows:

```powershell
.\configure.ps1
```

Probe results are written to `runtime-config/backends.json` and ignored by Git.
Source-checkout commands are diagnostics and never prove backend readiness.
Only the application-managed probe API can write sealed capability evidence.
Version, alias, executable, and runtime presence checks do not prove readiness.
LiteRT commands launched by `configure.ps1` default to 180 seconds; set
`LITERT_TEST_COMMAND_TIMEOUT_SECONDS` to override them.

## Verification

```bash
scripts/validate.sh
go test ./...
scripts/runtime-backend-e2e.sh
bun run e2e:tui
bun run web:check
bun run web:test
bun run web:build
bun run web:e2e
scripts/build-release.sh dist
scripts/desktop-lifecycle-e2e.sh
(cd desktop/wails && GOWORK=off go vet ./...)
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
bash -n configure.sh install.sh build-release.sh build-debug.sh g0litellama.sh launch-g0litellama.sh debug-g0litellama.sh desktop.sh desktop-build.sh desktop-install.sh desktop-release.sh clean.sh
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

Chat uses one versioned persisted session schema across the TUI and desktop
web UI. Legacy TUI and API-observed sessions migrate without dropping history.
Mutations use per-session revisions so stale writes return `409` instead of
silently replacing newer messages. Partial assistant output survives cancel,
disconnect, or restart as `interrupted` and is not reused as completed model
context.

Desktop and TUI Chat offer managed main runners with Chat capability.
Legacy embedding or reranking sessions retain their history and draft until
the user explicitly selects a main runner. Embedding and reranking remain in
their dedicated workflows.
The desktop sends Chat through the typed concrete-runner route.
A selected session runner does not change global role routes,
and the renderer cannot supply an upstream URL or arbitrary path. Streaming
chat remains renderer-owned: fetch carries OpenAI-compatible SSE tokens,
AbortController cancels the request, and durable events invalidate the shared
session projection.
Invalid Top K and Seed edits stay local and show field errors. Clear a valid
field to request the persisted default.

## Security / Trust Boundary

g0liteLLaMa is a localhost-only project. Do not expose it to your LAN, a
reverse proxy, a VPN, or the public internet. The API is intentionally a
trusted local operator surface, not a multi-user or remotely administered
service.

The runner control API executes caller-supplied commands directly. `POST
/g0litellama/v1/runners` and the `.../start` / `.../restart` actions take
`executable`, `command`, and `commandLine` fields and run them as-is — there is
no allow-list. TUI/headless compatibility mode has no authentication; the
desktop shell requires its in-process bearer session. Any authorized client, or
any client that can reach a legacy-mode port, can launch arbitrary local
commands with the privileges of the server process.

The default startup enforces a loopback bind (`127.0.0.1:9379`, `localhost`, or
`[::1]`) plus strict Origin rejection. Treat the port as a fully trusted,
operator-only surface:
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
