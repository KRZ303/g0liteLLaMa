---
id: windows-and-review-corrections
title: Correct the Windows defects and the findings of the review of WU-28 to WU-31
status: accepted
agent: codex
work-unit: WU-34
depends-on:
  - react-ui-cutover
verification:
  - scripts/validate.sh
  - go build ./...
  - go vet ./...
  - GOOS=windows GOARCH=amd64 go build ./...
  - GOOS=windows GOARCH=amd64 go vet ./...
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - scripts/runtime-backend-e2e.sh
  - git diff --check
---
# Windows and review corrections

## Goal

The app works on Windows as it works on macOS.
No window flashes while the app runs. LiteRT-LM installs. A stopped runner reports that it stopped.
A model that the publisher replaced stays usable, with a warning.
The New runner panel looks like the rest of the app.

I tested the release on Windows x64 on November 20. I built and installed with the PowerShell scripts.
I downloaded llama.cpp and a Qwen model and had a chat. I found five defects.
Claude traced each defect to the code and reviewed WU-28 to WU-31 the same day.
The review found no blocker. This spec holds each finding that needs a change.
Each item names the file and the line at commit `fe99f98`.

Read these documents before you start:

- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the items marked WU-34 changed with this spec.
- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): "UI Rules" and "Limits For Checks".
- [API.md](../../../API.md): the model entry and the runner snapshot.

## Requirements

- **R1.** WHEN the app starts a process, THE SYSTEM SHALL open no window for it (`PR-1`).
- **R2.** WHEN LiteRT-LM is installed correctly on Windows, THE SYSTEM SHALL report it as installed.
- **R3.** WHEN I stop or remove a runner, THE SYSTEM SHALL report the result after the process has ended (`PR-2`).
- **R4.** WHEN the checksum of a complete model file differs from the pinned value, THE SYSTEM SHALL keep the file, mark it Unverified, and let a runner use it (`LM-6`, `N-7`).
- **R5.** WHEN a model download ends before the last byte, THE SYSTEM SHALL report a failure and SHALL keep no model file.
- **R6.** WHEN the New runner panel is open, THE panel SHALL follow `LK-1` to `LK-5`.
- **R7.** WHEN a task fails, THE control that started it SHALL show the reason (`FB-3`, `FB-7`).
- **R8.** WHEN a Main runner has passed one health check, THE Setup step "Launch the first runner" SHALL stay done (`SU-6`).
- **R9.** WHEN the task of a tool no longer exists, THE tool SHALL return to its idle state.

## Design

`…` stands for `/g0litellama/v1`.
This unit changes two response bodies: the model entry (`B1`) and the runner snapshot (`D2`).
Update `API.md` and `docs/openapi/g0litellama.openapi.json` in the same commit as each change.

### A. Processes on Windows

**A1. Windows without a console (`R1`).**
The desktop app has no console. Windows then opens a console window for each console program that the app starts.
No call site sets the flag that prevents this.

- Add one function to `internal/platform` that creates a command from a context, a program, and its arguments. On Windows it adds `CREATE_NO_WINDOW` to `SysProcAttr.CreationFlags`. On other systems it adds nothing.
- Use `CREATE_NO_WINDOW`. Do not use `DETACHED_PROCESS`: a child of a detached process opens its own window.
- Do not set `HideWindow`. That field can hide the first window of a program with a window.
- Create every command of the core with this function. The call sites are:
  - `internal/hardware/hardware.go:238`
  - `internal/launchrecovery/strategy.go:255`
  - `internal/runtimeinstaller/installer.go:1383` and `:1393`
  - `internal/runtimeinstaller/uv.go:169`
  - `internal/launch/discovery.go:523`
  - `internal/litert/litert.go:288`, `:324`, `:357`, `:432`, and `:500`
  - `internal/supervisor/command.go:88`, `:232`, and `:248`
  - `internal/backendprobe/probe.go:454`
