---
id: react-ui-library
title: Build Library with Models and Runtimes
status: accepted
agent: codex
work-unit: WU-28
depends-on:
  - react-ui-runners
  - react-ui-styling
verification:
  - scripts/validate.sh
  - go test ./...
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - bun run ui:test
  - bun run ui:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - git diff --check
---
# React UI library

## Goal

One place shows me what is installed.
A runtime card tells me whether the runtime is installed and which of its backends work.
The model list has one state and one action for each model.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): the decisions, the query keys, and the rules for every unit.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the screens Library, Runtimes (`LR-*`) and Library, Models (`LM-*`).
- [docs/ui/current-ui.md](../../../docs/ui/current-ui.md): the views `resources-page`, `resources-runtime-delete`, `resources-model-delete`, and the readiness and probe regions of `system-page`.

This unit also carries small corrections from Claude's review of WU-32 and WU-33. See "Carried corrections" below.

## Requirements

- **R1.** WHEN I open `/library/runtimes`, THE SYSTEM SHALL show one card for each runtime with its candidates and its backends.
- **R2.** WHEN I press Probe on a backend row, THE SYSTEM SHALL probe that backend and show the result on the row.
- **R3.** WHEN I choose an Override entry, THE SYSTEM SHALL apply it and show the effective state on the row.
- **R4.** WHEN I open `/library/models`, THE SYSTEM SHALL show each model with one state and one action.
- **R5.** WHEN I press Download recommended, THE SYSTEM SHALL download each default model that is missing.
- **R6.** WHEN I delete a model that a runner uses, THE SYSTEM SHALL name that runner in the confirmation.

## Design

### Routes that this unit uses

All routes exist. `…` stands for `/g0litellama/v1`.

| Purpose | Route |
| --- | --- |
| Runtime candidates and the `uv` state | `GET …/runtime-installs` |
| Install or update, select, remove | `POST …/runtime-installs/{key}/install`, `POST …/runtime-installs/{key}/select`, `DELETE …/runtime-installs/{key}` |
| Backend readiness | `GET …/backend-readiness` |
| Probe | `POST …/backend-probes` with one `managed` entry |
| Override | `PATCH …/backend-overrides` with `runtime`, `backend`, `action`, `revision` |
| Hardware | `GET …/hardware` |
| Models and the default set | `GET …/models` |
| Download, delete | `POST …/models/download`, `POST …/models/delete` |
| Runners, for "used by" | `GET …/state/runners` |
| Cancel a task | `POST …/tasks/{id}/cancel` |

### Before you build

Move the logic of `Resources.svelte` and of the readiness part of `System.svelte` into `resources.ts` and `system.ts`, with tests.
Remove the second `HostConfiguration` and `RuntimeCandidate` types from `system.ts`. Use the types of `resources.ts`.

### Frame of the page

- Two tabs: Models and Runtimes. Each has its address. `/library` opens Models.
- Show the count of missing default models on the Models tab and the count of installed runtimes on the Runtimes tab.
- Do not build the three summary cards (`M-30`).
- Do not build a Storage section. WU-30 builds it in Settings (`M-31`).

### Runtimes

**Hardware line (`LR-1`).**
Show the CPU, the core count, the accelerators, and the NPU in one line. Reuse `hardwareSummary` from `setup.ts`.
Details opens `/settings/about`.

**Runtime card (`LR-2`, `LR-4`).**

- One card for each runtime: llama.cpp and LiteRT-LM.
- List each candidate for this host in the card: label, platform, state, and the recommended mark.
- States: Installed, Not installed, and Unavailable with the reason.
- Actions by state: Install, Update, Remove. Show Select when more than one candidate of the runtime is installed.
- Show the task progress and Cancel on the candidate (`FB-2`).
- A candidate with a missing prerequisite states what to do about it.
- Show the `uv` state of WU-23 on the LiteRT-LM card.
- Ask before Remove. Carry over the text of `resources-runtime-delete` (`CF-1`).

**Backend rows (`LR-2`, `LR-3`).**

- List the readiness records of the runtime inside its card.
- Each row shows the backend, the effective state, the detected state, and the probe result in words.
- Show the reason, the sources, and the diagnostic messages in an expandable part of the row.
- Show Probe only on a backend that the core can probe. Today that is LiteRT-LM CPU and GPU.
- Probe sends one `managed` entry for that backend and shows the task progress on the row.
- Do not send `markFailed`. Do not build "Run and mark failed".
- Override is a menu with three entries. Each entry has one line that states its effect.

