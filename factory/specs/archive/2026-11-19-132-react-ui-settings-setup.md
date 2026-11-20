---
id: react-ui-settings-setup
title: Build Settings and a Setup page that does its own steps
status: accepted
agent: codex
work-unit: WU-30
depends-on:
  - react-ui-library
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
# React UI settings and setup

## Goal

My account, my folders, the appearance, and the maintenance actions are in Settings.
On a first start, Setup installs what fits my machine, launches the first runner, and sends me to Chat, all on one page.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): the decisions, the query keys, and the rules for every unit.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the screens Settings (`S-*`) and Setup (`SU-*`).
- [docs/ui/current-ui.md](../../../docs/ui/current-ui.md): the views `account-section`, `resources-storage`, `system-page`, `system-recovery`, `system-reset`, and `setup-page`.
- The archived specs of WU-22 and WU-23: the folders, the landing rule, and the recommended set.

## Requirements

- **R1.** WHEN I open a Settings address, THE SYSTEM SHALL show that section.
- **R2.** WHEN I press Replace on the API key, THE SYSTEM SHALL ask first and state that the current key stops working.
- **R3.** WHEN I press Choose on a folder, THE SYSTEM SHALL fill the field and save nothing.
- **R4.** WHEN I press Install recommended in Setup, THE SYSTEM SHALL install each missing item on that page.
- **R5.** WHEN I press Launch in Setup, THE SYSTEM SHALL launch the recommended runner on that page.
- **R6.** WHEN every setup step is done, THE SYSTEM SHALL remove Setup from the rail.

## Design

### Routes that this unit uses

All routes exist. `…` stands for `/g0litellama/v1`.

| Purpose | Route |
| --- | --- |
| Account | `GET …/account`, `POST …/account/logout`, `PATCH …/account/password` |
| API key | `GET …/account/api-key`, `POST …/account/api-key` |
| Folders | `GET …/host-configuration`, `PATCH …/host-configuration` |
| Folder picker, quit | `POST …/desktop/native/select-directory`, `POST …/desktop/native/quit` |
| Stale processes | `GET …/launch/recovery`, `POST …/launch/recovery/{confirmationId}` |
| Factory Reset | `POST …/maintenance/reset` with `confirm` |
| Hardware, persistence | `GET …/hardware`, `GET …/status` |
| Setup data | `GET …/runtime-installs`, `GET …/models`, `GET …/state/runners`, `GET …/launch/discovery` |
| Setup actions | `POST …/runtime-installs/{key}/install`, `POST …/models/download`, `POST …/launch/plans`, `POST …/launches` |

### Before you build

Move the logic of `Account.svelte`, `Storage.svelte`, `Recommended.svelte`, and `Setup.svelte` into plain modules, with tests.
Keep `setupSteps` in `setup.ts` as the one rule for the state of the steps.

### Settings

**Section list (`S-1`).**
Five sections, each with its address: Account and API key, Storage, Appearance, Maintenance, About this machine.
`/settings` opens the first. The account menu of the top bar opens it too.

**Account and API key (`S-2`).** Carry over `account-section`.

- Show the username and the API address with Copy.
- Change password: keep both fields when the request fails (`FB-5`).
- In a browser, a password change ends the session. State that on the sign-in page.
- Show, Copy, and Hide for the API key.
- Replace asks first. The dialog states that the current key stops working at once (`CF-1`).
- Show Sign out in the browser.

**Storage (`S-3`).** Carry over `resources-storage` and the five folders of WU-22.

- For each folder: the current value, the value for the next start, the source, and an active environment override.
- Choose opens the folder picker and fills the field. It saves nothing (`W-08`).
- Save sends the change. State that it applies at the next start.
- Show Choose only in the desktop app.
- Desktop: show Quit and the sentence "Start the app again to apply." Quit asks first (`CF-1`).
- Browser: show the sentence "Restart the core to apply."
- Keep the sentences of WU-22 for a change of the application home.
- No route starts the app again. Do not label a control Restart.

