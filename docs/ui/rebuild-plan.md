# UI Rebuild Plan

WU-31 completed the React UI rebuild on November 20, 2026.
[Target layout](target-layout.md) defines the shipped UI. This plan records the decisions and work order.

## Documents

| Document | Use |
| --- | --- |
| [target-layout.md](target-layout.md) | The target structure, wording, and behaviour. Every item has an identifier. This file is the reference. |
| [target-layout.html](target-layout.html) | The original November 19 wireframes. The current layout documents later changes. |
| [current-ui.md](current-ui.md) | The Svelte UI that the rebuild replaces: every view and control, the findings, and the backend surface. |
| This plan | The decisions, the structure during the rebuild, the query keys, the units, and the rules. |
| The specs | One unit each. A spec cites the identifiers of the two documents above. |

## Why

- The target layout moves all 40 sections of the current UI. Most Svelte components change in any case.
- The removed Svelte checker required TypeScript 6. The shipped UI uses TypeScript 7.
- The Svelte UI imported two of 114 primitive files. Its look came from 4,142 lines of CSS.
- The target layout needs sheets, toasts, menus, tabs, dialogs, and a command palette.

## Decisions

I accepted the layout and this stack on November 19. Claude owns the plan and the specs.

| Topic | Decision |
| --- | --- |
| Framework | React with the React Compiler. Do not add manual memoisation. |
| Language | TypeScript 7 only in the React UI. |
| Build | Vite with the React plugin. Tailwind 4 stays. |
| Components | shadcn/ui, themed with the current tokens. |
| Desktop window | Use the shared React header for window controls. Wails handles native window actions. |
| Scrollbars | Style the native thumb. Reveal it while its own pane scrolls and hide it after scrolling stops. |
| Data that the server owns | TanStack Query. An event invalidates the query keys that it changes. |
| State that the browser owns across pages | zustand. Examples: the New runner draft, tool inputs, the Activity panel state. |
| Navigation state | The address, through `react-router`. Each page, tab, and settings section has one. |
| All other state | Component state. |
| Look | Unchanged. Carry the colours, both themes, the three accents, the fonts, the radii, and the panel style. |
| Layout, words, behaviour | [target-layout.md](target-layout.md). |

WU-24 settles three points and records them in its spec:

- whether `react-router` can serve every row of the Addresses table
- the primitive base that shadcn/ui installs
- how the build reports a component that the React Compiler skips

If a result differs from what a later spec names, update that spec before you activate it.

## Shipped Structure

- The React UI and its tests live in `web/`.
- Vite writes to `web/dist`. The release Go core and the Wails shell embed the same output.
- The React UI uses TypeScript 7 across the app, scripts, and tests.
- WU-31 removed the Svelte UI and brought the framework-free modules below into the single React source tree.

Framework-free modules shared across the UI:

- `web/src/lib/api/client.ts`, `sse.ts`, `stream.ts`, `websocket.ts`
- `web/src/lib/session.ts`, `native.ts`, `workspace.ts`
- `web/src/features/chat/chat.ts`
- `web/src/features/launch/launch.ts`
- `web/src/features/resources/resources.ts`
- `web/src/features/benchmarks/benchmarks.ts`
- `web/src/features/embeddings/embeddings.ts`
- `web/src/features/system/system.ts`
- `web/src/features/setup/setup.ts`

TanStack Query owns resource refresh and cache invalidation.

## Queries And Events

`…` stands for `/g0litellama/v1`.
One module in the React UI holds this table. No component invalidates a key by itself.

