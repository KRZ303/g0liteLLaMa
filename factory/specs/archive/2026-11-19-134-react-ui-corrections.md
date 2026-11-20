---
id: react-ui-corrections
title: Correct the defects that the review of WU-24 to WU-27 found
status: accepted
agent: codex
work-unit: WU-32
depends-on:
  - react-ui-chat
verification:
  - scripts/validate.sh
  - go build ./...
  - go vet ./...
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - bun run ui:test
  - bun run ui:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - scripts/runtime-backend-e2e.sh
  - git diff --check
---
# React UI corrections

## Goal

The four accepted React units keep my data and tell me the truth.
A reply that I leave running is saved. A box that I clear is obeyed. A fresh installation shows no runner that I did not launch.

Claude reviewed WU-24 to WU-27 on November 19, after their acceptance.
The review ran the unit suites, the React end-to-end suite, and the React build. All passed.
Three reviewers read the code, and Claude used the React UI against a disposable core.
This spec holds each finding that needs a change. Each item names the file and the line at commit `a71d0bf`.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): the decisions, the query keys, and the rules for every unit.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): `R-8`, `N-5`, `N-6`, `C-1`, `C-2`, and `CF-4` changed with this spec.
- The archived specs of WU-24 to WU-27.

## Requirements

- **R1.** WHEN the final save of a reply fails, THE SYSTEM SHALL keep the reply marked as unsaved and SHALL not write it over a later server state.
- **R2.** WHILE a reply generates, THE SYSTEM SHALL save it, however long I stay on another page.
- **R3.** WHILE a confirmed request runs, THE confirmation dialog SHALL stay open with its buttons disabled.
- **R4.** WHEN I open the New runner panel with a role, a runtime, or a model, THE SYSTEM SHALL keep every other field of my draft that stays valid.
- **R5.** WHEN the core routes a new runner by itself, THE New runner panel SHALL state that and SHALL show no checkbox.
- **R6.** WHEN the core marks a runner `implicit` and its health is not `healthy`, THE SYSTEM SHALL not list that runner.
- **R7.** WHEN a browser at an allowed origin calls a proxied route, THE response SHALL carry one `Access-Control-Allow-Origin` header.
- **R8.** WHEN the React Compiler skips or rejects a component, THE build SHALL fail.

## Design

`…` stands for `/g0litellama/v1`. This unit adds no route and changes no request or response body.

### A. Chat data

**A1. Failed final save (`R1`).** `ui/src/chat-store.ts:444` and `:453-458`.
The outer `catch` does not clear the local transcript when the final `saveTranscript` fails.
`renderedSession` then lays the old messages over every later server state.
The next send merges them back and can undo a Clear from another client.

- Keep the local transcript after a failed final save, and mark the session as unsaved.
- Show the cause beside the composer with a Retry save button (`FB-3`).
- Retry save sends the final state again. A success clears the local transcript.
- A transcript change from the server while the session is unsaved discards the local transcript. State that in a toast.
- Do not start a new reply in a session that is unsaved.

**A2. Cache lifetime (`R2`).** `ui/src/main.tsx:10`.
The query client uses the default `gcTime` of five minutes.
Only the mounted Chat page observes `chat-sessions`, so a reply that runs longer off the page loses its cache entry.
Every later save then fails with "This chat no longer exists."

- Set `gcTime: Infinity` in the default options of the query client. The cached server data is small.

**A3. Progress saves (`FB-1`).** `ui/src/chat-store.ts:416` and `:119`.

- Show one toast for a failing progress save, not one for each interval. Use one toast identifier for each session.
- Send no progress save while the previous one is in flight. Send the newest state when it returns.

**A4. Clear and Close after my own save.** `ui/src/Chat.tsx:292-294`, `ui/src/chat-store.ts:289`.
The dialog keeps the revision from the moment it opened.
A pending draft or settings save of this client then makes Clear and Close fail with "The chat changed."

- Wait for the pending saves of this client before you open the dialog. Take the revision after them.
- Keep the conflict for a change from another client.

**A5. Session without a runner (`C-1`).**
The Svelte UI gives the runner of the Main route to every session that has no runner.
The React UI does that for a new chat only.

- Give the runner of the Main route to a selected session without a runner, when that runner is usable.

**A6. Words and empty states (`C-2`, `FB-3`).**

