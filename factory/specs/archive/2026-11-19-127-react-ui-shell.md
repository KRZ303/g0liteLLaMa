---
id: react-ui-shell
title: Give every action an answer and build the Activity panel and the palette
status: accepted
agent: codex
work-unit: WU-25
depends-on:
  - react-ui-foundation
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
# React UI shell

## Goal

Every click in the React UI answers me.
I see running tasks without opening anything, and one panel holds tasks, events, and logs.
The command palette reaches every address.

This unit also builds the shared parts that every later unit uses for feedback and confirmation.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): the decisions, the query keys, and the rules for every unit.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the target. This spec cites its identifiers.
- [docs/ui/current-ui.md](../../../docs/ui/current-ui.md): the behaviour to carry over. This spec cites its control identifiers.
- The archived WU-24 spec: the settled router, primitive base, and compiler report.

## Requirements

- **R1.** WHEN an action completes or fails, THE SYSTEM SHALL show a toast that names the object and the result.
- **R2.** WHILE a task that a control started runs, THE SYSTEM SHALL show the progress on that control.
- **R3.** WHILE a task runs, THE Activity button SHALL show the count of running tasks.
- **R4.** WHEN a task fails, THE Activity button SHALL show a failure mark until I open the panel.
- **R5.** WHEN I open the Activity panel, THE SYSTEM SHALL show the tabs Tasks and events, and Logs.
- **R6.** WHEN I press Ctrl K or Cmd K, THE SYSTEM SHALL open the command palette.
- **R7.** WHEN an action needs a confirmation, THE SYSTEM SHALL ask in a dialog that Escape and Cancel close.

## Design

### Shared parts

Build these once, in `ui/src`, for every later unit.

| Part | Contract |
| --- | --- |
| Toast function | Takes the object name, the result, and an optional link. A success toast leaves after about four seconds. An error toast stays until I dismiss it. |
| Task progress hook | Takes a task identifier. Returns the state, the percent, the message, and a cancel function. |
| Task button | A button that starts a task, shows its progress in place, and offers Cancel while it runs. |
| Inline error | Shows an error beside the control that caused it. It stays until I act or dismiss it (`FB-3`). |
| Confirmation dialog | Takes a title, one sentence that states the effect, and the confirm word. Escape and Cancel close it (`CF-4`). |
| Mutation helper | Runs a request, shows the toast, and invalidates the query keys that the plan names for that route. |

A form that uses the mutation helper stays open until the server accepts the request (`FB-5`).

### Activity button and panel

Replace the disabled Activity control of WU-24 (`F-2`, `F-6`).

- The button shows the count of tasks in the states `pending` and `running`.
- The button shows a failure mark when a task fails. Opening the panel clears the mark.
- The panel sits at the bottom of the frame. It is closed by default. I can resize it with the pointer and with the arrow keys.
- Keep the storage keys `g0litellama.shell.log-open.v2` and `g0litellama.shell.log-size.v1`.

**Tab Tasks and events.**

- List the tasks from the `tasks` query. Show running tasks first.
- Each row shows the kind, the object, the state, the progress, and Cancel for a pending or running task. Carry over `shell.30`.
- Below the tasks, list the events of the event stream. Keep the last 200. Carry over `shell.31`.
- Omit individual historical event frames over 8 MiB. Keep the later events.
- A selected event shows its action identifier, source, revision, and payload. Pass the payload through `sanitizeStructuredEvidence` from `workspace.ts`.
- Do not build a Local feedback list (`M-08`).

**Tab Logs.**

- Subscribe with `logs.subscribe` through `websocket.ts`. Keep the last 500 lines.
- Carry over the filters for source, stream, level, and text (`shell.33` to `shell.36`).
- Carry over Pause with the count of pending lines, and Clear (`shell.26`, `shell.27`).
- Follow new lines while the view is within 24 pixels of the end.
- A WebSocket status frame sets the data of the `status` query. It starts no other request.