- The runner process needs the flag too. Keep `CREATE_NEW_PROCESS_GROUP` in `internal/supervisor/process_windows.go:20`.
- Leave `internal/appboot/desktop.go:172` as it is. It starts the desktop app, which must show its window.
- Add a check to `scripts/validate.sh`. It fails when a Go file that is not a test calls `exec.Command` or `exec.CommandContext` outside `internal/platform`. Name `internal/appboot/desktop.go`, `cmd/g0litellama-desktop-fixture`, and `e2e/` as the exceptions.
- Add a Windows unit test that reads the flag from a created command.

**A2. Hardware scan on every request.** `internal/server/server.go:293`, `:305`, and `internal/server/runtime_installer.go:26`.
Each of these requests runs the full scan. On Windows that is up to seven processes: three `powershell.exe`, `nvidia-smi`, `nvcc`, `vulkaninfo`, and `rocminfo`.
The launch planner already keeps one result (`internal/launch/planner.go:679-696`).

- Scan the hardware one time for each core run. Keep the result in the server.
- Let concurrent first requests share one scan.
- Do not keep a scan whose context ended before the scan was complete. Scan again on the next request.
- No control of the UI promises a new scan. A new device needs a restart of the app.
- Add a unit test: three requests cause one scan.

**A3. LiteRT-LM check on Windows (`R2`).** `internal/runtimeinstaller/installer.go:612-625`.
The check joins the expected versions with `\n` and compares the whole output. Python on Windows prints `\r\n`.
The check fails for a correct install, so the runtime shows "Runtime is not installed".

- Compare the output line by line after `strings.Fields`, or normalize the line ends first.
- Add a unit test with `\r\n` output and `goos` set to `windows`.
- Two parsers of command output were not read for this defect: `internal/launchrecovery/strategy.go:162` and `internal/platform/application_root.go:441`. Read both. Fix a parser that fails on `\r\n`.

**A4. A failed check runs again on every request.** `internal/runtimeinstaller/installer.go:646-666`.
`validateInstalledLiteRT` keeps a result only when the check passes.
A runtime that fails the check starts two processes for each runtime list and each launch plan.

- Keep the failed result with the same fingerprint as the passed result.
- Run the check again when the fingerprint changes, and after Install, Select, and Remove.
- Add a unit test: two list calls on a failing runtime cause one check.

**A5. Stop reports a failure (`R3`).** `internal/supervisor/process.go:16` and `:97-131`, `internal/supervisor/process_windows.go:64-66`.
On Windows the core ends the job of the runner and waits one second.
Then it returns "runner process did not exit after kill", and the UI shows "could not stop".
The process ends a moment later. This cause is read from the code. It is not reproduced.

- Wait up to ten seconds for the exit on Windows before you return an error.
- A second text is possible: "runner … is restarting" (`internal/supervisor/supervisor.go:786`). That is a different cause, and this item does not cover it.
- Set `WaitDelay` on the runner command to two seconds. A child that holds the output pipes then cannot block the wait.
- The request stays open while the wait runs. The row then shows the pending text of the action, "Stopping…" or "Removing…" (`PR-2`).
- Add a unit test with a process that ends after three seconds. Stop returns no error.

### B. Model checksum

**B1. A mismatch is a warning (`R4`, `R5`).** `internal/catalog/catalog.go:551-590` and `:615-720`.
Today a mismatch after a download deletes the file. A mismatch of an existing file sets the state `error`.
Launch accepts a model in the state `present` only (`internal/launch/discovery.go:128`, `:454`, `:607`).
I decided on November 20 that a mismatch warns and does not block.

- After a download with a mismatch: keep the file under its target name. Set the state `present`.
- For an existing file with a mismatch: set the state `present`.
- Treat a companion file in the same way (`internal/catalog/catalog.go:77-85`, `:568-580`, `:603-613`). A mismatch of a companion gives the entry `verification: mismatch`.
- Add two fields to the model entry:
  - `verification`: `verified` or `mismatch`. Omit it for a model that is not present.
  - `actualSha256`: the digest of the file. Send it only with `mismatch`.