- Without a session, show the sentence and a New chat button in the page (`ui/src/Chat.tsx:280`).
- When no Main runner exists, the banner button reads Launch a runner (`ui/src/Chat.tsx:102`).
- Do not show the badge `unselected`. The picker already reads Choose runner.
- Show "Showing X of Y" only when the session has more messages than the limit (`ui/src/Chat.tsx:259`).
- Show the error of a Generation setting beside its field.

### B. Shared parts

**B1. Confirmation lock (`R3`, `CF-4`).** `ui/src/feedback.tsx:88-110`.
The lock lives in the dialog instance. Escape during a pending request unmounts the dialog and loses the lock.
In Chat, I can then confirm Clear a second time, and the second request fails with a false error.

- While `onConfirm` runs, ignore Escape, the Cancel button, and a click outside. Disable both buttons.

**B2. Cache writes outside the query module.** `ui/src/chat-store.ts:160-166` and `:181-184`.

- Move `cancelQueries`, `setQueryData`, `invalidateQueries`, and `fetchQuery` for `chat-sessions` into `ui/src/queries.ts` as named functions.
- After the move, no file under `ui/src` except `queries.ts` calls a cache function of the query client.

**B3. Cancel toast (`FB-1`).** `ui/src/feedback.tsx:142`.

- Name the kind and the object of the task in the toast. Do not show the task identifier.

**B4. Activity.**

- Keep at most 64 KiB of payload for one stored event. Replace a larger payload with its size (`ui/src/queries.ts:258-260`, `:309`).
- Mark the Activity button only for a task that fails after the page loaded (`ui/src/Frame.tsx:184`, `:198`). Confirm the defect first with a failed task in `…/state` and a reload.
- Remove `aria-live` from the log list (`ui/src/Activity.tsx:202`).
- Give the Setup count and the running count as visually hidden text, not as `aria-label` on a `span` (`ui/src/Frame.tsx:93`, `:277`).

**B5. Robustness.**

- Guard the `localStorage` reads and writes in `ui/src/theme.ts:9-10` and `:34-36`, as `activity-store.ts` does.
- Handle a rejection of `apply` in `ui/src/queries.ts:323`.
- Add `status` to `startupReads` (`ui/src/queries.ts:173`), when a failed first `…/status` read stays in error. Confirm that first.

**B6. Compiler gate (`R8`).** `ui/vite.config.ts:31-41`.
A skipped component prints a warning only.

- Collect each `CompileSkip` and each `CompileError` event. Fail the build at its end when the list is not empty.
- Allow one named exception list in the config. Leave it empty unless a component needs it, and state the reason beside each entry.

### C. Runners and the New runner panel

**C1. Draft and preset (`R4`, `N-6`, `ST-2`).** `ui/src/new-runner-draft.ts:30-37`.
`openNewRunner` with a different preset replaces the draft with an empty one.

- Apply a preset as a change of the role, the runtime, or the model.
- Clear the model when the role or the runtime no longer matches it. Clear the backend when the runtime changes.
- Keep every other field.
- Change the test in `new-runner-draft.test.ts:97-101` to this rule.

**C2. Route line (`R5`, `N-5`).** `ui/src/NewRunner.tsx:131`, `:215`, `:515-519`.
The core routes the first ready runner of a role that has no route and no selected runner (`internal/supervisor/route_lifecycle.go:23-28`).
A cleared box does not stop that.

- Role without a route and without a selected runner: show "This runner becomes the <role> route when it is ready." Show no checkbox. Send no route request.
- Every other case: show the checkbox Route <role> to this runner.
- Set the checkbox when no usable runner serves the role. Clear it otherwise. A choice of mine wins over both.
- Read `routes` and `selectedRoutes` from the queries. Use the shared function for usable runners.

**C3. Implicit runner (`R6`, `R-8`).**
A fresh home shows the row `main-litert` with the states `external` and `degraded`, then `unavailable` and `failed`.
The core keeps this runner for an older setup. `setupSteps` in `setup.ts` already ignores it.

- Add one shared function that returns the runners to show. It leaves out a runner with `implicit: true` whose health is not `healthy`.
- Use it for the runner list, the pickers of the API routes cells, the Chat picker, and the palette.
- A role whose only runner is left out reads "No runner" and offers Launch.

