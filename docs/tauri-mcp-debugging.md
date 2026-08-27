# Tauri MCP Debugging

Use the Tauri MCP for live desktop debugging and current UI screenshots. The
bridge exists only in debug builds and binds to `127.0.0.1`.

## Start the application

Run these commands from the repository root:

```bash
bun run desktop:prepare
G0LITELLAMA_BACKGROUND_TEST=1 bun run desktop:dev
```

Keep `desktop:dev` attached. The debug bridge listens on port `9223`.
The background test flag keeps the visible debug window from taking keyboard focus.
Omit the flag when testing normal foreground launch behavior.

If the MCP client lacks the `tauri` server, configure it to run:

```bash
bunx --bun @hypothesi/tauri-mcp-server@0.12.0
```

## Connect and inspect

1. Start `driver_session` with host `127.0.0.1` and port `9223`.
2. Resize the `main` window to 1920x1080 logical pixels.
3. Use an accessibility DOM snapshot to locate controls and confirm state.
4. Use a structure DOM snapshot when CSS selectors or layout are unclear.
5. Use element find, interaction, keyboard, and wait operations for reproduction.
6. Use JavaScript execution only for focused inspection or temporary redaction.
7. Read console logs after each reproduced failure.
8. Read system logs when the Rust shell or sidecar lifecycle is involved.

Prefer semantic roles, labels, and visible text over screen coordinates. Wait
for loaded content before capturing asynchronous workflows.

If service navigation invalidates the helper connection, stop all driver
sessions. Start a new session on port `9223` after navigation completes.

## Capture current screenshots

1. Reproduce the required page or significant component state.
2. Confirm the window remains 1920x1080 logical pixels.
3. Save the PNG under `docs/screenshots/current/` with its stable filename.
4. Inspect the image for clipped, loading, transitional, or obscured content.
5. Remove credentials, tokens, private chat text, and personal paths.
6. Update `docs/screenshots/current/README.md` when coverage changes.
7. Update `g0litellama_ui_analysis_report.md` and relevant UI documentation.

Use an isolated `G0LITELLAMA_HOME` when the state does not require local data.
Temporary DOM redaction may normalize documentation text. It MUST NOT change
persisted application data or conceal a UI defect.

## Security and cleanup

The bridge MUST remain debug-only and loopback-only. Do not enable it in release
builds or bind it to a LAN interface.

Stop the driver session when inspection finishes. Stop `desktop:dev` with
`Ctrl+C`. Confirm the desktop app and its owned sidecar exit.