### Command palette

Replace the disabled Search control of WU-24 (`M-11`).

| Group | Entries |
| --- | --- |
| Navigate | One entry for each row of the Addresses table |
| Actions | Open or close the Activity panel. Cycle theme. Cycle accent. Sign out. |
| Entities | One entry for each task. It opens the Activity panel and selects that task. |

- Carry over the keyboard behaviour of `shell.40` and the shortcuts in "Keyboard".
- Show Cmd K on macOS and Ctrl K elsewhere.
- WU-26 adds New runner, the runner entities, and the runner actions.

### Connection

Complete the connection pill of WU-24 (`F-3`).

- Show the state in plain words: Connected, Connecting, Offline, Server error.
- Show in the popover whether the event stream and the log stream are connected.
- Retry an offline core with a delay that grows from 1 second to 30 seconds.
- Retry after an HTTP 5xx with the same delay. The Svelte UI waits for a click.

### Feedback rules

Apply `FB-1` to `FB-5` and `CF-4` in the shared parts.
Later units apply `CF-1` to `CF-3` with the confirmation dialog.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run.

| Case | Required observation |
| --- | --- |
| Toast on success | Sign in, Sign out, Copy, and the palette's Activity actions show a toast with the object and result (`F-1`, `F-4`, `F-5`, `M-11`, `FB-1`). |
| Toast on failure | A failed request shows a readable error toast in both themes. The toast stays until dismissed (`F-5`, `FB-3`). |
| Running count | With one running task fixture, the Activity button shows 1 while the panel is closed (`F-2`, `FB-4`). |
| Failure mark | A failed task fixture marks the button. Opening the panel clears the mark (`F-2`, `FB-4`). |
| Task row | A running task row shows progress and Cancel. Cancel sends one `POST …/tasks/{id}/cancel` (`F-6`, `M-09`, `FB-2`). |
| Events | A new event appears in the list. Reload restores up to 200 recent events within the frame limit. Selecting an event shows a sanitized payload (`F-6`, `M-09`). |
| Logs | Log lines arrive. Each filter reduces the list. Pause holds new lines and shows their count (`F-6`, `M-10`). |
| No reload on status | A WebSocket status frame starts no HTTP request (`F-3`, `F-6`). |
| No Local feedback | The panel has two tabs and no Local feedback list (`F-6`, `M-08`). |
| Panel state | The open state and height survive a reload. Toasts stay within the workspace when Activity resizes (`F-5`, `F-6`). |
| Palette | Cmd K opens the palette in Wails on macOS. Each Navigate entry opens its address (`M-11`, Addresses). |
| Palette task | A task entry opens Activity with that task selected (`M-09`, `M-11`). |
| Confirmation dialog | Escape and Cancel close the dialog. Reopening it during a confirmed request prevents a duplicate (`CF-4`). |
| Form stays open | A form fixture with a failing request stays open and keeps its values (`FB-5`). |
| Reconnect | With the core stopped, the retry delay grows. The UI reconnects when the core returns (`F-3`). |

## Implementation tasks

- [x] Build the shared parts and their unit tests.
- [x] Build the Activity button and the panel with both tabs.
- [x] Build the command palette.
- [x] Complete the connection pill and the retry behaviour.
- [x] Add the Playwright cases for the React UI.
- [x] Update `g0litellama_ui_analysis_report.md` and `docs/desktop-debugging.md`.
- [x] Verify the changed screens in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec.
- [x] Push, then start the acceptance thread. Follow "Execution Loop" in the plan.

## Implementer evidence

The production React build uses the installed Base UI autocomplete and tabs.
Sign-out still reloads the browser and shows its success toast on the sign-in
page. A one-use session storage flag carries that result across the reload.
The core and API contract are unchanged.

