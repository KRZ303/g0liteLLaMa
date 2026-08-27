# Current Desktop UI Screenshots

This directory contains the canonical current Tauri desktop screenshots. Capture
each image at 1920x1080 logical pixels through the live Tauri MCP.

Agents MUST replace every affected screenshot after a visible Web or Tauri UI
change. Agents MUST add a stable filename for each new page or significant
component state. A significant state includes a persistent tab, workflow,
dialog, drawer, inspector, or global control.

Follow [the Tauri MCP debugging guide](../../tauri-mcp-debugging.md). Playwright
screenshots do not replace this live desktop evidence.

## Page coverage

- `dashboard.png` — Compact two-tile Dashboard workspace with inline runtime and role sections.
- `chat.png` — Chat workspace.
- `benchmarks.png` — Benchmarks workspace.
- `resources.png` — Resources workspace.
- `system.png` — System workspace.

## Significant component coverage

- `chat-thinking.png` — Expanded thinking row in chat messages.
- `runner-inspector-overview.png` — Dashboard runner inspector Overview tab with an enabled Start action.
- `runner-inspector-configuration.png` — Dashboard runner inspector Configuration tab.
- `runner-inspector-logs.png` — Dashboard runner inspector Logs tab with buffered stdout and stderr entries.
- `runners-launch.png` — Dashboard launch modal before backend selection.
- `launch-advanced.png` — Dashboard launch modal with advanced options expanded.
- `runners-delete-confirm.png` — Dashboard runner close confirmation.
- `system-factory-reset.png` — Factory Reset confirmation.
- `command-palette.png` — Global command palette.
- `activity-logs.png` — Expanded activity drawer with compact event rows and collapsed raw-log filters.

Before committing, inspect every changed image. Remove credentials, tokens,
private chat text, and personal paths. Use an isolated application home or
temporary rendered-text redaction without changing persisted application data.

Do not add transient filenames. Replace the stable file for an existing state.
