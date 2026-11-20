---
id: react-ui-cutover
title: Make the React UI the only UI and remove Svelte
status: accepted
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

- [x] Fill the control ledger.
- [x] Delete the Svelte UI and move the React UI into `web/`.
- [x] Update the scripts and the packages.
- [x] Update the documents.
- [x] Run the stale-path search.
- [x] Verify the ten flows in the Wails app on macOS.
- [x] Verify the Linux target in a browser.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec.

## Control ledger

This ledger accounts for all 215 controls in the [Svelte inventory](../../../docs/ui/current-ui.md).
Number ranges include both endpoints. The layout IDs identify the reason for each change.

| Inventory view | Carried over | Changed by the layout | Removed by the layout |
| --- | --- | --- | --- |
| `shell` | 1 skip link, 2–6 service fixes, 10 palette shortcut, 15 landing check, 17–18 dismissal, 23–24 Activity resize, 26–27 log controls, 30–31 tasks and events, 33–37 log filters and lines, 38–42 palette controls | 7 rail (M-01–M-05), 8 page title (Frame), 9 connection popover (F-3), 11–12 Appearance (F-7, S-4), 14 and 28 Activity button (F-2), 22 connection popover (M-07) | 13 and 19–21 global inspector (F-7), 16 unreachable parity placeholder (Frame), 25 local activity clearing and 29 local feedback (F-6), 32 expander for log filters now shown in the Logs tab (F-6) |
| `signin` | 1–3 username, password and submit | — | — |
| `service-gate` | 1–4 retry, diagnostics, Quit and development exchange | — | — |
| `setup-page` | 1 retry | 2–5 Storage fields, Choose, Save and confirmed Quit (S-3, SU-1), 6 managed uv check and runtime install (SU-2, M-28), 7 in-place install (SU-2), 8 in-place launch and Change (SU-3) | — |
| `dashboard` | — | 1–2 and 5 role runner pickers and state actions (R-1, M-14), 6 New runner and in-place Install (R-2, N-3) | 3–4 separate selection clear controls (R-1) |
| `runners-table` | 1 sorting, 2 select runner, 3 Restart, 4 Stop | 5 Remove (R-3, W-03) | — |
| `runner-inspector` | 1–3 lifecycle actions, 5 Edit, 7 Cancel task, 9–17 configuration form | 4 Set as route (R-4), 6 Remove (W-03), 8 tabs in the adjacent runner detail with filtered Logs (R-4, R-5) | — |
| `runner-close-dialog` | 3 Escape | 1 Remove and 2 Cancel (M-18, CF-4) | — |
| `launch-modal` | 1–4 close, Escape, retry and Role, 7–13 backend, variant, device, offload, port and advanced disclosure, 15–22 reset, option controls and Copy, 24–25 cancel and replan | 5 editable Runtime (N-3), 6 catalog with in-place Download (N-2), 14 Save as default (New runner Review), 23 Launch with inline progress (W-01, FB-2) | — |
| `launch-recovery-dialog` | 3 Escape closes New runner (N-4) | 1 Free the port and 2 Use another port in Review (M-20) | — |
| `chat` | 1–4 session tabs and New chat, 8–13 transcript, Thinking, composer, shortcuts, Send and Abort, 15 and 17–21 generation fields, 23 Reasoning effort | 5 Start, 6 and 16 header runner picker, 7 Launch another (C-1, C-2), 14 confirmed Clear (C-3), 22 Streaming and 24 Thinking (C-4) | — |
| `chat-rename-dialog` | 1–3 label, Save and dismissal | — | — |
| `chat-close-dialog` | 1 Close chat | 2 Cancel or Escape (CF-4) | — |
| `benchmarks` | — | 1 Benchmark and 2 Embeddings tabs with addresses (T-1) | — |
| `benchmarks-retrieval` | 1–7 role, runner, Run benchmark, Cancel, filter and sort controls | — | — |
| `embeddings` | 1–8 picker, text, Add files, Remove file, Create embedding, Cancel, Clear files and Copy JSON | — | — |
| `resources-page` | 1–2 retry by failed query, 3–5 install, task cancel and candidate selection, 7–12 source and filters, 17–19 per-model actions | 6 Remove runtime (Library, Runtimes), 13–16 Download recommended replaces batch selection (LM-1) | — |
| `resources-storage` | — | 1–4 confirmed Quit, path, Choose and Save in Settings (S-3) | — |
| `resources-runtime-delete` | — | 1 Remove runtime and 2 Cancel (CF-1, CF-4) | — |
| `resources-model-delete` | 1 Delete model | 2 Cancel (CF-4) | — |
| `system-page` | 1–2 retry by failed query, 6 Evidence and recovery, 9 Cancel probe | 3–5 Override menu (LR-3), 7 per-backend Probe (M-38), 11 Recover and 12 Factory Reset in Maintenance (S-4) | 8 Run and mark failed (LR-3), 10 cross-page prerequisite link replaced by colocated controls (LR-2, LR-4) |
| `account-section` | 1–8 password form, browser sign-out and key visibility and copy | 9 confirmed Replace (S-2) | — |
| `system-recovery` | 1 process-specific recovery | 2 Cancel (CF-4) | — |
| `system-reset` | 1 typed phrase, 3 Cancel | 2 Factory Reset (CF-1) | — |

