# Current Desktop UI Screenshots

This directory records capture provenance. Any Svelte, terminal, or Tauri capture documents a historical UI.
The React UI became the shipped interface on November 20, 2026.
The unprefixed desktop captures used live Tauri MCP on an FHD-equivalent landscape display.
The Tauri shell has been removed. Codex Computer Use now captures the native Wails window inline.
The current Retina MacBook qualifies at 1512x982 logical pixels, 3024x1964 physical pixels, and 2x scale.
Native chrome and OS-reserved areas reduce the content viewport.
Record physical and logical display sizes, usable area, content viewport, device scale, and PNG dimensions for each capture.

Agents MUST refresh affected evidence after a visible desktop UI change. Agents MUST add a stable filename for each new page or significant
component state. A significant state includes a persistent tab, workflow,
dialog, drawer, inspector, or global control.

Follow [the desktop debugging guide](../../desktop-debugging.md). The unprefixed desktop images
were captured through the removed Tauri debug bridge. Treat those files as historical evidence.
Use screenshots from Playwright and the release-built core for the browser target.
Use live Wails captures for the macOS and Windows app.

## December 7 Library suggestions and dismissal

The hidden macOS arm64 Wails development window used Vite on port 5173 and a disposable core on port 31835.
The screen measured 1512×982 logical pixels and 3024×1964 physical pixels. Usable bounds were (59, 0, 1453, 949).
WebKit rendered a 1440×866 CSS viewport at 2× scale. `WKWebView.takeSnapshot` exported the views as 2880×1732 PNGs.
The shell stayed inactive and the window stayed hidden.

- A fresh account showed both optional Qwen3-VL models under the `Qwen3-VL` filter. [Before dismissal](wails-library-qwen-suggestions.png)
- Dismissing the embedder left the reranker visible. [After dismissal](wails-library-suggestion-dismissed.png)
- Tools → Embeddings returned a 2048-dimensional vector for text and a PNG using the Qwen embedder on Metal. [Native embedding result](wails-tools-qwen-embedding.png)