**C4. Hidden error text.** `ui/src/Runners.tsx:157`, `ui/src/RunnerDetail.tsx:187`.
The core replaces a diagnostic that contains an address with `[REDACTED]` (`internal/server/public_redaction.go:12`).
The React UI prints that word in red under the row.

- When `lastError` or `detail` equals `[REDACTED]`, show "The core hid the detail of this error."

**C5. Runner detail (`R-4`, `W-04`).** `ui/src/RunnerDetail.tsx:163-187`.

- Add Set as route for a runner that is not the route of its role. The note for an external runner promises it.
- Show the health check time as a local time.
- Remove the row Log sequence.

**C6. Route picker and keys.** `ui/src/Runners.tsx:55-59`.
A native select sends `change` for each arrow key in Chromium on Windows and Linux. Each key would send a route request.

- Send one route request for each committed choice. Arrow keys alone send none.
- Verify this in the Linux browser check.

**C7. Model list (`N-1`).** `ui/src/NewRunner.tsx:357-380`.
The default Main model is the fourth row of a list that shows three rows.

- Show the model in `defaultSetupModelIDs` first, with the mark Recommended.
- Show six rows before the list scrolls.
- Show the readiness `unknown` of a backend as Not checked.

**C8. Labels and repeated errors.**

- The port field has the accessible name Port (`ui/src/NewRunner.tsx:436`).
- Each "Remove catalog default" checkbox names its option (`ui/src/NewRunner.tsx:102-105`).
- Show a route error once, on the role cell (`ui/src/Runners.tsx:80`, `:156`).

### D. Logic into tested modules

WU-26 and WU-27 left decisions inside `ui/src/chat-store.ts` (496 lines, no unit test) and `ui/src/NewRunner.tsx`.
Only Playwright covers them. Move each into a plain function with unit tests.

| Decision | Now at |
| --- | --- |
| The choice of `final`, `interrupted`, or `error`, and of the recovered prompt | `chat-store.ts:423-429` |
| The skip of a progress save and the prefix check | `chat-store.ts:341-353` |
| The guard that keeps one generation across sessions | `chat-store.ts:357` |
| The stale-revision rule for Clear and Close | `destructiveChange` in `chat-store.ts` |
| The match of an event to an own action | `isOwnChatAction` |
| The default of the route line and the route request after a launch | `NewRunner.tsx:131`, `:200-247` |
| The busy-port state and Use another port | `NewRunner.tsx:148-150`, `:262-273` |
| The changes after a new role or runtime | `NewRunner.tsx:351-353`, `:389-395` |

`createSendGuard.begin` in `chat.ts` still aborts the reply of another session. Only the check at `chat-store.ts:357` prevents that.
Make the guard itself refuse a second generation, and test it.

### E. One change to the core

The rule "change no API" stays. This unit makes one correction to the proxy, because the next units need it.

**E1. Duplicate CORS header (`R7`).** `internal/proxy/proxy.go:120`, `internal/server/server.go:955`.
`withCORS` sets `Access-Control-Allow-Origin` for every route.
The proxy also passes the CORS headers of the upstream runner. llama.cpp answers with its own.
A browser at another origin then gets two values and rejects the response.
The embedded UI is not affected. Wails development mode is: it serves the UI from Vite, so Chat and Tools fail there with a llama.cpp runner.
WU-26 recorded this failure in its evidence.

- In `ModifyResponse`, delete every `Access-Control-*` header of the upstream response.
- Add a Go test with an upstream that sets its own `Access-Control-Allow-Origin`.
- Add one sentence to the section CORS of `API.md`. Run `python3 scripts/check-openapi.py`.
- Change no other Go file.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run. Record one observation for each row.