**Appearance (`S-4`).**
Theme: System, Dark, Light. Accent: Bone, Iris, Peony. Use the storage keys that WU-24 kept.

**Maintenance (`S-4`).** Carry over the Maintenance region of `system-page` and both dialogs.

- List the stale runner processes with Recover. Add a Check again button.
- Factory Reset asks for the typed text `RESET APP STATE`. Close the dialog after success and show a toast.
- State before the reset which runners are running.
- A link opens `/setup`.

**About this machine (`S-4`).**

- The full hardware inventory of `system-page`.
- The derived paths: database, runtimes, and probe results.
- The persistence state from the `status` query.
- The API does not report the app version. Do not show one.

**Not in Settings (`S-5`).** Backend readiness and probes are in Library since WU-28.

### Setup

**Rail and landing (`SU-4`, `SU-5`, `D-2`).**

- Show Setup in the rail while a step of `setupSteps` is open. Show the count of open steps.
- Keep the landing rule of WU-22: at `/`, open `/setup` while a step is open.
- `/setup` stays reachable when every step is done. It then shows the steps as done.

**Folders line (`SU-1`).**
State in one line where the app stores its data. Change folders opens `/settings/storage`.

**Checks.** Carry over the checks of WU-22 and the `uv` state of WU-23.

**Step 1, Install (`SU-2`).** Carry over the recommended set of WU-23.

- List each recommended runtime and each default model with its size and state.
- Install recommended starts one task for each missing item.
- Show the progress, the failure reason, and a retry on each item.
- Do not start an install for a candidate that has an unavailable reason. Show the reason on its row.

**Step 2, Launch the first runner (`SU-3`).**

- Enable the step when one default model of the role Main is present and its runtime is installed.
- State the choice: the model, the runtime, and the backend.
- Choose the first default model of the role Main that is present.
- Choose the backend as the New runner panel does.
- Launch requests a plan with an automatic port and sends it. Show the task progress on the step.
- Change opens the New runner panel with the same choice.
- A failure shows on the step and keeps Launch available.

**Step 3, First message.** Open Chat is enabled when a runner is usable.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run. Run one real first start on macOS.

| Case | Required observation |
| --- | --- |
| Addresses | Each of the five Settings addresses opens its section after a reload (`S-1`). |
| Account menu | The account menu opens Account and API key. |
| Replace asks | Replace shows the dialog. Cancel keeps the key (`S-2`). |
| Password failure | A wrong current password keeps both fields (`FB-5`). |
| Choose | In the Wails app, Choose fills the field. No request is sent until Save (`S-3`, `W-08`). |
| Quit asks | Quit shows the dialog. No control reads Restart (`S-3`). |
| Browser storage text | In a browser, Storage shows "Restart the core to apply." and no Choose. |
| Theme | A theme and an accent change apply at once and survive a reload. |
| Factory Reset | The dialog needs the typed text. After success it closes and a toast appears. |
| About | About shows the hardware, the paths, and the persistence state. It shows no version. |
| Setup in the rail | A fresh home shows Setup with the count 3. With all steps done, the rail has no Setup (`SU-4`). |
| Install in place | Install recommended starts one task for each missing item. The address stays `/setup` (`SU-2`). |
| Unavailable candidate | A fixture with an unavailable LiteRT-LM candidate starts no install for it and shows the reason. |
| Launch in place | Launch starts the recommended runner. The address stays `/setup`. The runner becomes the Main route (`SU-3`). |
| Change | Change opens the New runner panel with the same choice. |
| First start | `FL-01` works as written in the Wails app on macOS, with a real runtime and a real model. |
| Folder flow | `FL-09` works as written. |
| Key flow | `FL-10` works as written. |

## Implementation tasks