| Query key | Route | Refetch when |
| --- | --- | --- |
| `account` | `GET …/account` | Sign-in, sign-out, a password change |
| `health` | `GET …/health` | A reconnect |
| `status` | `GET …/status` | An event `runner:*` or `runners:*`. An event `projection:refresh` with `runtime`. A finished launch task. A WebSocket status frame sets the data directly. |
| `runners` | `GET …/state/runners` | An event `runner:*` or `runners:*`. An event `projection:refresh` with `runners`. A finished launch task. |
| `tasks` | `GET …/state`, field `tasks` | An event `task:*` without a task identifier |
| `tasks`, one task | `GET …/tasks/{id}` | An event `task:*` with a task identifier. Write the result into the `tasks` data. |
| `models` | `GET …/models` | An event `projection:refresh` with `models`. A finished model task. |
| `runtime-installs` | `GET …/runtime-installs` | A finished runtime task |
| `readiness` | `GET …/backend-readiness` | An event `backend:override`. A finished probe task. A finished runtime task. |
| `discovery` | `GET …/launch/discovery` | An event `backend:override` or `wizard:state`. A finished probe, runtime, or model task. |
| `recovery` | `GET …/launch/recovery` | A finished launch task. A recover request. |
| `hardware` | `GET …/hardware` | Never after the first load |
| `host-configuration` | `GET …/host-configuration` | A save by this client |
| `chat-sessions` | `GET …/chat/sessions` | An event `chat:*` that this client did not cause |
| `benchmark` | `GET …/benchmarks`, `GET …/benchmarks/{id}` | A finished benchmark task |

After an own request, the module can refetch the key that the request changed, before the event arrives.
It does that for `runners` and `status` after a runner action, for `discovery` after a launch profile save, and for `tasks` after a task cancel.
Keep every shared cached key for the life of the page. Set `gcTime: Infinity`.
Scope the file definition preview to the active runner's Configuration tab.
Obtain the session-scoped revision with an explicit unlock POST.
Send DELETE on Cancel. Keep the draft if Cancel fails.
Clear the draft after successful Cancel or Save.
After Save, refresh the runner projection. On conflict, allow an explicit reread.
Trusted browser bootstrap uses the account response code and retains explicit sign-out.

- Settings events, legacy tab events, and proxy events refetch nothing.
- An event of an unknown type refetches every key.
- A task is finished when its state is `completed`, `failed`, or `cancelled`. Take the task kinds from `internal/store/task.go`.
- Start the event stream up to 200 revisions before the startup snapshot. Show those events in Activity without refetching queries.
- Omit individual replayed frames beyond the browser's 8 MiB event limit. Continue replaying later frames.
- On reconnect, use the last received revision or the authoritative revision returned by stream recovery.
- After a gap in the event stream, refetch every key.
- Keep the latest 2,000 WebSocket log lines in Activity. While paused, hold up to 2,000 pending lines separately.
- Refresh the bar preview at most four times per second.
- Show output opens Logs and selects the exact runtime candidate or backend source.

## Units

| Order | Work unit / spec ID | Builds | Layout items | Depends on |
| --- | --- | --- | --- | --- |
| 1 | WU-24 / `react-ui-foundation` | Toolchain, theme, build switch, gates, frame, addresses | `F-1`, `F-3`, `F-4`, Addresses, `D-6` | WU-23 |
| 2 | WU-25 / `react-ui-shell` | Toasts, Activity panel, command palette, feedback and confirmation parts | `F-2`, `F-5`, `F-6`, `F-7`, `FB-*`, `CF-4`, `M-01` to `M-11` | WU-24 |
| 3 | WU-26 / `react-ui-runners` | Runners page and New runner panel | `R-*`, `N-*`, `M-12` to `M-20`, `FL-02`, `FL-03`, `FL-07`, `FL-08`, `D-1`, `D-3` | WU-25 |
| 4 | WU-27 / `react-ui-chat` | Chat | `C-*`, `M-21` to `M-23`, `FL-05` | WU-26 |
| 5 | WU-28 / `react-ui-library` | Library: Models and Runtimes | `LR-*`, `LM-*`, `M-12`, `M-13`, `M-30`, `M-32`, `M-33`, `M-37`, `M-38`, `FL-04`, `D-5` | WU-26 |
| 6 | WU-29 / `react-ui-tools` | Tools: Embeddings, Rerank, Benchmark | `T-*`, `M-24` to `M-26`, `FL-06`, `D-4` | WU-26 |
| 7 | WU-30 / `react-ui-settings-setup` | Settings and Setup | `S-*`, `SU-*`, `M-27` to `M-29`, `M-31`, `M-34` to `M-36`, `M-39`, `M-40`, `FL-01`, `FL-09`, `FL-10`, `D-2` | WU-28 |
| 8 | WU-31 / `react-ui-cutover` | React becomes the only UI. Svelte and TypeScript 6 are deleted. | All | WU-27, WU-29, WU-30 |

