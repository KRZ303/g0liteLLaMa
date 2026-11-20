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

### Verify the React foundation

Set `G0LITELLAMA_HOME` to a new disposable directory.
Run `G0LITELLAMA_UI=next bun run desktop:dev` to select React on macOS.
If you run the processes separately, use `bun run ui:dev` in place of
`bun run web:dev` with the same fixed core origin.
Open the WebKit inspector with the macOS procedure below.
Confirm that the document has the `react` UI marker.
Record the work area, viewport, and device scale.

1. Capture the empty Create account form and its password hint.
2. Create a disposable account.
3. Confirm that Setup opens and the rail shows the count of open steps.
4. Capture the frame. Check the API address, connection popover, and account menu.
5. Select Runners in the rail. Confirm that Runners opens with Setup still visible in the rail.
6. Reload at Runners. Confirm that the same session opens Setup again while steps remain open.
7. Open the Appearance address from the account menu and reload.
8. Confirm that the authenticated frame returns.
9. Quit and confirm that the core listener exits.

For a theme comparison, capture the same gate and frame with each build.
Use dark and light browser contexts for the embedded release comparison.
Record browser and native capture provenance separately.

### Verify the React shell

Start the React Wails development shell with a disposable application home.
Detach the WebKit inspector and record the display, work area, viewport, and scale.
Use the following console fixture after the authenticated frame opens.
It creates a task record in the disposable core.

```js
(async () => {
  const action = async (type, payload) => {
    const response = await fetch('http://127.0.0.1:9379/g0litellama/v1/actions', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ type, source: 'api', payload }),
    });
    if (!response.ok) throw new Error(`Fixture action failed with HTTP ${response.status}`);
  };
  const taskId = 'wu25-native-fixture';
  await action('task:create', { taskId, kind: 'runnerStart', statePath: `runners.${taskId}.start`, status: 'running' });
  await action('task:progress', { taskId, progress: { percent: 42, message: 'Preparing fixture runner' } });
})();
```

1. Focus the webview. Confirm that the closed Activity button shows one running task.
2. Press Cmd K on macOS or Ctrl K on Windows. Capture the command palette.
3. Search for `wu25-native-fixture`. Press Enter.
4. Capture Tasks and events with the selected task, progress, and Cancel button.
5. Select Cancel. Confirm that the row shows `cancelled` and capture the toast.
6. Select Logs. Capture the four filters, Pause, and Clear.
7. Open the connection popover. Capture both stream states.
8. Drag the Activity resize handle upwards. Use WebKit Reload and confirm the open state and height return.
9. Quit the shell. Confirm that port 9379 is free.

To verify the review repairs, keep Activity open.

1. In the detached inspector, paste this fixture before selecting Cancel.

   ```js
   (() => {
     const fetchCore = window.fetch;
     window.fetch = (input, init) => {
       const url = new URL(input instanceof Request ? input.url : input, location.href);
       if (url.pathname !== '/g0litellama/v1/tasks/wu25-native-fixture/cancel') {
         return fetchCore(input, init);
       }
       window.fetch = fetchCore;
       return Promise.reject(new TypeError('Fixture cancellation failure.'));
     };
   })();
   ```

2. Select Cancel in dark theme. Capture the error toast above Activity.
3. Use Cycle theme in the palette until the light theme appears. Capture the same error.
4. Focus the resize handle. Press Up and confirm the toast remains in the workspace.
5. Select Cancel again. Confirm the core cancels the fixture task.
6. Run Close Activity and Open Activity in the palette. Confirm both toasts.
7. Use WebKit Reload. Confirm the resize height and the task events return.
8. Select the cancellation event. Confirm its revision and payload. Capture the event list.

For oversized history, use the session and task requests from the
[Playwright fixture](../ui/e2e/shell.spec.ts) named
`keeps later history when a persisted event exceeds the browser limit`.
Send the requests to the disposable Wails core before reloading the webview.
Keep Activity open on Tasks and events. Confirm that the task creation
event appears and the oversized event is omitted before any further write.
Check that the startup snapshot used one state request. Send a task progress
action and confirm that the live stream shows the new event and progress.

