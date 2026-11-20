---
id: react-ui-cutover
title: Make the React UI the only UI and remove Svelte
status: inbox
agent: codex
work-unit: WU-31
depends-on:
  - react-ui-chat
  - react-ui-tools
  - react-ui-settings-setup
verification:
  - scripts/validate.sh
  - go test ./...
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - scripts/runtime-backend-e2e.sh
  - bash -n scripts/build-release.sh scripts/build-desktop.sh desktop.sh install.sh launch-g0litellama.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---
# React UI cutover

## Goal

The app ships the React UI and nothing else.
The repository holds no Svelte file, no Svelte package, and no TypeScript 6.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): the decisions and the structure during the rebuild.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the target. This unit checks all of it.
- [docs/ui/current-ui.md](../../../docs/ui/current-ui.md): the UI that this unit deletes.

## Requirements

- **R1.** THE default build SHALL embed the React UI.
- **R2.** THE repository SHALL contain no `.svelte` file and no Svelte package.
- **R3.** THE repository SHALL depend on TypeScript 7 only.
- **R4.** WHEN I open an address of today, THE SYSTEM SHALL redirect to its new address.
- **R5.** THE React UI SHALL satisfy every item of the target layout.

## Design

### Before you delete

Compare the React UI with `docs/ui/current-ui.md`, view by view.
For each control, record one of three results in this spec: carried over, changed by a layout item, or removed by a layout item.
A control without one of these results blocks the cutover. Build it or ask me.

### Move

The end state has one web directory.

1. Delete the Svelte sources: `web/src/**/*.svelte`, `web/src/main.ts`, `web/src/app.css`, `web/src/lib/components/ui/`, `web/svelte.config.js`.
2. Delete `web/src/lib/connection.ts` and its tests.
3. Move the framework-free modules and their tests from `web/src` into the React source tree.
4. Move the React UI from `ui/` into `web/`, so that `web/src`, `web/index.html`, and `web/vite.config.ts` are the React UI.
5. Keep `web/assets_embed.go`, `web/assets_default.go`, and their tests unchanged.
6. Replace the Svelte Playwright suites in `web/e2e` with the React suites.
7. Remove the path alias that pointed from `ui/` to `web/src`.

Treat this as a whole-repository migration. Run a search for stale paths afterwards.

### Scripts and packages

- Remove the `ui:*` scripts. `web:dev`, `web:build`, `web:test`, and `web:e2e` now refer to the React UI.
- `web:check` runs the TypeScript 7 compiler. Remove `svelte-check`.
- Remove `G0LITELLAMA_UI` from every script. Remove the meta tag check for `svelte`. Keep the `react` tag.
- Remove these packages: `svelte`, `svelte-check`, `@sveltejs/vite-plugin-svelte`, `@lucide/svelte`, `bits-ui`, `tailwind-variants`, and `typescript` 6.
- Install TypeScript 7 under the name `typescript`. Remove the alias `@typescript/native` and update the scripts that use it.
- If a tool fails without the alias, keep the alias and record the tool in this spec.
- Keep a package only if a file imports it. Check `clsx`, `tailwind-merge`, and `tw-animate-css`.
- Regenerate the lock file.

### Documents

- `AGENTS.md`: describe one React UI. Update the Web UI Boundary, the Project Map, and the verification commands.
- `README.md`: update the description, the structure, the commands, and the TypeScript paragraph.
- `docs/desktop.md` and `docs/desktop-debugging.md`: update every step that names Svelte, `ui/`, or the switch.
- `g0litellama_ui_analysis_report.md`: rewrite it for the React UI, with actual capture provenance.
- `docs/screenshots/current/README.md`: mark the Svelte captures as historical.
- `docs/ui/target-layout.md`: replace "Nothing in it is built yet" with the date of the cutover.
- `docs/ui/rebuild-plan.md`: mark the plan as complete.
- `docs/ui/current-ui.md`: state at the top that it describes the removed Svelte UI.
- `docs/roadmap.md`: update the rows of WU-24 to WU-33.
- `scripts/check-desktop-config.ts`, `scripts/validate.sh`, `tsconfig.tooling.json`, `tsconfig.tests.json`: update paths and checks.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run.

| Case | Required observation |
| --- | --- |
| No Svelte | A search for `*.svelte` files and for `svelte` in `package.json` finds nothing. |
| One TypeScript | `package.json` lists TypeScript 7 only. `bun run typecheck` passes. |
| Default build | A release built with no variable contains the `react` tag. |
| No switch | A search for `G0LITELLAMA_UI` finds nothing outside archived specs and dated documents. |
| Stale paths | A search for `ui/src`, `ui:`, `$lib`, and `svelte-check` finds nothing outside archived specs and dated documents. |
| Redirects | `/runners`, `/launch`, `/benchmarks`, `/resources`, and `/system` lead to their new addresses. |
| Control ledger | This spec lists each control of `current-ui.md` with its result. None is open. |
| Moves | Each of `M-01` to `M-40` is observed in the app. |
| Words | Each of `W-01` to `W-10` holds on every page. A search of the UI text finds no old word. |
| Rules | Each of `FB-1` to `FB-5`, `CF-1` to `CF-4`, and `ST-1` to `ST-5` is observed once. |
| Flows on macOS | Each of `FL-01` to `FL-10` works as written in the Wails app on macOS, with real runtimes and models. |
| Linux | The headless core on Linux serves the React UI. `FL-01` and `FL-02` work in a browser. |
| Windows | The Windows release builds for both architectures. State that it was not run if no Windows host is available. |
| Look | Each page matches the look of the Svelte UI in colour, font, radius, and panel style, in dark and light. |
| Bundle | Record the size of the built UI before and after. |

## Implementation tasks

- [ ] Fill the control ledger.
- [ ] Delete the Svelte UI and move the React UI into `web/`.
- [ ] Update the scripts and the packages.
- [ ] Update the documents.
- [ ] Run the stale-path search.
- [ ] Verify the ten flows in the Wails app on macOS.
- [ ] Verify the Linux target in a browser.
- [ ] Run the verification commands above.
- [ ] Record the evidence for each acceptance case in this spec.

## Out of scope

- A new feature or a layout change.
- Removal of unused backend routes, WebSocket messages, action types, or state fields.
- A release, an upload, or a version change.

## Commit and push authority

I authorized this on November 19:

- Commit whenever the unit needs it.
- Push when the unit is complete.
- Use the kAI LXC for the Linux check.

## Grill Gate

I accepted the target layout and the React rebuild on November 19.
Claude owns the UI plan and wrote this spec from the accepted layout.
The move of the React UI into `web/` at the cutover is Claude's choice as the owner of the plan. Treat it as decided.