| Case | Observation |
| --- | --- |
| Toast on success | Chromium copied the API address and signed out through the real core. The toasts reported `API address copied.` and `Account signed out.` |
| Toast on failure | A fixture returned HTTP 503 on sign-in. The error toast remained after ten seconds and closed on dismissal. |
| Running count | Chromium and native Wails showed one running task while Activity was closed. The task record came from the disposable core. |
| Failure mark | A committed task failure marked the closed Activity button. Opening Activity cleared the mark in Chromium. |
| Task row | Chromium and Wails showed 42% progress, its message, and Cancel. Chromium observed exactly one cancellation POST. The core returned the cancelled state. |
| Events | A real task event appeared through the release core. A separate synthetic stream proved that the event details redact a credential-shaped field. |
| Logs | A WebSocket fixture exercised subscribe, all four filters, Pause, pending count, Follow, Clear, and the 24-pixel follow threshold. Wails showed the filters and empty state while its real log socket was connected. |
| No reload on status | One WebSocket fixture status update started zero HTTP requests in Chromium. |
| No Local feedback | Chromium found exactly the Tasks and events and Logs tabs and no Local feedback list. |
| Panel state | Chromium resized with the pointer and arrows and reloaded. The native pointer resized from 216 to 296 pixels. WebKit Reload preserved the open state and 296-pixel height. |
| Palette | Cmd K opened the focused native webview palette. Chromium opened all 13 addresses and exercised keyboard navigation and shell actions. |
| Palette task | Searching a task in Chromium and Wails opened Activity and selected its task row. |
| Confirmation dialog | Chromium used the desktop recovery fixture to open the Quit confirmation. Escape and Cancel closed it without a Quit request. |
| Form stays open | The failed sign-in fixture retained both fields and kept the form open. Retrying signed in against the release core. |
| Reconnect | The disposable release core stopped and restarted. Probe delays grew and the browser returned to Sign in when the old session expired. Separate HTTP 503 responses retried automatically after about one and two seconds. |

All listed verification commands passed on macOS arm64. `bun run web:test`
passed 90 cases, `bun run ui:test` passed 76, `bun run web:e2e` passed 76, and
`bun run ui:e2e` passed 23. Both six-target release builds passed. The React
Compiler reported no skips or errors. Vite emitted its chunk-size warning.
The browser suites used the matching release binaries through
`G0LITELLAMA_E2E_RELEASE_DIR` and `G0LITELLAMA_E2E_SVELTE_RELEASE_DIR`.
Chromium captured both builds in light and dark at 1920×1080 and 1× scale on
macOS. The material and typography checks matched.

The 23 React Playwright cases also passed on the kAI Linux amd64 container
with Chromium 157.0.8103.50. The run used both embedded Linux releases and
disposable data. No kAI service stopped. Gateway, Codex, and Embeddings
reported active before and after the run. The container scratch was removed.