- Keep `sha256` as the pinned value.
- Keep the failure for a download that ends early. The HTTP client reports a body that is shorter than `Content-Length`. Add a test for that case: no file under the target name, state `error`.
- Keep the failure for a file that cannot be read.
- Write one line to the core log for each mismatch: the model ID, the pinned digest, the actual digest.
- Document both fields in `API.md` and in the OpenAPI file. State the security effect in one sentence: the app does not prove the origin of an Unverified file.
- `API.md:1041-1043` says that a mismatched digest returns a structured error. Replace that text. `API.md:1039` says that an omitted revision resolves `main`. Keep it for entries that a later catalog change adds without a revision.
- `docs/desktop-acceptance.md:435` asks to preserve the checksum check before model use. It is a dated record. Leave it. The roadmap row "Model checksums delay native startup" records the new decision.

**B2. Do not hash a mismatched file on every refresh.** `internal/catalog/catalog.go:556-561` and `:782-810`.
The cache of verified files holds a passed result only. A file with a mismatch is hashed again on each catalog refresh. For a 2.6 GB file that is a full read each time.

- Keep the actual digest of a mismatched file with its size and modification time.
- Add a unit test: two refreshes hash a mismatched file one time.

**B3. Pin each model to a revision.** `internal/catalog/catalog.go:186-320` and `:841-845`.
Eight of eleven entries have no `Revision`. Their URL uses `main`, so a new upload by the publisher breaks the pin.
That happened to `gemma4-gguf`: the publisher replaced `gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf`.
The file on `main` has the digest `e531007218dfab990486a5de7676a6932d6ea8dea233d1f698d7c21cf8a16889` and 2,620,370,976 bytes. Claude read both from the public file list on November 20.

- Give every entry a `Revision`: a commit of its repository that holds the file with the pinned digest. Companion files use the revision of their entry.
- Read the commit and the digest from the public Hugging Face API. Use no token. Download no model.
- For `gemma4-gguf`, keep the pinned digest `cd4526…`. Pin the commit `2ea637031baa8dc847d64b5dbb7011fd6a445849` of July 9. Claude read from the public commit list that this commit holds the file with the pinned digest, and that the commit of July 17 replaced it. Confirm both first.
- Do not adopt the file of July 17 in this unit. No run has loaded it, and the limits forbid a model download. The file in my model folder has the pinned digest.
- Update the digest in `docs/runtime-physical-20261107.md:45` only if that document describes current state. Leave a dated record unchanged.
- Add a unit test: every catalog entry has a revision of 40 hexadecimal characters.

**B4. The UI of an Unverified model.**

- Library, Models: the row shows the state Downloaded and the badge Unverified. Under the name it states: "This file differs from the pinned checksum. The publisher can have replaced it." The actions are Download again and Delete.
- New runner panel: the row shows the mark Unverified. The user can select the model.
- Review: the plan shows one warning for an Unverified model. It does not block Launch.
- Setup: an Unverified model counts as installed.
- Put the decision into `web/src/features/resources/resources.ts` with a unit test.

### C. New runner panel and shared look

Claude captured the panel in headless Chromium on macOS at 1920×1080 in both themes.
The captures show each item below. They are not Wails or Windows evidence.

**C1. Floating panel (`LK-1`, `N-8`).** `web/src/components/ui/sheet.tsx:56`.
The panel is a slab from the top to the bottom of the window, with radius 0. Every page card has radius 20px.
In the light theme the panel is translucent, and the text of the page shows through the fields.

- Inset the panel from the top, right, and bottom edges by the gap of the frame.
- Give it the radius and the border of a page card.
- Raise the opacity of its background until no page text is readable behind it. Use a token of `theme.css`.
- Make the line under the heading as light as a card border.
- Apply the change in `sheet.tsx`, so that each sheet of the app gets it.

**C2. Field borders (`LK-2`).** `web/src/theme.css:58`.
`--color-input` maps to a background colour. The class `border-input` therefore draws a border in the colour of the field.
Selects and text fields show no border. In the light theme the Port field is invisible.

- Map `--color-input` to a border token that is visible on a card in both themes.
- Check each field of the app after the change: New runner, Library filters, Tools, Settings, Setup, Chat, sign-in.
- A disabled field keeps its border.

