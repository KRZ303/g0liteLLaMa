---
id: react-ui-runners
title: Build the Runners page and the New runner panel
status: accepted
agent: codex
work-unit: WU-26
depends-on:
  - react-ui-shell
verification:
  - scripts/validate.sh
  - go test ./...
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - bun run ui:test
  - bun run ui:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - scripts/runtime-backend-e2e.sh
  - git diff --check
---
# React UI runners

## Goal

The home page shows me what is serving and which runner answers each role.
I launch a runner from a panel that opens over the page I am on, and I never leave that page to fetch a model or a runtime.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): the decisions, the query keys, and the rules for every unit.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the screens Runners (`R-*`) and New runner panel (`N-*`).
- [docs/ui/current-ui.md](../../../docs/ui/current-ui.md): the views `dashboard`, `runners-table`, `runner-inspector`, `runner-close-dialog`, `launch-modal`, and `launch-recovery-dialog`.

## Requirements

- **R1.** WHEN I open `/`, THE SYSTEM SHALL show the API routes, the runner list, and the detail of the selected runner.
- **R2.** WHEN I pick a runner in a role cell, THE SYSTEM SHALL set that runner as the route of the role.
- **R3.** WHEN I press New runner on any page, THE SYSTEM SHALL open the New runner panel over that page.
- **R4.** WHEN the chosen model is not downloaded, THE panel SHALL offer the download in the model row.
- **R5.** WHEN the chosen runtime is not installed, THE panel SHALL offer the install in place.
- **R6.** WHEN I close the panel without a launch, THE SYSTEM SHALL keep the draft.
- **R7.** WHEN a launch completes with the route box set, THE SYSTEM SHALL route the role to the new runner.
- **R8.** WHEN I stop a runner that is the route of a role, THE SYSTEM SHALL ask first and name the role.

## Design

### Routes that this unit uses

All routes exist. `…` stands for `/g0litellama/v1`.

| Purpose | Route |
| --- | --- |
| Runners and routes | `GET …/state/runners` |
| Start, stop, restart | `POST …/runners/{id}/start`, `/stop`, `/restart` |
| Set as route | `POST …/runners/{id}/route` with the role |
| Edit | `PATCH …/runners/{id}` |
| Remove | `POST …/runners/{id}/close` |
| Launch data | `GET …/launch/discovery` |
| Plan | `POST …/launch/plans` |
| Launch | `POST …/launches` |
| Save and reset the default | `POST …/launch/profiles`, `POST …/launch/profiles/reset` |
| Busy port | `GET …/launch/recovery`, `POST …/launch/recovery/{confirmationId}` |
| Model list and download | `GET …/models`, `POST …/models/download` |
| Runtime list and install | `GET …/runtime-installs`, `POST …/runtime-installs/{key}/install` |
| Cancel a task | `POST …/tasks/{id}/cancel` |

### Before you build

Move the logic that sits in `Launch.svelte`, `Runners.svelte`, and `CommandCenter.svelte` into plain modules, with tests.
Keep `launch.ts` as the owner of selection, plan, and profile logic.
Add one function that maps a runner state to its primary action. Add one function that lists the runners of a role.

### Runners page

**API routes (`R-1`).**

- Show one cell for each role: Main, Embedding, Reranking. Use these three names everywhere (`W-07`).
- A cell with runners of the role shows a picker and the state of the routed runner.
- A pick sends the route request. The cell shows the progress and the result.
- Show Start in the cell when the routed runner is stopped.
- A cell without a runner shows "No runner" and Launch. Launch opens the panel with the role set.
- Show the sentence that states what a route does: the runner answers this role on `/v1`.

**Runner list (`R-2`, `R-3`).**

- One row for each runner: name, role, runtime, backend and device, state, health, and a routed mark.
- Sort by name. Carry over the sort of `runners-table.1`.
- Primary action by state: Stop for `running` and `starting`. Start for every other managed runner.
- An external runner has no primary action.
- Row menu: Restart, Edit, Set as route, Remove.
- Show an action error on the row and keep it until I act (`FB-3`).
- Show the progress of Start, Stop, and Restart on the row (`FB-2`).
- With no runner, show one sentence and the New runner button.

**Runner detail (`R-4`, `R-5`).**

- Show the detail beside the list when a runner is selected.
- Keep the selected runner in the address as `?runner=<id>`.
- Buttons: Start or Stop by state, Restart, Edit, Remove. Disable an action that the state does not allow.
- Carry over the note for an external runner.
- Tabs: Overview, Configuration, Logs, and Capabilities when the runner reports them.
- Overview: carry over the rows of the Overview tab of `runner-inspector`.
- Configuration: carry over the read view and the seven fields of the Edit form.
- The Edit form stays open until the server accepts it (`FB-5`). After a save, state that Restart applies the change.
- Logs: show the lines of this runner from the shared log buffer. Add Level, a text filter, and Pause.
- Selecting a runner changes no filter of the Activity panel (`ST-1`).

