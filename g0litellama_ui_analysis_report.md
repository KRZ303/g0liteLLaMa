# g0liteLLaMa UI & Component Analysis Report

This report preserves historical captures and the last recorded UI evidence.
Canonical desktop screenshots are under `docs/screenshots/current/`. Stable
LiteRT-LM 0.15 evidence remains under `docs/screenshots/litert-015/`.

The desktop shell moved from Tauri to Wails v3 on October 28, 2026.
The linked desktop PNG files below remain historical Tauri evidence.
The October 29 Wails Dashboard was captured inline through Codex Computer Use
and exported from the native WebKit inspector as `wails-dashboard.png`.
That explicitly named artifact does not replace the historical unprefixed PNG files.
The current native workflow is documented in `docs/desktop-debugging.md`.

The Wails webview exchanges its initial fragment token for an HttpOnly session
cookie before starting API consumers. It records the core origin in session
storage to retain native controls after reload. HTTP, SSE, and WebSocket use
the cookie for reload authentication. Native directory selection uses
`POST /g0litellama/v1/desktop/native/select-directory`.

October 29 native development observations confirmed the connected Dashboard,
Resources, directory-dialog cancellation, and authenticated reload with Browse
controls retained. Cmd+W hides the fixed shell while its core listener remains.
A second launch restores the existing window. Cmd+Q removes the listener.
These observations establish shell behavior, not inference or Windows/Linux acceptance.
The acceptance receipt records final verification and its limits.

![Native Wails Dashboard](docs/screenshots/current/wails-dashboard.png)

## November 19 React foundation

The opt-in React UI adds the account gates, the rail, and the top bar. Search
and Activity are disabled for this unit. The destination addresses open
placeholders for the units that build their content.