**C3. One radius for controls (`LK-3`).**
A select has radius 20px on a height of 32px. A button has 12px. Measure the text field and the text area before you change them.

- Use `--radius-control` for buttons, selects, text fields, and text areas.
- Use `--radius-surface` for cards, panels, and dialogs.
- Change the primitives in `web/src/components/ui`. Do not change each use.

**C4. Rows and collapsed parts (`LK-4`, `LK-5`).**

- Model rows in the panel: use the card border. Use the strong border for the selected row.
- Advanced options (`web/src/NewRunner.tsx:111`): use the chevron row of Download source in `web/src/LibraryModels.tsx`. Remove the triangle.
- Metric guide (`web/src/BenchmarkTool.tsx:150`): use `components/ui/collapsible.tsx` in place of the native `<details>`.
- A closed panel takes no space. Today the closed panels at `web/src/NewRunner.tsx:111` and `web/src/Chat.tsx:73` keep their margin.

**C5. Download row in the panel (`N-2`).**
While a model downloads, the row shows the name on three lines, a disabled Download, the progress, and Cancel in one line.

- Keep the name and the state on the first line.
- Show the progress and Cancel on a second line of the row. Hide Download.

**C6. Port field.**
With the automatic port on, the field is empty and has no border.

- Show the field disabled with the text "Automatic".
- Place the checkbox "Choose an available port automatically" directly under the Port field.

**C7. Number formats (`FB-8`).**

- `web/src/feedback.tsx:214`: show the percent as a whole number. My screenshot shows "9.00124521147192%".
- `web/src/RerankTool.tsx:77`: show a score with three decimals.
- `web/src/EmbeddingsTool.tsx:86`: use `formatBytes`.
- `web/src/Settings.tsx:141`: show no "?" for an unknown core count. Omit the item.
- Add a browser fixture with a fractional percent.

**C8. Error text (`FB-6`).** `web/src/feedback.tsx:35-38`, `web/src/LibraryFeedback.tsx:11`.
`feedbackError(error, fallback)` shows the fallback only when the error has no text.
The user then reads "Failed to fetch" and never the sentence of the app.

- Show the sentence of the app first. Show the text of the server after it.
- Clamp the server text to three lines, with Show more.
- Apply this in `InlineError`, so that each error of the app gets it.
- The LiteRT-LM error of my screenshot then reads: "LiteRT-LM did not pass its check." and the detail below.

**C9. Focus outline of the Message field.** `web/src/ChatGeneration.tsx:39`.
The class sets the outline style to `none`. A reviewer reports that the field had a solid 1px outline before WU-28. This is not confirmed.

- Focus the field in a browser first. If no outline shows, restore the solid outline.
- Extend the browser case at `web/e2e/chat.spec.ts:493` to check the style.

**C10. System colours.** `web/src/components/ui/native-select.tsx:41` and `:54` use `Canvas` and `CanvasText`. Use tokens of `theme.css`.

### D. Review findings

**D1. Benchmark stays "running" (`R9`).** `web/src/BenchmarkTool.tsx:31-34`.
The task ID in the Tools store wins over the answer of the server. When that task is gone, `active` stays true.
A Factory Reset after a benchmark causes it: the tab shows Cancel and "Starting…" until a reload.

- When the task request answers 404, clear the stored task ID and show the idle state.
- Do the same for an install row of Setup (`web/src/Setup.tsx:115`).
- Clear the Tools store after a Factory Reset.

**D2. Setup step 2 opens again (`R8`, `SU-6`).** `web/src/setup-decisions.ts:26-35`.
The step counts a runner in the state `created` or `stopped` as done, and the same runner while it starts or fails as open.
Start on a restored runner brings Setup back and redirects `/` to `/setup`. The user can then launch a second Main runner.

