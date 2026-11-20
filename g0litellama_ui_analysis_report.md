# g0liteLLaMa UI Analysis

WU-31 moved the React UI to `web/`. The default release embeds its Vite output in
the headless core and the Wails shell. The [target layout](docs/ui/target-layout.md)
defines the screens and behaviour. The [rebuild plan](docs/ui/rebuild-plan.md)
records the component and data choices.

## Frame and account gates

The rail lists Runners, Chat, Tools, Library, and Settings. Setup appears when
a step is open. The top bar shows the page title, API address, command palette,
Activity, the connection popover, and the account menu.

Create account and Sign in appear before the frame. Wails exchanges the
startup fragment for an HttpOnly cookie before loading workspace resources.
The webview saves the core origin in session storage for native commands.
The connection banner exposes recovery actions when the core is unavailable.

Activity holds Tasks and events and Logs. Running tasks update the top bar
while the panel is closed. Task rows provide progress and Cancel. The Logs tab
filters all sources by source, stream, level, and text. Runner detail filters
one runner independently.

## Runners and New runner

API routes show the selected runner and serving state for Main, Embedding, and
Reranking. The runner list exposes state-dependent actions and inline results.
The selected runner opens detail beside the list. Overview shows local times
and the restart policy. Configuration has an Edit form. Logs offers filtering
and Pause. Capabilities appears when the runner reports them.

New runner opens over the current view and keeps its draft on dismissal. Model
and runtime actions show progress where they start. Review shows the command,
route decision, warnings, and any busy-port recovery. A successful launch
closes the sheet. On Runners, the new runner becomes selected.

## Chat and Tools

Chat keeps conversation tabs, transcript, and generation controls. The
runner picker and state sit in the header. For a stopped runner, Start shows
progress in the banner. Launch another opens New runner over Chat.

Tools has Embeddings, Rerank, and Benchmark tabs with distinct addresses.
Embeddings supports text and files accepted by the selected runner. It shows
dimensions, a vector preview, and Copy JSON. Rerank shows the documents in rank
order with scores. Benchmark keeps running progress, metrics, and query ranks.
Tool input and results survive navigation during the session.

## Library, Settings, and Setup

Library Models shows the catalog, filters, recommendation counts, and download
state. A model row shows which runner uses it. Library Runtimes shows installed
candidates alongside backend state, evidence, Probe, and Override. A runtime
removal asks for confirmation.

Each Settings section has an address. Account and API key keeps the key hidden
by default. Storage separates Choose from Save and explains when paths apply.
Appearance keeps theme and accent. Maintenance holds Recover, Factory Reset,
and the Setup link. About this machine shows hardware, paths, and persistence.

Setup starts installs and the first runner in place. The three steps show
progress and outcomes. Open Chat becomes available when the Main runner can
serve. Setup then leaves the rail and remains reachable from Maintenance.

## Appearance

Instrument Sans is the body font. Bricolage Grotesque is the display font.
JetBrains Mono is the code font. The shared theme keeps the light and dark
palettes, Bone, Iris, and Peony accents, and the panel and control radii.
Glass panel rules define the border, shadow, and backdrop. Page structures and
wording follow the target layout.

## Capture provenance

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