| Case | Required observation |
| --- | --- |
| Failed final save | A fixture fails the final save. The reply stays with Retry save. A server Clear then wins. Retry save on a second fixture saves the reply (`R1`). |
| Long reply off the page | A unit test with fake timers leaves Chat for six minutes during a reply. The final save succeeds (`R2`). |
| One progress toast | Five failed progress saves show one toast. |
| Clear after own save | I type a draft and press Clear at once. Clear succeeds (`A4`). |
| Session without a runner | A session with an empty runner takes the usable Main route runner. |
| Chat words | The page without a session has New chat. Without a Main runner the banner reads Launch a runner. No badge reads `unselected`. |
| Dialog lock | With a held response, Escape and Cancel do not close the dialog. One request is sent (`R3`, `CF-4`). |
| Cache writes | A search of `ui/src` finds the cache functions of the query client in `queries.ts` only. |
| Draft and preset | I build a Main draft, close the panel, and press Launch in the Embedding cell. The port and the Advanced options are kept (`R4`, `N-6`). |
| Route sentence | A role without a route shows the sentence and no checkbox. The launch sends no route request (`R5`, `N-5`). |
| Route checkbox | A role with a usable routed runner shows the checkbox cleared. Launch leaves the route. With the box set, the route changes. |
| Fresh home | A fresh home shows no runner row and three cells that read "No runner" (`R6`, `R-8`). |
| Implicit runner returns | A fixture makes the implicit runner healthy. It appears in the list and in the Main picker. |
| Hidden error | A runner with the error `[REDACTED]` shows the sentence, on the row and in the detail. |
| Set as route in detail | The detail of a runner that is not the route has Set as route. It sends one route request. |
| Route picker keys | In Chromium on Linux, arrow keys on the route picker send no request. A committed choice sends one. |
| Model list | The default Main model is the first row and reads Recommended. Six rows show without scrolling. |
| CORS | A request with an allowed `Origin` to a proxied route of a llama.cpp fixture returns one `Access-Control-Allow-Origin` header (`R7`). |
| Chat in development mode | In Wails development mode on macOS, a real llama.cpp runner answers one message in Chat. |
| Compiler gate | A fixture component that the compiler skips fails `bun run ui:build`. The normal build passes (`R8`). |
| Unit tests | Each row of the table in D has unit tests. `ui/src/chat-store.ts` holds no decision without a test. |

## Implementation evidence

The browser runs use Chromium 159.0.8154.6 on macOS arm64 with an embedded React release and disposable core data.
The native run uses the macOS arm64 Wails development shell and React Vite.

| Case | Observation |
| --- | --- |
| Failed final save (`R1`) | The Chromium fixture returned HTTP 503 for the final save. Retry save retained and then persisted the reply. A peer Clear discarded the unsaved reply in the near-navigation case. |
| Long reply off the page (`R2`) | Fake timers advanced six minutes after removing the Chat observer. The final save succeeded. |
| One progress toast (`FB-1`) | Five failed streaming saves showed one toast. The final transcript contained each chunk once. |
| Clear after own save (`A4`) | The dialog opened after the draft save settled. The confirmed Clear succeeded at the new revision. |
| Session without a runner (`C-1`) | A blank session selected the usable Main runner. A concurrent explicit runner assignment survived a revision conflict in the automatic assignment. |
| Chat words (`C-2`, `FB-3`) | The empty page offered New chat. The missing-runner banner read Launch a runner. No badge read `unselected`. |
| Dialog lock (`R3`, `CF-4`) | A held Clear disabled both buttons. Escape and the backdrop left the dialog open. The browser sent one request. |
| Cache writes (`B2`) | A search found query-client cache operations in `queries.ts` only across production files under `ui/src`. |
| Draft and preset (`R4`, `N-6`) | Main to Embedding kept the port and valid Advanced options. Repeating a role preset restored its role. |
| Route sentence (`R5`, `N-5`) | The first Main launch showed the automatic sentence and no checkbox. The core routed the runner without a client route request. |
| Route checkbox (`R5`, `N-5`) | The checkbox started cleared with a usable route. Both the unchanged and switched route cases passed. |
| Fresh home (`R6`, `R-8`) | The fresh core showed an empty runner list and three No runner cells. Wails showed the same state before the real launch. |
| Implicit runner returns (`R6`, `R-8`) | The healthy implicit fixture appeared in the runner list and Main picker. |
| Hidden error (`C4`) | The row and detail showed the redaction notice. The detail still showed the notice when its plain detail and redacted last error differed. |
| Set as route in detail (`R-4`, `W-04`) | Set as route sent one request for the selected runner. |
| Route picker keys (`C6`) | Chromium on Linux amd64 and macOS arm64 recorded zero route requests during arrow navigation and one on Enter. |
| Model list (`N-1`) | The first row showed Recommended. The Chromium geometry check counted six visible rows. |
| CORS (`R7`) | The Go HTTP fixture sent a proxied request from the allowed Vite origin. The core returned one allowed-origin value and preserved the runner request ID. |
| Chat in development mode (`R7`) | A real llama.cpp b12359 Metal runner answered with Qwen3.5 0.8B GGUF. The native webview showed a final reply, and WebKit confirmed it after restart. |
| Compiler gate (`R8`) | `bun run ui:build` passed with an empty exception list. An isolated skipped component failed the same command. Compiler error probes also failed. |
| Unit tests (`D`) | Unit cases exercise outcomes, transcript prefixes, the generation guard, revision checks, action ownership, route choices, port recovery, and preset changes. |

