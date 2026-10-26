# g0liteLLaMa

Localhost-only Go TUI/API workbench for managing LiteRT-LM and llama.cpp
runners. The repo also contains a Svelte command shell and a small Tauri 2
desktop companion. Workspace parity remains incremental; the desktop shell
does not replace the TUI.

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
- `desktop/` - Tauri 2 window, tray, approved native dialogs, and sidecar owner.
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
do not create checksum manifests or signatures. Desktop packaging is separate
and native. Linux stages Tauri-generated AppImage, deb, and rpm files when the
required package backends exist. Windows stages native x64 NSIS and MSI
installers. AUR packaging, signing, an updater, and store publication are not
configured. Generated artifacts are ignored and are not part of a checkout.

## Fresh Windows or Linux Checkout

No binary release is currently published in
[GitHub Releases](https://github.com/KRZ303/g0liteLLaMa/releases). Build from
an authenticated source checkout, or copy a trusted host artifact from another
builder. A local `dist/` directory does not prove remote publication.

The CLI/TUI path needs Git and Go 1.27.3 or newer. It does not need Bun, Rust,
or the desktop prerequisites. The helpers build all six raw target directories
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

Desktop packages require the complete native toolchain described below.
Windows builds unsigned x64 NSIS and MSI installers, including for x64
emulation on Windows ARM. Linux builds unsigned AppImage, deb, and rpm outputs
when Tauri emits them. Linux native bundle acceptance remains incomplete.
Installers do not add the CLI to `PATH`.

## Developer Quickstart

Run these commands from the repository root. The CLI/TUI needs Go 1.27.3 or
newer. The desktop companion additionally needs Bun 1.4.4, Rust 1.95 or newer,
and the native Tauri prerequisites for the host platform.

### Linux (Debian or Ubuntu)

1. Install dependencies:

```bash
sudo apt update
sudo apt install -y \
  build-essential curl wget file unzip \
  libwebkit2gtk-4.1-dev libxdo-dev libssl-dev \
  libayatana-appindicator3-dev librsvg2-dev

# Install the current stable Go toolchain from the official distribution.
GO_VERSION="$(curl -fsSL 'https://go.dev/VERSION?m=text' | sed -n '1p')"
GO_ARCH="$(dpkg --print-architecture)"
curl -fLO "https://go.dev/dl/${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf "${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
rm "${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
export PATH="/usr/local/go/bin:$PATH"

curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs |
  sh -s -- -y
. "$HOME/.cargo/env"

curl -fsSL https://bun.com/install |
  bash -s "bun-v1.4.4"
export PATH="$HOME/.bun/bin:$PATH"

bun install --frozen-lockfile
```

Persist `/usr/local/go/bin` and `$HOME/.bun/bin` in your shell `PATH`. For
another Linux distribution, use its package names from the
[Tauri prerequisites](https://v2.tauri.app/start/prerequisites/).

2. Build debug:

```bash
# CLI/TUI
./build-debug.sh

# Desktop sidecar and native development app
./desktop.sh
```

`desktop:dev` stays attached and runs the desktop app. Stop it with `Ctrl+C`.

3. Build release:

```bash
# Thin CLI/TUI release artifacts
./build-release.sh

# Unsigned native desktop packages for this Linux host
./desktop-build.sh
```

Desktop output is under `dist/desktop-<target>/`. Build Linux packages on the
oldest supported distribution because newer glibc builds may not run on older
systems.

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

# Release desktop AppImage
TARGET="$(rustc -vV | awk '/^host:/ { print $2 }')"
chmod +x "dist/desktop-$TARGET/"*.AppImage
"dist/desktop-$TARGET/"*.AppImage
```

Alternatively install the generated Debian package with
`sudo apt install ./dist/desktop-"$TARGET"/*.deb`.

6. Useful checks:

```bash
go version
rustc --version
bun --version
scripts/validate.sh
bun run web:check
bun run desktop:check
cargo test --manifest-path desktop/src-tauri/Cargo.toml
```

### Windows (PowerShell)

1. Install dependencies:

```powershell
winget install --exact --id GoLang.Go
winget install --exact --id Rustlang.Rustup
winget install --exact --id Microsoft.VisualStudio.2022.BuildTools `
  --override "--wait --passive --add Microsoft.VisualStudio.Workload.VCTools --includeRecommended"

iex "& {$(irm https://bun.com/install.ps1)} -Version 1.4.4"
```

Restart PowerShell so the new tools are on `PATH`, then run:

```powershell
rustup toolchain install stable-x86_64-pc-windows-msvc
rustup default stable-x86_64-pc-windows-msvc
bun install --frozen-lockfile
```

The release target is x64, including on Windows on ARM. Windows 10 1803 and
newer normally include WebView2. If MSI creation reports `light.exe` or
VBSCRIPT errors, enable the Windows VBSCRIPT optional feature as described in
the [Tauri Windows prerequisites](https://v2.tauri.app/start/prerequisites/#windows).

2. Build debug:

```powershell
# CLI/TUI
.\build-debug.ps1

# Desktop sidecar and native development app
.\desktop.ps1
```

`desktop:dev` stays attached and runs the desktop app. Stop it with `Ctrl+C`.

3. Build release:

```powershell
# Thin CLI/TUI release artifacts
.\build-release.ps1

# Native x64 NSIS/MSI desktop installers
.\desktop-build.ps1
```

Desktop installers are under
`dist\desktop-x86_64-pc-windows-msvc\`.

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

# Build and install the desktop app
.\desktop-install.ps1

# Build, install, and run the desktop app
.\desktop-release.ps1
```

6. Useful checks:

```powershell
go version
rustc --version
bun --version
go test ./...
bun run web:check
bun run desktop:check
cargo test --manifest-path desktop/src-tauri/Cargo.toml
```

### macOS

1. Install dependencies:

```bash
xcode-select --install
brew install go

curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs |
  sh -s -- -y
. "$HOME/.cargo/env"

curl -fsSL https://bun.com/install |
  bash -s "bun-v1.4.4"
export PATH="$HOME/.bun/bin:$PATH"

bun install --frozen-lockfile
```

The commands assume [Homebrew](https://brew.sh/) is installed. Persist
`$HOME/.bun/bin` in your shell `PATH`.

2. Build debug:

```bash
# CLI/TUI
./build-debug.sh

# Desktop sidecar and native development app
./desktop.sh
```

`desktop:dev` stays attached and runs the desktop app. Stop it with `Ctrl+C`.

3. Build release:

```bash
# Thin CLI/TUI release artifacts
./build-release.sh

# Unsigned native .app and development .dmg for this Mac
./desktop-build.sh
```

Desktop output is under `dist/desktop-<target>/`.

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

# Build and install the desktop app
./desktop-install.sh

# Build, install, and run the desktop app
./desktop-release.sh
```

6. Useful checks:

```bash
go version
rustc --version
bun --version
scripts/validate.sh
bun run web:check
bun run desktop:check
cargo test --manifest-path desktop/src-tauri/Cargo.toml
scripts/desktop-packaged-smoke.sh
```

Release bundles are unsigned. Signing, notarization, updater, and store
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
These modes select the standalone core binary. `--desktop` and
`--desktop-service` also select the core binary.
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
--desktop          # launch the installed desktop companion and exit
--desktop-service  # internal companion-owned service; not for normal users
-desktop-dev-origin http://127.0.0.1:5173
-allow-unsafe-bind  # unsafe: do not expose this project to LAN clients
```

The `g0litellama-tui` binary starts the interactive TUI without a mode flag.
Its `--headless` mode runs the embedded core. The standalone `g0litellama`
binary runs headless by default and preserves default-runner startup for
automation. `--desktop` finds `g0litellama-desktop` beside the core executable,
in its application-bundle/release locations, then `PATH`, starts it, and exits.
`--desktop-service` is the internal companion-owned mode: it binds
loopback on an ephemeral port by default, restores persisted state without
starting managed runners, never initializes Bubble Tea, and stops gracefully on
stdin EOF or a line containing `quit`. It fails before readiness if its SQLite
path, open, or replay is degraded instead of starting with empty state. The
installed desktop may therefore contain the user-facing companion plus the
internal Go service executable.

Desktop-service writes one JSON readiness line to stdout before normal service
logs. It contains protocol version `1`, PID, exact base URL, and a fresh
one-time capability. The companion exchanges that capability at
`POST /g0litellama/v1/desktop/session` for a host-only, `HttpOnly`,
`SameSite=Strict` session cookie. Desktop REST, SSE, WebSocket, and `/v1/*`
traffic require the cookie; normal TUI/headless API compatibility is unchanged.
Never log, persist, or place the capability/session in a URL or browser storage.

Registered production UI assets are served from the same Go listener. A phase-1
Go-only build has no compiled SPA and returns a clear `503` for UI routes while
API routes remain available. Vite access is development-only and requires one
exact HTTP loopback `-desktop-dev-origin` whose host literal matches the
readiness base URL; HTTPS, wildcards, remote hosts, and arbitrary origins are
not accepted.

### Web command-shell foundation

Install the pinned frontend toolchain from the one root lockfile:

```bash
bun install --frozen-lockfile
```

For browser development, start desktop-service with the exact Vite origin:

```bash
go run ./cmd/g0litellama --desktop-service \
  -desktop-dev-origin http://127.0.0.1:5173
```

Use the readiness record's `baseURL` for Vite:

```bash
VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:<readiness-port> bun run web:dev
```

If the service requests authentication, paste the readiness record's one-time
capability into the development-only password field. The shell exchanges it in
the bounded session POST, clears it from memory, and never puts it in a URL or
browser storage. Production builds omit this development form; the Tauri
companion will own the exchange.

The release builders run a fresh `web:build` and compile Go with the
`webassets` build tag. Plain `go test` and Go-only development builds use no
generated frontend, so stale `web/dist` output cannot enter them.

The September 26 candidate `a1be33b` emits 454,984 JS/CSS bytes, or 114,028 bytes with gzip-9 (111.4 KiB).
Bundled fonts are separate assets.
Three unlocked native macOS arm64 starts measured a 5,910.25 ms median to the owned Go listener, above the 300–650 ms soft target.
Median controller-plus-sidecar RSS was 110.3 MiB after five seconds, within the historical soft range.
The earlier locked-host median was 5,162.54 ms; neither measurement establishes authenticated interactive time.
WU-16 accepted the declared macOS scope after independent review, native observations, and shutdown checks.
See `docs/desktop-acceptance.md` for exact source, artifact hashes, physical runtime results, and measurement limits.

The shell has two independent appearance axes. The Theme control selects
`system`, `dark`, or `light` and writes `data-theme` on the root element. The
Accent control selects `bone`, `iris`, or `peony` and writes `data-accent`. Only
the accent, its hover/selection washes, and its ambient bloom change with the
accent; the ground, role, and status colours stay fixed. Both choices persist in
`localStorage`. The shell also steps its type, rail width, control height, and workspace padding up at 1700, 2100, 2600, and 3200 CSS pixels, so a larger desktop panel shows a larger interface instead of the same interface further away.

### Tauri desktop companion

Build the production web assets and the target-suffixed Go sidecar before
starting the native shell in development:

```bash
bun run web:build
scripts/build-desktop-sidecar.sh
bun run desktop:dev
```

Use [the Tauri MCP debugging guide](docs/tauri-mcp-debugging.md) for live
desktop inspection and screenshot regeneration.

The Tauri process starts only that packaged sidecar with `--desktop-service`,
validates its one-record readiness handshake, exchanges the capability, checks
the authenticated health route, and then navigates the main window to the
same-origin Go service. Closing the window hides it; the tray exposes only
Show, Hide, and Quit. Quit first writes `quit` to the owned child, then applies
a bounded kill fallback and waits for termination. A second companion launch
focuses the existing window instead of starting a second service.

The renderer bridge contains only folder selection, service retry, application
quit, and typed bootstrap-status events. It cannot choose executables or invoke
generic shell, filesystem, process, or HTTP operations.

Run the desktop checks with:

```bash
bun run desktop:check
cargo test --manifest-path desktop/src-tauri/Cargo.toml
scripts/desktop-lifecycle-e2e.sh
```

Build an unsigned native development bundle on the current platform:

```bash
scripts/build-desktop.sh dist aarch64-apple-darwin
scripts/build-desktop.sh dist x86_64-apple-darwin
```

Native Windows uses `scripts/build-desktop.ps1 -OutDir dist -Target
x86_64-pc-windows-msvc`. Builders use explicit target triples, print every
artifact path, and keep generated bundles separate from the thin CLI output of
`scripts/build-release.*`. Signing, notarization, an updater, and store
publication are not configured.

See [docs/desktop.md](docs/desktop.md) for installation/CLI access, the trust
boundary, build inputs, lifecycle contract, and platform support. Historical
native, accessibility, security, and performance evidence is in
[docs/desktop-acceptance.md](docs/desktop-acceptance.md).

## Install And Setup

CLI release users run `g0litellama-tui` for the interactive application or
`g0litellama` for the headless API. Desktop bundles contain the internal core
companion described above. Use Install for the application home, runtime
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
shared task progress. Browser users enter absolute writable directories;
Tauri adds only its approved folder picker and submits the selected path to the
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
no allow-list. TUI/headless compatibility mode has no authentication; desktop
service mode requires its per-launch session. Any authorized client, or any
client that can reach a legacy-mode port, can launch arbitrary local commands
with the privileges of the server process.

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