- [x] Move the logic into plain modules, with tests.
- [x] Build the five Settings sections.
- [x] Build Setup with its three steps.
- [x] Add the Playwright cases for the React UI.
- [x] Update `g0litellama_ui_analysis_report.md` and `docs/desktop-debugging.md`.
- [x] Verify the changed screens in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec.

## Implementation evidence

The native run used the React Vite build in Wails on macOS arm64.
The display measured 2560×1440 with a 2479×1410 usable area.
The WebKit viewport measured 1279×820 at 2× scale.
Chromium used the embedded React release on macOS at 1920×1080.
Windows and Linux were outside this execution scope.

| Case | Observation |
| --- | --- |
| Addresses | Embedded Chromium reopened all five Settings sections at their addresses after reload. |
| Account menu | Wails and Chromium opened Account and API key from the account menu. |
| Replace asks | Wails showed the immediate-revocation warning with the key hidden. Chromium canceled without a POST and kept the key. |
| Password failure | The core rejected the current password in Chromium. Both inputs remained. A successful change opened Sign in with the reason. |
| Choose | In Wails, Choose filled the field. WebKit counted zero host configuration PATCH requests before Save and one after Save. |
| Quit asks | Wails showed the Quit confirmation after Save. Cancel had focus. The only exit control read Quit. |
| Browser storage text | Chromium showed “Restart the core to apply.” The picker and Quit were absent. The typed path saved separately. |
| Theme | Wails applied Light and Iris. Chromium applied Light and Peony immediately and kept both selections on reload. |
| Factory Reset | Wails listed the running Main runner and showed the disabled confirmation with an empty field. Chromium typed the exact phrase and observed the dialog close and the success toast appear. |
| About | Wails and Chromium exposed hardware, database and runtime paths, probe results path, and persistence. The page omitted an app version. |
| Setup in the rail | A new Wails home showed three open checks. After the native launch, Setup left the rail. The completed page remained reachable. |
| Install in place | Wails completed the two missing runtime installs at `/setup`. Chromium sent one install and two downloads in its fixture, showed progress, and retried only the item that failed. |
| Unavailable candidate | Chromium displayed the LiteRT-LM reason and sent no install for that candidate. |
| Launch in place | Wails displayed launch progress at `/setup`. The core reported `LR-M-1` running and healthy as the Main route. Chromium kept Launch available after a failed request. |
| Change | Wails and Chromium opened New runner with the same model, runtime, backend, and automatic port. |
| First start | The final Wails run created a fresh account, installed both pinned runtimes, and imported real Gemma 4 E2B into an empty registry. Open Chat selected the running Main route and returned the real final reply `ready`. |
| Folder flow | Independent Wails review chose a disposable model clone, saved it, confirmed Quit, and reopened with the clone current. |
| Key flow | Chromium showed, copied, canceled replacement, and confirmed replacement on a disposable account. The previous key received HTTP 401 without a browser cookie. The replacement authenticated. |

The existing files under Nextcloud supplied every default model.
The official runtime tasks installed LiteRT-LM 0.19.2, llama.cpp b12359, and managed uv 0.13.9.
The shell launched LiteRT-LM on CPU with an automatic port.
The final registry import matched the canonical model byte-for-byte on a separate filesystem.

The first import verification temporarily raised the source inode link count and changed its ctime.
LiteRT-LM 0.19.2 hard-links an import on the same filesystem.
Removing the disposable registry link restored the count to one. The ctime reflects this cleanup.
The initial off-volume comparison matched regular-file metadata and omitted directory ctimes.
An earlier Save to the canonical folder ran the write/remove probe. Its directory ctime effect was unmeasured.
The independent review used a model clone for Save and compared all 37 canonical entries, including directories.
Its before and after manifests matched for paths, devices, inodes, link counts, mtimes, ctimes, and sizes.
No model download or Hugging Face token was used for the native run.

