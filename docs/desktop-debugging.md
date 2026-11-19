# Desktop Debugging

This guide covers the browser and the Wails v3 shell in `desktop/wails`.
Use Wails on macOS and Windows. Use the headless core with a browser on Linux.

## Available paths

- Development runs the native shell against Vite at `http://127.0.0.1:5173`.
- Development builds permit platform inspection; macOS local inspector startup requires an explicit build tag and opt-in.
- Codex Computer Use can inspect, operate, and capture the native Wails window.
- The headless lifecycle script checks process and listener ownership, not UI behavior.
- Wails' optional `mcp` build tag is not configured or required by this repository.

## Verify the browser target

Run from the repository root:

```bash
bun install --frozen-lockfile
bun run web:e2e --project=headless-core
```

Playwright builds a release core, creates a disposable account, and signs in. To reuse
a current release build, run:

```bash
scripts/build-release.sh dist
G0LITELLAMA_E2E_RELEASE_DIR=dist bun run web:e2e --project=headless-core
```

Open Resources, type an absolute model folder path, and select Save next start.
Confirm the saved value. Check that Browse and Quit are absent. Record the
browser, viewport, scale, and release build in the capture receipt.

Capture the empty Sign in form before entering credentials. Sign in with the disposable account.
Open System and capture Account with the key hidden. Keep credential traces, video, and failure captures disabled.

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
8. Open Resources and verify that Browse remains available after reload.
9. Open the tray menu and verify that Quit remains available.

The initial URL fragment is stripped before API consumers start. The page posts
its bearer token to `/g0litellama/v1/desktop/session`. The server sets an
HttpOnly SameSite=Strict session cookie. The webview stores the core origin in
session storage for native controls. Reload uses the cookie for authentication.
Keep the token out of browser storage, query strings, and logs.

### Verify native account states

Start Wails and Vite with a new disposable application home. Use the platform inspector to check the settled viewport.
Capture the empty Create account form as `wails-create-account`. Confirm the workspace is absent.
Close the inspector before entering credentials. Create a disposable account.
Open System. Capture the Account section as `wails-account`, with the API key hidden.
Open Change password and capture its empty fields as `wails-account-password`. Close the form.
Quit the shell, then start it again with the same application home. Confirm the workspace opens without signing in.
Keep the key and password out of screenshots, inspector output, and the capture receipt.
For the password policy check, capture the eight-character hint next to Password on Create account.
Open Change password and capture the same hint next to New password. Keep both fields empty in the capture.

### Verify native Setup

Start Wails and Vite with a fresh application home. Create a disposable account.
Confirm that Setup opens with five storage cards, three checks, and three open steps.
Capture the settled page as `wails-setup-first-start`.
Save a disposable model folder. Confirm that the current path and saved path differ.
Capture `wails-setup-restart` with Restart required, Quit, and “Start the app again to apply.”
Select Quit. Restart the shell and confirm that the saved folder is current.
With an installed runtime, a catalog model, and a runner, confirm that Dashboard opens after restart.
Open Setup from the navigation and confirm that all three steps are done.

### Verify native recommended setup

Start Wails and Vite with a disposable home and runtime folder. Omit `uv` from the shell's `PATH`.
Open Setup. Scroll to Checks and Recommended.
Confirm the `uv` state, the recommended runtimes and models, and the available Install recommended button.
Capture the section as `wails-setup-recommended` before starting downloads.
Open Resources. Confirm the Recommended labels on the runtime candidates.
Capture the Runtimes cards as `wails-resources-recommended`.

On macOS, the normal development webview context menu exposes Reload. Safari
can inspect an inspectable webview. To open the local Wails inspector on
startup, build with the opt-in private API tag:

```bash
cd desktop/wails
GOWORK=off go build -tags private_mac_apis -o bin/g0litellama-desktop .
G0LITELLAMA_DESKTOP_DEV=1 G0LITELLAMA_DESKTOP_INSPECTOR=1 ./bin/g0litellama-desktop
```

Keep Vite running with the fixed core origin. The inspector flag enables
`OpenInspectorOnStartup` only when `G0LITELLAMA_DESKTOP_DEV=1`. The default
macOS context menu offers Reload. Windows uses WebView2 DevTools. Release shells omit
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

## Reproduce managed probe captures

Use disposable database and backend evidence paths when checking missing readiness against existing runtimes and models.
Set `G0LITELLAMA_DB_PATH` and `RUNTIME_BACKEND_CONFIG` before starting the development shell.
Preserve the actual model, runtime selection, and registry link.
Verify that the registered main model resolves to the configured canonical file before probing.

1. Open System and scroll to Backend probes.
2. Capture the description and both available action buttons.
3. Select Run probes and capture the running task and Cancel probe control.
4. Wait for completion and confirm fresh CPU/GPU evidence in the readiness matrix.
5. Select Run and mark failed and confirm the same managed checks complete.
6. Check the inspector console and reload the authenticated service.
7. Capture the completed task and CPU/GPU readiness.

Use stable state names `wails-system-managed-probes-idle`, `wails-system-managed-probes-running`, and `wails-system-managed-probes-completed`.
Record inline captures separately from exported PNG files.
The [November 7 receipt](managed-probe-button-20261107.md) records the actual completed observations.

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
generated frontend assets on a supported host. The macOS lifecycle script
builds the shell and uses a temporary application home. It checks one process,
one listener, and clean SIGTERM shutdown. Use native inspection for the window,
tray, dialog, and Cmd+Q behavior.

## Security and cleanup

Keep inspectors and debug listeners local. Do not enable them in release builds.
Never expose a debug or MCP endpoint on a LAN interface.

Stop the task-created shell and Vite processes after verification. Confirm that
its listener and managed runner processes exited. Close only task-created
resources. Preserve the user's application data, models, runtimes, and other
running applications.