| Entry | `action` | Line under the entry |
| --- | --- | --- |
| Use detected state | `clear` | The app decides from what it detects and probes. |
| Force on | `enable` | Offer this backend in New runner even if detection or a probe says no. |
| Force off | `disable` | Hide this backend from New runner. |

- Mark a row that has an override.
- Use the state words of the status list in `current-ui.md`. Show each state as a word and a colour.

### Models

**Recommended set (`LM-1`).**

- Take the default set from `defaultSetupModelIDs`.
- Show the count of missing models and Download recommended.
- The button starts one download for each default model that is not present. It skips a present model.
- Hide the row when no default model is missing.
- Do not build the checkboxes, Select defaults, Select required, or Download selected.

**Filters.** Carry over Find, Role, Runtime, and State.

**Model row (`LM-2`, `LM-3`).**

- Show the name, the role, the runtime, and the size.
- States: Downloaded, Downloading with percent, Not downloaded, and Failed with the reason.
- One action by state: Download, Cancel, Retry, Delete.
- Show the runners whose model is this model.
- Ask before Delete. Name the runners that use the model (`CF-1`).
- Remove the note of a finished task after ten seconds.

**Download source (`LM-4`).**

- Show a collapsed row. The default is Hugging Face.
- Carry over the Nextcloud share URL field and Clear source.
- Keep the URL in memory only. Do not store it.
- A failed download of a gated model shows the server reason and names `HF_TOKEN`.

### Carried corrections

Claude reviewed WU-32 and WU-33 on November 20, after their acceptance. The review found no blocker.
Each item names the file and the line at commit `2a3a25b`.
Make these corrections first, in their own commit. They touch shared parts that the Library pages use.
`N-5` and `C-1` in the target layout changed with this section.

**K1. A second preset blocks the default model.** `ui/src/new-runner-draft.ts:83-92`, `:183`.
`launchContextPatch` stores an empty model as a choice. `resolveLaunchDraft` then selects no default model.
I press Launch in the Embedding cell, close the panel, and press Launch in the Main cell. No Main model is selected.

- Store no model choice when the model of the draft does not fit the new role or runtime.
- Change the unit test at `ui/src/new-runner-draft.test.ts:109`. It asserts the empty model.

**K2. Route line and the hidden runner (`N-5`).** `ui/src/new-runner-draft.ts:122-128`.
After a core start, the implicit runner holds the Main route until its health checks fail.
The cell reads "No runner", and the panel shows a checkbox in place of the sentence.

- In `launchRouteChoice`, treat a route that a hidden runner holds as no route. Use `visibleRunners`.

**K3. "Choose runner" (`C-1`).** `ui/src/Chat.tsx:218`, `:281-285`.
A Main session can select "Choose runner". The session then takes the Main route runner again.

- Make the entry a disabled placeholder for every session.

**K4. Compiler gate.** `ui/vite.config.ts:50`.
The gate fails the build on `CompileError` and `CompileSkip`. The compiler also reports `PipelineError`, and the build passes.

- Fail the build on `PipelineError` too. Add a case to `ui/src/compiler.test.ts`.

**K5. Unsaved reply without unit tests.** `ui/src/chat-store.ts:101-108`, `:158-162`, `:380-409`.
WU-32 required a unit test for each decision in this file. These have none:
the choice between the local and the server transcript (`renderedSession`), the fields of a combined edit (`editFields`), and the steps of `markUnsaved` and `retrySave`.

- Move each decision into `ui/src/chat-decisions.ts`, with unit tests. Change no behaviour.

**K6. Chat feedback.** `ui/src/chat-store.ts:457-467`, `ui/src/feedback.tsx:79-117`, `ui/src/Chat.tsx:358`.

- Remove the toast of a failed progress save when a later save of that session succeeds.
- After a confirmed Clear, move the focus to the Message field.
- After a confirmed Close, move the focus to the Message field of the next session, or to New chat when no session stays.

