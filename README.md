# g0liteLLaMa

Localhost-only Go TUI/API workbench for managing LiteRT-LM and llama.cpp
runners. The repo also contains a Svelte command shell and a small Tauri 2
desktop companion. Workspace parity remains incremental; the desktop shell
does not replace the TUI.

The repo root is the Go module. There is no nested project directory. Root
scripts install, configure, launch, clean, test, and build the native TUI/API
process directly.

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

Desktop companion bundles are a separate matrix owned by
`scripts/build-desktop.*`; packaging (deb, rpm, AUR) is not provided.

## Developer Quickstart

Run these commands from the repository root. The CLI/TUI needs Go 1.26.4 or
newer. The desktop companion additionally needs Bun 1.3.14, Rust 1.85 or newer,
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
  bash -s "bun-v1.3.14"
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
bun run desktop:prepare
bun run desktop:dev
```

`desktop:dev` stays attached and runs the desktop app. Stop it with `Ctrl+C`.

3. Build release:

```bash
# Thin CLI/TUI release for this Linux host
CLI_DIR="dist/g0litellama-linux-$(go env GOARCH)"
mkdir -p "$CLI_DIR"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o "$CLI_DIR/g0litellama" ./cmd/g0litellama

# Unsigned native desktop packages for this Linux host
TARGET="$(rustc -vV | awk '/^host:/ { print $2 }')"
scripts/build-desktop.sh dist "$TARGET"
```

Desktop output is under `dist/desktop-$TARGET/`. Build Linux packages on the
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
./dist/g0litellama-linux-"$(go env GOARCH)"/g0litellama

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

iex "& {$(irm https://bun.com/install.ps1)} -Version 1.3.14"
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
bun run desktop:prepare
bun run desktop:dev
```

`desktop:dev` stays attached and runs the desktop app. Stop it with `Ctrl+C`.

3. Build release:

```powershell
# Thin CLI/TUI release artifacts
.\build-release.ps1

# Native x64 NSIS/MSI desktop installers
.\scripts\build-desktop.ps1 `
  -OutDir dist `
  -Target x86_64-pc-windows-msvc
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

# Run the generated desktop installer
$Installer = Get-ChildItem `
  .\dist\desktop-x86_64-pc-windows-msvc\ `
  -Filter *.exe |
  Select-Object -First 1
Start-Process -FilePath $Installer.FullName -Wait
```

Launch the installed desktop app from the Start menu.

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
  bash -s "bun-v1.3.14"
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
bun run desktop:prepare
bun run desktop:dev
```

`desktop:dev` stays attached and runs the desktop app. Stop it with `Ctrl+C`.

3. Build release:

```bash
# Thin CLI/TUI release artifacts
./build-release.sh

# Unsigned native .app and development .dmg for this Mac
TARGET="$(rustc -vV | awk '/^host:/ { print $2 }')"
scripts/build-desktop.sh dist "$TARGET"
```

Desktop output is under `dist/desktop-$TARGET/`.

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

# Open the generated development DMG
TARGET="$(rustc -vV | awk '/^host:/ { print $2 }')"
open "dist/desktop-$TARGET/"*.dmg

# After copying the app to Applications
open /Applications/g0liteLLaMa.app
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
--desktop          # launch the installed desktop companion and exit
--desktop-service  # internal companion-owned service; not for normal users
-desktop-dev-origin http://127.0.0.1:5173
-allow-unsafe-bind  # unsafe: do not expose this project to LAN clients
```

The executable has four mutually exclusive launch modes. No mode flag preserves
the interactive TUI. `--headless` preserves automation startup, including the
legacy default runner. `--desktop` finds `g0litellama-desktop` beside the Go
executable, in its application-bundle/release locations, then `PATH`, starts it,
and exits. `--desktop-service` is the internal companion-owned mode: it binds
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

The phase-10 production JS+CSS measurement is 322,816 bytes uncompressed and
91,843 bytes gzip (89.7 KiB): JS is 250,357 / 76,404 bytes and CSS is 72,459 /
15,439 bytes. This remains below the 180-300 KB compressed soft target; locally
bundled font files are separate assets selected by Unicode range. Exact
methodology and process measurements are in `docs/desktop-acceptance.md`.

### Tauri desktop companion

Build the production web assets and the target-suffixed Go sidecar before
starting the native shell in development:

```bash
bun run web:build
scripts/build-desktop-sidecar.sh
bun run desktop:dev
```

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
boundary, build inputs, lifecycle contract, and platform support. The current
native, accessibility, security, and performance evidence is in
[docs/desktop-acceptance.md](docs/desktop-acceptance.md).

## Install And Setup

CLI-only release users run the `g0litellama` executable; desktop bundles may
also contain the internal companion described above. Use Install for the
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

The Benchmark workspace runs any configured main, embedding, or reranking
runner against the built-in 24-document/12-query synthetic retrieval dataset.
It reports Hit@1, Recall@3, MRR, nDCG@10, throughput, p50/p95 latency, and every
query's relevant-document rank. Embedding runs use the documented asymmetric
retrieval prefixes; main runners use the `/v1/rerank` chat adapter.
The default embedding model is Qwen3 Embedding IQ4 on llama.cpp; LiteRT-LM's
OpenAI-compatible server does not expose `/v1/embeddings`.
The desktop Benchmarks workspace uses the same Go benchmark service and task
engine as the TUI. Results survive renderer hide, reload, and reconnect for the
life of the Go service, but are intentionally cleared by a full service restart.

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

Chat uses one versioned persisted session schema across the TUI and desktop
web UI. Legacy TUI and API-observed sessions migrate without dropping history.
Mutations use per-session revisions so stale writes return `409` instead of
silently replacing newer messages. Partial assistant output survives cancel,
disconnect, or restart as `interrupted` and is not reused as completed model
context.

The desktop sends inference through typed concrete-runner chat, embeddings,
and rerank routes. A selected session runner does not change global role routes,
and the renderer cannot supply an upstream URL or arbitrary path. Streaming
chat remains renderer-owned: fetch carries OpenAI-compatible SSE tokens,
AbortController cancels the request, and durable events invalidate the shared
session projection.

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