Use `bun run ui:e2e` for log delivery, connection failures, and browser sign-out.
Playwright supplies the log and fault fixtures. It also stops and restarts a disposable release core.

### Verify React Runners and New runner

Use the React Wails development shell and the platform inspector. Set
`G0LITELLAMA_UI=next` when using `desktop.sh`. For a separate Vite process,
run `bun run ui:dev` with `VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:9379`.
Give the core a disposable process home, application home, database, runtime
folder, and caches. Point the disposable bootstrap config at the model folder
that already holds the catalog model. Use that folder read-only.

1. Open Runners from the rail. Capture API routes and the empty list.
2. Open Chat. Run New runner from the command palette.
3. Confirm the panel opens over Chat. Change a selection and cancel.
4. Reopen the panel. Confirm it kept the selection.
5. Open Runners. Select an installed llama.cpp runtime and an existing Main model.
6. Confirm Review shows the command and the automatic route sentence for the first Main runner. Capture the panel.
7. Select Launch. Confirm the panel shows progress and the runner becomes the Main route.
8. Confirm the panel closes and the address selects the new runner. Capture the list and detail.
9. Open Logs. Filter by Level and text. Toggle Pause and confirm the Activity filters stay the same.
10. Select Stop. Capture the confirmation that names Main. Cancel the confirmation.
11. Sign in to the disposable core with a loopback HTTP client.
12. Send a chat completion request to `/v1` with the session cookie.
13. Record the HTTP status and whether the first choice has nonempty content.
14. Quit the native shell.
15. If you ran Vite separately, stop it.
16. Confirm that both listeners and the managed runner exit.

Use the Playwright release cases for simulated task failures, discovery changes,
busy ports, and in-place downloads. Keep those results separate from the real
macOS launch. Record the native display, work area, viewport, and scale.

For a role with a serving or selected runner, Review shows a route checkbox.
Confirm that it starts cleared when the serving runner is usable.
Open an unrouted runner's detail and confirm that Set as route appears.

### Verify React Chat

Use React Vite and the Wails development shell with a disposable app home.
Install the managed LiteRT-LM runtime in the disposable runtime folder.
Import the existing Gemma 4 model as `gemma4-litert` into the disposable registry.
Set `LITERT_LM_DIR` to that registry for the shell and the import command.

1. Launch a Main runner with the model on the CPU backend.
2. Open Chat. Create a session and confirm its header identifies the Main runner.
3. Capture the selected session, transcript, composer, and Generation controls.
4. Send a short message and confirm the reply appears in the transcript.
5. Reload the webview and confirm the saved reply returns.
6. Select Clear. Capture the confirmation. Cancel and check the messages remain.
7. Stop the disposable runner from Runners. Reopen Chat and capture the banner.
8. Use Start on the banner and observe the task before it clears.
9. Quit the shell. Stop Vite if it ran separately. Confirm both listeners exit.

Use the embedded release cases for slow streaming, concurrent clients,
aborts, and revision conflicts. Record the native and browser evidence separately.

### Verify the React corrections

Start the inspector-enabled Wails development shell with React and a disposable process home.
Wait for the workspace to settle before reading its address or capturing the window.
Use the existing GGUF model folder read-only. Install llama.cpp in the disposable runtime folder.

1. Open Runners. Confirm that the empty list and three No runner cells appear.
2. Select Main Launch. Confirm that Review shows the automatic route sentence.
3. Select the existing GGUF model and Metal. Launch the runner.
4. Open Chat and select New chat. Confirm that the healthy Main runner is selected.
5. Send a short message. Capture the final assistant reply as `wails-react-chat-llama-reply`.
6. Restart the disposable shell. Confirm that Chat shows the saved reply.
   Open the restored runner's Overview before starting it. Confirm Health check reads Not reported.
   Capture the restored Overview as `wails-react-runner-health-missing`.