Computer Use captured the command palette, selected task, cancellation toast,
Logs, connection popover, and reloaded panel inline in macOS Wails.
The display was 2560×1440 logical pixels. The usable area was 2479×1410.
The WebKit viewport was 1279×820 at 2× scale. Cmd Q released the listener.
The native run used a disposable application home and a task fixture.
No native Windows session or physical inference ran.
[Capture steps](../../../docs/desktop-debugging.md#verify-the-react-shell)

## Review round 1

The source paths and line numbers in these reviews refer to the original revisions.
Browse the [public pre-cutover milestone](https://github.com/KRZ303/g0liteLLaMa/tree/425feddde854732150d196f59a32fd06c5d86ce2) for the later source.

**CHANGES_REQUESTED.** Reviewed `1f4d1c9` against `f607a14`.

### Open findings

1. **P2 · `F-6`, `M-09`, `shell.31`.** Activity loses committed events on
   reload. The stream starts after the current snapshot revision, so it
   excludes all events already stored in the core. Chromium and Wails both
   showed an empty event list after reload with the task row still present.
   Restore the last 200 replayed events. Preserve the snapshot cursor for
   query invalidation so historical events do not restart requests.
   React stream (`ui/src/queries.ts:263`) ·
   Svelte subscription (`web/src/App.svelte:758`) ·
   Control inventory (`docs/ui/current-ui.md:53`)
2. **P2 · `F-3`.** The pill can stay Connected while the core is stopped.
   In Chromium, HTTP 503 on the initial state reads blocked the event stream.
   The log stream connected, then dropped when the disposable core stopped.
   The pill stayed Connected and made no health request for 3.5 seconds.
   Trigger a core probe when the log socket drops before the event stream
   connects. Reuse the existing probe guard.
   Initial state gate (`ui/src/queries.ts:245`) ·
   Log socket callback (`ui/src/queries.ts:312`)
3. **P2 · `CF-4`.** Dismissing and reopening a pending confirmation allows
   a duplicate request. Chromium held the Quit response, closed the dialog
   with Escape, reopened it, and confirmed again. Both POSTs reached the
   fixture. Keep the in-flight lock until the request settles. Keep Escape
   and Cancel available to close the dialog.
   Confirmation state (`ui/src/feedback.tsx:91`)
4. **P2 · `F-5`, `FB-1`.** Successful sign-in at `/chat` loses its toast.
   Chromium observed HTTP 204 and the authenticated frame without a toast.
   Signing in from `/` in a fresh browser context showed the expected toast.
   Preserve the result across the deep-link redirect.
   Sign-in result (`ui/src/gates.tsx:69`) ·
   Document replacement (`ui/src/App.tsx:191`)
5. **P2 · `F-5`, `FB-3`.** Error toast descriptions have poor contrast in
   dark mode. Chromium reported `rgb(63, 63, 63)` text over
   `rgba(18, 18, 20, 0.85)` after a failed sign-in. The toaster uses light
   description colors with the app's dark background. Use the effective
   theme for the description and verify it in both themes.
   Toaster (`ui/src/main.tsx:27`) ·
   Theme styles (`ui/src/components/ui/sonner.tsx:29`)
6. **P3 · `M-11`, `FB-1`.** Open Activity and Close Activity run from the
   palette without a toast. Chromium observed both panel transitions and
   confirmed that Cycle theme produced a toast in the same session. Give
   the two palette actions feedback that names Activity and the result.
   Activity command handler (`ui/src/Frame.tsx:218`)
7. **P3 · `F-5`, `F-6`.** The toast overlaps the Activity panel. Wails showed
   the cancellation toast covering the server events area. Anchor toasts
   to the bottom right of the workspace when Activity is open.
   Toaster (`ui/src/main.tsx:27`) ·
   Workspace and panel (`ui/src/Frame.tsx:239`) ·
   Frame layout (`docs/ui/target-layout.md:82`)
8. **P3 · Acceptance criteria.** Most cases omit a layout identifier. Map
   each case to its layout identifier as the rebuild plan requires.
   [Acceptance table](#acceptance-criteria) ·
   Rules for every unit (`docs/ui/rebuild-plan.md:117`)

### Verification

- All frontmatter commands passed on macOS arm64. Svelte passed 90 unit and
  76 browser cases. React passed 76 unit and 23 browser cases. Separate
  Chromium probes reproduced findings 1 through 6 against the embedded
  React release. Both UI selections built all six core targets. The React
  Compiler reported no errors or skips. Vite reported a chunk-size warning.
- The release browser tests covered the task fixture, cancellation, event
  redaction, logs, status frames, panel state, all 13 addresses, confirmation,
  toast dismissal, form retention, and reconnect. The Svelte and React theme
  comparison captured eight images at 1920×1080 and 1× scale on macOS.
- On kAI Linux amd64, Chromium 157.0.8103.50 passed 23 React and four Svelte
  headless cases against the fresh releases. Gateway and Codex stayed active.
  Embeddings was inactive at both checks. No services were stopped.
- On macOS arm64, native Wails development mode showed the running count,
  Cmd K, task selection, cancellation, the log controls, and both streams
  connected. Keyboard resize changed 216 pixels to 248. WebKit Reload kept
  the panel open at 248 pixels, with no server events. Computer Use captured
  the palette, cancellation, Logs, and the reloaded panel inline. WebKit
  reported a 2560×1440 logical display and a 2479×1410 usable area. The
  viewport was 1279×820 at 2× scale. Cmd Q released the listener.
- The unit changed no API, Go, or Svelte source. A count-only scan found no
  credential matches in the commit, spec, or acceptance logs. Live platform
  checks covered macOS arm64 and Linux amd64. Native Windows and physical
  inference were outside the observed coverage.

### Implementer repairs for round 1

| Finding | Repair and observation |
| --- | --- |
| 1 | One event stream restores up to 200 revisions. The startup snapshot remains the boundary for query invalidation. Chromium replayed an 80 KiB event and the following task failure after reload with one state read. A separate test confirmed that a merged Chat event over 8 MiB leaves later history available with one state read. A live registry event refetched status once. WebKit Reload restored the fixture task's Create, Progress, and Cancel events. |
| 2 | Loss of an open log socket triggers a core probe if events are disconnected. Chromium showed Offline after the disposable core stopped while initial state reads returned HTTP 503. |
| 3 | Escape and Cancel close the dialog during a request. Chromium reopened the dialog twice before the response and observed one Quit request. |
| 4 | Sign-in uses a client-side redirect from protected addresses. Chromium reached Setup from `/chat`, retained the failed form's values, and showed `Account signed in.` on retry. |
| 5 | Toast descriptions use the active theme. Chromium measured at least 4.5:1 contrast in dark and light. Wails displayed the same persistent cancellation failure in both themes. |
| 6 | The palette reports `Activity opened.` and `Activity closed.` Chromium and Wails showed both results. |
| 7 | Toasts follow the bottom of the workspace. Chromium measured a gap above Activity before and after resize. Native captures show the error toast above Activity with the panel at 216 and 232 pixels. |
| 8 | Every acceptance case names its target layout identifiers. |

All frontmatter commands passed on macOS arm64. React passed 76 unit tests
and 25 Chromium cases. Svelte passed 94 unit tests and 76 Chromium cases.
Both embedded releases built for all six targets. The React Compiler reported
zero errors or skips. Vite repeated its chunk-size warning.

The kAI Linux amd64 run used Chromium 157.0.8103.50 and both embedded releases.
It passed 25 React cases and four Svelte headless cases with disposable data.
Gateway, Codex, and Embeddings stayed active before and after verification.
The run stopped no services and removed its scratch directory.

Computer Use captured the two error toast states and replayed Activity
inline. The native WebKit viewport was 1279×820 at 2× scale. The display
was 2560×1440 logical pixels with a 2479×1410 usable area. The cancellation
failure came from a one-request fixture. The retry and replay used the
disposable native core. Both test listeners were released. Native Windows
and physical inference remain unverified.
[Capture steps](../../../docs/desktop-debugging.md#verify-the-react-shell)

## Review round 2

**CHANGES_REQUESTED.** Reviewed `397d1a9` against `f607a14`.
Keep WU-25 active until independent review accepts the repairs.
Stop the rebuild chain after WU-25 is accepted and archived.
Leave WU-26 in the inbox.

### Open findings

1. **P2 · `F-6`, `M-09`, `shell.31`.** Wails development loses later
   history after a replay frame exceeds 8 MiB. Chromium used Vite and
   the disposable Wails core on their configured ports. The event request
   returned HTTP 200, but the browser could not read the stream mode.
   Activity showed the task row and omitted its creation event.
   The app made three state reads. Allow the bounded native frame check
   when the response hides the mode. Keep the historical revision guard.
   Overflow gate (`web/src/lib/api/sse.ts:114`) ·
   Core CORS headers (`internal/server/server.go:954`)
2. **P2 · `F-3`.** The core can stop while the pill still shows Connected.
   Chromium returned HTTP 503 for the initial state reads and closed
   each log socket before it could open. After the core stopped, the
   pill stayed Connected for four seconds and sent no account or health
   request. Probe the core during socket retry when neither stream is
   connected. Reuse the probe guard and retry delay.
   Startup state gate (`ui/src/queries.ts:255`) ·
   Socket retry callback (`ui/src/queries.ts:326`)

### Verification

- All frontmatter commands passed on macOS arm64. React passed 76 unit
  tests and 25 Chromium cases. Svelte passed 94 unit tests and 76 Chromium
  cases. Both embedded releases built for all six targets. Vite reported
  the React chunk-size warning.
- The release suites reproduced the repaired behaviours under their fixtures.
  They covered toasts in both themes, task cancellation, event replay and
  redaction, logs, status frames, panel state, all 13 addresses, confirmation,
  form retention, and reconnect. Chromium compared the embedded React and
  Svelte skins at 1920×1080.
- kAI Linux amd64 passed 25 React and four Svelte headless cases against
  the embedded releases with Chromium 157.0.8103.78. The Svelte run used
  a scratch config that omitted the Vite server for headless-only tests.
  Gateway, Codex, and Embeddings stayed active. No services stopped.
- The desktop lifecycle check passed. After the Mac was unlocked, native
  WebKit showed the running count, Cmd K, task selection, and both streams
  connected. The cancellation error stayed above Activity in both themes.
  The retry cancelled the task. The palette reported Activity opened and
  closed. WebKit reload restored the 264-pixel panel and the task events.
- Computer Use captured the palette, error feedback in both themes, and
  replayed events inline. The logical display was 2560×1440. The usable
  area was 2482×1410. The WebKit viewport was 1280×820 at 2× scale.
  Cmd Q released the core listener. The oversized replay finding came from
  Chromium against the Wails core. Native Windows and physical inference
  were outside the observed coverage.
- The unit adds no route and changes no API contract or Svelte component.
  A count-only scan found no credential-pattern matches in the unit
  patches, spec, or local verification logs.

### Implementer recheck

- **`F-6` · Chromium passed.** The cross-origin Vite page could not read
  the stream-mode header. It skipped a 9,831,034-byte historical frame
  and showed the subsequent task creation event with one state read.
  The stream still uses authoritative recovery for an oversized live frame.
- **`F-3` · Chromium passed.** The core stopped after HTTP 503 state reads
  and log sockets that closed before opening. The connection pill changed
  to Offline. The WebSocket client reports each scheduled retry once.
- **`F-6` · Native replay blocked.** On macOS 27.2.1 (26B131), WebKit
  reload showed the task projection and the preceding events. It showed
  the later history only after a subsequent task progress write. The
  oversized frame stayed omitted. A direct HTTP reader received all replay
  frames immediately. The native result matches the withholding behavior in
  [WebKit bug 322545](https://bugs.webkit.org/show_bug.cgi?id=322545).
  Computer Use captured the stall inline. See the
  [capture procedure](../../../docs/desktop-debugging.md#verify-the-react-shell).
- Every frontmatter command passed on macOS arm64. React passed 76 unit
  and 26 browser cases. Svelte passed 95 unit and 76 browser cases. Each
  embedded release built for all six targets. Vite reported the React
  chunk-size warning. This recheck used no native Windows, kAI Linux, or
  physical inference session.

### Native replay repair

- macOS Wails uses a credentialed EventSource for historical replay.
  The client applies the 8 MiB limit before it parses an event payload.
  EventSource assembles the event in WebKit before the app can inspect it.
  At the snapshot, the app resumes fetch from the last validated revision.
  A gap, error, or five seconds without progress also returns to fetch.
  If fetch stalls before reaching the snapshot, replay retries from its
  last validated revision.
- A direct HTTP reader received all five persisted events. The unmodified
  native UI stopped at revision 3 while the core was idle. WebKit's
  EventSource delivered through revision 6 in the same fixture.
- With the repair, two native reloads showed the later task events without
  another write. The second reload omitted 9,831,034-byte and 9,831,035-byte
  frames at revisions 4 and 9 and showed revisions 6 and 11. The inspector
  recorded one state read. A subsequent live event reached revision 12 and
  updated the task to 57%.
- Computer Use captured the replay inline in native Wails on macOS 27.2.1.
  The logical display was 2560×1440. The usable area was 2482×1410.
  The WebKit viewport was 1279×820 at 2× scale.
  Cmd Q released the test listener.
  [Capture steps](../../../docs/desktop-debugging.md#verify-the-react-shell)
- A browser run exposed a sign-in race at a protected address. The frame
  now waits for the router to reach the root after sign-in. The repeated
  deep-link test opened Setup in all 16 runs against the repaired release.
- All frontmatter checks passed on macOS arm64. React passed 76 unit and
  26 browser cases. Svelte passed 100 unit and 76 browser cases. Each
  embedded release built for all six targets. Vite reported the React
  chunk-size warning.

## Review round 3

**ACCEPTED.** Independently reviewed `3d9bb57` against `f607a14`.
The round-two replay and reconnect findings are closed.

### Native macOS verification

- Tested React Vite in Wails development mode on macOS arm64 27.2.1
  (26B131), against a disposable core and account.
- The persisted fixture contained a 9,831,035-byte frame at revision 4.
  A direct stream read returned all five fixture events. Before reload,
  the open Activity stream had reached revision 3 at the observation.
- WebKit Reload kept Tasks and events open at 216 pixels. With the core
  idle, Activity displayed revisions 1, 2, 3, 5, and 6. The task creation
  appeared at revision 6 and the oversized frame at revision 4 was omitted.
- The detached WebKit Inspector showed one startup state request with
  HTTP 200. After that observation, a progress write reached Activity
  as revision 7 and updated the task to 63% without a reload.
- Computer Use captured the replay and live progress inline. The logical
  display was 2560×1440, the work area was 2482×1410, and the viewport was
  1279×820 at 2× scale. Cmd Q released the listener.
  [Capture steps](../../../docs/desktop-debugging.md#verify-the-react-shell)

### Verification

- All nine frontmatter commands passed on macOS arm64. Svelte passed
  100 unit and 76 Chromium cases. React passed 76 unit and 26 Chromium
  cases. The first Svelte browser run used the React release for its
  headless cases. The full rerun used the Svelte release and passed.
- Built the React and Svelte embedded releases for all six targets.
  The browser suites used their matching builds. Chromium captured
  eight sign-in and frame comparisons in light and dark at 1920×1080.
  The React Compiler reported no errors or skips. Vite reported a
  React chunk-size warning.
- The React suite exercised both log-socket disconnect cases, startup
  replay, task feedback, confirmation, palette navigation, and reconnect.
  Acceptance cases cite layout identifiers. The unit adds no routes,
  changes no API contract, and edits no Svelte components.
- A count-only credential scan covered the unit patches, spec, and
  verification logs. Linux evidence is recorded in earlier rounds.
  This round used no native Windows, Linux, or physical inference session.

## Out of scope

- The content of any destination.
- The New runner panel and the runner entries of the palette. WU-26 owns them.
- A change to the Go server, an API route, or `API.md`.
- A change to the Svelte UI.

## Commit and push authority

I authorized this on November 19:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I accepted the target layout and the React rebuild on November 19.
Claude owns the UI plan and wrote this spec from the accepted layout.
The toast durations and the retry delays are Claude's choices as the owner of the plan. Treat them as decided.
