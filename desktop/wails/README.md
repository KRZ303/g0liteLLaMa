# g0liteLLaMa desktop shell (Wails v3)

This module is the Go desktop shell for macOS and Windows. It links Wails and
platform frameworks. Run its checks separately from the root module's checks.
On Linux, run the [headless core and web UI](../../README.md#run).

Build production with `-tags production,webassets` after `bun run web:build`
from the repository root. Development loads Vite and omits `webassets`.

The shell is one process. It boots the core in-process through
`g0litellama/pkg/desktopboot` and points the webview at the core's loopback
origin. There is no sidecar or readiness parsing. The core mints a session
token, and the shell passes it in the initial URL fragment. The page strips
the fragment and exchanges the token for an HttpOnly SameSite=Strict session
cookie. The webview stores the core origin in session storage to keep native
controls available after reload.

## Build

Run from this directory:

```bash
GOWORK=off go build -tags production,webassets -o bin/g0litellama-desktop .
```

The linker prints macOS minimum-version warnings from Wails' cgo objects. They
do not fail the build. `bin/` is a build output. Keep it out of Git or place
the binary outside the repository.

To refresh the desktop icons on macOS, install Pillow for Python 3.
Run `python3 scripts/generate-icons.py` from the repository root.
The script generates the icons from `docs/mascot.png`.
The macOS menu bar uses a template image, and the Windows tray uses a color image.
Then run `GOWORK=off go generate ./assets` from this directory.
Go links the resulting icon resources into Windows executables.

## Run

```bash
./bin/g0litellama-desktop
```

The tray and platform event loop start before the core. The shell creates the
window once the core reports readiness, without an arbitrary startup deadline. The close button hides the
window. Quit from the tray menu, the in-app native route, or Cmd+Q. Shutdown waits
at most twenty seconds for the core.

## Development

```bash
GOWORK=off go build -o bin/g0litellama-desktop .
G0LITELLAMA_DESKTOP_DEV=1 ./bin/g0litellama-desktop
```

From the repository root, run `./run-desktop.sh` on macOS or
`.\run-desktop.ps1` on Windows. The script starts Vite and uses the debug
executable in `dist/debug/`. If the executable is missing, the script builds it.

The shell passes `http://127.0.0.1:5173` as the core's development origin and
loads that origin. Start Vite with
`VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:9379` when running the pieces by hand.
The Vite server at that address owns hot reload.

## Environment

| Variable | Effect |
| --- | --- |
| `G0LITELLAMA_HOME` | Application root for the core. |
| `G0LITELLAMA_DESKTOP_DEV=1` | Load the Vite dev origin instead of the core origin. |
| `G0LITELLAMA_BACKGROUND_TEST=1` | Never show or focus the window. For automated runs. |

## Not included

No `wails3` CLI, no Taskfile, and no generated bindings. The webview loads the
core origin directly because the app's realtime channel is a WebSocket to that
origin, and the Wails asset server cannot carry WebSocket upgrades. The SPA
itself is embedded in the core through `-tags webassets`.

Native UI inspection and screenshot capture use Codex Computer Use. Follow
[the debugging guide](../../docs/desktop-debugging.md). Release builds disable
the webview inspector.