The baseline Chromium build reproduced the historical failure marker after reload and the unretried first HTTP 503 status read.
The corrections suppress the historical marker and retry the failed status read on Check connection.
Activity also summarizes an 80 KiB event payload and names the kind and object in the cancellation toast.
The theme controls work when browser storage throws.

Computer Use captured the native reply and Activity Logs inline. WebKit measured
a 2560×1440 logical display, a 2479×1410 work area, and a 1279×820 viewport at 2× scale.
The shell, Vite, and managed runner exited. Windows and Linux arm64 had no live run.
[Native reproduction](../../../docs/desktop-debugging.md#verify-the-react-corrections)

### Verification commands

The implementation checks used the working tree based on `834a211`.

- `scripts/validate.sh`, `go build ./...`, `go vet ./...`, `go test ./...`, and `python3 scripts/check-openapi.py` passed.
- `bun run typecheck`, `bun run ui:test` (101), and `bun run web:test` (111) passed.
- `bun run ui:e2e` (55) and `bun run web:e2e` (76) passed on macOS arm64.
- `scripts/desktop-lifecycle-e2e.sh` passed on macOS arm64 with one listener and a clean shutdown.
- `scripts/runtime-backend-e2e.sh` passed 39 cases. Six opt-in physical cases skipped. The real Chat run above used Wails.
- `git diff --check` passed. The independent source recheck closed the four findings from the implementation review.

On kAI Linux amd64, Chromium 157.0.8103.78 passed the required keyboard case
and the full 55-case React suite. The run used the embedded release and
disposable application data. Gateway, Codex, and Embeddings kept the same
running process IDs. The test processes exited and the scratch directory was removed.
The first attempt stopped before testing because Bun was absent. The passing
run used the pinned Bun 1.4.4 in scratch.
See Review round 1 for the independent result.

## Implementation tasks

- [x] Correct the Chat data items A1 to A6.
- [x] Correct the shared parts B1 to B6.
- [x] Correct the Runners items C1 to C8.
- [x] Move the decisions of D into plain functions with unit tests.
- [x] Correct the proxy, with its Go test and the `API.md` sentence.
- [x] Add or change the Playwright cases for the React UI.
- [x] Update `g0litellama_ui_analysis_report.md` and `docs/desktop-debugging.md`.
- [x] Verify the changed screens in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec, one row for each case.
- [x] Push, then start the acceptance thread. Follow "Execution Loop" in the plan.

## Review round 1

**CHANGES_REQUESTED.** The independent review tested commit
`9d24cf2e2d76da503f0aeb8712c400f0492d213e`. WU-32 remains active.

### Open findings

1. **P2, A6 and FB-3. A combined save hides the Thinking error.**
   `ui/src/chat-store.ts:157–160` and `ui/src/ChatGeneration.tsx:121–126`.
   Select a llama.cpp runner from a LiteRT-LM session and check Thinking within the same 300 ms save window.
   An HTTP 503 for the combined PATCH marks only the Runner picker invalid in Chromium.
   Preserve the fields the user edited when combining changes. Show the save error beside Thinking.
2. **P2, C1 and N-6. An invalid Advanced option returns after a runtime change.**
   `ui/src/NewRunner.tsx:401–403` and `ui/src/new-runner-draft.ts:44–45,179–185`.
   Set llama.cpp context size to 2048, switch to LiteRT-LM, then switch back and choose a GGUF model.
   A probe of the draft functions found that the old override returns in the selection sent to the planner.
   Clear invalid overrides and removed defaults from the stored draft when its context changes.
3. **P2, C1 and R4. A runtime preset can leave the draft with an unsupported role.**
   `ui/src/new-runner-draft.ts:72–81` and `internal/launch/discovery.go:133–145`.
   A probe reopened a llama.cpp Reranking draft with a LiteRT-LM preset.
   The resolved draft kept Reranking and could not produce a launch plan.
   Keep the current role when the requested runtime supports it. Resolve a supported role otherwise.
   The current React launch buttons supply role presets. This case exercises the required runtime preset interface.
4. **P3, C5. A missing health check appears as a date in year one.**
   `ui/src/RunnerDetail.tsx:187–188` and `internal/server/control_mapping.go:97,206`.
   After restart, the restored runner was in the created state and had no health check.
   Wails showed `1.01.1, 01:24:00` in Overview.
   Treat the core's zero timestamp as missing and show “Not reported.”

### Independent observations

The browser checks used disposable data and embedded React and Svelte releases.

| Case | Observation |
| --- | --- |
| Failed final save | A final-save HTTP 503 left the reply visible with Retry save. Retry persisted the reply. In the peer Clear case, the server transcript won. |
| Long reply off the page | Fake timers advanced six minutes with no Chat observer. The final save succeeded. |
| One progress toast | Five failed progress saves produced one toast. The final reply contained each chunk once. |
| Clear after own save | Clear waited for the pending draft save and used the new revision. The confirmed request succeeded. |
| Session without a runner | A blank runner selection took the usable Main runner. An explicit peer selection survived a revision conflict. |
| Chat words | The empty page offered New chat. The banner said Launch a runner when Main was absent. The unselected badge was absent. |
| Dialog lock | A held Clear disabled both buttons. Escape and an outside click left the dialog open. One request completed. |
| Cache writes | Production query-client cache calls were confined to `ui/src/queries.ts`. |
| Draft and preset | The Main-to-Embedding browser case kept the port and valid Advanced options. See findings 2 and 3 for the additional context changes. |
| Route sentence | The fresh Main launch showed the automatic route sentence and no checkbox. The browser fixture recorded no route request from the launch form. |
| Route checkbox | A usable Main route started with the checkbox cleared. The unchecked launch kept the route. The checked launch changed it. |
| Fresh home | The embedded core and native Wails showed no runner row and three No runner cells. |
| Implicit runner returns | The healthy implicit fixture appeared in the runner list and Main picker. |
| Hidden error | The row and Overview showed “The core hid the detail of this error.” |
| Set as route in detail | The detail action sent one route request for the chosen runner. |
| Route picker keys | Chromium 157.0.8103.78 on kAI Linux amd64 sent zero route requests for arrow keys and one on Enter. |
| Model list | The recommended Main model appeared first. The browser measured six visible rows. |
| CORS | The proxy test observed one allowed-origin value from the core and preserved the upstream request ID. |
| Chat in development mode | A real llama.cpp b12359 Metal runner with Qwen3.5 0.8B GGUF replied “Ready” in Wails. The final reply survived restart. |
| Compiler gate | The normal `bun run ui:build` passed. The same command failed when a scratch fixture emitted a compiler skip. |
| Unit tests | The unit suites exercised the decisions listed in D. The combined field error and unsupported runtime preset escaped those cases. |

Computer Use captured the native final reply and the reopened Activity Logs inline.
WebKit reported a 2560×1440 logical display, a 2479×1410 usable area, and a
1279×820 viewport at 2× scale. The shell used React Vite at `127.0.0.1:5173`
and the core at `127.0.0.1:9379`. The process home, application data, database,
runtime, and caches were disposable. The existing model folder was read-only.
The shell, core listener, Vite, and runner exited.

### Verification

- `scripts/validate.sh`, `go build ./...`, `go vet ./...`, and `go test ./...` passed.
- `python3 scripts/check-openapi.py` and `git diff --check` passed.
- `bun run typecheck`, `bun run web:test` (111), and `bun run ui:test` (101) passed.
- `bun run web:e2e` (76) and `bun run ui:e2e` (55) passed on macOS arm64.
- `scripts/desktop-lifecycle-e2e.sh` confirmed one listener and clean shutdown.
- `scripts/runtime-backend-e2e.sh` passed 39 cases. Six opt-in physical cases skipped.
- The kAI check used the embedded Linux release and verified scratch Bun 1.4.4.
  Gateway, Codex, and Embeddings kept their running process IDs. The remote scratch directory was removed.
- The commit, spec, and check logs had no credential-shaped matches.

Windows and Linux arm64 had no live run. The live Linux rerun covered the required keyboard case.

## Repairs after review round 1

| Finding | Change and implementation check |
| --- | --- |
| 1. Thinking feedback | Queued edits retain the fields changed by the operator. Only field values go to the core. Chromium received HTTP 503 for one combined runner and Thinking PATCH and found the error beside both controls. |
| 2. Advanced options | Role, runtime, and model changes remove inapplicable stored overrides and removed defaults. Unit tests and the Chromium runtime round trip confirmed a removed context override stays gone. |
| 3. Runtime-only preset | The draft retains its role when the requested runtime supports it. If the runtime cannot serve that role, the draft selects a supported role. Unit tests cover first and subsequent presets. |
| 4. Missing health check | Overview shows Not reported for a missing, zero, or invalid time. Unit and Chromium cases passed. Wails showed a local time while the runner was healthy and Not reported after restart. |

The repaired releases passed 56 React and 76 Svelte browser cases on macOS arm64.
React passed 104 unit tests. Svelte passed 111. The type check, Go build, vet,
tests, OpenAPI checker, repository validation, and desktop lifecycle passed.
The runtime backend script passed 39 cases and skipped six opt-in physical cases.
Computer Use captured the restored runner inline. The 2560×1440 display had a
2479×1410 work area and a 1279×820 viewport at 2× scale. The test shell, Vite,
and runner exited. See Review round 2 for the independent result.

## Review round 2

**CHANGES_REQUESTED.** The independent recheck tested
`c35478fafdd2a53a21e9fb8cd13866741d6120f1`. WU-32 remains active.

### Open finding

**P2, C1 and N-6. Choosing LiteRT-LM can replace an Embedding draft with Main.**
`ui/src/new-runner-draft.ts:72–81`, `ui/src/NewRunner.tsx:406–411`,
and `internal/launch/discovery.go:126–145`.

1. Use a fresh core with a missing LiteRT embedding model in the catalog.
2. In Runners, select Launch in the Embedding cell.
3. Confirm Role reads Embedding and the Runtime menu offers LiteRT-LM.
4. Select LiteRT-LM. Role changes to Main and the embedding model's Download control disappears.

Chromium 159.0.8154.6 reproduced the switch against the embedded macOS arm64 release.
The fixture used `supportedRoles: ["main"]` for LiteRT-LM and the missing catalog model
`embeddinggemma2-270m-litert`. The core adds Embedding to the runtime's declared roles
when a matching model is present. The Runtime menu also considers downloadable catalog models.
Preset resolution checks only the declared roles.

Use the same compatibility rule for the Runtime menu and the preset.
Keep Embedding when a matching catalog model can be downloaded.
Keep the fallback for roles the runtime cannot serve, such as Reranking on LiteRT-LM.
Add a rendered case that verifies the role and Download control after this runtime change.

### Independent recheck

| Round 1 finding | Observation |
| --- | --- |
| Thinking feedback | A combined HTTP 503 marked both Runner and Thinking invalid. A newer Thinking edit preserved the pending runner change. A successful save advanced the revision and cleared the field errors. |
| Advanced options | The Chromium runtime round trip cleared the llama.cpp context-size override and kept the port. The unit cases also covered removed defaults and shared options. |
| Runtime-only preset | The first and subsequent LiteRT-LM presets resolved an unsupported Reranking draft to Main. The new Embedding case above remains open. |
| Missing health check | Chromium and native Wails showed a local time for a healthy runner and Not reported for a zero timestamp. |

Fresh React and Svelte releases passed 56 and 76 browser tests on macOS arm64.
The React and Svelte unit suites passed 104 and 111 tests. All listed
verification commands passed. The runtime backend suite passed 39 cases and
skipped six opt-in physical cases. The normal compiler build passed and a
compiler-skip fixture failed the same build in scratch. The OpenAPI and Go CORS
checks passed. The commit, spec, and review logs had no credential-shaped matches.

The embedded Linux amd64 release passed the required keyboard case on kAI with
Chromium 157.0.8103.78. Arrow navigation sent zero route requests. Enter sent one.
Gateway, Codex, and Embeddings kept their running process IDs. Test processes
exited and remote scratch was removed.

Native Wails on macOS arm64 showed the automatic Main route sentence.
A real llama.cpp b12359 Metal runner using Qwen3.5 0.8B GGUF replied “Ready.”
The reply survived restart. The restored runner showed Not reported before
starting. Computer Use captured the final reply, restored Overview, and
Activity Logs inline. WebKit measured a 2560×1440 logical display, a
2479×1410 usable area, and a 1279×820 viewport at 2× scale. The disposable
shell, Vite, core listener, and runner exited. The existing model folder
was read-only for the run.

The live Linux rerun covered the keyboard case. Windows and Linux arm64 had
no live run.

## Repair after review round 2

The Runtime menu and draft resolution now consider the same advertised roles
and catalog entries. Embedding stays selected when LiteRT-LM has a model
available to download. Reranking still falls back when neither source offers it.
Launch planning still requires a present model.

The regression test uses Main-only LiteRT-LM discovery and a missing Embedding
model in the catalog. It checks that the role and Download control remain after
selecting LiteRT-LM. The repaired release passed all 56 React Chromium cases
and all 105 React unit tests. The full type check and `git diff --check` passed.
An independent source recheck confirmed the matching role and planning gates.

In macOS Wails, a fresh home with an empty model folder kept Embedding selected
when changing from llama.cpp to LiteRT-LM. Download remained visible and Launch
was disabled. Computer Use captured the launch panel inline. The 2560×1440
display had a 2479×1410 work area and 1279×820 viewport at 2× scale. The shell
and Vite exited. See Review round 3 for the independent result.

## Review round 3

**ACCEPTED.** The independent review verified commit
`19260a56652204e6dbc82e57294e2c9569215e07`. All findings are closed.

| Case | Independent observation |
| --- | --- |
| Downloadable Embedding model | Chromium 159.0.8154.6 kept Embedding when selecting LiteRT-LM with a missing catalog model. Download stayed visible. Selecting the missing model and CPU kept Launch disabled and sent zero plan requests. |
| Unsupported role and planning | The first and subsequent LiteRT-LM presets still fall back from unsupported Reranking. The planning test rejected a missing model and accepted the matching present model. |
| Earlier repair cases | The Chromium rerun covered the combined Thinking save error, the runtime round trip for Advanced options, and the zero timestamp. The manual port survived the runtime change. |
| Native Embedding draft | Wails used an empty disposable model folder. Switching from llama.cpp to LiteRT-LM kept Embedding and its Download control. Launch stayed disabled. The model folder remained empty. |
| Native Chat and runner detail | A real llama.cpp b12359 Metal runner with Qwen3.5 0.8B GGUF answered “Ready.” Chat kept the final reply after restart. Before the restored runner started, Overview showed Not reported. |
| Linux route picker | Chromium 157.0.8103.78 on kAI Linux amd64 passed against the embedded release. Arrow navigation sent zero route requests. Enter committed the choice and sent one Main route request. |

The macOS arm64 suites passed 56 React and 76 Svelte browser tests.
The unit suites passed 105 React and 111 Svelte tests. Type checking, Go build,
vet, tests, repository validation, OpenAPI, and the desktop lifecycle passed.
The runtime backend suite passed 39 cases and skipped six opt-in physical cases.
The normal React compiler build passed. A scratch compiler-skip fixture failed
the same build. The proxy CORS test passed. The unit adds no route or schema.
The commit, spec, and review logs had no credential-shaped matches.

Computer Use captured the Embedding launch panel, final reply, restored runner
Overview, and Activity Logs inline. WebKit measured a 2560×1440 logical display,
a 2479×1410 work area, and a 1279×820 viewport at 2× scale. The real run used the
existing model folder read-only. The shell, Vite, core listener, and runner exited.

The kAI check used checksum-verified Bun 1.4.4 in scratch. Gateway, Codex, and
Embeddings kept their running process IDs. Test processes exited and remote
scratch was removed. The Linux rerun covered the keyboard case. Windows and
Linux arm64 had no live run.

## Out of scope

- A guard against a send from a second tab or window into the same session. The Svelte UI has the same gap.
- A session that stays `busy` on the server after a sign-out or a closed tab during a reply.
- Styling, primitives, and CSS. WU-33 owns them.
- A route, a request body, or a response body.
- A change to the Svelte UI, except the move of logic into a plain module.

## Commit and push authority

I authorized this on November 19 for every unit of the rebuild plan:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I asked Claude on November 19 to review the finished units and to put the fixes into a corrective spec.
Claude owns the UI plan and wrote this spec from that review.
The rule for the implicit runner, the route line, and the 64 KiB limit are Claude's choices as the owner of the plan. Treat them as decided.
The items that say "Confirm that first" are not confirmed. Record the result of each check.