**Words and confirmations.**

- Use Remove for `runner-close-dialog` and every control that leads to it (`W-03`).
- Use Set as route for `dashboard.5` and `runner-inspector.4` (`W-04`).
- Ask before Remove (`CF-1`).
- Ask before Stop when the runner is the route of a role. Name the role (`CF-2`).
- Stop on a runner without a route asks nothing (`CF-3`).

### New runner panel

**Opening (`N-6`, `ST-2`, `ST-3`).**

- Mount the panel in the frame, so that every page can open it.
- Open it through one store function that takes an optional role, runtime, and model.
- `/launch` redirects to `/` and opens the panel.
- Keep the draft in a zustand store. It ends on Launch or Discard.
- A discovery update keeps every field that I changed.

**Model (`N-1`, `N-2`).**

- Role select, then the models of that role.
- Show each model with its runtime and state.
- A model that is not downloaded has Download. Show the task progress on its row. Keep the panel open.

**Runtime and backend (`N-3`).**

- Runtime select. I can change it. A change keeps the role and clears a model of another runtime.
- A runtime that is not installed shows Install. Install the candidate that the API marks `recommended`.
- Prefill the backend from the saved default.
- Without a saved default, use the backend of the candidate that the API marks `recommended`, when discovery reports it as ready.
- Otherwise use the first backend that discovery reports as ready.
- Carry over the variant, device, offload, and port controls of `launch-modal`.
- Carry over the Advanced options with their filter and every option kind.
- Save as default saves the profile. Reset default removes it.

**Review (`N-4`, `N-5`).**

- Request the plan when the selection is complete. Wait 300 milliseconds after a typed change.
- Show the command with Copy, the warnings, and the blockers.
- Request a new plan when the plan expires.
- A busy port shows two buttons inside Review: Free the port, and Use another port.
- Show the route box. Set it when the role has no route.
- Launch sends the plan. Show the task progress and Cancel in the panel.
- On success: close the panel, show a toast, clear the draft, and select the runner when the page is Runners.
- On success with the route box set: send the route request when the role does not point to the new runner.
- On failure: keep the panel open and show the reason.

**Do not carry over.**

- The hidden stepper, the "Measured estimates" block, and the banner that cannot show.
- The `restarting` state.
- A control for `customArgs`. Send an empty list.

### Palette

Add New runner, one entity for each runner, and Start, Stop, and Restart for the selected runner.
A runner entity opens `/` with that runner selected.
The palette actions use the same confirmations as the page.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run. Run one real launch on macOS.

| Case | Required observation |
| --- | --- |
| Home | `/` shows the API routes, the list, and no hardware or runtime tile (`R-6`, `R-7`). |
| Set a route | A pick in a role cell sends one route request. The cell and the list show the new route (`R-1`). |
| Empty role | A role without a runner shows "No runner" and Launch. Launch opens the panel with that role. |
| One primary action | A running runner shows Stop. A stopped runner shows Start. An external runner shows neither (`R-3`). |
| Row error | A failed Start shows its reason on the row. The reason stays until I act (`FB-3`). |
| Stop a routed runner | Stop asks and names the role. Stop on an unrouted runner asks nothing (`CF-2`, `CF-3`). |
| Remove | Every control for this action reads Remove. The dialog asks first (`W-03`, `CF-1`). |
| Detail | A selected runner shows the detail beside the list. A reload keeps the selection (`R-4`). |
| Edit | A failed save keeps the form open with my values. A good save states that Restart applies it (`FB-5`). |
| Runner logs | The Logs tab shows only this runner. Level, text, and Pause work (`R-5`). |
| Selection is local | Selecting a runner leaves the filters of the Activity panel unchanged (`ST-1`). |
| Panel over a page | New runner from the palette on `/chat` opens the panel. The address stays `/chat` (`N-6`). |
| Draft | I close the panel and open it again. My choices are there. Discard clears them (`ST-2`). |
| Discovery update | A discovery event keeps the fields that I changed (`ST-3`). |
| Download in place | A model that is not downloaded downloads from its row. The panel stays open (`N-2`, `FL-03`). |
| Install in place | A runtime that is not installed installs from the panel (`N-3`, `FL-03`). |
| Prefilled backend | With a saved default, the backend is set when the panel opens (`N-3`). |
| Busy port | A plan with a busy port shows both buttons. Escape closes the panel (`N-4`). |
| Route box | With no route for the role, the box is set. After the launch, the role points to the new runner (`N-5`). |
| Launch flow | `FL-02` works as written, on one page. |
| Feedback | A Restart shows progress on the row and ends in a toast (`FL-08`). |
| Real launch | On macOS, one real runner launches from the panel and answers a request on `/v1`. |