**K7. Checked controls.** `ui/src/components/ui/checkbox.tsx:12`, `ui/src/components/ui/radio-group.tsx:20`, `:29`.
Both fill with the system colours `AccentColor` and `AccentColorText`. The colour then follows the operating system, not the theme.

- Use the tokens `primary` and `primary-foreground`, as the shadcn source does.
- This changes the look: a checked control is white in the dark theme. Record one capture in each theme.

**K8. Find in page.** `ui/src/NewRunner.tsx:111`, `ui/src/Chat.tsx:72`, `ui/src/theme.css:344-347`.
A closed `details` opened on a find match. The Collapsible does not.

- Set `hiddenUntilFound` on both panels.
- Delete the `[hidden]` rule of `theme.css`. The Tailwind base has the same rule with the `until-found` exception. Confirm that first.

**K9. Styling leftovers.**

- Put the `input:focus` rule (`ui/src/theme.css:336-342`) into `@layer base`. Then remove the `!` marks that it forced (`ui/src/ChatGeneration.tsx:39`, `ui/src/Chat.tsx:51`, `:80-81`). The focus look stays.
- Make one component for the section heading. Four places repeat its utilities (`ui/src/Runners.tsx:220`, `:231`, `ui/src/Frame.tsx:333`, `ui/src/RunnerDetail.tsx:167`). Use it in Library.
- Remove the class `app-shell` (`ui/src/Frame.tsx:279`). No rule defines it.
- Delete the `[data-hue]` rules (`ui/src/theme.css:270-284`) unless a Library card uses them.

Accepted as built, with no change: the red label of a field with a save error, and the native select for the log filters in Activity and in the runner detail.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run. Record one observation for each row.

| Case | Required observation |
| --- | --- |
| Addresses | `/library` opens Models. Both tabs survive a reload. |
| Hardware line | The Runtimes tab shows the hardware in one line. Details opens `/settings/about` (`LR-1`). |
| One card per runtime | A Linux fixture with three llama.cpp candidates shows them in one card (`LR-2`). |
| Install | Install shows progress on the candidate and ends in a toast. The state becomes Installed (`LR-4`). |
| Unavailable | An unavailable candidate shows its reason and no Install. |
| Readiness in the card | Each readiness record of a runtime shows as a row in that runtime's card (`LR-2`, `D-5`). |
| Probe | Probe shows only on LiteRT-LM CPU and GPU. One press sends one `managed` entry (`LR-3`). |
| Override | Each menu entry sends its `action`. The row shows the new effective state and an override mark. |
| No old controls | The page has no "Enable with warning" and no "Run and mark failed" (`LR-3`). |
| Recommended set | With two default models missing, the button starts two downloads. A present model is not downloaded again (`LM-1`). |
| One action per model | Each state shows exactly one action (`LM-2`). |
| Used by | A model of a running runner names that runner. Delete names it in the dialog (`LM-3`). |
| Gated failure | A gated-model fixture shows the server reason and `HF_TOKEN` (`LM-4`). |
| Backend flow | `FL-04` works as written. |
| Second preset | With a present default Main model: Launch in the Embedding cell, close, Launch in the Main cell. The default Main model is selected (`K1`). |
| Hidden route | A fixture gives the Main route to an implicit runner that is not healthy. The panel shows the sentence and no checkbox (`K2`, `N-5`). |
| Placeholder | "Choose runner" is disabled in a Main session. Selecting a runner sends one PATCH (`K3`, `C-1`). |
| Compiler gate | A unit case reports a `PipelineError` and the gate records a failure (`K4`). |
| Chat decisions | Each decision named in `K5` has unit tests in `ui/src/chat-decisions.ts`. |
| Progress toast | A failed progress save shows the toast. The next successful save removes it (`K6`). |
| Focus | After Clear, the Message field has the focus. After Close of the last session, New chat has it (`K6`). |
| Checked controls | A checked checkbox and a checked radio use the `primary` token in dark and in light. One capture for each theme (`K7`). |
| Find in page | In Chromium, a find match inside closed Advanced options opens the panel (`K8`). |
| Styling leftovers | The four headings use one component. A search of `ui/src` finds no `app-shell`. The focus look of an input matches WU-33 in one capture pair (`K9`). |

## Implementation tasks