- Core: record the time of the first health check that a managed runner passes. Add `firstHealthyAt` to the runner snapshot. Keep it with the runner registry. Remove and Factory Reset delete it with the runner.
- Step 2 is done when one of these holds:
  - A Main runner has `firstHealthyAt`.
  - A Main runner is usable now. This covers an external runner and a healthy implicit runner.
  - A managed Main runner exists and the task list holds no start task of it. This covers a runner of an older version after an update. It also passes a restored runner that never worked. Accept that.
- In every other case the step is open: the first start runs, failed, or was cancelled, or no Main runner exists.
- A runner of another role does not complete the step (`web/src/Setup.tsx:201`).
- Disable Launch in Setup while a start task of a Main runner is active.
- Unit tests: one case for each line above, and one for each runner state after `firstHealthyAt` is set.

**D3. Library, Runtimes.**

- `web/src/LibraryRuntimes.tsx:77-88`: a failed install or remove shows nothing on the runtime entry. Show the reason there (`FB-3`, `FB-7`), with Dismiss. Read it from the task, so that it is still there after the user comes back.
- `web/src/LibraryRuntimes.tsx:166-171`: a running probe is lost when the user leaves Library. Find the probe task with `backendProbeTask` (`web/src/features/system/system.ts:71`). Show its progress after a return. Keep Probe disabled while it runs.
- `web/src/LibraryRuntimes.tsx:149-151`: give the alert of a failed probe a Dismiss.
- A failed Remove reports the error in the dialog, under the entry, and in a toast. Keep the dialog and the toast.

**D4. Library, Models.**

- `web/src/queries.ts:298`: a task event writes into the task cache while a state request is in flight. The older answer can then mark a finished task as running. Cancel the request first, as lines 59 and 264 do. Add a unit test with a late answer.
- `web/src/LibraryModels.tsx:54`: a download ends without a toast. Pass the model name, so that it ends in a toast (`FB-1`).
- `web/src/LibraryModels.tsx:91` and `:166`: when the runner request fails, Delete stays disabled with no way out. Show Retry.
- `web/src/LibraryModels.tsx:34` and `:79`: show the sentence of the app for a task state. Do not show internal text such as "model download running".

**D5. Tools (`T-5`).**

- `web/src/tool-decisions.ts:17`: when the chosen runner stops, the tool takes the first other runner without a word. Keep the choice. Disable the action. State: "<runner> is <state>."
- `web/src/RerankTool.tsx:22-29`: add an abort signal and Cancel.
- `web/src/EmbeddingsTool.tsx:41-46` and `web/src/RerankTool.tsx:25-28`: end each action in a toast (`FB-1`).
- Show in the Rerank result which runner produced it.

**D6. Command palette (`F-10`).** `web/src/CommandPalette.tsx:67-73`.
The palette keeps Start, Stop, and Restart for the selected runner (`web/src/Frame.tsx:279-286`).
A runner entry matches its name only. The Svelte palette also matched role, backend, and model. WU-31 dropped that without a ledger row.

- The search matches name, role, runtime, backend, and model of a runner.

**D7. Decisions without unit tests.** Move each into a plain function with a unit test. Change no behaviour.

- `web/src/BenchmarkTool.tsx:31-40`: which task counts, when it is active, the role, the runner.
- `web/src/Setup.tsx:108-119` and `:190-201`: when an install row starts, the failure text, when Launch is enabled.
- `web/src/LibraryFeedback.tsx:17-19` and `web/src/LibraryModels.tsx:63`, `:125-135`: the task ID, the active state, the order of the failure reasons.
- `web/src/NewRunner.tsx:221`: the check that a launch answer names the planned runner.

**D8. Browser cases that the cutover deleted.** Add them to `web/e2e` for the React UI.

- No page scrolls sideways at 1920×1080 and at 1512×982. Cover each address of the layout and the open New runner panel.
- Text contrast is AA for each accent in both themes. Cover body text, secondary text, and the text of a primary button.
- With reduced motion, no panel or toast animates.
- The log store holds at most its limit of lines.
- A runtime task that fails shows its reason on the entry.
- Embeddings: an unsupported file type, the same file chosen twice, a 502 answer, no usable runner.
- A browser with a stale `g0litellama_desktop` cookie and a `#g0token` fragment shows no Quit and removes the fragment.