WU-24 to WU-27 are accepted and archived. Claude reviewed them on November 19 and added two units.
They run before WU-28 and WU-29.

| Order | Work unit / spec ID | Builds | Layout items | Depends on |
| --- | --- | --- | --- | --- |
| 4a | WU-32 / `react-ui-corrections` | The corrections from the review of WU-24 to WU-27, and one proxy correction | `R-8`, `N-5`, `N-6`, `C-1`, `C-2`, `CF-4`, `FB-1`, `FB-3` | WU-27 |
| 4b | WU-33 / `react-ui-styling` | shadcn primitives and Tailwind utilities in place of feature CSS | None. The look stays. | WU-32 |

The specs have the filenames 126 to 135. WU-28 and WU-29 depend on WU-33.
Run WU-28 before WU-29. Run one unit at a time.
Claude reviewed WU-32 and WU-33 on November 20 and found no blocker. WU-28 carries the small corrections from that review.

WU-28 to WU-31 are accepted and archived. I tested the release on Windows x64 on November 20 and found five defects.
Claude reviewed the four units the same day and found no blocker. Two units follow the rebuild.

| Order | Work unit / spec ID | Builds | Layout items | Depends on |
| --- | --- | --- | --- | --- |
| 9 | WU-34 / `windows-and-review-corrections` | No window for a process, the LiteRT-LM check on Windows, the stop wait, the checksum warning, the look of the New runner panel, and the review findings | `PR-1`, `PR-2`, `LK-1` to `LK-5`, `FB-6` to `FB-8`, `N-7`, `N-8`, `LM-6`, `T-5`, `SU-6`, `F-10` | WU-31 |
| 10 | WU-35 / `output-panel` | The Activity bar, and the output of helper processes in the Logs tab | `F-2`, `F-8`, `F-9`, `FB-4` | WU-34 |

The specs have the filenames 136 and 137.
Both units can change the API. Each change goes into `API.md` and the OpenAPI file in the same commit.
No unit of the rebuild ran on Windows. Each defect of my Windows test was in the core before the rebuild, or in a look that no unit captured.

## UI Rules

- State each acceptance case against a layout identifier.
- Apply `W-*` and `ST-*` to every control that the unit builds.
- Use the shared parts of WU-25 for every toast, task progress, inline error, and confirmation.
- Send every new request that changes data through the mutation helper of WU-25.
- Call the cache functions of the query client in `web/src/queries.ts` only.
- Use the shadcn primitive when shadcn/ui provides the control. Add it with the `shadcn` command.
- Colour a primitive through the tokens of `theme.css`. Use no system colour.
- Use `native-select` only inside a form that the user submits, or for a filter that sends no request.
- Style with Tailwind utilities. Add a CSS rule to `theme.css` only when no utility expresses it, with the reason in a comment. Add no CSS file.
- Put each decision of a page into a plain function with a unit test. A Playwright case does not replace that test.
- Keep the look. Compare each rebuilt screen with the Svelte screen that it replaces.
- Run Playwright against the embedded release UI.
- Verify each changed screen in Wails development mode on macOS.
- Update `g0litellama_ui_analysis_report.md` with actual capture provenance.
- Add no route and change no API in a rebuild unit. Record a missing backend capability in "Follow-Ups" below.
- Capture each new panel and page at 1920×1080 in both themes. Compare its radius, its borders, and its fields with a page card (`LK-1` to `LK-5`).
- A unit that changes how the core starts a process, reads command output, or handles a path covers the Windows path with a unit test. A native Windows observation is not required for acceptance.
- Use disposable application data for every check.
- Follow "Limits For Checks" below.