## Implementation evidence

| Case | Observation |
| --- | --- |
| No Svelte | A source-tree search found zero `.svelte` files. The package manifest and lock contain no Svelte dependency. |
| One TypeScript | The manifest and lock select TypeScript 7.0.2. `bun run typecheck` passed. |
| Default build | `scripts/build-release.sh` built the six core targets using the default environment. Embedded Chromium verified the `react` marker. |
| No switch | The switch is absent from the active source and runtime scripts. Historical docs and the spec retain the migration instruction. |
| Stale paths | The source has no old build directory, UI script prefix, cross-tree alias, checker name, or native TypeScript alias. The existing `ui:` API action identifiers remain in use. |
| Redirects | Embedded Chromium followed `/runners`, `/launch`, `/benchmarks`, `/resources`, and `/system`. It observed the New runner sheet for `/launch`. |
| Control ledger | The ledger above records a result for all 215 inventory controls in 24 views. |
| Moves | The browser suite and Wails walk covered the cases grouped below. |
| Words | The browser suite and Wails walk showed the target action labels. The source scan found no obsolete control wording. |
| Rules | Browser and Wails observations below cover feedback, confirmation, and state. |
| Flows on macOS | Native Wails completed FL-01 through FL-10. The operator confirmed FL-10 in Wails. The reviewer verified revocation and authentication over HTTP. |
| Linux | The Linux amd64 release served React through Chromium on kAI. Five browser cases passed. FL-01 used fixture install and inference. FL-02 used fixture discovery and launch. |
| Windows | The default release built the amd64 and arm64 core executables. The Wails module cross-built both production shells with embedded web assets. Windows was unavailable for execution. |
| Look | Chromium captured 14 matched states per theme at 1920×1080 and 1× scale. It matched the heading font, shared theme tokens, and gate and chrome panel treatment. |
| Bundle | The raw built UI increased from 763,593 bytes to 1,291,745 bytes. See the breakdown below. |

### Moves and rules