**D9. Find in page in the Wails webview.** `web/src/NewRunner.tsx:111`, `web/src/Chat.tsx:73`, `web/src/LibraryRuntimes.tsx:124`.
WU-28 checked `hidden="until-found"` in Chromium only. A webview without that value can show a closed panel as open.

- Open each of the three panels closed in macOS Wails. Record whether it is hidden.
- If one shows, hide closed panels with a rule that does not depend on `until-found`. Keep find in page where the webview has it.

**D10. Dead code.**

- Delete `readResources` (`web/src/features/resources/resources.ts:114`) and `readSystem` (`web/src/features/system/system.ts:21`). Nothing calls them.
- These functions have test callers only: `startProbe` (`system.ts:30`), `readinessCounts` (`system.ts:76`), `setupTaskSignature` (`features/setup/setup.ts:45`), `loadWorkspaceSnapshot` (`lib/workspace.ts:104`), `eligibleBenchmarkRunners` (`features/benchmarks/benchmarks.ts:60`). Delete each with its tests, unless this unit starts to use it.

**D11. Documents and scripts.**

- `README.md:460` names the System page. Name Settings, Account and API key.
- `docs/screenshots/current/README.md:305-329` lists the pages of the removed UI as current. Mark each Svelte section as history. List the React pages, with the captures of this unit.
- `docs/desktop-debugging.md:550` names captures that the manifest does not have. Use one set of names.
- `scripts/check-rust-free.py:13` does not scan `.tsx` files. Add `.tsx`. Remove `.svelte`.
- `scripts/windows_setup_test.go:139` runs the `.sh` launcher only. Add the case for `launch-g0litellama.ps1`, and skip it where PowerShell is absent.
- `scripts/build-desktop.sh` does not run `bun run desktop:check`. `scripts/build-desktop.ps1:26` does. Run it in both.
- Update `g0litellama_ui_analysis_report.md` for each changed screen, with the capture provenance.

## Acceptance criteria

Record one observation for each row.

| Case | Observation |
| --- | --- |
| No window (`PR-1`) | On Windows, start the desktop app, open each page, open New runner, install a runtime, launch and stop a runner. No console window appears. |
| Spawn guard | `scripts/validate.sh` fails for a new `exec.Command` outside `internal/platform`. |
| Hardware scan | Three requests cause one scan. |
| LiteRT-LM on Windows | On Windows, Install of LiteRT-LM ends with the state Installed. The New runner panel shows no check error. |
| Failed check | Two list calls on a failing runtime cause one check. |
| Stop (`PR-2`) | On Windows, Stop and Remove of a llama.cpp runner with a loaded model end in the toasts "stopped." and "removed.". |
| Mismatch after download | A complete file with a wrong digest stays. The entry is `present` with `verification: mismatch`. A runner launches with it. |
| Mismatch of a file | An existing file with a wrong digest is `present` with `verification: mismatch`. Two refreshes hash it one time. |
| Short download | A body that ends early gives the state `error` and no file. |
| Revisions | Every entry has a 40-character revision. The file list of each pinned commit shows the pinned digest. |
| Unverified in the UI | Library shows Downloaded and Unverified with the sentence. The panel lets me select the model. Review warns and Launch works. |
| Floating panel (`LK-1`) | The panel has the gap, the radius, and the border of a page card in both themes. No page text is readable behind a field. |
| Field borders (`LK-2`) | Each select and text field of the panel has a visible border in both themes. The disabled Port field shows "Automatic". |
| Radius (`LK-3`) | A button, a select, and a text field have the same computed radius. |
| Rows (`LK-4`, `LK-5`) | Model rows use the card border. Advanced options and Metric guide show a chevron and no triangle. A closed panel takes no space. |
| Download row | During a download the row shows the progress and Cancel on a second line, and no Download. |
| Numbers (`FB-8`) | A percent of 9.0012 shows as "9%". A score shows three decimals. |
| Error text (`FB-6`) | A failed catalog request shows "The model catalog could not be loaded." and then the server text. |
| Benchmark after reset | After a Factory Reset, Benchmark shows Run benchmark. |
| Setup step 2 (`SU-6`) | After the first healthy check, Start, Stop, and a failed restart of that runner keep Setup out of the rail. An Embedding runner alone leaves step 2 open. |
| Runtime failure (`FB-7`) | A failed install shows its reason on the entry, also after I leave Library and come back. |
| Probe | A probe that runs is shown after I leave Library and come back. Probe is disabled. |
| Late state answer | A state answer that arrives after `task:complete` does not mark the task as running. |
| Tools (`T-5`) | When the chosen runner stops, the tool keeps it and names its state. Rerank has Cancel. Both tools end in a toast. |
| Palette (`F-10`) | The palette finds a runner by its role, its backend, and its model. |
| Browser cases | Each case of `D8` exists and passes. |
| Find in page | Each of the three closed panels is hidden in macOS Wails. |
| Documents | Each item of `D11` is done. |
| Look | Captures of the panel at 1920×1080 in both themes, in macOS Wails, with their provenance. |