- [x] Make the carried corrections K1 to K9, in their own commit.
- [x] Move the logic into `resources.ts` and `system.ts`, with tests.
- [x] Build the Runtimes tab.
- [x] Build the Models tab.
- [x] Add the Playwright cases for the React UI.
- [x] Update `g0litellama_ui_analysis_report.md` and `docs/desktop-debugging.md`.
- [x] Verify the changed screens in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec, one row for each case.

## Library evidence

The four `ui/e2e/library.spec.ts` cases ran in Chromium at 1920×1080 and
1× scale against the embedded macOS arm64 release core. Linux candidate and
task evidence came from fixtures. On macOS, Computer Use also captured Models,
the download source, Runtimes, backend evidence, and Override in Wails development mode.
The detached WebKit inspector measured 1279×820 content pixels at 2× scale.
The 2560×1440 logical display had a 2479×1410 work area. The inspector showed
no application errors after authenticated reload. Native Windows and Linux
were outside this run. The native core used a disposable home and empty model
and runtime folders. Chromium covered install, probe, download, and delete actions with fixtures.

| Case | Observation |
| --- | --- |
| Addresses | Chromium redirected `/library` to Models. Models and Runtimes each stayed selected after reload. Wails also reloaded Models and reconnected. |
| Hardware line | Chromium displayed the fixture processor, 12 logical cores, GPU, Vulkan, and NPU in one line. Details opened `/settings/about` in Chromium and Wails. |
| One card per runtime | Chromium showed three Linux llama.cpp candidates in one region and LiteRT-LM in its own region. |
| Install | Linux CUDA showed 42% and Cancel. The task completion showed a toast and changed the candidate to Installed with Update. |
| Unavailable | The LiteRT-LM fixture displayed `Requires glibc 2.27 or later.` Its candidate had no Install button. |
| Readiness in the card | Chromium showed each fixture backend in its runtime region. The GPU evidence showed the reason, source, and diagnostic. Wails showed the live LiteRT-LM CPU reason and source. |
| Probe | Chromium found Probe on LiteRT-LM CPU and GPU only. GPU submitted one managed entry and showed 42% before the available result. |
| Override | Chromium sent disable, enable, and clear with successive revisions. Wails changed the disposable CPU backend to Blocked and restored Unknown with the mark cleared. |
| No old controls | Chromium found neither Enable with warning nor Run and mark failed. |
| Recommended set | Chromium submitted two Hugging Face downloads for two missing defaults. The present default was skipped. The row disappeared once both completed. |
| One action per model | Chromium observed Download, Cancel, Retry, or Delete on the corresponding row. The completed task note disappeared after ten seconds. |
| Used by | The present model row and its confirmation named the running fixture runner. The mutation submitted only that model ID with the confirmation. |
| Gated failure | The failed fixture preserved the server reason and showed `HF_TOKEN`. The Nextcloud URL applied to the next request and cleared on reload. |
| Backend flow | The GPU probe completed in Library. Chromium then selected GPU in New runner from Runners. |

The probe task record uses a shared `backendProbes` path. Library tracks the
backend for a probe started in the open workspace. After a full reload,
Activity shows any ongoing task and the backend row shows current readiness.

### Verification commands

| Command | Result |
| --- | --- |
| `scripts/validate.sh` | Passed on macOS arm64. |
| `go test ./...` | Passed on macOS arm64. |
| `bun run typecheck` | Passed. Svelte reported zero warnings. |
| `bun run web:test` | 119 passed. |
| `bun run web:e2e` | 76 passed, including four cases against the embedded Svelte release. |
| `bun run ui:test` | 114 passed. |
| `bun run ui:e2e` | 68 passed in the final serial run against the embedded React release. An earlier run timed out in the Offline fixture. |
| `scripts/desktop-lifecycle-e2e.sh` | Passed. The Wails process held one listener and released it on exit. |
| `git diff --check` | Passed. |

The React release used `G0LITELLAMA_UI=next bash scripts/build-release.sh` with a
disposable output directory. Playwright used that release through
`G0LITELLAMA_E2E_RELEASE_DIR`. The Svelte Resources and System reference captures
used Chromium with the existing Vite fixtures.

### Review repair verification

The shared unit tests cover the request set for Download recommended. They
cover missing and failed defaults, pending requests, accepted tasks, active
tasks, and present models. They also cover candidate status and Select
availability within each runtime.