## Limits For Checks

These limits hold for every check and every real run of a unit.

- Use the kAI LXC for Linux checks. Record each service that you stop there. Restart it and confirm that it runs.
- For a real run on this Mac, install the runtimes and the managed `uv` into disposable folders.
- For a real run, set the disposable app's model folder to the user-designated model directory. Read it only.
- Do not add, change, or delete a file in that directory. Do not start a model download or delete while that directory is selected.
- Do not download a model for a real run. Do not use the Hugging Face token.
- LiteRT-LM hard-links an imported model when the registry is on the same filesystem. That changes the link count of the source file. For an import check, use a copy of the model in a disposable folder.
- Do not save the selected model directory in Settings, Storage. Save writes a probe file. Use a copy.
- If a real run needs a model that is not in that folder, cover that part with a fixture and record it in the spec.
- Do not use or change `~/.g0liteLLaMa`, `~/.litert-lm`, or the `uv` caches.
- Do not access or start a VM.
- Never print, log, or commit a password, a hash, an API key, or a token.

## Deviations

The code can make a spec item impossible without an API change.
Then build the nearest behaviour that needs no API change.
Record it in the spec under "Deviations" with the reason, and change `target-layout.md` to match.
Add the missing capability to "Follow-Ups".
`target-layout.html` can lag behind. List each change that it lacks under "Follow-Ups".

## Risks

| Risk | Control |
| --- | --- |
| Behaviour that took several units to get right is lost | Reuse the plain modules and their tests. Move component logic into them first. WU-31 checks every control of `current-ui.md`. |
| A build embeds stale frontend assets | Run the default release build and check the React marker in Chromium. |
| The React Compiler skips components without a signal | WU-24 makes the build report each skipped component. |
| The look changes by accident | WU-24 ports the tokens once. Later units add no colour, font, or radius. |

## Follow-Ups

These need a change to the core. No rebuild unit makes them.

- A route that starts the app again, so that Storage can offer a restart.
- A route that reports the app version, for About this machine.
- Download sizes for recommended runtime packages and catalog models whose sizes are unknown.
- A way to sign out of a Wails companion session and return to an account gate.
- A probe for llama.cpp backends and for the NPU.
- The backend target in a managed probe task, so Library can restore row progress after a full reload.
- A recommended LiteRT-LM candidate that is unavailable on the host. The core still marks it. WU-30 guards it in the UI.
- Image and audio in Chat, external runners, and a benchmark history.
- Removal of unused routes, WebSocket messages, action types, and state fields. `current-ui.md` lists them.
- The size of `chat:update-session` events, which carry the whole message list.
- A guard against a send from a second tab or window into one chat session.
- A chat session that stays `busy` on the server after a sign-out or a closed tab during a reply.
- The diagnostic text of a runner. The core replaces a text that holds an address with `[REDACTED]`. A text without the address would serve the user.
- The implicit runner of an older setup. The core creates it on every start. WU-32 hides it in the UI while it does not answer.

The HTML wireframes still show Sign out without the browser condition in `F-4` and Settings.
They also lack the November 19 changes to `R-8`, `N-5`, `N-6`, `C-1`, `C-2`, and `CF-4`, and the November 20 changes to `N-5` and `C-1`.
They lack every item of WU-34 and WU-35: `F-8` to `F-10`, `N-7`, `N-8`, `LM-6`, `T-5`, `SU-6`, `FB-6` to `FB-8`, `LK-1` to `LK-5`, `PR-1`, and `PR-2`.

## Not In This Plan

- A new visual style.