7. Open Activity and select Logs. Capture `wails-react-chat-activity-logs`.
8. Record the display, work area, viewport, and device scale in the detached WebKit inspector.
9. Quit the shell and stop the task-created Vite process. Confirm that both listeners and the runner exit.

Use the browser cases to reproduce final-save failures, peer Clear, confirmation lock, and large event summaries.

To check a missing Embedding model, use a fresh disposable home with an empty model folder.
Open the Embedding launch panel. Select llama.cpp, then select LiteRT-LM.
Confirm that the role stays Embedding and the missing LiteRT-LM model offers Download.
Capture `wails-react-missing-embedding-model` before starting any task.

### Verify the React styling migration

Start React in the Wails development shell with a new disposable home.
Detach the platform inspector. Record the display, work area, viewport, and scale.
Use an existing model read-only and install its runtime in disposable storage.

1. Launch a Main runner. Capture Runners with the selected runner's Overview.
2. Open New runner. Capture the Sheet with its model list and Runtime picker.
3. Focus a model radio. Change the selection with an arrow key.
4. Focus Role. Press Enter to open it. Press Escape twice to close the list and the Sheet.
5. Open Chat and send one message. Capture the reply and Generation controls.
6. Open Activity. Capture Tasks and events.
7. Open the command palette with Cmd K. Capture the search field and its options.
8. Close the palette. Open Storage in the detached inspector.
9. Select the loopback cookie store. Select Clear Cookies in the disposable webview.
10. Open Console. Run the commands below to clear the session marker and reload.
11. Close the inspector. Capture the empty Sign in form.
12. Quit the shell. Stop Vite and verify that the listeners and runner exit.

```js
sessionStorage.removeItem('g0litellama.desktop.origin');
location.reload();
```

For the browser comparison, capture the same six states before and after the change.
Use embedded releases at the same viewport and device scale in both themes.
Keep these captures separate from native window evidence.

