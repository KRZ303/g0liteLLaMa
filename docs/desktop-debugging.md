# Desktop Debugging

This guide covers the Wails v3 shell in `desktop/wails`. The removed Tauri MCP
bridge and port `9223` do not connect to this shell.

## Available paths

- Development runs the native shell against Vite at `http://127.0.0.1:5173`.
- Development builds permit platform inspection; macOS local inspector startup requires an explicit build tag and opt-in.
- Codex Computer Use can inspect, operate, and capture the native Wails window.
- The headless lifecycle script checks process and listener ownership, not UI behavior.
- Wails' optional `mcp` build tag is not configured or required by this repository.

## Start development

Run from the repository root:

```bash
bun install --frozen-lockfile
bun run desktop:dev
```

The launcher builds without `webassets`, starts Vite, and boots the shell.
A fresh checkout needs no prior `web/dist` build. Vite serves the UI and the
core uses the fixed address `127.0.0.1:9379`.

To run the pieces separately:

```bash
VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:9379 bun run web:dev
```

In another terminal:

```bash
cd desktop/wails
GOWORK=off go build -o bin/g0litellama-desktop .
G0LITELLAMA_DESKTOP_DEV=1 ./bin/g0litellama-desktop
```

Set `G0LITELLAMA_HOME` to an isolated temporary application home for disposable
test data. Do not change the user's installed application or model selection.
Use `G0LITELLAMA_BACKGROUND_TEST=1` only for checks that must hide the window.
Omit that setting for native UI verification.

The tray and platform event loop start before the core. The shell creates the
main window after the core reports readiness. Slow model verification has no
arbitrary shell deadline, and native Quit remains available during startup.

## Inspect the native shell

1. Use an FHD-equivalent landscape display at its native desktop scale.
2. Fit the window within the OS work area, accounting for native chrome.
3. Record logical display size, usable area, content viewport, and device scale.
4. Open the platform inspector using the host procedure below.
5. Confirm the inspector belongs to the running Wails window.
6. Inspect the console, network requests, and changed UI state.
7. Reload the webview and confirm that the service reconnects.
8. Confirm that native folder selection remains available after reload.

The initial URL fragment is stripped before API consumers start. The page posts
its bearer token to `/g0litellama/v1/desktop/session`. The server sets an
HttpOnly SameSite=Strict session cookie and the nonsecret
`g0litellama_desktop=1` marker. Reload uses the cookie, so losing the fragment
must not produce an authentication failure. The token must not appear in
browser storage, query strings, or logs.

On macOS, the normal development webview context menu exposes Reload. Safari
can inspect an inspectable webview. To open the local Wails inspector on
startup, build with the opt-in private API tag:

```bash
cd desktop/wails
GOWORK=off go build -tags private_mac_apis -o bin/g0litellama-desktop .
G0LITELLAMA_DESKTOP_DEV=1 G0LITELLAMA_DESKTOP_INSPECTOR=1 ./bin/g0litellama-desktop
```

Keep Vite running with the fixed core origin. The inspector flag enables
`OpenInspectorOnStartup` only when `G0LITELLAMA_DESKTOP_DEV=1`. Do not expect
Inspect Element in the default macOS context menu. Linux uses WebKitGTK
inspector; Windows uses WebView2 DevTools. Release shells omit
`private_mac_apis`, use `production,webassets`, and disable developer tools.

## Native capture with Codex Computer Use

Select the running test application with `cua.getApp(...)` in `cua_repl`.
Use its exact app path when another installed application has the same name.
Read `getAXState()` before each interaction. Prefer named controls from that
fresh accessibility tree. Use `getScreenshot()` to capture the native window.
Use `getAXStateAndScreenshot()` when both forms of evidence help.

For a retained page PNG, open the native WebKit inspector's Elements tab.
Select `.app-shell`, then use its Capture Screenshot action.
Save the PNG under `docs/screenshots/current/` with an explicit `wails-` prefix.
This captures the native webview surface without native window chrome.
Inspect the saved file and record its dimensions separately from the viewport.
Use Computer Use's window screenshot for native chrome and transient dialogs.

Capture each changed page or significant component state after it settles.
The stable coverage includes Dashboard, Resources, the directory dialog,
authenticated reload, close-to-hide, tray Show/Hide, second-instance focus,
and explicit Quit. Record the action and expected visible result for each
capture. Inspect the platform inspector for viewport dimensions and console
errors. A browser fixture does not replace this native observation.

Use disposable data so captures contain no private chat or credentials.
Inspect every image for clipping, transitional content, personal paths, and
secrets before retaining it. Update `docs/screenshots/current/README.md` and
`g0litellama_ui_analysis_report.md` with exact provenance. Existing Tauri images
remain historical until replaced by an identified Wails capture. An inline CUA
capture is separate evidence; it does not replace a repository PNG without an
explicit export and provenance entry. Temporary DOM
redaction must not change persisted data or conceal a defect.

The capture path is available; availability alone does not establish a pass.
Record completed observations and limits in `docs/desktop-acceptance.md`.

## Automated checks

```bash
scripts/check-desktop.sh
python3 scripts/check-rust-free.py
scripts/desktop-lifecycle-e2e.sh
bun run web:check
bun run web:test
bun run web:e2e
```

The desktop module check runs vet, race tests, and a production build without
generated frontend assets. It reports a skip when native libraries are absent.
The lifecycle script builds the shell, uses a temporary application home, and
asserts one process, one listener, and clean SIGTERM shutdown. It does not
verify window, tray, dialog, or Cmd+Q behavior. Native Linux requires `gtk4` and
`webkitgtk-6.0`; a prerequisite skip is not acceptance.

## Security and cleanup

Keep inspectors and debug listeners local. Do not enable them in release builds.
Never expose a debug or MCP endpoint on a LAN interface.

Stop the task-created shell and Vite processes after verification. Confirm that
its listener and managed runner processes exited. Close only task-created
resources. Preserve the user's application data, models, runtimes, and other
running applications.
