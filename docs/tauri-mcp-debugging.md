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
bunx --bun @hypothesi/tauri-mcp-server@0.13.2
```

## Connect and inspect

1. Start `driver_session` with host `127.0.0.1` and port `9223`.
2. Use an FHD-equivalent landscape display at its native desktop scale.
3. Fit the `main` window within the OS work area, accounting for native chrome.
4. Record physical and logical display dimensions, OS work area, content viewport, and device scale.
5. Use an accessibility DOM snapshot to locate controls and confirm state.
6. Use a structure DOM snapshot when CSS selectors or layout are unclear.
7. Use element find, interaction, keyboard, and wait operations for reproduction.
8. Use JavaScript for focused inspection, isolated fixture setup, temporary redaction, or unsupported automation actions.
9. Record each scripted action and distinguish it from native keyboard or mouse input.
10. Read console logs after each reproduced failure.
11. Read system logs when the Rust shell or sidecar lifecycle is involved.

Prefer semantic roles, labels, and visible text over screen coordinates. Wait
for loaded content before capturing asynchronous workflows.

If service navigation invalidates the helper connection, stop all driver
sessions. Start a new session on port `9223` after navigation completes.

## Capture current screenshots

1. Reproduce the required page or significant component state.
2. Confirm the display meets the FHD-equivalent boundary and the window fits its usable area.
3. Save the PNG under `docs/screenshots/current/` with its stable filename.
4. Inspect the image for clipped, loading, transitional, or obscured content.
5. Remove credentials, tokens, private chat text, and personal paths.
6. Update `docs/screenshots/current/README.md` when coverage changes.
7. Update `g0litellama_ui_analysis_report.md` and relevant UI documentation.

Use an isolated `G0LITELLAMA_HOME` when the state does not require local data.
The current Retina MacBook qualifies at 1512x982 logical pixels, 3024x1964 physical pixels, and 2x scale.
Use its available logical work area; native chrome and OS-reserved areas reduce the content viewport.
Record the actual PNG dimensions and viewport instead of assuming a 1920x1080 content capture.
Temporary DOM redaction may normalize documentation text. It MUST NOT change
persisted application data or conceal a UI defect.
If a locked host freezes finite CSS animations, finish those animations before capturing a stable state.
Record that normalization; it does not verify animation timing or native OS interaction.
Do not infer user resize constraints from MCP resize calls, which can bypass native minimum bounds.

## Security and cleanup

The bridge MUST remain debug-only and loopback-only. Do not enable it in release
builds or bind it to a LAN interface.

Stop the driver session when inspection finishes. Stop `desktop:dev` with
`Ctrl+C`. Confirm the desktop app and its owned sidecar exit.