The same check dismissed a downloaded 0.6B fixture. Its bytes and inventory entry survived a full restart.
The application restored both dismissals. Both Qwen runners used the pinned llama.cpp b12774 build in the Tools check.
The Rerank form ranked Warsaw first for a question about Poland’s capital. [Native reproduction steps](../../desktop-debugging.md#verify-library-dismissal)

## December 7 mascot

The Runners workspace shows the llama beside the product name in the desktop title bar.
Three external test runners on loopback supplied the Main, Embedding, and Reranking routes. [Runners workspace](wails-mascot.png)

The hidden macOS arm64 Wails development shell used Vite on port 5173 and a disposable core on port 31834.
The display measured 1512×982 logical pixels and 3024×1964 physical pixels. Usable bounds were (59, 0, 1453, 949).
WebKit rendered the 128×128 portrait at 36×36 CSS pixels, with 12 px before the product name.
`WKWebView.takeSnapshot` exported the 1440×866 CSS viewport at 2× scale to a 2880×1732 PNG. The shell stayed inactive.
[Native reproduction steps](../../desktop-debugging.md#verify-the-mascot)

## December 7 Library resizing

- Models shows a 192-character runner ID wrapping within the inventory. [Model inventory](wails-model-inventory.png)
- Suggestions shows the built-in downloads with the Action column in view. [Model suggestions](wails-model-suggestions.png)
- Runtimes shows candidates and backend controls under each runtime heading. [Runtime inventory](wails-library-runtimes.png)

The hidden macOS arm64 Wails development shell used Vite on port 5173 and a disposable core on port 19379.
The display measured 1512×982 logical pixels and 3024×1964 physical pixels. Usable bounds were (59, 0, 1453, 949).
WebKit rendered at 1280×820 and 1440×900 CSS pixels, both at 2× scale. The shell stayed inactive.
`WKWebView.takeSnapshot` exported the three 2560×1640 PNGs at the smaller viewport.

The assigned runner and the model files were fixtures. At both widths the table fit with the shard list expanded.
At 1280×820 the table and its container both measured 946 px. The managed model's Delete dialog wrapped the runner ID and fit its controls.
[Native reproduction steps](../../desktop-debugging.md#verify-library-resizing)

## December 7 first-launch storage

- The initial form shows credentials and the application home picker. [Default form](wails-first-launch-storage-default.png)
- The checked override option reveals four additional pickers. [Expanded form](wails-first-launch-storage-overrides.png)

The hidden macOS arm64 Wails development window used a disposable user home. Both credential fields were empty during capture.
A native host fixture supplied the selected directories through the desktop picker route.
WebKit rendered at 1439×903 logical pixels and 2× scale. Its snapshot API exported both 2878×1806 PNGs.
The display measured 1512×982 logical pixels and 3024×1964 physical pixels. The work area measured 1453×949 at (59, 0).
Account creation opened Setup in the same window. Storage showed all five selected paths as current, including after relaunch.
[Native reproduction steps](../../desktop-debugging.md#verify-native-account-states)

## December 7 desktop frame and scrollbars

- The account gate shows the full-width title bar and the app outline on all four edges. [Create account](wails-window-controls-account.png)
- The New runner page shows the same frame and a scrollbar thumb in the nested model list. [New runner](wails-window-controls-workspace.png)

The macOS arm64 Wails development shell ran hidden with prohibited activation and a disposable core on port 19379.
Vite used port 5173. The display measured 1512×982 logical pixels and 3024×1964 physical pixels. Usable bounds were (59, 0, 1453, 949).
WebKit rendered the account gate at 1280×820 CSS pixels and the workspace at 1360×880 CSS pixels, both at 2× scale.
`WKWebView.takeSnapshot` exported 2560×1640 and 2720×1760 PNGs.

The WebKit surface matched the borderless native window bounds. Pixel scans confirmed the outline's color across all four edges and corners.
The window could become the AppKit key and main window while the test left it inactive.
The scrollbar appeared for a WebKit scroll event. It hid after inactivity with the same list dimensions and scroll position.
The custom Maximize and Restore controls changed the native zoom state. The desktop core stayed available after Close.
The native frame returned when the page signaled it was leaving. The custom controls returned when the page became available.
[Native reproduction steps](../../desktop-debugging.md#verify-the-desktop-frame-and-scrollbars)

## December 7 model inventory and workbench

- The Hugging Face dialog lists files and sizes. The direct link selected `tokenizer_config.json`. [Hugging Face download](wails-download-hugging-face.png)
- The New runner page shows a selected LiteRT-LM file marked On disk beside Runtime and backend and Review. [New runner](wails-new-runner-page.png)
- The API explorer shows the test Main route, callable model, example controls, and the complete HTTP 200 response. [API explorer](wails-api-explorer.png)
- Activity is expanded on Logs. The tabs, filters, and actions share one row above real hardware scan output. [Activity logs](wails-activity-logs.png)

The macOS arm64 Wails development shell ran hidden with prohibited activation.
Vite used port 5173. The in-process core used port 19379 and a disposable account, database, model folder, and runtime folder.
The display measured 1512×982 logical pixels and 3024×1964 physical pixels. Usable bounds were (59, 0, 1453, 949).
WebKit rendered at 1441×867 CSS pixels and 2× scale. `WKWebView.takeSnapshot` exported 2882×1734 PNGs without window chrome.

The model files were discovery fixtures. The Hugging Face file list and its 321-byte download used the live public repository.
The API explorer used the real core and a disposable external runner with scripted responses.
The shell and window stayed inactive and hidden throughout. [Native reproduction steps](../../desktop-debugging.md#verify-inventory-runner-setup-api-explorer-and-activity)

## November 30 Decision runners and Tools

- [Decision runner](wails-decision-runner.png). The Decision card routes to `LM-D-1`. The runner list shows Julia-1 running and healthy.
- [Decisions result](wails-decision-result.png). Julia-1 answers one Choice, one Yes/No, and one Score question about a duplicate charge.

The dark-theme macOS arm64 Wails development shell used Vite on 5173 and a disposable in-process core on 19379.
The session-authenticated runner API started the verified Julia-1 Q8_0 GGUF with the installed llama.cpp `b12774` and Metal.
The Decisions form submitted the three questions from the native webview.
The built-in display measured 1512×982 logical pixels and 3024×1964 physical pixels.
The usable bounds were (58, 0, 1454, 949). WebKit rendered at 1441×867 CSS pixels and 2× scale.
`WKWebView.takeSnapshot` exported both PNGs at 2882×1734 without window chrome.
The window stayed hidden. The application stayed inactive with prohibited activation.
[Native reproduction steps](../../desktop-debugging.md#verify-decision-runners-and-tools)

## November 26 runtime versions

The hidden macOS arm64 Wails development shell displayed LiteRT-LM 0.20.0 and llama.cpp v1.1.0 (b12774) under Library, Runtimes.
The disposable home had no installed runtimes. Vite ran on port 5173 and the in-process core on port 9379.
The logical display measured 1512×982. The usable area measured 1456×949 and the WebKit viewport measured 1440×866 at 2×.
`WKWebView.takeSnapshot` exported `library-runtimes-macos-wails.png` at 2880×1732. The window stayed hidden and the app stayed inactive.
Follow [Verify React Library](../../desktop-debugging.md#verify-react-library) to reproduce this state.

## November 20 service configuration and embedding benchmark

A hidden macOS arm64 Wails development shell used Vite on 5173 and its
disposable core on 9379. The logical display was 1512×982. Usable bounds were
(59, 0, 1453, 949). WebKit used a 1920×1080 CSS viewport at 2×. The window
stayed hidden and the application stayed inactive.

`WKWebView.takeSnapshot` exported six 3840×2160 PNGs to a temporary directory.

- `wails-wu36-benchmark-retrieval.png`
- `wails-wu36-benchmark-result.png`
- `wails-wu36-file-runner-locked.png`
- `wails-wu36-file-runner-unlock.png`
- `wails-wu36-file-runner-edit.png`
- `wails-wu36-file-runner-conflict.png`

The native benchmark used the desktop core and a managed fixture that returned
synthetic vectors. The native file editor used WebKit request fixtures for
headless-only routes. Chromium captured the trusted workspace at 1920×1080
through an embedded release core with a loopback service policy. The captured
Chromium file editor states used mocked responses. A separate release browser
test saved to a disposable service file.

Reproduce the native exports with [Verify WU-36](../../desktop-debugging.md#verify-wu-36).
Reproduce Chromium file editor captures with
`G0LITELLAMA_E2E_CAPTURE_FILE_RUNNER=1 bun run web:e2e file-runner.spec.ts`.


## November 20 Activity bar and process output

- [Dark Activity bar](wails-wu35-activity-bar-dark.png). Close Activity on Runners in the dark theme.
- [Dark Logs panel](wails-wu35-activity-panel-dark.png). Open Activity and select Logs in the dark theme.
- [Light Activity bar](wails-wu35-activity-bar-light.png). Close Activity on Runners in the light theme.
- [Light Logs panel](wails-wu35-activity-panel-light.png). Open Activity and select Logs in the light theme.

The macOS arm64 Wails development shell used Vite on 5173 and a disposable
in-process core on 9379. The actual `WKWebView` rendered at 1920×1080 CSS
pixels and 2× scale. `WKWebView.takeSnapshot` exported four 3840×2160 PNGs
without window chrome. The built-in display measured 1512×982 logical and
3024×1964 physical pixels. Its usable bounds measured (59, 0, 1453, 949).
The window stayed hidden and the shell stayed inactive with prohibited activation.

The closed bar shows one running task and one failed task seeded in the
disposable core. The preview and Logs use real hardware scan output from the
same core. The capture overlay settled transitions paused by hidden WebKit.
[Native reproduction steps](../../desktop-debugging.md#verify-wu-35)

## November 20 Windows and review corrections

- [`wails-wu34-new-runner-dark.png`](wails-wu34-new-runner-dark.png). Open New runner in dark theme. Select the Unverified Main model. Keep automatic port selection enabled and Advanced options closed.
- [`wails-wu34-new-runner-light.png`](wails-wu34-new-runner-light.png). Switch to light theme. Capture the same model, fields, and closed disclosure.

The Wails development shell served React from Vite on 5173 and its disposable
core on 9379. It rendered the captures in a hidden macOS arm64 `WKWebView`
at 1920×1080 CSS pixels and 2× scale. `WKWebView.takeSnapshot` exported
3840×2160 PNGs without window chrome. The display was 1512×982 logical pixels
and 3024×1964 physical pixels. The usable bounds measured (59, 0, 1453, 949).
The shell stayed inactive. A temporary capture fixture settled the hidden
webview's paused transitions. The model bytes and CPU runtime were fixtures.

The React pages are Runners, Chat, Tools, Library, Settings, and Setup. The
account gates precede the workspace. The [WU-34 native procedure](../../desktop-debugging.md#verify-wu-34)
identifies the changed states and fixture inputs. Earlier page captures are
listed below with their original provenance.

## November 20 React cutover

- `wails-cutover-create-account`. Start with an empty disposable home. Capture Create account before entering credentials.
- `wails-cutover-embedding-result`. Launch the real EmbeddingGemma 2 GGUF runner. Open Tools, Embeddings. Add text and a disposable PNG. Capture the 768-dimensional result.
- `wails-cutover-healthy-runner`. Install the missing llama.cpp runtime in New runner. Launch the selected model. Capture the running runner and Overview.
- `wails-cutover-replace-key`. Open Account and API key. Hide the key. Open Replace API key and capture the warning. Press Escape.

These are inline Wails window captures on macOS arm64. Vite served React on
port 5173 and the disposable core used port 9379. The display measured
2560×1440 logical pixels, with a 2479×1410 work area. The detached WebKit
inspector reported a 1279×820 content viewport at 2× scale. No native PNG was exported.

For visual comparison, build the Svelte reference from a disposable snapshot
of `425feddde854`. Build the current release separately. Capture both in Chromium
at 1920×1080 and 1× scale, with the same theme and disposable data. Compare
Sign in, Runners/Dashboard, New runner/Launch, Chat, Tools/Benchmarks,
Library/Resources, Settings/System, and Setup. Capture Rerank in the current
release. Keep these captures separate from native Wails captures.

## November 20 React Library prerequisites

- `wails-react-checked-controls-dark`. Open the Reranking launch panel. Select the model radio and keep automatic port selection checked.
- `wails-react-checked-controls-light`. Cycle to the light theme. Reopen the same panel and capture both checked controls.
- `wails-react-chat-message-focus`. Open a disposable Chat session and focus Message.

Computer Use captured these states inline on macOS arm64. Vite served React
on port 5173 and Wails held the disposable core on port 9379. The display measured
2560×1440 logical pixels with a 2479×1410 work area. The detached WebKit inspector
reported a 1279×820 content viewport at 2× scale. No native PNG was exported.

## November 20 React Library

- `wails-react-library-models`. Open Library. Capture the missing default count, filters, catalog, and row actions.
- `wails-react-library-download-source`. Filter for `reranker`. Open Download source and capture the empty URL field.
- `wails-react-library-runtimes`. Open Runtimes. Capture the hardware line and the runtime cards.
- `wails-react-library-backend-evidence`. Expand LiteRT-LM CPU evidence. Capture the reason, source, and probe result.
- `wails-react-library-override`. Force off the disposable LiteRT-LM CPU backend and open Override. Capture all three choices.

Computer Use captured these states inline in the macOS arm64 Wails development
shell. Vite served React on port 5173. The disposable core listened on port
9379. The display measured 2560×1440 logical pixels with a 2479×1410 work area.
The detached inspector measured 1279×820 content pixels at 2× scale.
Chromium captured the install task, backend results, model catalog, and delete
confirmation at 1920×1080 and 1× scale from release fixtures. No native PNG was exported.

## November 20 React Tools

- `wails-react-tools-launch`. Select Launch one from Embeddings. Capture the sheet with Role set to Embedding.
- `wails-react-tools-embeddings`. Add the disposable PNG and text. Capture the file, dimensions, and vector.
- `wails-react-tools-file-check`. Switch to the text-only runner. Capture the file error and retained vector.
- `wails-react-tools-rerank`. Submit three documents to the Main fixture. Capture scores and original positions.
- `wails-react-tools-benchmark`. Open Benchmark. Capture the fixture report, metrics, and per-query ranks.
- `wails-react-tools-guide`. Reload Benchmark. Capture the guide and Connected with the same tab selected.
- `wails-react-tools-benchmark-role`. Add a second Main runner to the fixture. Select it in Benchmark, then change Role to Reranking. Capture the retained runner.

Computer Use captured these states inline in macOS arm64 Wails development mode.
Vite served React on port 5173 and the disposable core listened on port 9379.
The display measured 2560×1440 logical pixels and 5120×2880 physical pixels.
The usable bounds were (81, 30, 2479, 1410). The detached WebKit inspector measured
a 1279×820 content viewport at 2× scale without horizontal document overflow.
The capture included native chrome. The inference and report values came from a
WebKit fixture. No native PNG was exported. [Native reproduction](../../desktop-debugging.md#verify-react-tools)

## November 20 React Settings and Setup

Computer Use captured the native Wails window inline on macOS arm64.
React Vite served port 5173 and the disposable core served port 9379.
WebKit reported a 1279×820 viewport at 2× on a 2560×1440 display.
The work area measured 2479×1410 logical pixels.

Captures include the Setup count of three, running install rows, the Quit and API key confirmations, Appearance, Factory Reset, About, and the first Chat reply.
The reply used real LiteRT-LM 0.19.2 and Gemma 4 E2B on CPU.
The capture of the key confirmation kept the key hidden.
The repair capture shows real launch progress, one open rail check, and both remaining steps Open.
The cold restart captures show the restored runner on Runners and disabled Setup controls after reopening from Maintenance.
No repository PNG was exported for WU-30.

[Reproduce the native captures](../../desktop-debugging.md#verify-react-settings-and-setup)

## November 19 React Runners

- `wails-react-runners-empty`. Open Runners with no runner. Capture the three routes and the empty list.
- `wails-react-new-runner-panel`. Open New runner and choose a downloaded model. Capture the selected model and runtime.
- `wails-react-runners-detail`. Launch the runner. Capture the Main route and the selected healthy runner.
- `wails-react-runners-stop`. Select Stop for the Main runner. Capture the dialog that names the role.

Computer Use captured these states inline on macOS arm64 with a live Wails
development shell. No native PNG was exported. The display measured 2560×1440
logical pixels and 5120×2880 physical pixels. WebKit measured a 2479×1410 work
area and 1279×820 content viewport at 2× scale.
[Native reproduction](../../desktop-debugging.md#verify-react-runners-and-new-runner)

## November 19 React Chat

- `wails-react-chat-reply`. Send a short message to the Main runner. Capture the final reply and Generation panel.
- `wails-react-chat-stopped`. Stop the runner and return to Chat. Capture the banner with Start and Launch another.
- `wails-react-chat-clear`. Select Clear. Capture the confirmation with Cancel focused.

Computer Use captured these states inline on macOS arm64 in Wails development
mode. No native PNG was exported. The display measured 2560×1440 logical pixels
and 5120×2880 physical pixels. WebKit measured a 2479×1410 work area and a
1279×820 content viewport at 2× scale.
[Native reproduction](../../desktop-debugging.md#verify-react-chat)

## November 19 React corrections

- `wails-react-chat-llama-reply`. Send a short message to the healthy llama.cpp Main runner. Capture the final reply.
- `wails-react-chat-activity-logs`. Restart the disposable shell. Open Chat and Activity Logs. Capture the saved reply and log filters.
- `wails-react-runner-health-missing`. Open the restored runner's Overview before starting it. Capture Health check with Not reported.
- `wails-react-missing-embedding-model`. Switch the Embedding draft to LiteRT-LM with an empty model folder. Capture the missing model and its Download control.

Computer Use captured these states inline from Wails on macOS arm64. The display
measured 2560×1440 logical pixels and 5120×2880 physical pixels. The work area
measured 2479×1410. The WebKit viewport measured 1279×820 at 2× scale. The
window captures included native chrome. No PNG was exported.
[Native reproduction](../../desktop-debugging.md#verify-the-react-corrections)

## November 20 React styling

- `wails-react-styling-runners`. Capture Runners with a healthy Main runner selected and Overview open.
- `wails-react-styling-new-runner`. Capture the Sheet with the model radios and Runtime picker visible.
- `wails-react-styling-chat`. Capture a completed reply with the Message field and Generation controls visible.
- `wails-react-styling-activity`. Open Activity on Chat. Capture Tasks and events with the completed runner start.
- `wails-react-styling-palette`. Open the command palette with Cmd K. Capture the search field and options.
- `wails-react-styling-sign-in`. End the disposable webview session. Capture Sign in with both fields empty.

Computer Use captured all six states inline in Wails development mode on macOS
arm64. Vite served React on port 5173. The disposable core listened on port 9379.
The display measured 2560×1440 logical pixels. The work area measured 2479×1410.
The WebKit content viewport measured 1279×820 at 2× scale. No native PNG was exported.
The separate before and after PNGs came from Chromium and embedded release cores.
[Native reproduction](../../desktop-debugging.md#verify-the-react-styling-migration)

The review repair has three additional inline Wails states at the same viewport.

- `wails-react-styling-sort`. Focus Name and press Enter. Capture the descending marker.
- `wails-react-styling-draft`. Reselect Backend. Capture Offload all and the context override.
- `wails-react-styling-thinking`. Open the Thinking disclosure. Capture the reasoning in the disposable transcript fixture.

## November 19 password policy

Computer Use captured `wails-create-account-password-hint` and `wails-change-password-hint` inline with empty password fields.
No native PNGs were exported. Follow the [native account capture steps](../../desktop-debugging.md#verify-native-account-states).
See the [desktop receipt](../../desktop-acceptance.md#november-19-password-policy) for viewport and display metrics.

## November 18 account and API key

Computer Use captured `wails-create-account`, `wails-account`, and `wails-account-password` inline.
The first form and password fields were empty. The Account capture kept the key hidden.
No native PNG was exported. Follow the [native account capture steps](../../desktop-debugging.md#verify-native-account-states).
See the [desktop receipt](../../desktop-acceptance.md#november-18-account-setup-and-restart) for display and viewport metrics.

## November 19 Recommended setup

- `wails-setup-recommended`. On Setup, scroll to Checks and Recommended. Capture the `uv` state and the bulk button.
- `wails-resources-recommended`. On Resources, scroll to Runtimes. Capture both recommendation labels.

Computer Use captured both Wails states inline. No native PNG was exported.
Chromium captured the embedded Linux release and the separate Vite fixture at 1920×1080 and 1× scale.
Follow the [native guided setup procedure](../../desktop-debugging.md#verify-native-recommended-setup).

## November 19 Setup flow

- `wails-setup-first-start`. Create a disposable account on a fresh home and capture Storage when Setup opens.
- `wails-setup-checks`. Scroll to Checks and Steps. Capture the three open steps.
- `wails-setup-restart`. Save a disposable model folder. Capture Restart required, Quit, and the native restart sentence.

Computer Use captured these states inline on macOS arm64 in Wails development mode. No native PNG was exported.
Linux Chromium separately captured the embedded core at 1920×1080 and 1× scale.
Follow the [native Setup procedure](../../desktop-debugging.md#verify-native-setup).

## November 18 LiteRT GPU embedding launch

Follow the [native debugging guide](../../desktop-debugging.md#start-development) with a disposable application home.
Install LiteRT-LM 0.19.2 and EmbeddingGemma 2 740M.
Open Dashboard and select Launch LiteRT-LM.
Select the Embedding role, the 740M model, and GPU. Expand Advanced options.

- `wails-litert-embedding-gpu-defaults`. Scroll to Advanced options. Capture both CPU checkboxes cleared.
- `wails-litert-embedding-vision-cpu`. Select the vision CPU checkbox. Save the profile. Capture the checked vision box, cleared audio box, and save confirmation.

Computer Use captured both Wails states inline. The PNGs were not exported.
The [desktop acceptance receipt](../../desktop-acceptance.md#november-18-litert-gpu-embedding-launch) records the display and viewport metrics.
The local TUI captures `tui-gpu-defaults.png` and `tui-cpu-overrides.png` use the real renderer with a 160×40 terminal and a catalog fixture.
To repeat the TUI states, open Wizard in the rendered fixture and choose LiteRT, Embedding, GPU, and the 740M model.
Open Advanced options and use the existing choice modal for each CPU override.
The TUI images and their ANSI sources are under `dist/litert-media-launch-20261118/`.

## November 18 EmbeddingGemma 2 variants

Follow the [native debugging guide](../../desktop-debugging.md#start-development) with a disposable application home.
Install LiteRT-LM 0.19.2 and the 270M and 440M artifacts in Resources.
In Dashboard, launch both models as CPU embedding runners on separate ports.
Open Benchmarks and select Embeddings.

- `wails-embeddings-270m-text-result`. Select the 270M runner. Confirm file selection is disabled. Submit text and capture the 768-dimensional result.
- `wails-embeddings-440m-image-result`. Select the 440M runner. Confirm PNG and JPEG are listed. Submit text and a PNG, then capture the 768-dimensional result.

Computer Use captured both states inline. The PNGs were not exported.
The [desktop acceptance receipt](../../desktop-acceptance.md#november-18-embeddinggemma-2-variants) records the display and viewport metrics.

## November 7 managed probe controls

Computer Use captured the native Wails development System controls, running task, and completed CPU/GPU result inline.
Stable state names are `wails-system-managed-probes-idle`, `wails-system-managed-probes-running`, and `wails-system-managed-probes-completed`.
No PNG artifacts with these names were exported.
Follow [the reproduction steps](../../desktop-debugging.md#reproduce-managed-probe-captures).
The display measured 2560×1440 logical pixels and 5120×2880 physical pixels at 2× scale.
The usable bounds were `(81,30,2479,1410)`; the content viewport measured 1279×820 without horizontal overflow.
The [repair receipt](../../managed-probe-button-20261107.md) records runtime provenance and final verification.
The clean installed `411049c` app also has inline captures of the completed probe task and restored healthy embedding runners.
The preceding dimensions describe the development inspector measurement.

## October 29 Wails native coverage

`wails-dashboard.png` was exported from the native Wails WebKit inspector.
Computer Use selected `.app-shell` and invoked Capture Screenshot.
The PNG measures 2560x1642 pixels and excludes native window chrome.
It contains no token, private chat, or personal path.
The ordinary content viewport measured 1279x820 logical pixels at 2x scale.
The app surface capture includes a one-pixel rounding difference at each edge.
The display measured 1512x982 logical pixels and 3024x1964 physical pixels.
Its usable area measured 1454x949 logical pixels, starting at (58,0) in Cocoa coordinates.
The native window measured 1279x851 logical pixels at (145,49).
The initial content bounds measured 1279x819 before the final webview layout.
The inspector console later measured the settled 1279x820 viewport without horizontal overflow.

Other PNG files retain their historical provenance.
Use these stable state names when repeating the native workflow:

- `wails-dashboard`: open Dashboard and confirm Service connected before capture.
- `wails-resources-reload`: open Resources, reload, and confirm Service connected and Browse controls remain.
- `wails-directory-cancel`: open Browse, cancel the native directory dialog, and confirm the path stays unchanged.
- `wails-startup-failure`: use a disposable file as the application home, confirm the native error dialog, then Quit and verify exit status 1.
- `wails-close-restore`: close the main window, launch again, and confirm the same core process serves the restored window.

Resources reload, directory cancellation, close, restoration, and explicit Quit were inspected through native accessibility actions.
Do not infer a retained screenshot for every inspected state.
See `docs/desktop-acceptance.md` for dimensions, final checks, and remaining limits.

## Recorded Dimensions

The September 26 baseline contains 18 live Tauri captures for WU-15.
The October 26 captures below supersede the affected baseline files.
The host ran macOS 26.6.2 on an Apple M2 Pro arm64.
The display measured 1512x982 logical pixels and 3024x1964 physical pixels at 2x scale.
Its available work area measured 1440x949 logical pixels at top-left coordinates (72,33).
The maximized native window occupied that work area and provided a 1440x917 content viewport.
Native title chrome accounted for 32 logical pixels.
Seventeen PNGs measure 2880x1898 pixels, including the native capture surface.
`chat-window-minimum.png` measures 2560x1600 pixels from a 1280x800 window and 1280x768 content viewport.

The isolated Go service used a managed HTTP fixture named `wu15-fixture-main`.
Its responses and logs demonstrate desktop behavior; they do not prove model inference.
Runtime readiness remains visibly missing or unknown where no native runtime was installed.
Personal and temporary paths were redacted in rendered text without saving application data.
Finite CSS animations were finished before capture because the locked host suspended their progress.
These static captures do not establish animation timing, native tray behavior, or VoiceOver order.
WU-16 in [the roadmap](../../roadmap.md) owns candidate acceptance and performance evidence.

## October 26 runtime upgrade captures

`resources.png`, `runners-launch.png`, and `launch-advanced.png` were refreshed through live Tauri MCP.
`resources-native-embedding.png` adds filtered catalog coverage for both embedding model identities.
The host ran macOS 27.0.1 on an Apple M2 Pro.
The active display measured 2560x1440 logical pixels and 5120x2880 physical pixels at 2x scale.
The available area measured 2482x1410 logical pixels, beginning at (78,30).
The 1440x949 native window provided a 1440x917 content viewport.
Each native PNG measures 2880x1898 pixels.
The isolated application installed official LiteRT-LM 0.18.1 through its runtime installation action.
The Resources captures were refreshed again after the second dependency batch.
They show selected LiteRT-LM 0.18.1 and llama.cpp b11669 with the updated Svelte and Tauri dependencies.
The display, viewport, scale, and redaction method remain the same.
Native clicks opened Resources and Launch; scripted select changes chose the model and GPU backend.
Scripted scrolling exposed the advanced controls and filtered catalog.
Temporary DOM redaction normalized personal paths without saving data.
Finite animations were finished before capture; animation timing was not verified.
The catalog shows optional models as missing in the configured model folder.
Physical inference used separate experiment copies, as recorded in the runtime upgrade receipt.

`tui-launch-options.png` is a deterministic `Model.View().Content` render from an isolated HTTP fixture.
It measures 1973x996 pixels from a 149-column by 40-row terminal.
It is TUI evidence, not a native Tauri capture or inference receipt.
The separate rendered TUI suite passed all 47 tests.

## Historical Svelte page coverage

- `dashboard.png` — Compact two-tile Dashboard workspace with inline runtime and role sections.
- `chat.png` — Chat workspace.
- `benchmarks.png` — Benchmarks workspace.
- `resources.png` — Resources workspace.
- `system.png` — System workspace.

## Historical Svelte and terminal component coverage

- `chat-thinking.png` — Expanded thinking row in chat messages.
- `chat-legacy-recovery.png` — Legacy embedding session with its original history, draft, and explicit main-runner recovery.
- `chat-recovered.png` — Same history and draft after explicit selection, with Send enabled.
- `chat-window-minimum.png` — Legacy recovery and sampling fields at the configured minimum window size.
- `runner-inspector-overview.png` — Dashboard runner inspector Overview tab with an enabled Start action.
- `runner-inspector-configuration.png` — Dashboard runner inspector Configuration tab.
- `runner-inspector-logs.png` — Dashboard runner inspector Logs tab with fixture startup stdout and stderr.
- `runners-launch.png` — Dashboard launch modal before backend selection.
- `launch-advanced.png` — Dashboard launch modal scrolled to its expanded advanced-options section.
- `runners-delete-confirm.png` — Dashboard runner close confirmation.
- `system-factory-reset.png` — Factory Reset confirmation.
- `command-palette.png` — Global command palette.
- `resources-native-embedding.png` — Separate legacy and native EmbeddingGemma catalog entries.
- `tui-launch-options.png` — Supported LiteRT GPU options without GPU decode tuning.
- `activity-logs.png` — Expanded activity drawer with compact event rows and collapsed raw-log filters.

Before committing, inspect every changed image. Remove credentials, tokens,
private chat text, and personal paths. Use an isolated application home or
temporary rendered-text redaction without changing persisted application data.

Do not add transient filenames. Replace the stable file for an existing state.

## November 7 maintenance captures

The following files record the historical maintenance run:

- `wails-chat-maintenance.png`: native Wails Chat, retained draft, and generation settings.
- `wails-palette-maintenance.png`: native Wails palette showing the current theme action.
- `tui-wu18-chat.png`: actual TUI model output with sessions, transcript, and retained draft.
- `tui-wu18-modal.png`: actual TUI model output with the production confirmation overlay.

The native host was macOS 27.2 on an Apple M2 Pro.
The shell linked Wails 3.1.0 and loaded Vite at `http://127.0.0.1:5173`.
The core used fixed port `9379` with `VITE_G0LITELLAMA_ORIGIN=http://127.0.0.1:9379`.
The process used `G0LITELLAMA_DESKTOP_DEV=1` and a disposable application home.
The private inspector build used `private_mac_apis` and `G0LITELLAMA_DESKTOP_INSPECTOR=1`.

The logical display measured 2560×1440 pixels at 2× scale.
The usable area measured 2479×1410 pixels at (81,30).
The content viewport measured 1280×820 pixels without document overflow.
The title chrome added approximately 32 logical pixels.
The native inspector exported Chat from `.app-shell` and the palette from `body`.
The PNG dimensions are 2562×1642 and 2562×1762 respectively.
Export bounds differ from viewport bounds; neither PNG contains native chrome.
The palette body export includes the skip link and omits compositor backdrop blur.
Use the inline native window capture for the composited modal appearance.
Computer Use also captured native windows and the rename dialog inline.
These are distinct captures, not browser fixtures or historical Tauri evidence.

Reproduce native Chat:

1. Follow `docs/desktop-debugging.md` with a disposable application home.
2. Open Chat.
3. Create a session.
4. Enter a disposable draft.
5. Rename the session to `Maintenance chat`.
6. Reload the webview and verify the session, draft, and connected service.
7. Inspect `.app-shell` in the native WebKit Elements tab.
8. Select Capture Screenshot and save `wails-chat-maintenance.png`.

Reproduce the palette:

1. Open Search workspaces and actions.
2. Search for `theme`.
3. Press Enter to cycle the theme.
4. Reopen the palette and search for `theme`.
5. Verify that Current choice matches the new theme.
6. Inspect `body` and select Capture Screenshot.
7. Save `wails-palette-maintenance.png`.

These historical captures used the screenshot skill and `tui/` module at the recorded revision.
Create a temporary test with a managed main runner, two sessions, a transcript, and an unsent draft.
Write `Model.View().Content` at 140 columns and 40 rows.
Open the production `openSetupConfirmation("factory-reset", "")` path for the modal capture.
Verify that the modal blocks a background footer click without executing the reset.
Render both ANSI files with `render_ansi_png.py --font-size 16 --padding 16`.
Remove the temporary test and ANSI files after capture.
The renderer used Menlo, Python 3.14.5, and Pillow 13.0.0.
Both TUI PNGs measure 1432×832 pixels.
They are deterministic model renders, not native Wails or interactive terminal captures.

## November 7 media embedding captures

Computer Use captured the live Wails embedding panel inline.
The shell used `G0LITELLAMA_DESKTOP_DEV=1`, the private inspector build, Vite on port 5173, and core port 9379.
The application home, user home, model folder, and LiteRT registry were disposable.
The selected runner used real LiteRT-LM 0.19.1 and the verified EmbeddingGemma 2 model.
The logical display measured 2560×1440 at 2× scale.
WebKit reported usable bounds (81,30,2479,1410) and a 1280×820 content viewport.
The native window measured 1279×851 logical pixels, including chrome.
No horizontal document overflow was present.

Inline captures cover the empty panel, selected image result, selected WAV result, and inline validation error.
The image and WAV produced actual 768-dimensional vectors.
Copy JSON announced successful completion.
Authenticated reload retained the service connection and restored Retrieval benchmark as the default tool.
No new native PNG export succeeded; no browser PNG is labeled as native evidence.

Reproduce the native states:

1. Start the documented Wails development shell with isolated application and user homes.
2. Install the optional native EmbeddingGemma 2 model and its pinned runtime into that home.
3. Launch the model with the embedding role and CPU backend.
4. Open Benchmarks and select Embeddings.
5. Capture the empty panel through Computer Use.
6. Select Google's Golden Gate PNG through the native file dialog.
7. Create the embedding and capture its selected file, model, dimensions, and JSON.
8. Clear the selected file.
9. Select the normalized mono 16 kHz spoken-poem WAV from the physical receipt.
10. Create the embedding and capture its result.
11. Clear the files and leave the text empty.
12. Create an embedding and capture the inline validation error.
13. Reload the webview and confirm the authenticated service reconnects.
14. Quit through the native application menu.
15. Confirm process and listener cleanup through terminal inspection.

Do not inspect the stopped application binding after Quit; it can automatically relaunch the bundle.
The execution receipt records the relaunch audit from this run.

`tui-embeddinggemma2-launch.png` is a deterministic TUI render, not a native Wails capture.
It measures 1675×876 pixels from actual `Model.View().Content` at 149 columns by 40 rows.
It uses Menlo at 18 pixels, 18-pixel padding, and the existing `win98` palette.
The fixture feeds actual catalog metadata and an actual `launch.BuildPlan` result into the model.
Its executable is the fixture path `/runtime/llama-server`; no runtime starts.
The visible header says “Fixture only; no inference”.
The temporary Go test and ANSI file were removed after rendering.
The separate rendered TUI suite passed all 47 tests.

Reproduce the deterministic render with the model screenshot skill and the declared catalog/planner fixture.
Use the renderer with `--font-size 18 --padding 18`.
Its SHA-256 is `bbf53fb430dd77ebb7b4940b97418a8a55854ca7172a97493feb0edd4e37821c`.