Native observations used disposable state and runtime caches.
Port checks found no remaining listener on 5173, 9379, or 9482 after Quit and Vite shutdown.
The disk image was detached. Inline captures stay in the task chat.
[Native receipt](../../../docs/desktop-acceptance.md#november-20-wu-30-react-settings-and-setup)

### Verification

- `scripts/validate.sh` passed, including Wails vet, race tests, and the production shell build.
- `go test ./...` passed independently after validation.
- `bun run typecheck` passed with zero Svelte errors or warnings.
- `bun run web:test` passed 125 tests. `bun run web:e2e` passed 76.
- `bun run ui:test` passed 130 tests. `bun run ui:e2e` passed 80.
- `scripts/desktop-lifecycle-e2e.sh` passed on macOS arm64.
- `git diff --check` passed.

### Review repair

- React Setup keeps the final rail check open while the first launch runs or after it fails. Svelte keeps its original rule.
- The persisted task and runner identify an in-flight or failed launch after reload. The failed launch allows retry.
- Storage preserves a newer edit while an earlier save refreshes. Setup Checks shows unavailable reasons for all candidates.
- The focused Settings and foundation Chromium suite passed 22 tests against the embedded release.
- Native Wails captured an in-flight launch at `/setup` with one open check and Open Chat disabled. The healthy CPU runner returned `ready`.
- Native Storage saved a separate disposable folder. Confirmed Quit and restart applied it.
- The off-volume registry copy matched the source. The complete 37-entry manifest matched after cleanup, including canonical directory ctimes.
- [Native repair receipt](../../../docs/desktop-acceptance.md#wu-30-repair-recheck)

### Cold restart repair

- A registered runner can keep Setup complete after a stop or restore without a completed launch task.
- The embedded Chromium test supplies an empty task projection for restored created and stopped runners.
- Native Wails relaunched into Runners with the runner created, health unknown, and Setup absent from the rail.
- Maintenance opened Setup with Launch and Open Chat disabled. Both states were captured inline.
- The disposable image detached after shutdown. The complete canonical manifest of 37 entries matched.
- [Native cold restart receipt](../../../docs/desktop-acceptance.md#wu-30-cold-restart-recheck)

### Deviations

Runtime inventory provides no package size, and model sizes may be absent until the catalog knows them.
Setup shows “Size not reported” for those rows.
Availability and first-start import use the existing planner, supervisor, and Wails boot setting.

## Independent acceptance

The same reviewer accepted the final candidate on November 20 after three repair rounds.
The initial review passed all nine prescribed checks, with 76 Svelte and 79 React Chromium cases.
The intermediate candidates passed 80 React Chromium cases after the pending launch, failed retry, folder draft, and cold restart repairs.
The final compatibility repair preserves completed Setup for an explicit external runner. Open Chat still requires a usable managed Main runner.

- The final independent run passed all eight Settings and Setup Chromium cases and three additional foundation and Runners cases.
- The reviewer passed 13 focused unit tests, `bun run typecheck`, and `git diff --check` on the final candidate.
- The final implementation run passed the full 81-case React Chromium suite and 132 React unit tests.
- The exact release registered the external runner through the core. It opened Runners and left Setup out of the rail.

Native macOS evidence covers the real first reply, the complete folder flow, and a cold restart after a successful launch.
The Wails viewport measured 1279×820 at 2× scale on a 2560×1440 logical display with a 2479×1410 work area.
The reviewer verified copy and key revocation through the embedded browser flow with a disposable account.
Windows and Linux did not run for this unit. The Wails, runner, Vite, and mounted image were removed.

## Out of scope

- A route that starts the app again.
- A route that reports the app version.
- Server-side settings.
- A change to the Go server, an API route, or `API.md`.
- A change to the Svelte UI, except the move of logic into a plain module.

## Commit and push authority

I authorized this on November 19:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I accepted the target layout and the React rebuild on November 19.
Claude owns the UI plan and wrote this spec from the accepted layout.
The layout first said "Restart now". The app has no route that starts it again, so the control is Quit.
The rule for the first runner in step 2 is Claude's choice as the owner of the plan. Treat it as decided.
