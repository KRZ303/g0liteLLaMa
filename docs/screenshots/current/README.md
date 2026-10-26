# Current Desktop UI Screenshots

This directory contains the canonical current Tauri desktop screenshots.
Capture each image through live Tauri MCP on an FHD-equivalent landscape display.
The current Retina MacBook qualifies at 1512x982 logical pixels, 3024x1964 physical pixels, and 2x scale.
Native chrome and OS-reserved areas reduce the content viewport.
Record physical and logical display sizes, usable area, content viewport, device scale, and PNG dimensions for each capture.

Agents MUST replace every affected screenshot after a visible Web or Tauri UI
change. Agents MUST add a stable filename for each new page or significant
component state. A significant state includes a persistent tab, workflow,
dialog, drawer, inspector, or global control.

Follow [the Tauri MCP debugging guide](../../tauri-mcp-debugging.md). Playwright
screenshots do not replace this live desktop evidence.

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

## Page coverage

- `dashboard.png` — Compact two-tile Dashboard workspace with inline runtime and role sections.
- `chat.png` — Chat workspace.
- `benchmarks.png` — Benchmarks workspace.
- `resources.png` — Resources workspace.
- `system.png` — System workspace.

## Significant component coverage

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