| Layout items | Observed |
| --- | --- |
| M-01–M-07 | Foundation and Settings showed the five destinations, conditional Setup, Appearance selectors, and connection popover. The frame had one workspace and no global inspector. |
| M-08–M-11 | Shell showed toasts, task progress, event details, four log filters, and palette task selection. |
| M-12–M-13 | Library Runtimes showed the hardware line and both runtime cards. Details opened About this machine. |
| M-14–M-18 | Runners showed the role pickers, New runner, runner table, adjacent detail, and the Remove confirmation. |
| M-19–M-20 | Runners and Chat opened the same New runner sheet. Review handled both busy-port actions. |
| M-21–M-23 | Chat showed session tabs, transcript, generation settings, a header runner picker, and Launch another. |
| M-24–M-26 | Tools opened Benchmark, Embeddings, and Rerank at separate addresses with their result panels. |
| M-27–M-29 | Setup showed Change folders, host checks, and in-place install and launch. |
| M-30–M-33 | Library tabs held the counts, catalog and runtimes. Settings held the five Storage cards after navigation. |
| M-34–M-36 | The account menu opened Account and API key. Settings displayed the hardware inventory in About and omitted System summary cards. |
| M-37–M-38 | Library displayed readiness under each runtime. The LiteRT-LM CPU row ran a real probe in Wails. |
| M-39–M-40 | Settings displayed current and saved folders, derived paths, Recover, Setup, and the typed Factory Reset. |
| W-01–W-04 | Runners and New runner used Launch, Start, Remove, and Set as route. |
| W-05–W-07 | Runtime Install started a task. Navigation links opened named views. API routes displayed Main, Embedding, and Reranking. |
| W-08–W-10 | Wails showed Choose and Save, Library showed the Override entries, and Runners held the single detail panel. |
| FB-1–FB-3 | Wails showed restart progress on the row and a completion toast. Chromium retained errors beside their controls. |
| FB-4–FB-5 | Shell asserted a closed-panel Activity warning and task count. Settings and runner edit kept rejected form values. |
| CF-1 | Chromium covered model deletion, runtime removal, runner removal, Clear, API key replacement, and Factory Reset. Wails confirmed Quit. |
| CF-2–CF-4 | Wails named the interrupted Main route before routed Stop. Chromium covered direct unrouted Stop, Escape, Cancel, and disabled dialog buttons during requests. |
| ST-1–ST-3 | Runners kept its log filter independent of Activity. Browser cases retained launch and tool drafts through changes and data refresh. |
| ST-4 | Chat and Tools applied the shared running and healthy-or-degraded rule. |
| ST-5 | Wails reopened the last Library tab through the rail. Chromium restored an 80-pixel workspace scroll offset. |

### macOS Wails flows

