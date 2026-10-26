# Desktop Companion

The desktop build is two processes with one ownership direction:

1. `g0litellama-desktop` owns the native Tauri window and tray.
2. Tauri starts the packaged `g0litellama` sidecar with
   `--desktop-service` and keeps its stdin open.
3. Go binds an ephemeral loopback port and emits one bounded readiness record.
4. Tauri validates protocol, child PID, loopback origin, and capability bounds.
5. Tauri exchanges the one-time capability, installs the host-only HttpOnly
   session cookie, verifies health, and navigates to Go-served web assets.

The capability is never put in a URL, browser storage, diagnostics, or logs.
The renderer receives no generic shell, filesystem, process, or raw HTTP IPC.
Its only native commands are approved folder selection, retry, and quit; Rust
also checks the main-window label and current service origin before acting.

## Build and development

Use the root Bun lockfile and the checked-in Cargo lockfile:

```bash
bun install --frozen-lockfile
bun run web:build
scripts/build-desktop-sidecar.sh
bun run desktop:dev
```

`scripts/build-desktop-sidecar.sh` maps the current or
`TAURI_ENV_TARGET_TRIPLE` Rust target to the matching Go target and writes the
external binary name expected by Tauri under `desktop/src-tauri/binaries/`.
The generated sidecar, Cargo target directory, schemas, and application bundles
are ignored build artifacts.

For a bundle, run `bun run desktop:build`. Models and inference runtimes remain
external and are never embedded in the application.

Release operators use the non-interactive wrappers instead:

```bash
scripts/build-desktop.sh dist aarch64-apple-darwin
scripts/build-desktop.sh dist x86_64-apple-darwin
```

```powershell
.\scripts\build-desktop.ps1 -OutDir dist -Target x86_64-pc-windows-msvc
```

The target must be explicit for release evidence. The wrappers validate the
Cargo/Tauri version, original/generated icons, capability surface, web assets,
target-named Go sidecar format, and resulting installer/bundle. They delete
only their own `dist/desktop-<target>` stage and print the copied artifacts.
macOS emits `.app` and unsigned development `.dmg` outputs; Windows emits its
native installer. The Bash wrapper supports Linux only on native Linux with
the Tauri prerequisites for that distribution (WebKitGTK development files,
GTK, a tray implementation, and the selected package backend).

## Installation, CLI, and application data

The application icon starts `g0litellama-desktop`. The installed
`g0litellama` beside it is the controller sidecar and supports `--desktop` and
`--headless`. The separate thin CLI release provides `g0litellama-tui` for the
terminal UI. Installers do not silently elevate or edit `PATH`.

On macOS, use the command inside the installed bundle directly or make an
explicit user-owned link:

```bash
mkdir -p "$HOME/.local/bin"
ln -s /Applications/g0liteLLaMa.app/Contents/MacOS/g0litellama "$HOME/.local/bin/g0litellama"
```

Add `$HOME/.local/bin` to `PATH` yourself if it is not already present. On
Windows, find the install directory from the application shortcut, invoke its
`g0litellama.exe` directly, or explicitly add that directory to the current
user's `PATH`. No system-wide PATH or elevation is required.

Unsigned development builds trigger normal Gatekeeper or SmartScreen warnings.
They are not notarized, signed, store-ready, or updater-enabled. Obtain them
only from the build output you trust; do not bypass a warning for an artifact
whose source or hash is unknown.

Program files contain only the Tauri controller, embedded UI, icons, and Go
sidecar. Models, runtimes, database, settings, and backend evidence remain in
the existing application home (normally `~/.g0liteLLaMa`, with models under its
configured model folder). Upgrade/reinstall replaces program files only.
Normal uninstall preserves application data; delete that external directory
separately only when intentionally erasing local state and downloaded assets.

## Lifecycle

- App launch starts exactly one packaged Go child.
- A second app launch signals the first instance to show and focus its window.
- Window close hides the WebView without stopping streams or the Go service.
- Tray Show/Hide controls visibility; tray Quit owns normal shutdown.
- Quit writes `quit\n`, waits two seconds, kills only the owned child if needed,
  waits again, and then exits Tauri.
- Unexpected child exit is drained and reported as a recoverable Retry/Copy/Quit
  state. Startup errors never leave a blank window.
- If Tauri exits abruptly, closed sidecar stdin drives Go through its normal
  cleanup path.

## Verification

```bash
bun run web:check
bun run desktop:check
cargo test --manifest-path desktop/src-tauri/Cargo.toml
go test ./cmd/g0litellama -count=1
scripts/desktop-lifecycle-e2e.sh
```

The lifecycle script is the deterministic process and protocol gate.
`scripts/desktop-packaged-smoke.sh` repeats launch, second-instance, and shell
crash cleanup against the produced macOS `.app`.
`scripts/desktop-lifecycle-e2e.ps1` provides the corresponding packaged-process
gate on native Windows, including explicit installed paths and uninstall/data
preservation. Window, close-to-hide, tray focus/actions, installer warnings,
screen-reader order, and representative native screenshots still require a
fresh UI run on each priority platform. Linux remains secondary and is not a
macOS/Windows substitute.

See [desktop-acceptance.md](desktop-acceptance.md) for the historical evidence matrix
and known native limits. Follow [the roadmap](roadmap.md) for current acceptance work.
The shipped window bounds still predate the Full-HD support rule; WU-15 owns their alignment.