Rows that name Windows do not block acceptance.
Cover each of them with a unit test where the row allows it, and record the row as "not observed on Windows".
I check those rows on my Windows machine after the unit.

## Verification evidence

Observed on November 20, 2026. The embedded browser checks ran in Chromium
against the release core on macOS arm64. Native checks used the Wails
development shell and an isolated application home. The native webview stayed
hidden and the shell stayed inactive. The capture fixture set a 1920×1080 CSS
viewport and settled paused transitions without showing a window.

| Case | Observation |
| --- | --- |
| No window (`PR-1`) | Not observed on Windows. Windows unit tests assert `CREATE_NO_WINDOW`, preserve the runner process group, and check `WaitDelay`. Windows amd64 build, vet, and test compilation passed. |
| Spawn guard | A disposable source tree with `exec.Command` in `internal/fixture/spawn.go` failed validation with the required helper message. |
| Hardware scan | `TestHardwareRoutesShareOneScan` observed one scan across three server requests. A cancelled scan was discarded and retried. |
| LiteRT-LM on Windows | Not observed on Windows. `TestValidateLiteRTWindowsComponentVersionsUseCRLF` accepted the installed versions with Windows line endings. Both other parsers already accept CRLF. |
| Failed check | `TestListCachesFailedLiteRTValidation` observed one check across two list calls. |
| Stop (`PR-2`) | Not observed on Windows. `TestWindowsStopWaitsForThreeSecondExit` passed on macOS with the Windows wait policy. The UI retains Stopping and Removing while the request is pending. |
| Mismatch after download | A complete fixture download stayed present with `verification: mismatch`. `TestLaunchUsesDownloadedModelWithChecksumMismatch` passed the same file to the runner controller. |
| Mismatch of a file | An existing mismatch stayed present and two refreshes reused the digest. A cached file lost its verification when read permission was removed. |
| Short download | The Content-Length truncation fixture returned `error` and left no target file. The empty and unsolicited partial response fixtures also failed. |
| Revisions | Public Hugging Face trees matched all 11 pinned entries and the companion. The July 9 Gemma revision retains the pinned digest. The July 17 revision contains the replacement. [July 9 tree](https://huggingface.co/api/models/unsloth/gemma-4-E2B-it-qat-GGUF/tree/2ea637031baa8dc847d64b5dbb7011fd6a445849) · [July 17 tree](https://huggingface.co/api/models/unsloth/gemma-4-E2B-it-qat-GGUF/tree/66a399f68ddd113b06dff02fca9523e55465d11d) |
| Unverified in the UI | Native Library showed Downloaded, Unverified, the reason, Download again, and Delete. New runner selected that fixture file, showed one Review warning, and launched a fixture process that passed a health check. |
| Floating panel (`LK-1`) | Native WebKit measured 14 px at the top, right, and bottom in both themes. The sheet used an opaque background, a 1 px border, and a 20 px radius. |
| Field borders (`LK-2`) | Native WebKit measured visible borders in both themes. Port was disabled and showed Automatic. Chromium checked 30 visible fields per theme and confirmed a solid 1 px keyboard focus outline on Message. |
| Radius (`LK-3`) | Native WebKit measured 14 px on the button, select, and input. The field sweep confirmed the same radius on text areas. |
| Rows (`LK-4`, `LK-5`) | Embedded Chromium confirmed stronger borders on selected rows and chevrons on Advanced options and Metric guide. Native Advanced options occupied zero height when closed. |
| Download row | Chromium showed progress and Cancel below the model name with Download hidden. |
| Numbers (`FB-8`) | Chromium rendered 9.0012 as 9% and a rerank score with three decimals. |
| Error text (`FB-6`) | A Chromium catalog error showed the app sentence first and expanded the server detail through Show more. |
| Benchmark after reset | Embedded Chromium showed Run benchmark after Factory Reset and after a task lookup returned 404. |
| Setup step 2 (`SU-6`) | Native Setup showed Done after the fixture's first health check and after Stop. The first health timestamp stayed the same. Chromium covered Start, failed restart, an Embedding-only state, and the older registry fallback. |
| Runtime failure (`FB-7`) | Chromium retained the failed install reason across navigation. Failed Remove showed its error on the entry, in the dialog, and in one toast. |
| Probe | Chromium restored progress after navigation and kept Probe disabled. A task without a backend target shows progress above the LiteRT-LM backend rows. |
| Late state answer | Query tests held aggregate and detail reads in flight. Terminal task events replaced the stale responses. |
| Tools (`T-5`) | Chromium kept the selected stopped runner, disabled its action, showed its state, and exercised Rerank Cancel and both terminal toasts. |
| Palette (`F-10`) | Chromium found a runner by name, role, runtime, backend, and model. |
| Browser cases | All 92 passed. D8 covers both viewports, six theme and accent pairs, reduced motion, the 500-line log cap, runtime errors, Embeddings, and stale desktop handoff. |
| Find in page | Native Advanced options, Chat Thinking, and runtime Evidence and recovery had zero closed height. WebKit retained `hidden=until-found`. Chromium find-in-page opened the matched panel. |
| Documents | Updated the API, OpenAPI, UI analysis, capture manifest, and native reproduction guide. Both launcher asset tests ran on macOS. The PowerShell fixture used PowerShell 7.7.0. |
| Look | Exported dark and light native WebKit PNGs at 3840×2160. [Capture manifest](../../../docs/screenshots/current/README.md#november-20-windows-and-review-corrections) |

All commands in the verification list passed. The desktop lifecycle command
used a temporary non-activating shell overlay to leave the foreground alone.
The runtime/backend command passed its fixture checks and skipped physical
inference because the disposable configuration contained no real runtimes.
The independent core and frontend reviews found no remaining blockers after
the repairs. The workspace stayed on `main`.

## Implementation tasks

- [x] Make `A1` to `A5`, with their tests and the guard in `scripts/validate.sh`.
- [x] Make `B1` to `B4`, with `API.md` and the OpenAPI file.
- [x] Make `C1` to `C10`. Capture the panel in both themes.
- [x] Make `D1` to `D11`, with `API.md` and the OpenAPI file for `D2`.
- [x] Run each verification command.
- [x] Verify each changed screen in Wails development mode on macOS.
- [x] Record the evidence in this spec, one row for each case.

## Out of scope

- The Activity bar and the output of helper processes in the Logs tab. WU-35 builds both.
- A check of the origin of a model beyond the pinned digest.
- New pages or new tools.
- A change to the `.ps1` installers beyond `D11`.

## Commit and push authority

I authorized this on November 20:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I reported the Windows defects on November 20 and asked Claude to review WU-28 to WU-31 and to write this spec.
I decided that a checksum mismatch is a warning and that no window may flash.
Claude owns the UI plan. The look rules `LK-1` to `LK-5`, the rule for Setup step 2, the two model fields, and the wait of ten seconds are Claude's choices. Treat them as decided.
The cause in `A5` is read from the code. Make the change without a Windows reproduction.