- `bun run web:test` passed 121 tests, including both new tests.
- `bun run ui:test` passed 114 tests.
- `bun run typecheck` passed with zero Svelte warnings.
- `bun run ui:e2e library.spec.ts` passed all four cases against a fresh embedded React release.
- `git diff --check` passed.

## Evidence for the carried corrections

Chromium ran against the embedded macOS arm64 core at 1920×1080 and 1× scale.
Native checks used a disposable macOS arm64 Wails development shell. The
WebKit viewport measured 1279×820 at 2× scale on a 2560×1440 display with a
2479×1410 work area. Linux and Windows did not run for the carried corrections.

| Case | Observation |
| --- | --- |
| Second preset (`K1`) | `runners.spec.ts` opened Embedding, closed the panel, then opened Main. Main selected the fixture default. |
| Hidden route (`K2`) | The same case assigned the Main route to a degraded implicit runner. Review showed the automatic-route sentence without a route checkbox. |
| Placeholder (`K3`) | `chat.spec.ts` found Choose runner disabled. Selecting the other runner wrote one PATCH. |
| Compiler gate (`K4`) | `compiler.test.ts` sent a `PipelineError` event to the gate. Vite rejected the build with the test diagnostic. |
| Chat decisions (`K5`) | `chat-store.test.ts` covered the decisions in `chat-decisions.ts` for transcript precedence, combined edit fields, invalidation of a marked reply, and retry. |
| Progress toast (`K6`) | `chat.spec.ts` observed one toast after five failed progress writes. The next successful write removed it before the final reply. |
| Focus (`K6`) | Chromium observed Message focus after Clear and after Close with a session remaining. Closing the only visible fixture session focused New chat. |
| Checked controls (`K7`) | Chromium checked both tokens and captured both themes. Computer Use captured both checked controls in both themes inline in Wails. |
| Find in page (`K8`) | Chromium matched text in the closed Advanced options panel through a text fragment. The match expanded the panel and made the input visible. |
| Styling leftovers (`K9`) | The four headings use `SectionHeading`. `rg -n app-shell ui/src` found no match. The Chromium focus capture pair had zero changed pixels. |

## Independent acceptance

The independent review requested direct unit tests for recommended download selection and runtime candidate status and Select eligibility.
The same reviewer accepted both repairs on November 20. The carried corrections are in `3c81cf3`.
An independent comparison matched the previous behavior across 192 model states and 36 runtime candidate groups.

- `scripts/validate.sh`, `go test ./...`, `bun run typecheck`, and `scripts/desktop-lifecycle-e2e.sh` passed during review.
- The independent embedded Chromium runs passed 76 Svelte and 68 React cases.
- After the repair, `bun run web:test` passed 121 tests and `bun run ui:test` passed 114.
- After the repair, `bun run typecheck` and `git diff --check 7843795` passed.
- A fresh embedded React release passed all four Library cases with `bun run ui:e2e library.spec.ts`.

The reviewer confirmed both tabs, authenticated reload, and a live LiteRT-LM CPU override and reset in macOS arm64 Wails development mode.
The WebKit viewport measured 1279×820 at 2× scale. The logical display measured 2560×1440, with a 2479×1410 work area.
The reviewer confirmed the carried control and focus changes in Wails and matched the Chromium focus captures byte for byte.
Browser fixtures covered transfers and probe inference. This review used macOS for execution. Linux and Windows did not run.
The reviewer removed the disposable app and builds. Ports 5173, 9379, and 4173 were free.

## Out of scope

- A probe for a llama.cpp backend or for the NPU.
- A model import from a local file.
- A delete of several models in one action.
- The Storage section. WU-30 builds it in Settings.
- A change to the Go server, an API route, or `API.md`.
- A change to the Svelte UI, except the move of logic into a plain module.
- A change to Runners, the New runner panel, or Chat beyond the carried corrections.

## Commit and push authority

I authorized this on November 19:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I accepted the target layout and the React rebuild on November 19.
Claude owns the UI plan and wrote this spec from the accepted layout.
The three lines under the Override entries are Claude's wording as the owner of the plan. Treat them as decided.
I asked Claude on November 20 to review WU-32 and WU-33 and to add the fixes to this spec.
The carried corrections are Claude's choices as the owner of the plan. Treat them as decided, except the item that says "Confirm that first".
