# g0liteLLaMa UI Analysis

WU-31 moved the React UI to `web/`. The default release embeds its Vite output in
the headless core and the Wails shell. The [target layout](docs/ui/target-layout.md)
defines the screens and behaviour. The [rebuild plan](docs/ui/rebuild-plan.md)
records the component and data choices.

## Frame and account gates

The rail lists Runners, Chat, Tools, API explorer, Library, and Settings. Setup appears when
a step is open. The top bar shows the page title, API address, command palette,
connection popover, and account menu.

The pixel-art llama appears beside the product name in the desktop title bar, browser account form, and browser rail.
The browser tab uses the same portrait. [Native workspace capture](docs/screenshots/current/README.md#december-7-mascot)

Create account and Sign in appear before the frame. Wails exchanges the
startup fragment for an HttpOnly cookie before loading workspace resources.
On first desktop launch, Create account shows an application home picker with the username and password.
An optional checkbox reveals the model, runtime, LiteRT-LM cache, and llama.cpp cache fields.
Submitting the form opens the workspace with the selected paths in the same window.
Both form states were captured before credentials were entered in a hidden macOS Wails development window.
[First-launch captures and verification](docs/screenshots/current/README.md#december-7-first-launch-storage)
The webview saves the core origin in session storage for native commands.
The connection banner exposes recovery actions when the core is unavailable.
The macOS and Windows apps draw a continuous outer border and a full-width title bar above the rail and workspace.
The title area supports dragging. The window controls sit at the right edge.
The controls remain available during the service check and sign-in. Close hides the window and leaves the core running.
Scrolling a pane shows a slim, rounded thumb. The thumb disappears when scrolling stops.
The command palette searches runner name, role, runtime, backend, and model.
The account form uses the same control radius and field borders as the workspace.
A trusted service peer opens Runners without a password prompt or first-run redirect.
After explicit sign-out, the browser shows the sign-in form.

The Activity bar stays at the bottom of every workspace. It shows the running
task count, a failure mark, and the source and text of the latest log line.
Click or drag the ticker to expand Activity upward. The ticker and content share one surface.
Activity remembers its height and open state. Task rows provide progress and Cancel.
The Logs toolbar places source, stream, level, search, Pause, and Clear beside the tabs.
Runner detail filters one runner independently.

## Runners and New runner

API routes show the selected runner and serving state for Main, Embedding,
Reranking, and Decision. The runner list exposes state-dependent actions and
inline results.
The selected runner opens detail beside the list. Overview shows local times
and the restart policy. Configuration has an Edit form. Logs offers filtering
and Pause. Capabilities appears when the runner reports them.
The runner list and detail mark file-sourced entries in every lifecycle state.
Configuration shows the saved entry in a locked preview. Unlock identifies
the runner and the file path before enabling edits. Save writes the definition
and relocks the editor. Cancel revokes the unlock on the server before discarding
the draft. If Cancel fails, the draft stays editable. A file conflict or an
invalidated unlock offers a fresh read. API routes show a stopped pin without
an active endpoint.

New runner has its own page at `/runners/new`. Back keeps the draft. Discard clears it.
The page groups model selection alongside runtime configuration and launch review.
Each compatible runtime candidate can be installed from the page.
The standalone llama.cpp CPU package is optional when another variant serves the selected device.
Model and runtime actions show progress where they start. Review shows the command, route decision, warnings, and busy-port recovery.
Successful launch returns to the originating workspace while New runner is open.
On Runners, the new runner becomes selected.
The disabled Port field reads Automatic. An Unverified model stays selectable
and adds one warning to Review. A model download shows progress and Cancel below
the model name.

## Chat and Tools

Chat keeps conversation tabs, transcript, and generation controls. The
runner picker and state sit in the header. For a stopped runner, Start shows
progress in the banner. Launch another opens New runner with Chat as the return destination.
The Message field has a solid focus outline. The closed Thinking disclosure
uses a chevron and occupies only its trigger row.

Tools has Embeddings, Rerank, Decisions, and Benchmark tabs with distinct addresses.
Embeddings supports text and files accepted by the selected runner. It shows
dimensions, a vector preview, and Copy JSON. Rerank shows the documents in rank
order with scores. Decisions submits multiple Choice, Yes/No, and Score
questions over one text or JSON state. The result shows each answer and its
probabilities. Benchmark keeps running progress, metrics, and query ranks.
Embedding benchmarks offer plain text and retrieval formatting. The retrieval
control can detect the model family or use an explicit Qwen or Gemma choice.
The result lists the effective format and model family.
Tool input and results survive navigation during the session.
The tools retain their runner selection when its state changes and disable
requests while it is unavailable. Embeddings, Rerank, and Decisions report the
outcome in a toast. Rerank offers Cancel and names its result runner beside
three-decimal scores. Decisions offers Cancel and keeps each result paired with
the questions submitted for that run. Benchmark returns to idle when its task
disappears or after Factory Reset.

The November 30 macOS Wails check captured the Decision route and a Julia-1 result.
The [capture record](docs/screenshots/current/README.md#november-30-decision-runners-and-tools)
identifies the runtime, viewport, and hidden webview used for the exports.

## API explorer

The explorer opens with inference operations, live models, and runner routes.
It also lists native commands, event streams, WebSocket, and the proxy.
Each operation shows its address, access requirements, and an editable example.
Send runs the request against the current core. Stop ends the active request or stream.
The response view shows the status and returned data. Copied client examples use credential placeholders.

## Library, Settings, and Setup

Library has one row of tabs for Models, Suggestions, and Runtimes.
Models shows files in the active folder, including those without a compatible runtime. Rescan refreshes the list immediately.
Grouped entries expand in place. Filenames, paths, runner IDs, and diagnostics wrap within their columns as the window changes width.
Suggestions offers optional downloads, including Julia-1 and the Qwen3-VL 2B embedding and reranking models.
Dismiss hides a suggestion across restarts and removes it from recommended downloads. Downloaded files remain in Models.
An active download continues in Activity when the operator dismisses its suggestion.
Both model tables keep row actions visible.
Download from Hugging Face accepts a file or repository link and lets the user choose files.
Runtimes lists candidates and backends under each runtime heading. Dividers separate rows in the workspace.
Each backend row shows its state, evidence, and available Probe and Override actions. Removing a runtime requires confirmation.
The llama.cpp row shows the stable version and build tag together, such as
`v1.1.0 (b12774)`. LiteRT-LM shows its package version.

On November 26, the hidden macOS Wails development shell displayed both updated versions in a disposable home.
The [capture record](docs/screenshots/current/README.md#november-26-runtime-versions) identifies the exported PNG and viewport.

The November 20 version check exported a PNG with `WKWebView.takeSnapshot`
from the hidden, inactive macOS arm64 Wails development shell. Vite ran on
port 5173. The disposable core ran on port 9379. The display was 1512×982
logical pixels, the usable area was 1453×949, and the viewport was 1512×900
at 2× scale. Playwright also captured the labels with Linux candidate fixtures
in Chromium against the embedded UI on macOS at 1920×1080 and 1× scale.

Suggested models with a checksum mismatch show a warning. Runtime task errors stay on the entry until dismissed. Show
output in an install, remove, check, or probe failure opens Logs filtered to the
runtime candidate or backend. Probe progress returns after navigation.
A restored task without a backend target
shows its progress above the LiteRT-LM backend rows.

Each Settings section has an address. Account and API key keeps the key hidden
by default. In Storage, each desktop picker fills the field with the selected parent's `.g0litellama` subfolder.
Selecting the app folder itself keeps its path. Typed paths are exact. Save applies the displayed path on the next start.
On December 7, all five pickers passed in a hidden macOS Wails development window with a simulated directory selection.
After Save and restart, the application home showed the selected subfolder as current.
The WebKit PNG captured a 1439×903 viewport at 2× scale on a 1512×982 display with a 1453×949 work area.
Appearance keeps theme and accent. Maintenance holds Recover, Factory Reset,
and the Setup link. About this machine shows hardware, paths, and persistence.
It omits the core count when the inventory cannot report one.

Setup starts installs and the first runner in place. The three steps show
progress and outcomes. Open Chat becomes available when the Main runner can
serve. Setup then leaves the rail and remains reachable from Maintenance.
Setup retains first-launch completion after a successful Main health check
through later stops and failed restarts. A missing install task returns its
row to idle.
Browser startup waits for runner state before choosing the landing page.
A file-driven service opens Runners even when Setup has open steps.

## Appearance

Instrument Sans is the body font. Bricolage Grotesque is the display font.
JetBrains Mono is the code font. The shared theme keeps the light and dark
palettes, Bone, Iris, and Peony accents, and the panel and control radii.
Glass panel rules define the border, shadow, and backdrop. Page structures and
wording follow the target layout.
Shared controls use a 14 px radius and a visible field border in both themes.
Cards and sheets use a 20 px radius. Inline errors lead with the app's sentence
and offer Show more for server detail beyond three lines. Progress shows whole
percentages and sizes use one decimal.

## Capture provenance

A fresh account showed 14 Library suggestions in a hidden macOS Wails development window at 1440×866 CSS pixels and 2× scale.
After the operator dismissed the Qwen3-VL embedder, the reranker stayed visible.
A second dismissal preserved a downloaded fixture in Models. Both dismissals survived a full restart.
In Tools, the Qwen embedder returned a 2048-dimensional vector for text and a PNG. The Qwen reranker ranked two text candidates.
[Native Library and Tools captures](docs/screenshots/current/README.md#december-7-library-suggestions-and-dismissal)

The desktop frame captures show the account gate and the New runner model list in a hidden macOS Wails development window.
The controls changed the native window's zoom state. The scrollbar disappeared at the same scroll position and pane width.
WebKit rendered the gate at 1280×820 and the workspace at 1360×880 CSS pixels, both at 2× scale.
The WebKit view filled the borderless AppKit window. Each capture shows the themed border across all four outer edges.
[Desktop frame and scrollbar captures](docs/screenshots/current/README.md#december-7-desktop-frame-and-scrollbars)

The December 7 Library captures show Models, Suggestions, and Runtimes at 1280×820 CSS pixels in a hidden macOS Wails development window.
At that width and at 1440×900, the workspace and table fit long paths and runner IDs.
[Library captures](docs/screenshots/current/README.md#december-7-library-resizing)

The earlier December 7 captures show a Hugging Face file selection, New runner, API explorer, and expanded Logs.
A hidden macOS arm64 Wails development window rendered them at 1441×867 CSS pixels and 2× scale.
The display measured 1512×982 logical pixels, with a 1453×949 usable area.
The Hugging Face download used a public repository. API explorer reached the core and a disposable runner with scripted responses.
[December 7 native captures](docs/screenshots/current/README.md#december-7-model-inventory-and-workbench)

WU-36 exported the locked file definition, unlock warning, editor, conflict,
benchmark controls, and benchmark result from a hidden macOS arm64 Wails
development webview. File editing used WebKit request fixtures. The real
desktop core ran the benchmark against a disposable runtime fixture.
Chromium exercised trusted login against the release-built headless core.
[WU-36 capture manifest](docs/screenshots/current/README.md#november-20-service-configuration-and-embedding-benchmark)

The WU-36 review fixes were exercised in a hidden, inactive macOS arm64 Wails
development shell with WebKit request fixtures. The display was 1512×982
logical pixels with a 1453×949 usable area. The WebKit viewport was 1920×1080
CSS pixels at 2× scale. Temporary WebKit snapshots captured pending Cancel,
failed Cancel with the draft retained, and the locked preview after success.
The fixture also verified relocking after a byte-identical save.

WU-35 exported the closed Activity bar and open Logs panel in dark and light
themes. A hidden macOS arm64 Wails `WKWebView` rendered them at 1920×1080 CSS
pixels and 2× scale. Its 3840×2160 PNGs show disposable task records and live
hardware scan logs. A native window-local drag opened Activity at 280 pixels.
The resize handle increased the height to 296 pixels, which survived reload.
The window stayed hidden and the shell stayed inactive. [WU-35 capture manifest](docs/screenshots/current/README.md#november-20-activity-bar-and-process-output)

WU-34 used a hidden macOS arm64 Wails development shell. WebKit rendered New
runner at 1920×1080 CSS pixels and 2× scale. The exported PNGs measure 3840×2160
and show the dark and light sheets. A temporary capture fixture settled paused
transitions in the hidden webview. The selected model and CPU runtime were
disposable fixtures. [WU-34 capture manifest](docs/screenshots/current/README.md#november-20-windows-and-review-corrections)

The November 20, 2026 Wails development run used macOS arm64, Vite on 5173,
and an isolated core on 9379. The display measured 2560×1440 logical pixels.
The usable area measured 2479×1410. The detached WebKit inspector reported a
1279×820 content viewport at 2× scale.

Computer Use captured the empty Create account gate, the real text-and-image
embedding result, the key replacement warning, and the healthy runner inline. The result returned 768 dimensions from the
llama.cpp EmbeddingGemma 2 runner. No native PNG was exported.

The browser comparison used two embedded releases in Chromium with the same
1920×1080 viewport and 1× scale. The reference built from original commit `8940eba`.
Dark and light captures covered 14 matched screen states per theme. The paired
gate and top bar matched on font, panel background, border, radius, shadow,
and backdrop filter. The comparison also checked shared theme tokens and viewport overflow. Rerank has a candidate capture because
the reference exposed no Rerank tool.

Read the [capture manifest](docs/screenshots/current/README.md) for the capture
steps and the [desktop acceptance receipt](docs/desktop-acceptance.md) for
platform results. The removed Svelte interface is documented in the
[historical inventory](docs/ui/current-ui.md). Earlier analyses are available
in this report at commit `425feddde854`.
