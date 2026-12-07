# Desktop Shell (Wails v3)

The macOS and Windows desktop application is one Go process. `g0litellama-desktop` links Wails v3
and boots the core inside its own process through `g0liteLLaMa/pkg/desktopboot`.
The webview then loads the core's own loopback origin.

On Linux, run the headless core and open its web UI in a browser. The same
browser workflow is available on macOS. See [Run](../README.md#run).

There is no sidecar process, shell readiness record, stdin shutdown handshake,
or supervised child to retry. The shell starts its tray before the core is
ready and creates the main window only after readiness.

## Architecture

1. `g0litellama-desktop` creates the Wails application and tray.
2. After `ApplicationStarted`, the shell calls `desktopboot.Run` on a goroutine.
3. With an existing account, the core locks and restores the database before binding the listener. On first launch, it serves account setup first.
4. The core reports its serving origin and session token.
5. The shell creates the window with `<origin>/#g0token=<token>` as its final URL.
6. The page strips the fragment and establishes the session cookie before opening its API consumers.
7. On first launch, Create account accepts the storage paths and credentials together. The workspace opens on the same listener and desktop session.
8. Closing the window hides it.
9. Quit cancels the core and waits at most twenty seconds before ending the process.

The readiness wait has no arbitrary deadline. Slow model verification does not
block the platform event loop or tray Quit.

The window is created hidden at 1280x820 logical pixels with a 1280x800
minimum. The shell requests a maximised start state. Record actual native bounds;
the October 29 observation used a smaller window within the OS work area.

## Session token

The core mints the token with `server.NewDesktopSessionToken` and retains only
its SHA-256 hash. The shell delivers the token through the initial URL fragment.

- The page strips `#g0token=<token>` from history and caches it only for that document.
- The page posts the bearer token to `/g0litellama/v1/desktop/session` before starting API consumers.
- The server sets an `HttpOnly`, `SameSite=Strict`, session cookie named `g0litellama_session`.
- After the exchange, the webview stores the core origin in session storage to keep native controls visible after reload.
- HTTP accepts the bearer token or session cookie.
- WebSocket accepts the `g0session.<token>` subprotocol or session cookie.
- The token never enters browser storage, query strings, logs, or persisted application state.

The session cookie keeps reload authenticated. Cookies carry no expiry, and the
server invalidates the session when the core stops. Restarting the shell creates
a new token. The initial document can use its cached bearer token; subsequent
documents use the HttpOnly cookie.

Settings, Account and API key shows the username and API address. Change the password and manage the key there.
Changing the password ends browser login sessions. The desktop window keeps its handoff session.

## Native commands

The app draws the title bar and the border around the entire desktop window. The title bar spans the rail and workspace.
The shell handles window movement, resizing, minimizing, maximizing, restoring, and closing.
The shell keeps the system frame until the page confirms it has drawn its controls.
Close hides the window and keeps the core running. The tray can show it again.
Window controls send messages from the main webview to the shell. The shell checks the source against its loopback origin.
On Windows 11, press Win+Z for Snap Layouts. The custom maximize button handles maximize and restore.
On macOS, double-clicking the title area follows the system preference. Control+Command+F toggles full screen.

Folder selection and application quit use authenticated HTTP routes.
The core registers them in desktop mode with a `NativeHost`. The headless
core returns `404` for both routes. In a browser, type paths in Settings, Storage.
The Wails app offers Choose and Quit.

| Command | Route | Response |
| --- | --- | --- |
| Select a directory | `POST /g0litellama/v1/desktop/native/select-directory` | `200` with `{"path": "<absolute path>"}`, or `{"path": null}` when the user cancels |
| Quit the application | `POST /g0litellama/v1/desktop/native/quit` | `202` with an empty body; the core stops asynchronously after the response is flushed |

Both routes reject any method other than `POST` with the shared `405` shape.
A directory-dialog failure returns `500` with
`{"error":"select directory failed","code":"internal_error"}`; the host error
text is withheld because it can contain a filesystem path. Both routes require the desktop session.

`API.md` documents the request and response shapes. The folder picker is
attached to the main window and accepts directories only.

## Prerequisites

| Host | Requirements |
| --- | --- |
| macOS and Windows | Go 1.27.4 or newer, and Bun 1.4.5 for the frontend build |
| macOS | Xcode command line tools (`xcode-select --install`) for cgo and the Cocoa/WebKit frameworks |
| Windows | WebView2 runtime, normally present on Windows 10 1803 and newer |

## Build

The shell is its own Go module at `desktop/wails`, because it links Wails and
cgo platform libraries. The root module's `go test ./...` never compiles it.
Use `GOWORK=off` so the root `go.work` does not pull the shell into workspace
builds.

```bash
bun install --frozen-lockfile
bun run web:build
cd desktop/wails
GOWORK=off go build -tags production,webassets -o bin/g0litellama-desktop .
```

The `webassets` build tag embeds `web/dist` into the binary. The `production`
tag disables Wails developer tools. Without `webassets`, the core
registers no UI assets and every UI route returns `503` while the API keeps
working. The macOS linker prints minimum-version warnings from Wails' cgo
objects; they do not fail the build.

`bin/` is a build output. Keep it out of Git.

## Run

Run `./run-release-desktop.sh` on macOS or `.\run-release-desktop.ps1` in
Windows PowerShell from the repository root. The script opens the staged app
under `dist/` and builds it if missing.

To run the production shell from source on macOS, use Go.

```bash
cd desktop/wails
GOWORK=off go run -tags production,webassets .
```

The window stays hidden until the core is listening. The tray exposes Show,
Hide, and Quit. The close button hides the window; the core keeps running.

| Variable | Effect |
| --- | --- |
| `G0LITELLAMA_HOME` | Application root for the core. |
| `G0LITELLAMA_DESKTOP_DEV=1` | Load the Vite development origin instead of the core origin. |
| `G0LITELLAMA_BACKGROUND_TEST=1` | Never show or focus the window. For automated runs. |

## Development

Development mode loads `http://127.0.0.1:5173` and boots the core with that
exact origin on its allow list, so the Vite server owns hot reload. Use the
same loopback host literal for Vite and the core to keep session cookies available.

```bash
VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:9379 bun run web:dev
cd desktop/wails
G0LITELLAMA_DESKTOP_DEV=1 GOWORK=off go run .
```

The shell passes `#g0token=<token>` on the development origin too, so the
session handoff is identical in both modes.

**Development origin.** Both development and production use `127.0.0.1:9379`.
The fixed port gives Vite and OpenAI API clients a stable address. From the
repository root, run `./run-desktop.sh` on macOS or `.\run-desktop.ps1` on Windows.
The script uses the executable in `dist/debug/` and builds it if missing.
It starts Vite with `VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:9379` and launches
the shell with `G0LITELLAMA_DESKTOP_DEV=1`. The page keeps hot reload and
receives the same session token through the fragment. The core allows the
Vite origin and answers its preflight so the page can reach native commands.

To run the pieces by hand:

```bash
VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:9379 bun run web:dev
(cd desktop/wails && GOWORK=off go build -o bin/g0litellama-desktop . && G0LITELLAMA_DESKTOP_DEV=1 ./bin/g0litellama-desktop)
```

## Debugging

Development builds omit the Wails `production` build tag. On macOS, the normal
build permits inspection through Safari, but its webview context menu exposes
only Reload. Opening an in-process inspector requires Wails' `private_mac_apis`
build tag and the shell's explicit development-only opt-in:

```bash
cd desktop/wails
GOWORK=off go build -tags private_mac_apis -o bin/g0litellama-desktop .
G0LITELLAMA_DESKTOP_DEV=1 G0LITELLAMA_DESKTOP_INSPECTOR=1 ./bin/g0litellama-desktop
```

Run Vite with the fixed core origin before launching this shell.
`G0LITELLAMA_DESKTOP_INSPECTOR=1` enables `OpenInspectorOnStartup` only when
`G0LITELLAMA_DESKTOP_DEV=1`. Release builds omit `private_mac_apis` and use
`production,webassets`. Windows uses WebView2 DevTools. Codex Computer Use can
operate the native window and inspector.
No Tauri bridge is used.

Wails can also serve its own MCP endpoint when the module is built with the
`mcp` tag. Nothing in this repository configures or requires it. Treat it as an
optional local tool: it binds `127.0.0.1` by default and must never be exposed
on a LAN interface or enabled in a release build.

Read the shell log for the core origin and for shutdown problems. A failure
before the window is ready opens a native error dialog with a single Quit
button and a non-zero exit status; there is no in-page recovery state because
there is no supervised child to retry.

See [desktop-debugging.md](desktop-debugging.md) for the inspection procedure.

## Installation and CLI access

The companion binary is named `g0litellama-desktop`, or `g0litellama-desktop.exe`
on Windows. `g0litellama --desktop` resolves it in this order:

1. Beside the `g0litellama` executable.
2. In a `desktop/` directory beside it, which is the release layout.
3. In the macOS bundle's `Contents/MacOS` directory.
4. On `PATH`.

The launcher starts the companion and exits without waiting for it.

Run the macOS scripts from the repository root. Choose the action you need.

```bash
./build-release-desktop.sh     # Stage an unsigned bundle under dist/.
./install-desktop.sh           # Build and copy the app to /Applications.
./install-and-run-desktop.sh   # Install and open the app.
```

Run the Windows scripts from the repository root in PowerShell.

```powershell
.\build-release-desktop.ps1     # Stage an unsigned bundle under dist/.
.\install-desktop.ps1           # Build and copy the app to %LOCALAPPDATA%.
.\install-and-run-desktop.ps1   # Install and open the app.
```

macOS produces `dist/desktop-<target>/g0liteLLaMa.app` with both executables,
an icon, and `Info.plist`. Windows produces
`dist/desktop-<target>/g0liteLLaMa/` with both executables and an icon.
Build each bundle on its target platform. The output is an unsigned bundle.

Both executables need the built frontend. The shell serves UI from its own
process, so a shell built without `-tags webassets` has no embedded SPA and
returns `503` on UI routes while its API keeps working. Both builders use `webassets`; the shell also uses `production`. Development builds omit `webassets`
because Vite supplies the UI, so no prior `web/dist` is required.

See [desktop acceptance](desktop-acceptance.md) for tested bundles and installed
runtime evidence.

Application data stays outside the program files. Open Settings, Storage to choose the folders.
See [Storage](../README.md#storage) for default paths and overrides.
Replacing the executables preserves the application data.

Unsigned development builds trigger normal Gatekeeper or SmartScreen warnings.
They are not notarized, signed, store-ready, or updater-enabled. Obtain them
only from the build output you trust; do not bypass a warning for an artifact
whose source or hash is unknown.

## Lifecycle

- App launch starts exactly one process and exactly one core.
- A second launch focuses the existing window through the single-instance lock
  instead of booting a second core.
- Window close hides the window; streams and the core keep running.
- Tray Show and Hide control visibility. Tray Quit owns normal shutdown.
- macOS Cmd+Q and the application Quit item route through
  `applicationShouldTerminate`, which cancels the core, waits at most twenty
  seconds for `desktopboot.Run` to return, and then lets the process exit.
- The in-app native quit route answers `202` first and then runs the same
  shutdown path.
- A core failure after the window is ready is logged and starts the same quit
  path. A failure before readiness opens the startup error dialog with one Quit
  button and a non-zero exit status. There is no Retry action, because there is
  no supervised child to restart.

## Verification

```bash
bun run web:check
bun run web:test
go test ./...
scripts/check-desktop.sh
python3 scripts/check-rust-free.py
python3 scripts/check-openapi.py
scripts/desktop-lifecycle-e2e.sh
```

`go test ./...` does not compile the shell module. `scripts/check-desktop.sh`
runs shell vet, race tests, and a production build when native libraries exist.
`scripts/validate.sh` includes both desktop and Rust-removal checks.

`scripts/desktop-lifecycle-e2e.sh` builds the shell from source, launches it with
`G0LITELLAMA_BACKGROUND_TEST=1` and a temporary application home, and asserts:

- exactly one shell process and one loopback listener;
- no child `g0litellama` process;
- a clean SIGTERM exit with no listener or process residue;
- no panic in the log.

Run the lifecycle check on macOS. On Windows, run
`scripts/desktop-lifecycle-e2e.ps1`. Use native inspection for the window, tray,
directory dialog, and macOS Cmd+Q behavior.

Native UI inspection and capture use Codex Computer Use and the platform
webview inspector. Follow [desktop-debugging.md](desktop-debugging.md).
[Desktop acceptance](desktop-acceptance.md) records current receipts and their
limits. Historical Tauri receipts do not establish Wails acceptance.