The Wails development shell used the desktop session and a temporary user home.
WebKit reported a 1279×820 viewport at 2× scale on a 2560×1440 logical display.
The usable work area measured 2479×1410.
[Capture steps and provenance](../../../docs/screenshots/current/README.md#november-20-react-cutover)

| Flow | Observation |
| --- | --- |
| FL-01 | Create account opened Setup. Install recommended ran two official runtime installs in place. Launch routed a real LiteRT-LM Gemma 4 E2B CPU runner. Open Chat returned `ready`. |
| FL-02 | The sheet proposed the Metal backend and verified Apple M2 Pro device for the existing EmbeddingGemma 2 GGUF. It used the automatic first-role route. Launch closed the sheet and selected the healthy Embedding runner. |
| FL-03 | An independent temporary home showed llama.cpp missing. Install showed progress in the sheet and retained the Qwen 3.5 0.8B selection. Launch selected a healthy Metal Main runner. |
| FL-04 | The LiteRT-LM CPU row ran a probe and reported Effective Available and Probe Available. The New runner backend picker offered CPU as available. |
| FL-05 | Stopping the Main runner prompted for confirmation and named the interrupted route. Chat displayed its stopped state and Start progress. Launch another opened the sheet in Chat. After Start, a real request returned `resumed`. |
| FL-06 | The Metal runner embedded text with a disposable PNG. The result held 768 dimensions. Copy JSON produced its success toast. |
| FL-07 | Runner detail Logs showed the real listener line. The text filter kept that line. Pause changed to Resume and a toast named the runner. |
| FL-08 | Restart showed progress on the row and reported completion in a toast. The embedding runner returned to running and healthy. |
| FL-09 | Native Choose filled the disposable llama.cpp cache draft. Save made it the next-start path. Quit required confirmation. Restart applied the path. |
| FL-10 | Account menu opened Account and API key. Show and Copy worked on the disposable key. An inline capture records the immediate-revocation warning. The operator confirmed Replace in the independent Wails run. The prior key returned HTTP 401, and the replacement returned HTTP 200 from `GET /v1/models`. |

LiteRT-LM 0.19.2 and llama.cpp b12359 installed in the temporary home.
The LiteRT-LM registry used a separate APFS device.
The imported Gemma file matched the source byte for byte.
The before and after manifests matched all 37 canonical entries, including
directories, for path, device, inode, links, size, mtime, and ctime.
The test used existing models and kept the canonical folder out of Choose and Save.
The run used no Hugging Face token or model download.

After Quit, the Wails processes and their runners exited. Vite stopped.
Ports 5173, 9379, 9482, and 9483 were free. The disposable APFS image detached.

### Bundle comparison

Use the built files under `web/dist`. The Svelte reference came from a
disposable snapshot of commit `8940eba`. Both builds used the same host.

| Bytes | Before | After |
| --- | ---: | ---: |
| JavaScript | 372,384 | 970,597 |
| CSS | 194,545 | 124,485 |
| Fonts | 196,100 | 196,100 |
| HTML | 564 | 563 |
| Total | 763,593 | 1,291,745 |

Vite reported a large-chunk warning for the 970.59 kB React JavaScript bundle.
Its Vite-reported gzip size was 314.30 kB, compared with 111.18 kB before.

### Commands

- `scripts/validate.sh` passed, including TypeScript, Wails vet and race tests, the production shell build, and architecture checks.
- `go test ./...` passed separately.
- `bun run typecheck` passed with the TypeScript 7 compiler.
- `bun run web:test` passed 245 tests across 25 files.
- `bun run web:e2e` passed all 81 embedded React cases on macOS Chromium. Five focused cases passed on kAI using Chromium 157 and Node 24.22.3.
- `scripts/desktop-lifecycle-e2e.sh` passed the single-process, listener, and clean shutdown checks.
- `scripts/runtime-backend-e2e.sh` passed its configured checks. Six real-runtime cases skipped because their prerequisites were absent from that invocation.
- `bash -n scripts/build-release.sh scripts/build-desktop.sh desktop.sh install.sh launch-g0litellama.sh` passed.
- `python3 scripts/check-openapi.py`, `bun run desktop:check`, and `git diff --check` passed.

### Source launcher review repair

Both launchers check the React marker before reusing cached web assets.
A disposable copy of the cutover source held the Svelte build from `8940eba`
and had no prebuilt release executable. Before the fix, both launchers served
the Svelte marker over HTTP. After the fix, each launcher rebuilt the assets
and served the React marker. The test ran Bash and PowerShell 7.7.0-rc.1 on
macOS with separate disposable account homes and loopback listeners.

The focused Go regression covers missing, stale, and current assets.
The prebuilt-launcher regression, Bash syntax, and PowerShell parser passed.
Setup removed its obsolete link metadata. The HTML wireframes now state the
cutover date and keep the design counts.

A fresh default release passed all 81 Chromium cases, including FL-01.
The earlier review log recorded one FL-01 timeout with no failing assertion.
The clean rerun used the existing timeout and test code.

### Independent acceptance

The reviewer accepted the code and packaging after the source launcher repair.
The independent final release built all six core targets and both Windows Wails targets.
The final embedded Chromium run passed 81 cases on macOS and five focused cases on kAI Linux.
The reviewer also passed 245 unit tests, TypeScript 7, repository validation, Go tests, OpenAPI, syntax, and whitespace checks.
The kAI checks used workflow fixtures. Both kAI services stayed active.
The operator confirmed native replacement on the disposable account.
The reviewer verified that the previous key returned HTTP 200 before confirmation and HTTP 401 afterward.
The replacement returned HTTP 200. The reviewer hid the key and retained only status codes.
The independent reviewer accepted WU-31 on November 20.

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