For the review repairs, focus the Name sort button and press Enter.
Capture the descending sort marker.
Open New runner and select a llama.cpp model with an installed backend.
Choose Offload all and set `ctx-size` to 2048 under Advanced options.
Reselect the current backend. Capture Offload all and the context override.
In Chat, send a message with Thinking enabled to a runner that returns reasoning.
For a fixture, set `thinkingText` and two messages through the chat session API.
Use the disposable session's revision in the PATCH. Record that the transcript is a fixture.
[Chat session API](../API.md#restful-shim-routes)

Open Thinking. Capture the reasoning above the assistant message.
Press Space to close the disclosure.

### Verify the Library prerequisites in React

Start the React Wails development shell with a disposable application home.
Open the WebKit inspector and detach it before recording the viewport and scale.
Close the inspector before capturing the native window.

1. Open Runners and select Launch in the Reranking cell.
2. Select the model radio and leave automatic port selection checked.
3. Capture New runner in the dark theme.
4. Close New runner. Run Cycle theme from the command palette until light appears.
5. Reopen New runner from the same cell. Capture both checked controls.
6. Open Chat and create a disposable session. Focus Message and capture its focus treatment.

Use the embedded Chromium cases for the hidden route fixture, streaming save recovery, and find in page.
Run the keyboard focus case against WU-33 and the current release to compare the Message field.

### Verify React Library

Start the React Wails development shell with disposable application data.
Detach the inspector. Record the display, usable area, viewport, and scale.

1. Open Library. Confirm that Models shows the missing default count and one action per row.
2. Capture the catalog. Enter `reranker` in Find and confirm that only the reranker remains.
3. Open Download source. Capture the empty Nextcloud field and Clear source.
4. Open Runtimes. Capture the hardware line, candidates, and backend states.
5. Expand Evidence and recovery on LiteRT-LM CPU. Capture the reason, sources, and probe result.
6. Select Force off on the disposable CPU backend. Confirm Blocked and Override active.
7. Capture the three Override entries, then select Use detected state. Confirm the mark clears.
8. Select Details. Confirm `/settings/about` opens.
9. Open Library again. Reload the webview and confirm Models reconnects.
10. Check the inspector console, then quit the shell. Stop Vite if it ran separately.

Use the embedded Library cases for task progress, cancellation, and data deletion.
Capture their model confirmations and simulated runtime tasks as Chromium evidence.

### Verify React Tools

Start the React Wails development shell with disposable application and user homes.
Detach the inspector. Record the display, usable area, viewport, and scale.

1. Open Tools. Select Launch one and capture the New runner sheet with Role set to Embedding.
2. Close the sheet. Paste the fixture below into the WebKit Console.
3. Return to Embeddings. Enter `A disposable image` and select a disposable PNG with Add files.
4. Select Create embedding. Capture the selected file and three-dimensional result.
5. Open Chat and return to Tools. Confirm that the prompt, file, and result remain.
6. Select `fixture-embed-text`. Capture the immediate image validation error and the retained result.
7. Open Rerank. Enter a query and three documents. Select Rerank and capture the scores in descending order.
8. Open Benchmark. Capture the metrics and both ranks. Use Filter and confirm that the matching row remains.
9. Check the inspector console. Reload at `/tools/benchmark` and confirm that Benchmark remains selected and Connected returns.
10. Capture the Benchmark guide after reload. Quit the shell and stop Vite if it ran separately.

The fixture supplies disposable runner and inference responses inside the native webview. It leaves the live account and catalog routes in use.
The registration request emits a runner event so that the picker refreshes. Reload clears the fixture. No inference runtime starts.

```js
(() => {
  const core = window.fetch.bind(window);
  const origin = 'http://127.0.0.1:9379/g0litellama/v1';
  const main = { id: 'fixture-main', runtime: 'litert', role: 'main', backend: 'cpu',
    modelId: 'fixture-main-model', state: 'running', health: 'degraded', launch: true };
  const image = { ...main, id: 'fixture-embed-image', role: 'embedding', runtime: 'llamacpp', modelId: 'embeddinggemma2-gguf' };
  const text = { ...image, id: 'fixture-embed-text', modelId: 'qwen3-embedding-iq4-mungert' };
  const task = { id: 'wu29-native-report', kind: 'benchmark', status: 'completed', statePath: 'benchmarks.current' };
  const report = { runnerId: main.id, role: 'main', durationMs: 1250, throughput: 13, throughputUnit: 'docs/s',
    p50Ms: 12, p95Ms: 36, hitAt1: 0.957, recallAt3: 1, mrr: 0.88, ndcgAt10: 0.93, cases: [
      { query: 'Fixture query', relevantDocument: 0, rank: 1 }, { query: 'Another query', relevantDocument: 1, rank: 2 },
    ] };
  const result = { task, result: { taskId: task.id, report } };
  const replies = {
    '/state/runners': { runners: [image, text, main] },
    '/runners/fixture-embed-image/embeddings': { model: image.modelId, data: [{ embedding: [0.25, -0.5, 0.125] }] },
    '/runners/fixture-main/rerank': { results: [
      { index: 0, relevance_score: 0.5 }, { index: 2, relevance_score: 0.9 }, { index: 1, relevance_score: 0.2 },
    ] },
    '/benchmarks': result,
    '/benchmarks/wu29-native-report': result,
    '/tasks/wu29-native-report': task,
  };
  window.fetch = (input, init) => {
    const path = new URL(input instanceof Request ? input.url : input, location.href).pathname.replace('/g0litellama/v1', '');
    return Object.hasOwn(replies, path) && !(path === '/benchmarks' && init?.method === 'POST')
      ? Promise.resolve(Response.json(replies[path])) : core(input, init);
  };
  return core(`${origin}/runners`, {
    method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id: 'wu29-native-registry', runtime: 'llamacpp', role: 'main', backend: 'cpu',
      launch: false, upstream: 'http://127.0.0.1:9379' }),
  }).then((response) => response.status);
})();
```

### Verify React Settings and Setup

Use a disposable user home, application home, and runtime folder.
Set `UV_CACHE_DIR` and `UV_PYTHON_INSTALL_DIR` to disposable directories.
Use the user-designated model directory as a read-only source.
Before starting the shell, write its absolute path to `modelPath` in the disposable user's `~/.g0liteLLaMa/config.json`.
Keep the canonical folder out of the Choose and Save test.
Save writes and removes a validation file in the chosen folder.
Use a separate disposable folder for that test.
Do not start model downloads or deletes in the canonical folder.

Put `LITERT_LM_DIR` on a separate disposable filesystem from the model source.
On macOS, use a disposable APFS disk image if both paths share a device.
Allow space for one model copy and its caches.
Compare their device numbers with `stat -f %d`.
LiteRT-LM 0.19.2 links files on one filesystem and copies files across filesystems.
The Wails shell imports the managed model into this registry and writes its caches there.
Remove `HF_TOKEN` and `HUGGING_FACE_HUB_TOKEN` from the shell environment.
Keep `uv` off PATH to verify the managed installation.

1. Start the React shell and detach the platform inspector.
2. Record the display, work area, content viewport, and device scale.
3. Create a disposable account. Confirm that the root opens Setup.
4. Open Change folders. Capture Storage and its five path cards.
5. Choose a separate disposable folder, such as a disposable llama.cpp cache folder.
   Confirm that the field changes before the saved path does.
6. Press Save. Capture the current and saved paths with Restart required.
7. Press Quit. Capture the confirmation and confirm it.
8. Start the shell with the same home. Confirm that the saved path is current.
9. Confirm that Setup sees the default models from the read-only source.
10. Confirm that the disposable LiteRT-LM registry is empty.
11. Press Install recommended. Capture one progress row per recommended runtime.
12. Wait for both runtime tasks to complete. Confirm `uv` reads Managed copy present.
13. Press Change. Confirm that the model, runtime, and backend match Setup.
14. Close New runner and press Launch. Confirm that the address stays `/setup`.
15. Confirm that Launch and First message stay Open while the runner starts.
   Confirm that the rail still shows Setup and that Open Chat stays disabled.
16. Check the registry file against the source. Confirm that the files have different device numbers.
17. Wait for Open Chat. Confirm that all three steps are Done and Setup leaves the rail.
18. Press Open Chat. Send a short prompt and capture the final reply.
19. Open Account and API key from the account menu.
20. Keep the key hidden. Open Replace API key, capture the warning, and cancel.
21. Open Appearance, change the theme and accent, and capture the result.
22. Reload the webview. Confirm that it stays connected and keeps the two preferences.
23. Open Maintenance. Confirm it shows the running runner and open the reset confirmation.
24. Capture the empty phrase field and disabled Factory Reset button. Cancel.
25. Open About this machine. Capture the hardware, derived paths, and persistence.
26. Quit the shell and start it again with the same disposable home and Vite process.
27. Confirm that Runners opens with the restored runner and Setup is absent from the rail.
28. Open Setup from Maintenance. Confirm that Launch and Open Chat are disabled while the restored runner is idle.
29. Quit the shell and stop Vite. Confirm that their listeners and the managed runner exit.
30. Detach the disposable filesystem and remove the temporary folders.

Use the embedded browser cases to exercise password failures and full key rotation.
Use those cases to complete Factory Reset and to simulate model downloads and an unavailable runtime.
Keep their evidence distinct from the native first message.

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
Select `#app > .aurora` for React or `.app-shell` for Svelte.
Use the element's Capture Screenshot action. Select `body` to include a portaled dialog or sheet.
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