On macOS arm64, Computer Use captured the empty Create account gate and the
authenticated Setup frame inline in Wails development mode. Vite served React
on port 5173. The fixed core used port 9379 and a disposable app home. The
2560×1440 logical display had a 2477×1410 work area. WebKit reported a
1279×820 viewport at 2× scale. Check connection, the Appearance menu link,
and authenticated reload passed. [Reproduction steps](docs/desktop-debugging.md#verify-the-react-foundation)

Chromium captured Svelte and React Sign in and the frame in dark and light
themes from the macOS arm64 embedded release cores at 1920×1080 and 1× scale.
The theme, accent, fonts, panel radius, and material checks matched. The
React frame follows the new layout and uses shadcn controls. On kAI, Chromium
also captured both dark Sign in gates and the React frame from the Linux
amd64 embedded release cores at 1512×982 and 1× scale. Browser captures are
task artifacts. The native captures are inline.

The review repair checks Setup on the first authenticated load at `/`. Selecting
Runners from Setup stays on Runners until reload. A known open step can open
Setup before the full count is available. Computer Use captured the empty gate,
Runners after explicit navigation, and Setup after WebKit Reload in Wails on
macOS arm64. The webview measured 1280×820 at 2× scale on a 2560×1440 display
with a 2479×1410 usable area. Playwright repeated the dark and light captures
from the embedded releases in Chromium at 1920×1080 and 1× scale.

The reconnect repair retries the startup snapshot after the service recovers.
Chromium verified that Setup and the event stream recover after the initial
state reads fail. Computer Use captured the Setup frame after authenticated
WebKit Reload in Wails on macOS arm64. A separate inspector launch measured
1280×820 webview bounds at 2× scale on a 2560×1440 logical display.

The round 4 repair covers an outage after the initial state response. The
embedded React release resumed the event stream and opened Setup after
the failed inventory reads retried. A Wails development run used a temporary
Vite fault fixture and captured the same automatic Setup recovery inline.
The [native receipt](docs/desktop-acceptance.md#wu-24-post-state-outage)
records the fixture and dimensions.

## November 19 React shell

The opt-in React build adds the Activity panel and command palette. Activity
shows the running count and failure indicator in the frame. Its two tabs show
tasks and server events, and logs with source, stream, level, and text filters.
The palette searches 13 addresses, shell actions, and tasks. The connection
popover shows the two stream states. Shared toasts, inline errors, and
confirmation dialogs carry the existing theme tokens.

Computer Use captured the command palette, selected task, cancellation toast,
Logs tab, connection popover, and reloaded Activity panel inline on macOS arm64.
The Wails shell used React Vite on port 5173 and the disposable core on port
9379. WebKit measured a 2560×1440 display, a 2479×1410 work area, and a
1279×820 viewport at 2× scale. Cmd K opened the palette. A fixture task at
42% selected from the palette and moved to `cancelled` after Cancel. Both
streams showed Connected. The panel reopened at 296 pixels after WebKit
Reload. These are inline native captures. [Reproduction steps](docs/desktop-debugging.md#verify-the-react-shell)

The native Logs capture shows the filters and empty state. The browser tests
supplied log lines, stream status frames, failed requests, and the native Quit
entry point. Chromium passed the React suite on macOS arm64 and kAI Linux
amd64 against the embedded releases. The macOS runs captured the Svelte and
React sign-in and frame comparison at 1920×1080 and 1× scale. Native Windows
was outside the observed platform coverage.

The round-one repair restores recent server events after reload and keeps
toasts above Activity when it opens or resizes. On macOS arm64, Computer Use
captured the cancellation error in dark and light Wails development mode.
The error came from a one-request fixture. A successful retry reached the
disposable core. WebKit Reload kept Activity open at 232 pixels and restored
the task's Create, Progress, and Cancel events. The viewport was 1279×820 at
2× scale on a 2560×1440 display with a 2479×1410 work area. The captures are
inline. [Reproduction steps](docs/desktop-debugging.md#verify-the-react-shell)

The next repair checks core health when log handshakes fail before events
connect. Chromium against React Vite and the Wails core skipped a 9.8 MB
historical frame and showed the later task creation event after one state read.
Native WebKit on macOS 27.2.1 withheld the later events after reload. They
appeared when the core sent a task progress event. Computer Use captured the
stall inline at a 1280×820 viewport and 2× scale. The display was 2560×1440
logical pixels with a 2479×1410 work area.
[Reproduction steps](docs/desktop-debugging.md#verify-the-react-shell)

The macOS Wails repair uses WebKit's EventSource for startup history.
The live fetch stream resumes after the last validated revision. On macOS
27.2.1, Activity skipped two 9.8 MB historical frames after WebKit reload
and showed both later task creation events before another write. The
inspector recorded one state request. A subsequent progress event updated
the task to 57%. Computer Use captured the replay inline at a 1279×820
viewport and 2× scale. The display was 2560×1440 logical pixels with a
2482×1410 work area. [Reproduction steps](docs/desktop-debugging.md#verify-the-react-shell)

## November 19 React Runners

The opt-in React home shows Main, Embedding, and Reranking routes above the
runner list and detail. The route picker keeps a stopped selection visible
while showing the runner that still serves the role. Runner detail keeps its
selected runner and tab in the address. The Logs tab has independent filters
and pause controls. The New runner panel keeps its draft across pages and
offers missing model downloads and runtime installs in place.

On macOS arm64, the Wails development shell loaded React from Vite on port
5173 and used a disposable core on port 9379. WebKit reported a 2560×1440
logical display, 2479×1410 work area, and 1279×820 viewport at 2× scale. No
horizontal workspace overflow appeared. Computer Use captured the empty
home, the New runner panel, the healthy routed runner, and the routed Stop
confirmation inline. No native PNG was exported. The visual comparison used
the Svelte Dashboard and Launch layout in the existing report. The React
page retains the theme, glass panels, typography, and color tokens.

The real launch used llama.cpp b12359 on Metal and a read-only Qwen3.5 0.8B
GGUF model. The panel opened from Chat and kept the draft after Cancel. Launch
closed the panel and selected the healthy Main runner. WebKit reload kept the
selected runner and Logs tab. An authenticated loopback HTTP client received
HTTP 200 and nonempty response content from `/v1/chat/completions`. A separate
request from the Vite origin failed WebKit's CORS check because the response
contained multiple origins. [Native reproduction](docs/desktop-debugging.md#verify-react-runners-and-new-runner)

## November 19 React Chat

React Chat retains the session tabs, transcript, composer, and Generation
panel from the Svelte layout. The runner picker is in the header. The banner
shows the reason a runner is unavailable and offers Start and Launch another.
A reply keeps streaming while another page is open. Clear asks for confirmation.

Wails development mode on macOS arm64 streamed a real Gemma 4 reply through
LiteRT-LM 0.19.2 on CPU. Reload kept the final reply. The stopped-runner
banner showed Start progress and cleared when the runner was healthy.
Launch another kept the Chat address. Cancel in the Clear dialog kept both
messages. The WebKit viewport was 1279×820 at 2× scale, on a 2560×1440
logical display with a 2479×1410 work area. Computer Use captured the reply,
stopped-runner banner, and Clear confirmation inline at that viewport.
[Native reproduction](docs/desktop-debugging.md#verify-react-chat)

## November 19 React corrections

Runners hides unhealthy implicit runners. Review states when the core will
route the first ready runner. A route picker sends a request on commit.
Chat marks an unsaved reply and offers Retry save. A newer server transcript
takes precedence. A pending confirmation keeps both buttons disabled.
Activity marks failures that arrive after the initial snapshot and summarizes
event payloads over 64 KiB.

On macOS arm64, Wails development mode launched llama.cpp b12359 on Metal
with the existing Qwen3.5 0.8B GGUF. Chat streamed a final assistant reply
through the Vite origin. WebKit confirmed the saved assistant message after
restart. Computer Use captured the final reply and Activity Logs inline.
The display measured 2560×1440 logical pixels with a 2479×1410 work area.
The detached inspector measured a 1279×820 viewport at 2× scale.
The review repair also captured the restored runner's Overview inline at that viewport.
The runner showed a local health-check time while running and Not reported after restart.
In a separate disposable home with an empty model folder, switching to LiteRT-LM kept the
Embedding role and its Download controls. Computer Use captured the launch panel inline.
[Native reproduction](docs/desktop-debugging.md#verify-the-react-corrections)

## November 20 React styling

The React UI uses shadcn Sheet, Textarea, Checkbox, Radio Group, Table, Badge,
Collapsible, and Select. Tailwind utilities replace the six feature stylesheets.
`ui/src/theme.css` retains 446 lines for tokens, glass, and shared rules.

Chromium compared the embedded WU-32 and WU-33 releases at 1920×1080 and 1×
scale in both themes. Sign in matched pixel for pixel. Runners and Overview
matched. The loopback port and a few dark shell edge pixels differed.
New runner kept its layout and uses
the new close, chevron, disclosure, and selection glyphs. The Chat runner
picker was about 19 px narrower for the selected fixture label. The Chat
checkboxes use the new glyphs. Activity and the palette kept their foreground
layout. Their background reflects the Chat control changes. The Activity
event time and the loopback port depend on the fixture.

The uncompressed embedded JavaScript grew from 775,460 to 847,065 bytes.
CSS grew from 103,044 to 120,823 bytes.

Computer Use captured all six states inline from Wails development mode on
macOS arm64. A managed llama.cpp b12359 runner on Metal replied to a Chat
message using an existing Qwen3.5 0.8B GGUF. The display measured 2560×1440
logical pixels with a 2479×1410 work area. The WebKit viewport measured
1279×820 at 2× scale.
[Native reproduction](docs/desktop-debugging.md#verify-the-react-styling-migration)

The review repairs preserve the New runner draft on a same-value selection.
They keep model navigation on the radios and Advanced options available during
a profile save. Wails captured the preserved offload and context settings,
the descending Name sort marker, and a Thinking disclosure with fixture
content. The browser comparison matched the original runner header pixels.
Reselecting the current Chat runner or reasoning effort leaves the session
revision intact. The browser replay found no new visible change.

### Library prerequisites

New runner selects a compatible default model after a role change. A hidden
implicit runner does not trigger a manual route choice. Chat disables the
Choose runner placeholder. Clear focuses Message. Close focuses the next
session's Message field or New chat when the conversation list empties.
A successful Chat save clears the streaming progress error toast.

The checked radio and checkbox follow the primary theme colors. Computer Use
captured both controls in dark and light New runner and the focused Message
field in macOS arm64 Wails development mode. The WebKit viewport measured
1279×820 at 2× scale. The display measured 2560×1440 logical pixels with a
2479×1410 work area. The native captures are inline.

Chromium revealed closed Advanced options from a text fragment match. The
1117×171 Message field captures matched pixel for pixel between WU-33 and
the corrected embedded release at 1920×1080 and 1× scale.
[Native reproduction](docs/desktop-debugging.md#verify-the-library-prerequisites-in-react)

### Library

Models shows the default download set, four filters, and one action per model.
The row shows each runner that uses the model. The delete confirmation repeats
those names. Download source keeps the Nextcloud URL in page memory.

Runtimes groups install candidates and backend readiness by runtime. The
hardware summary links to Settings About. LiteRT-LM shows the `uv` state and
Probe on CPU and GPU. The Override menu explains how each choice affects
New runner. Evidence and recovery shows each backend's reason and sources.

The macOS arm64 Wails development shell showed three missing defaults and zero
installed runtimes in its disposable home. Find narrowed the catalog to the
reranker. Details opened `/settings/about`, and reload restored Models.
Force off changed LiteRT-LM CPU to Blocked. Use detected state restored Unknown
and cleared the mark. Computer Use captured both tabs, the expanded download
source, backend evidence, and the Override menu inline. WebKit measured
1279×820 at 2× scale on a 2560×1440 logical display with a 2479×1410 work area.
[Native reproduction](docs/desktop-debugging.md#verify-react-library)

Embedded Chromium at 1920×1080 and 1× scale exercised install, probe, download,
cancellation, and deletion with fixtures. Physical runtime installation,
model download, and inference probes were outside the native check.
The dark Svelte references showed the same filters and in-place tasks under
Resources. The React catalog uses one row per model, and Runtimes puts the
readiness evidence from System inside each runtime card. Both use the dark
glass surface, muted secondary text, and state colors.

### Tools

Tools has linked Embeddings, Rerank, and Benchmark tabs. The shared picker
shows managed runners that are running and healthy or degraded. Launch one
opens New runner with a role preset on the current tab. Each tool retains its
inputs and last result in memory while the workspace is open.

Embeddings shows the selected runner's supported media, the 20 MiB and 16-part
limits, the selected files, and the vector. Changing to a text-only runner
shows an image error immediately. Copy JSON confirms the copy with a toast.
Rerank accepts a query, a document list, and optional Top N. It shows scores in
descending order with each document's original position. Benchmark keeps
progress and Cancel in the controls and displays all returned cases. The
filter and sort persist across navigation. A stopped runner leaves its last
report visible, and a failed task displays the server reason.

Computer Use captured the launch sheet, embedding and file error, ranking,
benchmark result, and guide inline in macOS arm64 Wails development mode.
WebKit measured 1279×820 at 2× scale on a 2560×1440 logical display with a
2479×1410 work area. Reload preserved Benchmark and reconnected the real core.
Runner and inference results came from a disposable webview fixture.
[Native reproduction](docs/desktop-debugging.md#verify-react-tools)

Chromium at 1920×1080 and 1× scale captured both the shipped Svelte references
and the embedded React release with fixtures. Embeddings retains the input
and vector columns. Benchmark places the controls above the ranks and metrics.
Both React tabs use the shared dark glass surfaces and controls. The fixture
report shows 13 rows to verify that the React table displays every case.

## November 20 React Settings and Setup

Settings moves the Svelte Account, Storage, hardware inventory, and maintenance into five addressable sections.
Appearance uses the existing local theme and accent preferences.
The native folder picker fills an editable path. Save applies it at the next start.
Desktop Quit and API key replacement use confirmations. Factory Reset also requires the typed phrase.

Setup shows the application home, host checks, and each recommended runtime and model.
Install and Launch run on the page. Launch uses the same backend choice as New runner and an automatic port.
Open Chat prepares the first conversation when needed.
The runtime, model, and runner checks determine rail visibility and root landing.
A registered runner keeps Setup complete when stopped or restored, unless its current start task is active, failed, or canceled.
Open Chat requires a currently usable Main runner.

The macOS arm64 Wails development run used React Vite on port 5173 and the disposable core on port 9379.
WebKit measured 1279×820 at 2× on a 2560×1440 logical display and a 2479×1410 work area.
Computer Use captured Setup before install, runtime install progress, Quit and API key confirmations, Light and Iris, typed reset, About, and the final real Chat reply.
The registry and runtime caches were disposable. Existing Nextcloud models supplied the three catalog defaults.
The macOS shell ran real LiteRT-LM 0.19.2 and Gemma 4 E2B on CPU.
[Native reproduction](docs/desktop-debugging.md#verify-react-settings-and-setup)

Chromium on macOS verified the embedded release for the five Settings addresses, storage save, preference persistence, actual account requests, and Factory Reset.
Chromium supplied simulated model downloads, task failure, unavailable runtime evidence, and a launch fixture.
The native captures are inline. The repo contains no new PNG exports for this unit.

The repair capture shows the native Setup rail count, the running task, and the two open steps.
The real reply still completed. Storage used a disposable test folder, and the full canonical metadata manifest matched.
After a cold Wails restart, Runners opened with the saved runner created and health unknown.
Setup stayed off the rail. Opening it from Maintenance showed disabled Launch and Open Chat controls.
The embedded suite verified created and stopped runners with an empty task projection.

## November 19 Recommended setup

Setup shows the recommended runtimes and catalog models above the manual steps.
The section lists known sizes and task states. It can start missing items and retry a failed item on its own.
Resources marks the recommended runtime candidates. Checks reports the `uv` lookup state.

Computer Use captured Recommended and both Resources labels inline in the macOS arm64 Wails development app.
Vite ran on port 5173 and the core ran on port 9379 in a disposable app home.
The logical display was 2560×1440 with a 2477×1410 usable area at 2× scale.
The detached WebKit console measured 1279×820 CSS pixels at 2× scale and showed Vite connected.
The native captures were not exported. [Native capture steps](docs/desktop-debugging.md#verify-native-recommended-setup)

Chromium 157 on kAI captured the Linux amd64 release core at 1920×1080 and 1× scale.
The embedded-core capture shows the Linux recommendations. The separate Vite fixture captures show the fresh batch and a gated model failure.

## November 19 Setup flow

Setup and Resources use the same five storage cards. Setup also shows hardware, runtime candidates, and three setup steps.
The initial authenticated page is Setup while a step is open. Dashboard opens when all three steps are done.
Setup remains available from the navigation. A changed storage path shows the restart instructions for the Wails app or headless core.

Computer Use captured the macOS arm64 Wails window inline after account creation, at Checks and Steps, and with the restart notice.
The shell used Vite on port 5173 and the core on port 9379. A separate disposable app home covered settings changes and completed setup.
The logical display was 2560×1440 with a 2477×1410 usable area at 2× scale.
The capture measures 1279×851 logical pixels including the title bar. The visible content was about 1279×820.
The native log confirmed inspector startup on the completed-setup run. The viewport estimate comes from the window capture.
The inline captures were not exported. [Native capture steps](docs/desktop-debugging.md#verify-native-setup)

On kAI, Chromium 157.0.8103.50 at 1920×1080 and 1× scale rendered the Linux amd64 release core's embedded UI.
The browser captures showed first sign-in, the browser-specific restart notice, and all three steps done.

## November 19 password policy

Create account and Change password show the eight-character minimum next to the new credential field.
Sign-in and Current password still accept existing shorter passwords.
Computer Use captured both empty forms inline in the macOS Wails development app.
The WebKit viewport measured 1279×820 CSS pixels at 2× scale. No native PNGs were exported.
The [desktop receipt](docs/desktop-acceptance.md#november-19-password-policy) records the capture and validation observations.

## November 18 account and API key

The first desktop launch shows only Create account. A subsequent launch opens the workspace through the desktop handoff.
An unauthenticated browser shows Sign in. The workspace, its data, and live streams wait for a session.

System shows Account above its readiness cards. It includes the username, OpenAI API address, and password and key controls.
The key is hidden until revealed. Sign out is available in a browser.

The macOS arm64 Wails development app ran against local Vite and a disposable core.
Computer Use captured the empty create form, the Account section with the key hidden, and the empty password form inline.
The detached native WebKit inspector measured 1279×820 CSS pixels at 2× scale.
The [desktop receipt](docs/desktop-acceptance.md#november-18-account-setup-and-restart) records the display, window, and restart observation.

Playwright rendered the macOS arm64 release core in Chromium Headless Shell 159.0.8154.6, revision 1255.
The browser viewport was 1920×1080 at 1× scale. `browser-sign-in.png` shows the empty form.
`browser-account.png` shows the signed-in Account section with the key hidden.
These PNGs are browser captures from the plain `bun run web:e2e` run.

Playwright also ran the Linux amd64 release core on kAI with Chromium 157.0.8103.50 at 1920×1080 and 1× scale.
Its browser captures are `wu21-linux-browser-sign-in.png` and `wu21-linux-browser-account.png`.
They show the empty sign-in form and the Account section with the key hidden.

## November 18 browser-hosted workbench

The release-built headless core serves the Svelte workbench from its loopback
origin. Resources exposes typed path fields and Save next start. Browse and the
native recovery Quit control are available in the desktop webview.

The Playwright `headless-core` project used a Darwin arm64 release core and
disposable application data. Chromium Headless Shell rendered at 1920×1080 CSS
pixels and 1× scale. The test exported `browser-live-route.png` after a runner
route changed in the open Dashboard and `browser-resources.png` after saving a
typed model folder. These are browser captures.

Native Linux verification used Chromium on the amd64 kAI LXC at 1920×1080
CSS pixels and 1× scale. The screenshot shows the Dashboard connected to the
release-built core started by the Linux launcher. The localhost recheck used
Chromium 157.0.8103.50 and exported `linux-localhost-dashboard.png` at 1920×1080.
The URL used `localhost` and the launcher started the core with a `localhost` bind.

The macOS Wails development session separately confirmed Browse, native folder
picker cancellation, authenticated reload, and Quit from the application menu.
Computer Use captured Resources inline. See the native metrics and capture
record. [Desktop acceptance](docs/desktop-acceptance.md#november-18-single-web-ui)

## November 18 LiteRT GPU embedding launch

GPU embedding launches use GPU for the vision and audio encoders present in the selected model.
Advanced options lets the operator keep either encoder on CPU and save the choices in the GPU embedding profile.
The 740M model shows both controls, the 440M model shows the vision control, and the 270M model shows neither.

Native Wails inspection captured the 740M GPU defaults and a saved vision-only CPU override.
The rendered TUI suite verified the vision override by mouse and the audio override by keyboard.
The [desktop acceptance receipt](docs/desktop-acceptance.md#november-18-litert-gpu-embedding-launch) records physical and native verification.

## November 18 EmbeddingGemma 2 variants

Resources lists the optional 270M and 440M LiteRT models alongside the 740M model.
The legacy 300M entry is retired from the catalog.
In Benchmarks, the 270M runner enables text input and disables file selection.
The 440M runner enables text and PNG or JPEG files.

Both runners launched on CPU in the native Wails development shell.
The 270M text request and the 440M text-plus-PNG request each returned a 768-dimensional vector.
Computer Use captured both result states inline.
The [desktop acceptance receipt](docs/desktop-acceptance.md#november-18-embeddinggemma-2-variants) records the shell and display metrics.
The [screenshot manifest](docs/screenshots/current/README.md#november-18-embeddinggemma-2-variants) records how to repeat these captures.

## November 18 dependency upgrade

The updated Svelte, Bits UI, Lucide, and Vite dependencies passed 88 unit tests and 65 Chromium tests.
The native Wails development shell displayed the Dashboard and current runtime candidates in Resources.
Resources listed LiteRT-LM 0.19.2 and llama.cpp b12359 in a fresh application home.
The authenticated service reconnected after reload.
The Resources model-folder dialog opened and returned to Resources on Cancel.
Codex Computer Use captured the connected Dashboard inline.
See [the native receipt](docs/desktop-acceptance.md#november-18-dependency-upgrade) for the viewport and capture steps.

## November 7 managed probe controls

Both System probe actions explicitly request managed LiteRT CPU and GPU checks.
The selected runtime and default main model come from the server configuration.
Missing or stale readiness does not suppress either check.
The actions preserve the shared task, cancellation, operator overrides, and their existing failure-recording modes.
A short description identifies the checked runtime, backends, and model.

Native Wails development verification used Vite on port 5173 and the fixed core on port 9379.
The shell used the actual managed runtime and canonical model with a disposable database and backend evidence file.
The initial missing CPU/GPU evidence became available after Run probes completed real inference.
Both commands returned `G0LITELLAMA_PROBE_OK` through LiteRT-LM 0.19.1.
Computer Use captured the controls, running task, cancellation control, and completed result inline.
The display measured 2560×1440 logical pixels; usable bounds were `(81,30,2479,1410)`.
The detached inspector measured a 1279×820 viewport at 2× scale without horizontal overflow.
The [repair receipt](docs/managed-probe-button-20261107.md) records final checks, preservation, and installation evidence.
The clean installed `411049c` bundle also completed both native actions against the live backend evidence path.
The app remains open on Dashboard with both preserved embedding runners healthy.
The completed card retains an inherited stale progress detail; terminal status and available controls remain correct.

## November 7 installed dependency upgrade

Lucide Svelte advanced to 1.70.0; Tailwind CSS and its Vite integration advanced to 4.3.5.
The component source and workspace structure retain their existing behavior.
All 65 browser tests, 86 web unit tests, and strict type checks passed.
The installed Wails app passed real LiteRT PNG/WAV embeddings and a llama.cpp MP4 embedding after the update.
Each result contains 768 finite values.
Native captures show the installed Dashboard, runtime availability, and embedding results.
These are inline Computer Use captures, without exported PNG artifacts.
The [installation receipt](docs/desktop-runtime-upgrade-20261107.md) records exact versions and capture provenance.
The unlocked follow-up repeated native PNG/WAV/MP4 inference on the clean installed `83e61e3` build.
The isolated Wails development shell passed native console, authenticated reload, and folder-chooser checks.
WebKit measured a 1279×820 viewport at 2× scale without horizontal overflow.
The console contained only Vite connection messages; no application errors were observed.
The installed app remains open with both embedding runners healthy; the isolated development resources are stopped.

## November 7 media embedding workflow

Benchmarks now has a local tool selector.
Retrieval benchmark remains the default and retains its fixed dataset and result behavior.
Embeddings opens a separate card with exact runner selection, optional text, and native file selection.
Declared modalities limit formats to PNG/JPEG, WAV, and llama.cpp MP4.
The panel shows only formats available to the selected model.
Each submission combines ordered parts into one joint vector.
Files remain in memory, and navigation cancels pending work.
The result shows its model, dimensions, selectable JSON, and Copy JSON.
A native download action was removed because it produced no file in Wails.

Native verification used Wails development mode, Vite on port 5173, and the fixed core on port 9379.
The disposable home contained the real managed runtimes and verified EmbeddingGemma 2 artifacts.
Native controls launched LiteRT CPU and selected the actual Golden Gate PNG and normalized spoken-poem WAV.
Both requests returned 768-dimensional vectors.
Copy JSON, inline empty-input validation, authenticated reload, and Quit passed.
The final platform console showed no errors after reload.

The display measured 2560×1440 logical pixels at 2× scale.
WebKit reported a usable area of 2479×1410 at (81,30).
The content viewport measured 1280×820 without horizontal overflow.
The native window measured 1279×851 logical pixels, including chrome.
Computer Use captured the empty state, image result, audio result, and validation error inline.
No new native PNG export succeeded during this run.
Browser captures remain browser evidence and do not replace these native observations.

The deterministic TUI artifact uses actual catalog metadata and the production launch planner.
It renders the new model, projector, mean pooling, video frame rate, and CPU offload flags.
Its header explicitly says “Fixture only; no inference”.
The separate rendered TUI suite passed 47 tests.

![EmbeddingGemma 2 launch model render](docs/screenshots/current/tui-embeddinggemma2-launch.png)

The [execution receipt](docs/multimodal-embeddings-20261107.md) records physical inference and the post-Quit relaunch audit.
The [screenshot manifest](docs/screenshots/current/README.md) records reproduction steps and evidence boundaries.

## November 7 maintenance verification

The current shell uses Wails 3.1.0 and the scoped `@lucide/svelte` icon package.
Native development verification used Vite on `127.0.0.1:5173` and the fixed core on `127.0.0.1:9379`.
The shell ran with `G0LITELLAMA_DESKTOP_DEV=1` and the private inspector opt-in.
All test data lived in a disposable application home.

The display measured 2560×1440 logical pixels at 2× scale.
Its usable area began at (81,30) and measured 2479×1410 logical pixels.
The webview content viewport measured 1280×820 logical pixels without document overflow.
Native title chrome added approximately 32 logical pixels above the webview.

Native clicks created and renamed a Chat session and retained its draft through authenticated reload.
A native rename dialog was captured inline through Computer Use.
The palette showed the connected service and updated its theme action after keyboard execution.
Native captures confirmed the scoped icons in navigation, Chat controls, and palette controls.
The platform inspector showed no new errors after the final reload.
Dependency replacement caused an earlier development hot-reload import failure; a fresh reload cleared it.
Closing the main window hid it while the core retained its listener.
A second launch focused that window; Cmd+Q stopped the application and removed its listener.

The native WebKit inspector exported `wails-chat-maintenance.png` from `.app-shell`.
It exported `wails-palette-maintenance.png` from `body`, which includes the sibling modal dialog.
The PNGs measure 2562×1642 and 2562×1762 respectively.
Their export bounds differ from the measured viewport and exclude native chrome.
Inline Computer Use captures additionally include window chrome and the rename dialog.
The [manifest](docs/screenshots/current/README.md) records reproducible steps and evidence limits.

![Native Wails Chat with retained draft](docs/screenshots/current/wails-chat-maintenance.png)

![Native Wails palette after a theme action](docs/screenshots/current/wails-palette-maintenance.png)

The two new TUI PNGs use actual `Model.View().Content` at 140 columns and 40 rows.
They measure 1432×832 pixels and demonstrate Chat and modal states with disposable fixtures.
These are model-rendered artifacts; the separate rendered TUI suite passed 47 tests.
The final production package also rendered Chat and the palette with the retained disposable draft.
Its rebuilt core cancels active HTTP streams during shutdown; native Cmd+Q then exited without a deadline error.
The [maintenance receipt](docs/maintenance-execution-20261107.md) records implementation, tests, and remaining acceptance limits.

## October 26 runtime upgrade evidence

The launch workspace now exposes only settings supported by unmodified LiteRT-LM 0.18.1.
GPU decode tuning is absent from both desktop and TUI controls.
Saved profiles discard that retired override when loaded.
The Resources catalog lists optional `embeddinggemma2-litert` separately from legacy `embeddinggemma-litert`.
Neither model replaces existing embedding indexes or the default model selection.

![Supported desktop launch options](docs/screenshots/current/launch-advanced.png)

![Separate embedding models](docs/screenshots/current/resources-native-embedding.png)

![Supported TUI launch options](docs/screenshots/current/tui-launch-options.png)

The screenshot manifest records the actual display, window, viewport, scale, and scripted actions.
The Resources captures were refreshed after the dependency batch with both managed runtimes selected.
The updated Svelte and Tauri dependencies passed the same browser suites and live desktop inspection at that time.
Those native captures used the Tauri application, which has since been removed, and an isolated managed runtime installation.
The TUI image uses the actual model renderer with an HTTP fixture.
Physical CPU/GPU inference is recorded separately in the [upgrade receipt](docs/litert-0181-unpatched-experiment.md).
Older GPU decode descriptions below document historical behavior and no longer describe the current controls.

## Current Reading Guide — 2026-09-26

The desktop has five workspaces: Dashboard, Chat, Benchmarks, Resources, and System.
Dashboard owns runner management and the launch modal. There is no separate Runners destination.
The [screenshot manifest](docs/screenshots/current/README.md) identifies the retained current-state captures.
The historical analyses below preserve older names, examples, and styling descriptions.
Their 23-entry inventory is not the current navigation or a fresh acceptance result.

The current stylesheet uses Instrument Sans, Bricolage Grotesque, and JetBrains Mono.
Theme and accent are independent: system/dark/light and bone/iris/peony.
`web/src/app.css` defines semantic colors; old literal color and class examples below are historical.

WU-15 implementation offers managed main runners with Chat capability in desktop and TUI Chat.
Legacy embedding and reranking sessions retain their saved history and draft.
Recovery requires explicit main-runner selection and preserves global routes.
The TUI exposes the runner picker through its bottom bar, settings, and session menu.
The desktop labels the selector **Concrete main runner** and explains legacy recovery beside the composer.

The fresh TUI captures below use actual `Model.View().Content` at 140 columns by 40 rows.
The repository ANSI renderer produced both images; they are UI fixtures, not inference evidence.

![TUI legacy session with preserved history and draft](docs/screenshots/tui-chat-legacy.png)

![TUI main runner picker](docs/screenshots/tui-chat-runner-picker.png)

The September 26 live Tauri captures show the final WU-15 UI on an FHD-equivalent Retina MacBook.
They predate the Wails shell and were not re-captured.
The display measures 1512x982 logical pixels and 3024x1964 physical pixels at 2x scale.
The maximized window fits its 1440x949 work area and provides 1440x917 content pixels.
The 1280x800 minimum window provides 1280x768 content pixels, including native title chrome.
Paired sampling fields remain inside the settings panel at both sizes.

![Legacy Chat recovery](docs/screenshots/current/chat-legacy-recovery.png)

![Recovered Chat with preserved draft](docs/screenshots/current/chat-recovered.png)

![Chat at the minimum native window size](docs/screenshots/current/chat-window-minimum.png)

Live recovery kept both saved messages and the draft until explicit selection.
Keyboard Enter and mouse Send completed through the selected main HTTP fixture.
The captures use an isolated application home and demonstrate UI behavior, not model inference.
All 18 canonical captures were refreshed; personal paths were redacted without saving application data.
Finite CSS animations were finished for stable captures while the host was locked.
The [native receipt](docs/desktop-acceptance.md) records measurements, checks, and automation limits.
WU-16 owns candidate acceptance, native OS interaction, and performance after WU-15 passes.

---

## Historical Architecture & Global Design System

- **Framework**: Svelte 5 + Vite Desktop App / Web UI (`web/src`)
- **Layout Shell**: `web/src/App.svelte` (`.app-shell` CSS Grid layout with collapsible `.rail` sidebar navigation, `.topbar` header, dynamic `.workspace` main content area, `.activity-drawer` bottom drawer, and `.inspector` slide-over panel).
- **UI Component Library**: Custom Radix/shadcn-inspired Svelte primitives (`web/src/lib/components/ui/*`) including `Button`, `Card`, `Dialog`, `Input`, `Select`, `Table`, `Tabs`, `Progress`, `Switch`, `Badge`.
- **Global Theme & Styling**: Defined in `web/src/app.css` using HSL CSS custom properties:
  - **Background Colors**: `--bg-app` (`#09090b`), `--bg-card` (`#18181b`), `--bg-subtle` (`#27272a`).
  - **Text Colors**: Foreground (`#fafafa`), muted (`#a1a1aa`), subtle (`#71717a`).
  - **Accent Colors**: Primary HSL hue variable `--hue`, success emerald (`#10b981`), warning amber (`#f59e0b`), danger red (`#ef4444`).
  - **Typography**: Inter/sans-serif (`font-sans`) for interface text; JetBrains Mono (`font-mono`) for API endpoints, code snippets, execution metrics, and logs.

---

## Historical Screenshot Analyses (23 Captures)

### 1. Activity & Logs Panel (`activity-logs.png`)

![Activity & Logs Panel](docs/screenshots/current/activity-logs.png)

* **Visible Elements**:
  - The drawer contains Local feedback, Durable Activity, and Raw logs columns.
  - Each column uses one compact header row.
  - Durable events keep the timestamp, event type, and abbreviated revision on one line.
  - The Raw logs header contains a right-aligned search and chevron toggle.
  - The Source, Stream, Level, and Text filters remain hidden until the toggle opens them.
* **Mapped Project Components & Files**:
  - [web/src/App.svelte](web/src/App.svelte) owns the drawer markup, filter state, and event rows.
  - [web/src/app.css](web/src/app.css) owns the compact grid and filter-toggle styles.
* **Applied Styling Details**:
  - **Layout**: The drawer uses three desktop columns and reserves the right rail for global drawer actions.
  - **Density**: Connection pills and repeated transport descriptions no longer consume drawer rows.
  - **Interaction**: The filter toggle exposes `aria-expanded` and `aria-controls` state.
  - **Follow mode**: Raw logs follow new entries only while the list is scrolled to the bottom. Scrolling up keeps the current reading position until the user returns to the bottom or resumes paused logs.

---

### 2. ML Benchmarks Ready State (`benchmarks-ready.png`)

![ML Benchmarks Ready State](docs/screenshots/current/benchmarks.png)

* **Visible Elements**:
  - Main ML Benchmarks workspace header with description ("Retrieval and latency evidence").
  - Configuration card for selecting benchmark suite, query batch size, target runner instance, and concurrency parameters.
  - Primary CTA button "Run benchmark" in ready state.
  - Pre-flight benchmark test scenario summary table listing query prompts and evaluation datasets.
* **Mapped Project Components & Files**:
  - [web/src/features/benchmarks/Benchmarks.svelte](web/src/features/benchmarks/Benchmarks.svelte) (Main benchmark view).
  - [web/src/lib/components/ui/card](web/src/lib/components/ui/card) & [button](web/src/lib/components/ui/button).
* **Applied Styling Details**:
  - **Layout**: Responsive flex column layout with structured metric cards.
  - **Card Styling**: `bg-zinc-900/50 border border-zinc-800 rounded-xl p-6 shadow-sm`.
  - **Button**: Primary accent button (`bg-primary text-primary-foreground font-medium px-4 py-2 hover:opacity-90`).

---

### 3. ML Benchmarks Result State (`benchmarks-result.png`)


* **Visible Elements**:
  - Completed benchmark summary banner with execution status.
  - KPI Stat Grid: Tokens per second (e.g. `45.2 t/s`), Time to First Token (TTFT `0.917s`), total query latency, memory bandwidth utilization.
  - Detailed results data table showing per-query metrics, token counts, and accuracy scores.
  - Export JSON / Copy results action buttons.
* **Mapped Project Components & Files**:
  - [web/src/features/benchmarks/Benchmarks.svelte](web/src/features/benchmarks/Benchmarks.svelte) (Results rendering view).
  - [web/src/lib/components/ui/table](web/src/lib/components/ui/table) & [badge](web/src/lib/components/ui/badge).
* **Applied Styling Details**:
  - **Stat Cards**: `grid grid-cols-4 gap-4`, numbers rendered in `text-3xl font-extrabold font-mono text-zinc-100`.
  - **Metrics Highlights**: Green text highlights (`text-emerald-400`) for high-throughput metrics.
  - **Table**: Striped rows with `hover:bg-zinc-900/60`, border-b `border-zinc-800/80`.

---

### 4. ML Benchmarks Running State (`benchmarks-running.png`)


* **Visible Elements**:
  - Benchmark in-progress progress bar ("5 of 12 queries complete").
  - Animated spinner indicator alongside status label "Evaluating queries...".
  - Live query preview terminal block displaying current prompt input and tokens generated in real time.
  - Disabled "Run benchmark" button to prevent duplicate triggers.
* **Mapped Project Components & Files**:
  - [web/src/features/benchmarks/Benchmarks.svelte](web/src/features/benchmarks/Benchmarks.svelte) (Active progress sub-view).
  - [web/src/lib/components/ui/progress](web/src/lib/components/ui/progress) (`Progress.svelte`).
* **Applied Styling Details**:
  - **Progress Bar**: `w-full bg-zinc-800 rounded-full h-2 overflow-hidden`, inner indicator `bg-primary transition-all duration-300`.
  - **Active State**: Pulsing status dot (`animate-pulse bg-emerald-500 rounded-full h-2 w-2`).
  - **Live Terminal**: `bg-zinc-950 font-mono text-zinc-300 p-4 rounded-lg border border-zinc-800`.

---

### 5. Chat Close Confirmation Dialog (`chat-close-dialog.png`)


* **Visible Elements**:
  - Modal overlay background covering the main chat interface.
  - Alert dialog box titled "Close Chat 3?".
  - Warning explanation text: "This removes the canonical session after a revision check. Other sessions remain."
  - Action buttons: "Close chat" (destructive primary button) and "Keep chat" (secondary button).
* **Mapped Project Components & Files**:
  - [web/src/features/chat/Chat.svelte](web/src/features/chat/Chat.svelte) (Close session handler).
  - [web/src/lib/components/ui/dialog](web/src/lib/components/ui/dialog) (`Dialog.svelte`, `DialogContent.svelte`).
* **Applied Styling Details**:
  - **Backdrop**: `fixed inset-0 bg-black/80 backdrop-blur-sm z-50`.
  - **Dialog Box**: Centered modal `bg-zinc-950 border border-zinc-800 rounded-lg p-6 max-w-md w-full shadow-2xl`.
  - **Buttons**: Destructive action button `bg-red-600 hover:bg-red-700 text-white rounded-md px-4 py-2 text-sm font-medium`.

---

### 6. Chat Rename Dialog (`chat-rename-dialog.png`)


* **Visible Elements**:
  - Modal popup box titled "Rename chat".
  - Text input field labeled "Session label", pre-filled with active chat name "Chat 3".
  - Action buttons: "Save name" (primary CTA button) and "Cancel" (secondary outline button).
* **Mapped Project Components & Files**:
  - [web/src/features/chat/Chat.svelte](web/src/features/chat/Chat.svelte) (Session rename handler).
  - [web/src/lib/components/ui/dialog](web/src/lib/components/ui/dialog) & [input](web/src/lib/components/ui/input).
* **Applied Styling Details**:
  - **Input Box**: `bg-zinc-900 border border-zinc-700 text-zinc-100 rounded-md px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-primary`.
  - **Typography**: Header text `text-lg font-semibold text-zinc-100`.

---

### 7. Main Chat Workspace (`chat.png`)

![Main Chat Workspace](docs/screenshots/current/chat.png)

![Chat tabs and expanded thinking row](docs/screenshots/current/chat-thinking.png)

![LiteRT Chat controls](docs/screenshots/litert-015/web-chat-litert-controls-1920x1080.png)

![LiteRT TUI Chat controls](docs/screenshots/litert-015/tui-litert-chat-controls.png)

Stable Web artifact: `docs/screenshots/litert-015/web-chat-litert-controls-1920x1080.png`.
Stable TUI artifact: `docs/screenshots/litert-015/tui-litert-chat-controls.png`.
Stable chat artifact: `docs/screenshots/current/chat-thinking.png`.
The Chat artifact was captured from the Tauri shell at a 1440x917 logical viewport and 2x scale; it has not been re-captured for the Wails shell.
The historical LiteRT Web and TUI captures show Top K `24`, Seed `0`, and Reasoning Effort `high`.

* **Visible Elements**:
  - The Web workspace uses a conversation column and a session settings column.
  - Browser-style tabs place session selection, rename, close, and new-chat actions above the conversation.
  - The active tab uses `aria-current="page"` and an accent top edge.
  - Tabs scroll horizontally when their combined width exceeds the conversation width.
  - The conversation shows the concrete runner, readiness, transcript, composer, and request actions.
  - Thinking appears as a transparent one-line row between the latest user and assistant messages.
  - The thinking row is always collapsed by default and expands through its native disclosure control.
  - The row appears when thinking is enabled or reasoning text exists.
  - The settings column contains the system prompt, routing, sampling, and runtime-specific reasoning controls.
  - The TUI settings popup exposes the same runtime-specific settings through keyboard and mouse actions.
  - Persisted sampling controls for Temperature, Top P, Top K, Seed, Max tokens, and streaming.
  - LiteRT runners show one Reasoning effort selector with `none`, `minimal`, `low`, `medium`, `high`, and `xhigh` choices.
  - The default LiteRT effort maps enabled thinking to `high` and disabled thinking to `none` for compatibility.
  - Top K accepts positive integers. Seed accepts non-negative integers, including zero.
  - llama.cpp runners retain the Enable thinking toggle instead of the LiteRT selector.
  - Selecting a llama.cpp runner clears the LiteRT reasoning effort in the same session mutation.
  - Returning to LiteRT does not restore the stale reasoning effort.
  - The Web interface no longer has a separate Show reasoning setting.
* **Mapped Project Components & Files**:
  - [web/src/features/chat/Chat.svelte](web/src/features/chat/Chat.svelte) (`.chat-tabs`, `.reasoning-row`, `.chat-conversation`, `.chat-settings`).
  - [web/e2e/shell.spec.ts](web/e2e/shell.spec.ts) verifies tab placement, default collapse, expansion, and message ordering.
  - The historical terminal client handled its settings popup in `tui/page_chat.go`.
* **Applied Styling Details**:
  - **Layout**: `.chat-workspace` uses a flexible conversation column and a `276px` maximum settings column at Full HD.
  - **Tabs**: `.chat-tabs` uses native horizontal overflow and browser-style active tab borders.
  - **Thinking**: `.reasoning-row` has no bubble background and keeps its collapsed summary one line.
  - **Transcript**: `.chat-transcript` scrolls independently and keeps the latest messages anchored near the composer.
  - **Messages**: `.chat-message` uses raised surfaces, with user messages aligned right and accented.
  - **Settings**: `.setting-pair` groups Temperature with Top P and Top K with Seed.

---

### 8. Command Palette Overlay (`command-palette.png`)

![Command Palette](docs/screenshots/current/command-palette.png)

* **Visible Elements**:
  - Centered spotlight modal popup "COMMAND PALETTE • Navigate and act".
  - Top search input bar with search icon and placeholder "Search workspaces, actions, and loaded entities".
  - Grouped command list categories ("NAVIGATE", "RUNNERS", "BENCHMARKS", "SYSTEM").
  - Command option items with keyboard shortcut tags (e.g., `⌘K`, `Esc`, `↵`).
* **Mapped Project Components & Files**:
  - [web/src/features/command-center/CommandCenter.svelte](web/src/features/command-center/CommandCenter.svelte) (Command palette implementation).
  - [web/src/App.svelte](web/src/App.svelte#L1183) (Command trigger binding).
* **Applied Styling Details**:
  - **Modal**: Floating container `max-w-xl w-full bg-zinc-950 border border-zinc-800 rounded-xl shadow-2xl overflow-hidden`.
  - **Selection Highlight**: Active item `bg-zinc-800/80 text-zinc-100 font-medium`.
  - **Keybinding Badges**: `bg-zinc-800 text-zinc-400 text-[10px] px-1.5 py-0.5 rounded font-mono`.

---

### 9. Dashboard and runner workbench (`dashboard.png`)

![Main Dashboard](docs/screenshots/current/dashboard.png)

* **Current visible elements**:
  - The left rail contains Dashboard, Chat, Benchmarks, Resources, and System.
  - Two stacked tiles use flat sections divided by thin rules.
  - The first tile places llama.cpp and LiteRT-LM side by side below the hardware inventory.
  - The second tile places Main agent, Embeddings, and Reranking in one row above the runner workbench.
  - The runtime sections list every backend reported by readiness.
  - Available backends use normal text. Missing evidence is muted. Hardware-inapplicable backends use struck text.
- The second tile combines role selectors with the runner CRUD table and inspector. It omits filters for the local runner set.
- The inspector stacks below constrained runner tables. Restart and Delete stay visible in a pinned action column.
  - Runtime and model selectors constrain each other. Either clear button resets the pair.
  - Runtime launch buttons open a modal. The standalone Runners page no longer exists.
* **Mapped components**:
  - [web/src/features/command-center/CommandCenter.svelte](web/src/features/command-center/CommandCenter.svelte) owns both tiles and role selectors.
  - [web/src/features/runners/Runners.svelte](web/src/features/runners/Runners.svelte) owns the embedded runner workbench.
  - [web/src/App.svelte](web/src/App.svelte) owns redirects and the launch modal.

<!-- Superseded dashboard analysis retained for report history.

* **Visible Elements**:
  - Topbar header with brand title (`g0liteLLaMa`), service status indicator dot ("Connected"), and global action triggers ("Open Activity & Logs", theme toggle).
  - Left primary rail navigation with destination icons (Dashboard, Chat, Runners, ML Benchmarks, Resources, System).
  - Central overview card "This machine" with system resource telemetry (CPU core load, RAM usage, active GPU).
  - Active runners status table (`dashboard-runners`) listing model runners, ports, memory usage, and health state.
* **Mapped Project Components & Files**:
  - [web/src/App.svelte](web/src/App.svelte#L1129-L1240) (App shell layout, rail, topbar).
  - [web/src/features/runners/Runners.svelte](web/src/features/runners/Runners.svelte) (Dashboard runner list widget).
* **Applied Styling Details**:
  - **Grid Shell**: `display: grid; grid-template-columns: auto 1fr; grid-template-rows: auto 1fr auto`.
  - **Nav Rail**: `w-60 bg-zinc-950 border-r border-zinc-800 p-4 flex flex-col gap-2`.
  - **Status Dot**: Emerald status mark `bg-emerald-500 h-2.5 w-2.5 rounded-full shadow-[0_0_8px_rgba(16,185,129,0.6)]`.

---

-->

### 10. Global System Inspector (`global-inspector.png`)


* **Visible Elements**:
  - Slide-over inspection drawer on the right edge of the window titled "Context".
  - Key-value detail definition list (`.detail-list`) displaying host architecture, OS platform (`macOS Darwin`), active HTTP port (`9482`), API proxy status, and store paths.
  - Role definition key list (`Main generation`, `Embedding retrieval`, `Reranking`).
  - Close button icon (X) at top right corner.
* **Mapped Project Components & Files**:
  - [web/src/App.svelte](web/src/App.svelte#L1426-L1500) (Inspector panel `.inspector`, `.inspector-content`, `.detail-list`).
  - [web/src/app.css](web/src/app.css) (Slide-over panel styles).
* **Applied Styling Details**:
  - **Drawer**: `w-96 bg-zinc-950 border-l border-zinc-800 shadow-2xl h-full flex flex-col`.
  - **Definition List**: `dt` in `text-xs text-zinc-400 font-medium uppercase tracking-wider`, `dd` in `font-mono text-sm text-zinc-200 mb-3`.

---

### 11. Dashboard launch modal (`runners-launch.png`)

![Dashboard launch modal](docs/screenshots/current/runners-launch.png)

* **Visible elements**:
  - The modal opens from either runtime pill without leaving Dashboard.
  - Role and local model are dependent dropdowns. Runtime is fixed by the launch pill.
  - Backend remains unselected in this state.
  - Advanced options is visible and disabled until backend selection.
  - Existing profile, port, recovery, planning, and confirmation controls remain available.
* **Mapped components**:
  - [web/src/App.svelte](web/src/App.svelte) mounts and prefills the modal.
  - [web/src/features/launch/Launch.svelte](web/src/features/launch/Launch.svelte) owns launch state and controls.

### 12. Launch modal advanced options (`launch-advanced.png`)

![Launch advanced options](docs/screenshots/current/launch-advanced.png)

* **Visible elements**:
  - Backend selection activates the Advanced options pill.
  - The expanded grid preserves every server-discovered option.
  - Fixed runtime, model, host, port, executable, and safety arguments are not free text.

<!-- Superseded standalone launch analysis retained for report history.

### 11. Launch Runner - Advanced CLI Options (`launch-advanced-cli.png`)


![LiteRT advanced launch options](docs/screenshots/litert-015/web-launch-litert-advanced-1920x1080.png)

Stable artifact: `docs/screenshots/litert-015/web-launch-litert-advanced-1920x1080.png`.
The 1920x1080 capture shows the selected `gpu` backend, the optional GPU decode steps field, and upstream-default controls.

* **Visible Elements**:
  - Launch Runner workspace form view with "Advanced CLI options" accordion expanded.
  - Advanced controls come from launch discovery metadata for the selected runtime, backend, and role.
  - GPU decode steps accept an optional positive integer. An empty field preserves the LiteRT upstream default.
  - LiteRT discovery exposes every effective LiteRT-LM 0.17.1 option, including cache, CPU threads, multimodal backends, thinking, and speculative decoding.
  - Boolean controls expose Use default, On, and Off without collapsing explicit Off into the default state.
  - The form renders boolean, enum, integer, and text controls from each discovered option's declared kind.
  - Switching the runtime, backend, or role filters the option list instead of retaining unrelated backend controls.
  - Primary "Launch runner" button at form footer.
* **Mapped Project Components & Files**:
  - [web/src/features/launch/Launch.svelte](web/src/features/launch/Launch.svelte) (Advanced options form section).
  - [web/src/lib/components/ui/input](web/src/lib/components/ui/input) & [label](web/src/lib/components/ui/label).
* **Applied Styling Details**:
  - **Accordion**: `border border-zinc-800 rounded-lg p-5 bg-zinc-900/40 space-y-4`.
  - **Inputs**: Number/text input fields `bg-zinc-900 border-zinc-700 text-zinc-200 font-mono text-sm px-3 py-1.5 rounded-md`.

---

### 12. Launch Runner - Default Form (`launch-default.png`)

![Launch Default](docs/screenshots/current/runners-launch.png)

* **Visible Elements**:
  - Default Launch Runner configuration form.
  - Model binary file dropdown selector (`gemma-2b-it.gguf`).
  - Runner alias input field ("main-runner").
  - Assigned port field (`9482`).
  - Runtime backend radio selection (llama.cpp vs LiteRT-LM).
  - Accent green "Launch runner" CTA button.
* **Mapped Project Components & Files**:
  - [web/src/features/launch/Launch.svelte](web/src/features/launch/Launch.svelte) (Main launch form).
  - [web/src/lib/components/ui/select](web/src/lib/components/ui/select).
* **Applied Styling Details**:
  - **Form Card**: `max-w-2xl bg-zinc-900/50 border border-zinc-800 rounded-xl p-6 shadow-sm space-y-6`.
  - **CTA Button**: `w-full bg-emerald-600 hover:bg-emerald-500 text-white font-semibold py-2.5 rounded-lg transition-colors`.

---

-->

### 13. Launch Port Recovery Dialog (`launch-port-recovery-dialog.png`)


* **Visible Elements**:
  - Modal warning header "RESTRICTED PORT RECOVERY • Port 9482 is occupied".
  - Process evidence details box displaying PID (`7331`) and active command string (`llama-server [arguments redacted]`).
  - Conflict resolution action options: "Terminate process and launch", "Use next available port (9483)", "Cancel".
* **Mapped Project Components & Files**:
  - [web/src/features/launch/Launch.svelte](web/src/features/launch/Launch.svelte) (Port conflict detector).
  - [web/src/lib/components/ui/dialog](web/src/lib/components/ui/dialog).
* **Applied Styling Details**:
  - **Alert Accent**: Yellow/amber warning border `border-amber-500/50`.
  - **Evidence Codebox**: `bg-zinc-950 border border-amber-500/30 p-3 rounded font-mono text-xs text-amber-300 overflow-x-auto`.

---

### 14. Resources & Model Catalog (`resources.png`)

![Resources Page](docs/screenshots/current/resources.png)

Historical Tauri-era evidence from 2026-08-23 shows the native folder picker saving `/Users/example/Models` for the next start. The Wails shell opens the same picker through its authenticated native route. The current path remains active until restart, and the page shows the restart-required state without an error alert.

* **Visible Elements**:
  - Resources management workspace overview.
  - Disk storage utilization bar showing model directory usage.
  - Installed local models table listing model files (`models/`), quantization tags (`Q4_K_M`, `FP16`), file sizes, and action options ("Delete", "Inspect").
  - Runtime backend installers status card (LiteRT-LM binary path, llama.cpp release tag).
* **Mapped Project Components & Files**:
  - [web/src/features/resources/Resources.svelte](web/src/features/resources/Resources.svelte) (Resources page view).
  - [web/src/lib/components/ui/table](web/src/lib/components/ui/table) & [progress](web/src/lib/components/ui/progress).
* **Applied Styling Details**:
  - **Storage Bar**: `w-full bg-zinc-800 rounded-full h-3 overflow-hidden`, active fill `bg-indigo-500`.
  - **Badges**: Quantization badges `bg-zinc-800 text-zinc-300 font-mono text-xs px-2 py-0.5 rounded`.

---

### 15. Dashboard runner close confirmation (`runners-delete-confirm.png`)

![Dashboard runner close confirmation](docs/screenshots/current/runners-delete-confirm.png)

* The dialog opens from the embedded runner row or inspector.
* The message explains route removal and managed-process shutdown.
* Keep runner retains focus as the safe default.

### 16. Dashboard runner inspector overview (`runner-inspector-overview.png`)

![Dashboard runner inspector overview](docs/screenshots/current/runner-inspector-overview.png)

* The runner table and inspector share the Dashboard Runners section.
* Overview shows lifecycle controls, endpoint, health, restart, log sequence, detail, and route evidence.

### 17. Dashboard runner inspector configuration (`runner-inspector-configuration.png`)

![Dashboard runner inspector configuration](docs/screenshots/current/runner-inspector-configuration.png)

* Configuration preserves model, redacted command, and endpoint evidence.
* The screenshot uses temporary DOM redaction for local paths.

### 18. Dashboard runner inspector logs (`runner-inspector-logs.png`)

![Dashboard runner inspector logs](docs/screenshots/current/runner-inspector-logs.png)

* Logs remains a persistent inspector tab inside Dashboard.
* Empty log state stays explicit instead of showing a blank console.

<!-- Superseded standalone Runners page analysis retained for report history.

### 15. Runner Close Confirmation Dialog (`runners-delete-confirm.png`)

![Runner Close Dialog](docs/screenshots/current/runners-delete-confirm.png)

* **Visible Elements**:
  - Modal dialog title "Close LM-M-1?".
  - Warning note: "Closing removes its route and stops its managed process when applicable."
  - Danger action buttons: "Close runner" (red destructive CTA) and "Keep runner" (cancel).
* **Mapped Project Components & Files**:
  - [web/src/features/runners/Runners.svelte](web/src/features/runners/Runners.svelte) (Runner termination modal).
  - [web/src/lib/components/ui/dialog](web/src/lib/components/ui/dialog).
* **Applied Styling Details**:
  - **Backdrop**: Semi-transparent dark overlay `bg-black/80 backdrop-blur-sm`.
  - **Destructive Button**: `bg-red-600 hover:bg-red-700 text-white font-medium px-4 py-2 rounded-md`.

---

### 16. Runner Inspector - Overview Tab (`runner-inspector-overview.png`)

![Runner Inspector Overview](docs/screenshots/current/runner-inspector-overview.png)

* **Visible Elements**:
- Right-side Runner Inspector panel with the "Overview" tab highlighted.
- Endpoint, health, restart, log sequence, detail, and route evidence.
- Runner controls for start, stop, restart, route, edit, and close actions.
* **Mapped Project Components & Files**:
  - [web/src/features/runners/Runners.svelte](web/src/features/runners/Runners.svelte) (Inspector drawer panel).
  - [web/src/lib/components/ui/tabs](web/src/lib/components/ui/tabs) (`Tabs.svelte`).
* **Applied Styling Details**:
  - **Tabs Bar**: `flex border-b border-zinc-800 mb-4`, active tab `border-b-2 border-primary text-primary font-medium`.
  - **Route Badges**: Endpoint chips in `font-mono bg-zinc-900 border border-zinc-800 text-emerald-400 text-xs px-2 py-1 rounded`.

---

### 17. Runner Inspector - Configuration Tab (`runners-inspector-configuration.png`)

![Runner Inspector Configuration](docs/screenshots/current/runner-inspector-configuration.png)

* **Visible Elements**:
  - Right-side Runner Inspector panel with "Configuration" tab selected.
  - Parameter grid detailing model file path (`models/gemma-2b-it.gguf`), context window limit (`8192`), backend engine (`llama.cpp`), port binding (`9482`), thread allocation (`8`).
  - "Copy launch args" button for CLI command replication.
* **Mapped Project Components & Files**:
  - [web/src/features/runners/Runners.svelte](web/src/features/runners/Runners.svelte) (Inspector configuration view).
* **Applied Styling Details**:
  - **Key-Value Grid**: `space-y-3`, field label `text-xs text-zinc-400 font-medium`, value block `font-mono text-xs text-zinc-200 bg-zinc-900 p-2 rounded border border-zinc-800`.

---

### 18. Runner Inspector - Logs Tab (`runners-inspector-logs.png`)

![Runner Inspector Logs](docs/screenshots/current/runner-inspector-logs.png)

* **Visible Elements**:
  - Right-side Runner Inspector panel with "Logs" tab active.
  - Embedded console terminal displaying stdout/stderr stream from backend runner process (`llama-server` / `litert-lm`).
  - Log control buttons ("Auto-scroll: ON", "Clear", "Copy logs").
* **Mapped Project Components & Files**:
  - [web/src/features/runners/Runners.svelte](web/src/features/runners/Runners.svelte) (Runner process log stream).
  - [web/src/lib/components/ui/scroll-area](web/src/lib/components/ui/scroll-area).
* **Applied Styling Details**:
  - **Console Box**: `bg-zinc-950 font-mono text-xs text-zinc-300 p-4 rounded-md h-[450px] overflow-y-auto border border-zinc-800`.
  - **Timestamp Prefix**: Muted timestamp styling `text-zinc-500 mr-2`.

---

### 19. Runners Quick Launch View (`runners-launch.png`)

![Runners Quick Launch View](docs/screenshots/current/runners-launch.png)

* **Visible Elements**:
  - Quick launch runner sub-panel embedded within the Runners management page.
  - Fast selection inputs for model binary, assigned port, and runner role (Main, Embedding, Reranker).
  - Quick submit action button.
* **Mapped Project Components & Files**:
  - [web/src/features/runners/Runners.svelte](web/src/features/runners/Runners.svelte) (Inline launch component).
  - [web/src/features/launch/Launch.svelte](web/src/features/launch/Launch.svelte).
* **Applied Styling Details**:
  - **Inline Container**: `bg-zinc-900/60 border border-zinc-800 rounded-lg p-4 mb-6 flex items-center justify-between gap-4`.

---

### 20. Runners Management Overview (`runners-manage-overview.png`)

* **Visible Elements**:
  - Main Runners workspace overview page.
  - Summary header showing active runner counts and memory consumption.
  - Data table listing all registered runners (`main-runner`, `embedding-runner`), assigned models, port routes, runtime state (Online / Stopped), and action menus (Inspect, Chat, Stop, Delete).
* **Mapped Project Components & Files**:
  - [web/src/features/runners/Runners.svelte](web/src/features/runners/Runners.svelte) (Main runners manager view).
  - [web/src/lib/components/ui/table](web/src/lib/components/ui/table).
* **Applied Styling Details**:
  - **Table**: `w-full text-left border-collapse`, header `text-xs uppercase tracking-wider text-zinc-400 bg-zinc-900/40 border-b border-zinc-800 p-3`.
  - **Status Badges**: Online runner badge `bg-emerald-500/10 text-emerald-400 border border-emerald-500/20 px-2 py-0.5 rounded-full text-xs`.

---

-->

### 21. System Factory Reset Confirmation Dialog (`system-factory-reset-dialog.png`)

![System Factory Reset Dialog](docs/screenshots/current/system-factory-reset.png)

* **Visible Elements**:
  - High-risk modal dialog titled "Factory Reset confirmation".
  - Destructive warning notice: "Destructive confirmation: database state and backend probe config are cleared. Models and downloads remain."
  - Text input requiring manual phrase verification to enable reset button.
  - Destructive action CTA "Factory Reset" and "Cancel" button.
* **Mapped Project Components & Files**:
  - [web/src/features/system/System.svelte](web/src/features/system/System.svelte) (Factory reset handler).
  - [web/src/lib/components/ui/dialog](web/src/lib/components/ui/dialog).
* **Applied Styling Details**:
  - **Critical Alert Header**: Red alert icon & red border accent `border-red-500/40`.
  - **Danger CTA**: Disabled state `opacity-50 cursor-not-allowed`, active state `bg-red-600 hover:bg-red-700 text-white font-bold`.

---

### 22. System Recovery Dialog (`system-recovery-dialog.png`)


* **Visible Elements**:
  - System recovery popup modal titled "Recover exact stale runner?".
  - Process detail summary: "Port 9482, PID 7331 • llama-server [arguments redacted]".
  - Notice text explaining recovery scope and safety implications.
  - Action buttons: "Recover runner", "Ignore", "Cancel".
* **Mapped Project Components & Files**:
  - [web/src/features/system/System.svelte](web/src/features/system/System.svelte) (Stale runner recovery module).
  - [web/src/lib/components/ui/dialog](web/src/lib/components/ui/dialog).
* **Applied Styling Details**:
  - **Dialog Box**: `bg-zinc-950 border border-amber-500/40 rounded-xl p-6 shadow-2xl max-w-md w-full`.
  - **Code Summary**: `bg-zinc-900 p-3 rounded font-mono text-xs text-zinc-300 border border-zinc-800`.

---

### 23. System Settings View (`system.png`)

![System Settings Page](docs/screenshots/current/system.png)

* **Visible Elements**:
  - Main System Settings workspace page.
  - Server Configuration card: HTTP listen port (`9482`), host binding (`127.0.0.1`), CORS allowed origins.
  - Telemetry & Logging settings: Log verbosity level dropdown, background health check toggle switches.
  - Security & API keys panel: Proxy routing rules and authentication tokens.
  - Danger Zone card containing "Factory Reset" trigger button.
* **Mapped Project Components & Files**:
  - [web/src/features/system/System.svelte](web/src/features/system/System.svelte) (Main system page).
  - [web/src/lib/components/ui/card](web/src/lib/components/ui/card) & [switch](web/src/lib/components/ui/switch).
* **Applied Styling Details**:
  - **Card Grouping**: `space-y-6 max-w-4xl`, cards styled with `bg-zinc-900/50 border border-zinc-800 rounded-xl p-6`.
  - **Switches**: Toggle switch element `data-[state=checked]:bg-primary data-[state=unchecked]:bg-zinc-700 w-11 h-6 rounded-full`.
  - **Danger Card**: `border-red-900/50 bg-red-950/10` with red title highlight.

---

## Historical TUI LiteRT Launch Control Evidence

![TUI LiteRT Launch controls](docs/screenshots/litert-015/tui-litert-launch-controls.png)

Stable artifact: `docs/screenshots/litert-015/tui-litert-launch-controls.png`.
The 1973x996 deterministic render shows the LiteRT GPU advanced catalog with GPU decode steps set to the upstream default.

* **Visible Elements**:
  - The GPU page includes verbose, max tokens, cache, CPU threads, GPU decode steps, speculative decoding, activation type, and vision.
  - GPU decode steps display `upstream default` until an operator saves a positive integer.
  - Page controls expose the remaining thinking and thinking-budget options.
  - Mouse and keyboard actions use the same option modal and persisted profile path.
* **Mapped Project Components & Files**:
  - `tui/page_wizard.go` rendered and handled the option modal.
  - `tui/apidata/launch_meta.go` mirrored launch option metadata.
  - `tui/wizard_profiles.go` persisted profile overrides.

---

## Visual Design Refactoring & Hierarchy Alignment (August 2026 Update)

Following visual analysis across all 23 views, a comprehensive refactoring of typography hierarchy, card framing, and action button alignment was applied across [web/src/app.css](web/src/app.css) and all feature components:

### 1. Typography Hierarchy & Font Weight Refactoring
- **Telemetry & Hardware Placeholders**: Muted empty/placeholder values (`Not reported`, `None detected`) in [CommandCenter.svelte](web/src/features/command-center/CommandCenter.svelte) using `.hardware-facts dd.fact-muted` (`color: var(--muted-text); font-weight: 400`) to prevent placeholder text from overpowering titles.
- **Detail-List Balance**: Updated `.detail-list dt` (`font-size: 12px; font-weight: 500; color: var(--secondary-text)`) and `.detail-list dd` (`font-size: 13px; font-weight: 500; color: var(--primary-text)`) in [app.css](web/src/app.css) to eliminate extreme visual contrast in key-value inspectors.
- **Resource Path Hierarchy**: Standardized `.path-card dt` / `.derived-paths dt` (`12px font-weight: 500`) and `.path-card dd code` (`12px font-weight: 400`) in [app.css](web/src/app.css) for balanced path display.
- **Table Cell Uniformity**: Set `font-weight: 400` across all `.runner-table td` cells in [app.css](web/src/app.css) to prevent random bolding in data rows.
- **Chat Settings Sidebar**: Adjusted label font weights to 500 in [Chat.svelte](web/src/features/chat/Chat.svelte) for accessible reading.
- **System KPI & Matrix Typography**: Balanced KPI titles (`11px font-weight: 500`) and readiness matrix term alignment in [System.svelte](web/src/features/system/System.svelte).

### 2. Framing & Layout Structure Streamlining
- **Glass Inset Containers**: Refined `.glass-inset` in [app.css](web/src/app.css) to use hairline borders (`border: 1px solid var(--hairline)`) and flat backgrounds, eliminating nested card border clutter.
- **Cyan Bar Pipe Removal**: Removed `.dashboard-section-heading h2::before` cyan gradient vertical bar pipe and reset padding-left to 0 in [app.css](web/src/app.css).
- **Bullet Dot Clean Up**: Disabled `.eyebrow + h2::before` floating bullet dot pseudo-elements in [app.css](web/src/app.css).
- **Detail-List Row Dividers**: Updated `.detail-list > div` padding (`8px 4px`) and hairline inset (`border-top: 1px solid rgba(255, 255, 255, 0.05)`) in [app.css](web/src/app.css).

### 3. Button & Action Alignment Standardisation
- **Resource Footer Actions**: Standardized `.resource-actions button` and `.selection-actions button` to use `border-radius: var(--radius-control)` (8px) in [Resources.svelte](web/src/features/resources/Resources.svelte).
- **Card Header Action Triggers**: Standardized `.dashboard-section-heading button` styling with hairline borders, `var(--surface)` backgrounds, and 11px 500-weight text in [app.css](web/src/app.css).

---

## Design Polish (August 2026)

This update improves hierarchy, wide-screen scanning, empty states, and the controls listed below.

### 1. Focused Action Hierarchy
- **Primary Action** (`.btn-primary`): Highlights the resource path save action.
- **Secondary Action** (`.btn-secondary`): Styles the runner close cancellation action.
- **Destructive Action** (`.btn-destructive`): Styles the runner close confirmation with a solid danger surface.

### 2. Status Badge & Chip Modernization
- **Backend Capability Chips**: In [CommandCenter.svelte](web/src/features/command-center/CommandCenter.svelte) and [app.css](web/src/app.css), replaced strikethrough styling (`<s>cuda</s>`) with clean, modern status chips using color-coded dot tokens (`● Available` in emerald, `○ Muted` in neutral, `— Unsupported` in soft muted text with no harsh strikethrough).
- **Hardware Telemetry Muting**: Applied `.machine-ledger dd.val-na` to soften `N/A` items (such as `NPUs: N/A`) so missing hardware doesn't visually distract from active CPUs and GPUs.

### 3. System Matrix Border Normalization
- **Warning Wall Elimination**: `UNKNOWN` and `LIKELY` cards use `var(--border)`. Amber borders remain reserved for `DEGRADED` states.

### 4. Rich Empty State Design (ML Benchmarks)
- **Elimination of the 70% Empty Void**: In [Benchmarks.svelte](web/src/features/benchmarks/Benchmarks.svelte), replaced the blank empty card with an informative **Benchmark Information & Guide Card** displaying:
  - 4-card metric definitions (`Hit@1`, `Recall@3`, `MRR`, `nDCG@10`) detailing accuracy thresholds and reciprocal ranking penalties.
  - Evaluation dataset breakdown (24 synthetic documents, 12 queries with semantic hard negatives).
  - Service-lifetime persistence explanation.

### 5. Resource KPI Gauges & Path Configuration
- **Visual KPI Progress Bars**: Runtime and model meters show installed ratios. The storage meter marks a configured location.
- **Storage Action Hierarchy**: Elevated the `Save next start` button to `.btn-primary` to clearly delineate primary saving from auxiliary `Browse…` actions.

### 6. Launch Workspace & Alerts
- **Structured Warning Lists**: Discovery, plan warning, and blocker lists use tinted surfaces and inset status accents.
- **Advanced Options Search Filter**: The keyword filter announces the visible result count to assistive technology.

### 7. Chat Workspace Refinement
- **Message Bubble Distinction**: In [Chat.svelte](web/src/features/chat/Chat.svelte), differentiated User messages (subtle accent surface tint, accent right-border) from Assistant messages (clean neutral surface with hairline border).
- **Thinking / Reasoning Pill**: Re-engineered the reasoning disclosure row into an elevated pill badge (`.reasoning-row summary`) with smooth dropdown indentation and monospace preformatted output.