## Implementation tasks

- [x] Move component logic into plain modules, with tests.
- [x] Build the API routes, the runner list, and the runner detail.
- [x] Build the New runner panel and its draft store.
- [x] Add the palette entries.
- [x] Add the Playwright cases for the React UI.
- [x] Update `g0litellama_ui_analysis_report.md` and `docs/desktop-debugging.md`.
- [x] Verify the changed screens in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec.
- [x] Obtain independent acceptance, archive the spec, and push the accepted unit.

## Out of scope

- A control to register an external runner.
- Fields of a runner that the Edit form does not have today.
- The hardware and runtime tiles. WU-28 builds them in Library.
- A change to the Go server, an API route, or `API.md`.
- A change to the Svelte UI.

## Commit and push authority

I authorized this on November 19:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I accepted the target layout and the React rebuild on November 19.
Claude owns the UI plan and wrote this spec from the accepted layout.
The `?runner=` address parameter and the plan delay are Claude's choices as the owner of the plan. Treat them as decided.

## Acceptance evidence

Chromium ran the five Runners cases against the embedded React release on
macOS arm64. The browser viewport was 1920×1080 at 1× scale.

| Cases | Observation |
| --- | --- |
| Home, set a route, empty role, primary action, Remove, detail, Edit | The release core accepted live and stopped route selections. One route request changed the live route. The picker kept a stopped selection while the live runner served. Reload kept detail. A conflicting Edit preserved values and showed an error. Saving and confirmed Remove reached the core. |
| Row error, Stop, feedback | An asynchronous Start failure stayed on its row. Stop named Main when routed and acted immediately elsewhere. Restart showed progress and a success toast. |
| Runner logs, local selection, palette | WebSocket fixtures showed only the selected runner's logs. Level, text, and Pause worked. The Activity filters stayed the same. The palette opened a loaded runner and used the same Stop confirmation. |
| Panel over Chat, draft, discovery, download, install, prefilled backend | The panel kept `/chat`, the typed draft, and active task IDs across disclosure and discovery updates. Both task controls retained 42% progress and Cancel when reopened. Discard cleared the draft. The saved backend prefilled on open. |
| Busy port, route box, launch flow | The plan and Copy worked. A stale recovery ID required a new plan and a second explicit Free the port click. Use another port was available. Launch showed progress and Cancel, then selected and routed the new runner. |
| Real launch | The Wails panel launched the read-only Qwen3.5 0.8B GGUF model with llama.cpp b12359 on Metal. The real runner became healthy and served Main. An authenticated `/v1/chat/completions` request returned HTTP 200 with nonempty content. |

The [native receipt](../../../docs/desktop-acceptance.md#november-19-wu-26-react-runners)
records the inline captures and display, work area, viewport, and scale.
WebKit reload retained the selected runner and Logs tab. The Mac locked
after the native launch captures. The browser checks covered the later
task-retention and port-confirmation repairs. Native Windows and Linux
were not run for this unit. The managed runtime, Wails, and Vite listeners
exited after verification.

Clearing the route box skips the explicit route request. The core can still
auto-route the first ready runner when a role has no existing route.
The separate Vite-origin `/v1` request failed because the response carried
multiple CORS origins. The loopback HTTP client verified the same route.

## Verification results

- `scripts/validate.sh`, `go test ./...`, and `bun run typecheck` passed.
- `bun run web:test` passed 101 tests. `bun run web:e2e` passed 76 cases.
- `bun run ui:test` passed 85 tests. `bun run ui:e2e` passed 31 cases.
- `scripts/desktop-lifecycle-e2e.sh` confirmed one core and a clean shutdown.
- `scripts/runtime-backend-e2e.sh` passed 39 tests. Six physical opt-in tests skipped.
- `git diff --check` passed.

The first full React runs left test runner definitions in the shared core.
A later Setup check saw two open steps instead of three. The real-core case
now removes its four fixtures before the worker proceeds. The focused
shared-worker regression passed six cases. The full suite then passed.

## Review round 1

CHANGES_REQUESTED. Task progress vanished when the drawer unmounted.
The palette offered actions while another runner's route update held the role.
An expired port confirmation offered the same rejected ID again.

The repairs retain active resource tasks, suppress conflicting palette
actions, and refresh expired or pruned confirmation IDs. A fresh click is
required before releasing the port.

## Review round 2

ACCEPTED. The independent reviewer verified the three repairs and the
fixture cleanup. Typecheck, lint, both unit suites, and whitespace passed
in the recheck. The final embedded React suite passed all 31 cases. The
native macOS launch and authenticated HTTP response satisfy the real runner
case. The drain used separate implementers and an independent reviewer in
this chat.
