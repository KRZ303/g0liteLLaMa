---
id: react-ui-foundation
title: Start the React UI with the toolchain, the theme, and the frame
status: accepted
agent: codex
work-unit: WU-24
depends-on:
  - guided-install
verification:
  - scripts/validate.sh
  - go test ./...
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - bun run ui:test
  - bun run ui:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - bash -n scripts/build-release.sh scripts/build-desktop.sh desktop.sh
  - git diff --check
---
# React UI foundation

## Goal

I can build a React version of the app beside the current UI.
It signs me in, shows the new frame with today's look, and proves the toolchain for the rest of the rebuild.

The Svelte UI stays the shipped UI. This unit changes nothing that I use today.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): the decisions, the query keys, and the rules for every unit.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the target. This spec cites its identifiers.
- [docs/ui/current-ui.md](../../../docs/ui/current-ui.md): the behaviour to carry over. The view `shell` lists the gates under "States".

## Requirements

- **R1.** WHERE a build runs with `G0LITELLAMA_UI=next`, THE SYSTEM SHALL embed the React UI.
- **R2.** WHERE a build runs without that variable, THE SYSTEM SHALL embed the Svelte UI as before.
- **R3.** WHEN no session exists, THE React UI SHALL show the same gate that the Svelte UI shows.
- **R4.** WHEN I am signed in, THE React UI SHALL show the frame with the rail and the top bar.
- **R5.** WHEN I open an address from the layout, THE React UI SHALL show that destination.
- **R6.** WHEN I open an address of today, THE React UI SHALL redirect to its new address.
- **R7.** THE React UI SHALL pass type checks with TypeScript 7 alone.
- **R8.** WHEN the React Compiler skips a component, THE build SHALL report that component.
- **R9.** THE React UI SHALL use the colours, fonts, radii, themes, and accents of the Svelte UI.

## Design

### Directory and scripts

Create the React UI in `ui/`: `ui/index.html`, `ui/src/`, `ui/vite.config.ts`, `ui/tsconfig.json`, `ui/components.json`.
Write the build output to `web/dist`. Do not change `web/assets_embed.go` or the Wails shell.
Run the development server on `127.0.0.1:5173`, the port that the Svelte UI uses.
Keep the production check that `web/vite.config.ts` applies to the development session boundary. Share one copy of it.

Add these scripts to `package.json`:

- `ui:dev` starts the development server.
- `ui:build` builds into `web/dist`.
- `ui:typecheck` runs the TypeScript 7 compiler on `ui/`.
- `ui:test` runs the unit tests under `ui/src`.
- `ui:e2e` runs the Playwright project for the React UI.

Add `ui:typecheck` to `typecheck`.

### Build switch

`G0LITELLAMA_UI=next` selects the React UI. Any other value, or no value, selects the Svelte UI.
Read the variable in `scripts/build-release.sh`, `scripts/build-release.ps1`, `scripts/build-desktop.sh`, and `desktop.sh`.
The core does not read it. The core serves the files that the build embedded.
Put `<meta name="g0litellama-ui" content="react">` in `ui/index.html` and `content="svelte"` in `web/index.html`.
Tests read this tag to confirm which UI a build contains.

### Packages

I verified these versions on the npm registry on November 19.
Verify each version again before you install it. Pin exact versions.

| Package | Version | Use |
| --- | --- | --- |
| `react`, `react-dom` | 19.3.1 | Framework |
| `@vitejs/plugin-react` | 6.3.0 | Vite plugin. It supports Vite 8 and lists the compiler as a peer. |
| `babel-plugin-react-compiler` | 1.0.0 | React Compiler |
| `typescript` | 7.0.2 | Already installed as `@typescript/native`. Use it for `ui/`. |
| `shadcn` | 4.23.0 | Command that adds components |
| `@tanstack/react-query` | 5.108.0 | Data that the server owns |
| `zustand` | 5.1.0 | State that the browser owns across pages |
| `react-router` | 8.5.2 | Addresses |
| `lucide-react` | 1.75.0 | Icons. The Svelte UI uses the same icon set. |

Keep `tailwindcss`, `@tailwindcss/vite`, `vite`, and the three font packages at their current versions.
Do not remove a Svelte package in this unit.

### Open points that this unit settles

Record each result and its reason in this spec before acceptance.

1. **Router.** Use `react-router` unless it cannot give one address to each row of the Addresses table.
2. **Primitive base.** Use the base that the current `shadcn` command installs by default. Record its name.
3. **Compiler report.** Find the supported way to list or reject components that the compiler skips. Use it in `ui:build`.
4. **Lint.** Try `eslint-plugin-react-hooks` 7.1.1 for the compiler rules. Adopt it only if it runs without TypeScript 6. If it does not, record that and rely on point 3.

### State rules

- Read data that the server owns with TanStack Query.
- Keep state that several pages share in the browser in a zustand store.
- Keep navigation state in the address.
- Keep all other state in the component.
- Do not write `useMemo`, `useCallback`, or `memo`. The compiler does that work.

### Shared modules

Import the framework-free modules from `web/src` through one path alias.
`docs/ui/rebuild-plan.md` lists them. Do not copy them and do not change their behaviour.
Do not use `web/src/lib/connection.ts`.

### Events and queries

Subscribe to the event stream once, after sign-in, with the existing `sse.ts` module.
Pass the state revision as the `after` cursor. The Svelte UI starts at revision 0 and replays the full history.
Build the one module that maps events to query keys. Implement the whole table in "Queries And Events" of the plan.
Test each row of that table.
This unit reads three queries: `account`, `health`, and `status`.

### Routes that this unit uses

All routes exist. `…` stands for `/g0litellama/v1`.

| Purpose | Route |
| --- | --- |
| Account state | `GET …/account` |
| Create account, sign in, sign out | `POST …/account`, `POST …/account/login`, `POST …/account/logout` |
| Desktop session | `POST …/desktop/session` |
| Health and status | `GET …/health`, `GET …/status` |
| Open setup steps, for the rail | `GET …/runtime-installs`, `GET …/state/models`, `GET …/state/runners` |
| Events | `GET …/events/stream` |
| Quit, in the fatal state of the desktop app | `POST …/desktop/native/quit` |

### Theme

Create `ui/src/theme.css` from the token layer of `web/src/app.css`.
The token layer is the `@theme` block at the top and the blocks from "Aurora glass" to "Glass surface recipes".
It also includes "Universal Button Hierarchy Tokens" and the aurora background of the shell.
Carry the colours of both themes, the three accents, the fonts, the radii, the panel style, and the background.
Map the tokens to the variables that shadcn/ui components read.
Do not copy a rule that styles one page or one component of the Svelte UI.
Keep the storage keys of the theme and the accent, so that my choice carries over.

### What the React UI shows in this unit

**Gates.** Port the behaviour of the Svelte gates in `web/src/App.svelte`.
They are the core check, the offline, degraded, and fatal states, Create account in the desktop shell, and Sign in in a browser.
Keep the desktop token handoff through `session.ts`.
Carry over the password hint and the rule of eight characters on Create account.
Keep the landing rule of WU-22: at `/`, open `/setup` while a setup step is open.
Do not carry over the narrow layout below 900 pixels (`F-7`).

**Frame.** Build the rail and the top bar of the layout.

- Rail: Runners, Chat, Tools, Library, Settings. Show Setup while a setup step is open.
- Top bar: the page title and the API address with Copy (`F-1`).
- Top bar: the connection pill with the state and Check connection (`F-3`).
- Top bar: the account menu (`F-4`). Sign out works. The other entries open their Settings address.
- Show Search and Activity as disabled controls. WU-25 builds them.
- Build no global inspector (`D-6`).

**Addresses.** Every row of the Addresses table resolves. Every address of today redirects.
Each destination shows one sentence that names the unit that builds it.

**Toast.** Mount the toast area. Copy on the API address shows one toast.

### Tests

- Unit tests under `ui/src` for the event-to-key mapping and the address redirects.
- A Playwright project for the React UI. It builds the release with `G0LITELLAMA_UI=next` and reuses the account fixture of `web/e2e/headless-core.spec.ts`.
- The Svelte unit and Playwright suites stay unchanged and pass.

### Documents

- `AGENTS.md`: state that two UIs exist during the rebuild, where each lives, and which one ships.
- `README.md`: add `ui/` to the structure and the new commands to the verification list.
- `docs/desktop-debugging.md`: add the steps to run the Wails shell against `ui:dev`.
- `g0litellama_ui_analysis_report.md`: add a section for the React UI with actual capture provenance.
- `docs/roadmap.md`: update the WU-24 row.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run.

| Case | Required observation |
| --- | --- |
| Default build | A release built without the variable contains the `svelte` tag. The Svelte Playwright suite passes. |
| React build | A release built with `G0LITELLAMA_UI=next` contains the `react` tag. |
| Sign in | In a browser, the React UI shows Sign in. After sign-in it shows the frame. |
| Create account | In the Wails app on macOS, a fresh home shows Create account. After it, the frame appears. |
| Session loss | A request that returns 401 returns me to the gate. |
| Offline | With the core stopped, the React UI shows the offline state and reconnects when the core returns. |
| Rail | The rail shows the five destinations. Setup shows only while a setup step is open. |
| API address | The top bar shows the API address. Copy puts it on the clipboard and shows a toast (`F-1`). |
| Connection | The pill opens the state and Check connection (`F-3`). |
| Account menu | Sign out ends the session and shows the gate (`F-4`). |
| Addresses | Each row of the Addresses table opens its destination after a reload. |
| Redirects | `/runners`, `/launch`, `/benchmarks`, `/resources`, and `/system` lead to their new addresses. |
| Look | Sign in and the frame match the Svelte UI in colour, font, radius, and panel style. Record both captures for dark and light. |
| Theme carries over | A theme and accent chosen in the Svelte UI apply in the React UI in the same browser. |
| TypeScript | `bun run ui:typecheck` passes. No file under `ui/` needs TypeScript 6. |
| Compiler | The build compiles every component. A test component that breaks a rule makes the build report it. |
| Event stream | The stream request carries a non-zero `after` cursor after the first load. One status event causes one status request. |
| Event table | A unit test covers each row of "Queries And Events" in the plan. |
| Landing | With a setup step open, `/` opens `/setup`. With none open, `/` opens Runners. |
| Desktop lifecycle | `scripts/desktop-lifecycle-e2e.sh` passes for the default build. |

## Implementation tasks

- [x] Verify the package versions and add the React toolchain in `ui/`.
- [x] Add the scripts and the build switch.
- [x] Settle the four open points and record them here.
- [x] Port the theme tokens.
- [x] Build the gates, the frame, the addresses, and the redirects.
- [x] Add the queries and the event-to-key mapping.
- [x] Add the unit tests and the Playwright project.
- [x] Update the documents.
- [x] Verify the React UI in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec.
- [x] Push, then start the acceptance thread. Follow "Execution Loop" in the plan.

## Implementation decisions

- React Router matches all 13 destination addresses and eight redirects. The legacy
  `/launch` redirect uses history state to open the New runner placeholder over Runners.
- The pinned shadcn CLI defaults to `base-nova`, which uses Base UI. Components
  read the carried-over tokens. Sonner loads its stylesheet as a build asset under
  the existing content security policy. The private UI workspace lets the CLI add
  components under `ui/` while Bun keeps one lockfile.
- The React Compiler logs skipped functions with their source locations. Production
  builds fail on compiler errors. An isolated conditional-hook component failed
  the build. An explicit compiler opt-out reported its source line.
- The React UI runs the native TypeScript 7.0.2 checker. ESLint uses the Babel
  TypeScript parser with the React Hooks 7.1.1 rules. An isolated check passed
  without TypeScript installed and rejected a conditional hook.
- The state snapshot establishes the event cursor before dependent reads.
  WebSocket status supersedes an in-flight status request. Event gaps reconcile cached data.

## Deviations

- `F-4` shows Sign out only in a browser. The existing logout route requires a
  browser login session. Wails uses a companion session and keeps the two Settings
  links. The target layout records the browser condition.
- A full core restart clears browser login sessions. The React UI reconnects,
  receives the expired-session response, and shows Sign in. A new sign-in
  restores the workspace.

## Implementer evidence

| Case | Observation |
| --- | --- |
| Default and React builds | `scripts/build-release.sh` built all six targets for both selections. The release HTML reported `svelte` or `react` as selected. The shipped Svelte suite passed all 76 browser cases. |
| Sign in | Both embedded React builds opened Sign in. A browser login returned 204 and opened the frame on Setup. |
| Create account | The fresh macOS Wails development app showed Create account and the eight-character hint. Account creation opened Setup. |
| Session loss | Revoking the browser login caused a real 401. The React UI returned to Sign in. |
| Offline | Stopping the release core displayed Offline. Restart led to Sign in. A new login restored the connected frame. |
| Rail | The five destinations appeared. Fresh data displayed Setup with three open steps. Completed inventory fixtures removed Setup from the rail. |
| API address (`F-1`) | The address used the core origin and `/v1`. Copy showed one toast. The kAI browser smoke confirmed the system clipboard contents. |
| Connection (`F-3`) | The popover opened with its state and Check connection. The browser observed a successful health request. Wails returned to Service connected. |
| Account menu (`F-4`) | The two links opened their Settings addresses. Browser logout returned 204 and showed Sign in. Wails opened Appearance and retained it after reload. |
| Addresses and redirects | The React browser suite opened and reloaded all 13 addresses. It checked all five legacy redirects and three section defaults. `/launch` opened the New runner placeholder over Runners. |
| Look | Playwright captured Sign in and the frame for both implementations in both themes at 1920×1080 and 1× scale. The token and gate material checks matched. |
| Theme carries over | The browser selected the theme and accent in Svelte. It kept them when the same origin served React. |
| TypeScript | `bun run typecheck` passed, including the standalone TypeScript 7 and lint checks for React. |
| Compiler | The production build passed without skip diagnostics. The isolated negative and opt-out component checks reported their source locations. |
| Event stream | The live release subscription sent the revision from `/state` as a non-zero `after` cursor. One committed runner event started one status request. |
| Event table | React unit tests covered every mapping and cache recovery. |
| Landing | The fresh release and native Wails opened Setup at `/`. Completed inventory fixtures opened Runners. |
| Desktop lifecycle | `scripts/desktop-lifecycle-e2e.sh` passed on macOS. It observed one process and one listener, then clean signal shutdown. |

The captures and live platform details are in the
[UI report](../../../g0litellama_ui_analysis_report.md) and the
[desktop receipt](../../../docs/desktop-acceptance.md#november-19-wu-24-react-foundation).
The full validator, Go suite, root type check, and desktop lifecycle passed.
Bun passed 90 Svelte tests and 59 React tests. Playwright passed 76 Svelte
tests and eight React tests on macOS. All eight React tests passed on kAI
with Chromium 157.0.8103.50 and the final Linux amd64 release. The Bash
scripts parsed individually. The whitespace check passed.

The completed Setup inventory and degraded and fatal health responses used
fixtures. No inference or runtime installation was required for this unit.
On kAI, OpenClaw Gateway, kAI Codex, and kAI Embeddings stayed active.
Native Windows and Linux arm64 were outside the run. Windows core targets
were cross-built.

Vite reported a 559 kB minified entry with its default 500 kB warning threshold.
If task detail and its snapshot fallback both fail, the next relevant
refresh updates the cache.

During a native recheck, an accessibility response displayed a token from
the disposable Wails process. Quit invalidated that session. A fresh Vite
process and a fresh app home passed account creation and Setup landing.

## Review round 1

The source paths and line numbers in these reviews refer to the original revisions.
Browse the [public pre-cutover milestone](https://github.com/KRZ303/g0liteLLaMa/tree/425feddde854732150d196f59a32fd06c5d86ce2) for the later source.

**CHANGES_REQUESTED.** Reviewed `9a9141e` against `03e8f5f`.

### Open findings

1. **P2 · Landing.** A Runners navigation flag survives full reloads, while
   a settled Runners page can run the landing check again on a server update.
   With three open steps, select Runners from Setup and reload `/`. The release
   stays on Runners. With complete inventory, open `/` and dispatch a runner
   event that leaves the runner step incomplete. The release redirects to Setup.
   Scope the landing decision to the first authenticated root visit of each
   document. Keep explicit rail navigation and the legacy redirects working.
   Address resolution (`ui/src/addresses.ts:56`) ·
   Rail navigation (`ui/src/Frame.tsx:54`) ·
   Svelte landing check (`web/src/App.svelte:901`)
2. **P2 · Landing.** A failed runtime inventory read blocks Setup even when
   the model and runner queries establish that a step is open. In a fresh
   release home, abort only `GET /g0litellama/v1/runtime-installs` and open `/`.
   The release stays at `/` and shows the retry alert. Open Setup once a known
   step is incomplete. Use the full inventory to calculate the rail count.
   React setup calculation (`ui/src/App.tsx:217`) ·
   Svelte runtime check (`web/src/App.svelte:910`)
3. **P2 · R8 and Compiler.** A file-level `"use no memo"` directive silently
   skips its components. An isolated production build packaged an imported JSX
   probe from such a file and printed no skip diagnostic. The same directive
   inside the function printed a diagnostic. Report or reject file-level compiler
   opt-outs, including `"use no forget"`, and add a regression check.
   Compiler logger (`ui/vite.config.ts:18`)
4. **P3 · Build documentation.** The README says the release builders run
   `web:build` in all cases. Describe the default and the `G0LITELLAMA_UI=next`
   selection at that location. Release build description (`README.md:536`)

### Independent verification

- `GOFLAGS=-count=1 scripts/validate.sh` and `go test ./...` passed. The first
  validator run overlapped the standalone Go suite and hit a fixed-port runner
  test failure. The serial retry passed.
- `bun run typecheck`, `bun run web:test`, and `bun run ui:test` passed. The
  unit totals were 90 Svelte and 59 React. Individual Bash syntax and whitespace
  checks passed. No API, Go core, Wails Go, or Svelte application source changed.
- Both release selections built all six targets. The default HTML marker was
  `svelte`. The opt-in release marker was `react`. `bun run web:e2e` passed 76
  tests. `bun run ui:e2e` passed eight on macOS. The same eight React tests passed
  on kAI Linux amd64 with Chromium 157.0.8103.50. The gateway and Codex services
  were active before and after. Embeddings was inactive before and after.
- Browser checks passed for sign-in, revocation, offline recovery, rail contents,
  connection, account links and logout, all addresses and redirects, and the
  event cursor and status refetch. The offline case returned to Sign in because
  core restart clears browser sessions. The real Chromium clipboard and toast
  passed. Three additional release probes reproduced the landing findings.
- Chromium captures compared both themes and both UIs at 1920×1080 and 1×.
  The gate and frame styles carried over. A light theme and Peony selection
  persisted at the same origin from Svelte to React. Setup completion and
  degraded and fatal health cases used fixtures.
- macOS arm64 Wails development mode passed Create account, Setup with three
  open steps, Check connection, Appearance and authenticated reload. WebKit
  showed the React marker and a cleared fragment. The logical display was
  2560×1440 with a 2477×1410 work area. The webview measured 1280×820 at 2×.
  Captured the empty form and Setup frame inline. Cmd+Q released the listener.
  `scripts/desktop-lifecycle-e2e.sh` passed independently.
- A redacted check found no credential matches in the candidate patch, the
  active spec, or the review logs. The implementer recorded an earlier revoked
  test credential in an accessibility tool response above.
- Windows, Linux arm64, and macOS amd64 were cross-built. Native verification
  covered macOS arm64. No real inference was needed for this unit.

### Implementer repairs and recheck

| Finding | Repair and observed result |
| --- | --- |
| 1. Landing lifetime | An authenticated root visit checks Setup once. An explicit Runners selection stays in place until a full reload. A runner event reopened a step and updated the rail count to one while Runners stayed open. Legacy `/runners` and `/launch` still opened Runners, and `/launch` opened the dialog. |
| 2. Partial inventory | With the runtime inventory request aborted, a known open step took the browser to Setup. Retry restored the runtime read and the rail showed three open steps. The rail displayed the count only after all three reads succeeded. |
| 3. Compiler directives | Production builds reject file-level `use no memo` and `use no forget` with the source location. Build probes verified both errors, a successful build with ordinary source text, and the existing warning for function-level opt-outs. |
| 4. Release documentation | The README describes the default Svelte build and the React opt-in. Both release selections produced the expected HTML marker. |

The three landing regressions failed against `0d165cb` and passed with the
repairs. Wails also exposed a race between account creation and the root
navigation. Account completion keeps the current document at `/` and loads a
fresh root document from a protected deep link. The browser regression signed
in from `/chat` and reached Setup. A fresh Wails account reached Setup.

`GOFLAGS=-count=1 scripts/validate.sh`, `go test ./...`, and `bun run typecheck`
passed. Svelte passed 90 unit tests and 76 Playwright tests. React passed 63
unit tests on macOS and 12 Playwright tests each on macOS arm64 and kAI Linux
amd64. Both release selections built all six core targets. The macOS desktop
lifecycle, individual Bash syntax checks, and `git diff --check` passed. The
React build reported the existing Vite chunk-size warning.

Chromium captured Sign in and the frame for both implementations in dark and
light at 1920×1080 and 1×. Computer Use captured the empty Create account form
and the Runners and Setup frames inline in Wails on macOS arm64. The
[desktop receipt](../../../docs/desktop-acceptance.md#wu-24-landing-repair)
records the native reload and dimensions. The kAI Gateway, Codex, and Embeddings
services were active before and after the run. No services were stopped.
Native Windows and the other cross-built platforms lacked a live run.

## Review round 2

**CHANGES_REQUESTED.** Reviewed `cf2af0a` against `03e8f5f`.

### Open findings

1. **P2 · Offline, Landing, and Event stream.** The first state read can
   exhaust its retries during an outage. After a successful connection
   probe, the query remains in error and the event stream still waits for
   state. In Chromium, the embedded React release showed Service connected
   at `/` after transport returned. It made three state requests and zero
   event requests. Retry setup checks opened Setup and started the stream.
   Retry failed startup reads when a connection probe succeeds.
   Successful connection probe (`ui/src/App.tsx:120`) ·
   Initial state retries (`ui/src/queries.ts:210`)
2. **P2 · Event table and Setup rail.** A `task:create` without a payload
   task ID refreshes the task list. That response can already show a
   runtime task as complete when its queued `task:complete` arrives.
   The completion handler then skips the runtime inventory refresh.
   An observer probe left `installed:false` in the cache after the task
   completed and the fixture began returning `installed:true`.
   Deduplicate refreshes against completions already handled by the
   subscriber. Add a regression case with the snapshot ahead of the stream.
   Completion guard (`ui/src/queries.ts:195`) ·
   Server task ID fallback (`internal/store/reducers.go:725`) ·
   Query rules (`docs/ui/rebuild-plan.md:83`)
3. **P2 · R8 and Compiler.** The production build rejected a JSX probe
   with a conditional hook. Adding either function-level compiler opt-out
   made that build pass without a diagnostic. The compiler emitted
   `CompileError`, while the logger only handles `CompileSkip`.
   Report or reject that outcome with the source location. Add a probe
   that combines a function-level opt-out with the compiler error.
   Compiler logger (`ui/vite.config.ts:32`) ·
   Compiler probes (`ui/src/compiler.test.ts:47`)

### Independent verification

- Both release selections built all six core targets. The embedded HTML
  markers were `svelte` and `react` as selected. `go test ./...`, root type
  checking, individual Bash syntax checks, and `git diff --check` passed.
  Svelte passed 90 unit tests and 76 Playwright tests. React passed 63 unit
  tests and 12 Playwright tests on macOS arm64. The validator passed with
  `GOFLAGS=-count=1` after a serial rerun. The first run shared the generated
  web output with a release build.
- The React suite passed on kAI Linux amd64 with Chromium 157.0.8103.50
  against the same candidate. Gateway and Codex were active before and
  after. Embeddings was inactive before and after. No services were stopped.
- Browser checks covered both build markers, sign-in, session loss, offline
  restart, the rail, connection, account links and sign-out, all addresses
  and redirects, and the event cursor and status refetch. All three landing
  regression cases passed. A separate Chromium run verified the clipboard
  contents and Copy toast. Setup completion and degraded and fatal health
  responses used fixtures.
- Inspected eight Chromium captures of the sign-in gate and frame in both
  UIs at 1920×1080 and 1×. The dark and light themes carried over. Choosing
  Peony in Svelte carried the accent to React at the same origin.
- TypeScript 7 and ESLint passed in a disposable dependency tree without
  TypeScript 6. The compiler accepted all 55 named TSX components. The
  existing file-level opt-out probes passed. No API, Go core, Wails Go,
  embed source, or Svelte application source changed. A count-only scan
  found no credential matches in the candidate commits, spec, or review logs.
- The default macOS desktop lifecycle passed. The React Wails development
  shell and WebKit inspector started, but the Mac was locked. Independent
  inspection, account creation, authenticated reload, and native captures
  remain pending. Native Windows, macOS amd64, and Linux arm64 lacked live runs.

The execution loop stopped at this review because the required Wails
inspection needed an unlocked Mac.

### Implementer repairs and recheck

1. A successful connection probe retries the failed startup snapshot. The
   release test exhausted three state reads. When transport returned, one
   more read opened Setup with three steps and started the event stream.
2. The event subscriber tracks which task completions it handled. When a
   snapshot already held the completed task, the completion event refreshed
   the runtime inventory once and a duplicate caused no second refresh.
3. Production builds report compiler errors with the source location even
   when a function-level opt-out permits the build. The probes cover a
   conditional hook with each opt-out spelling.

The tests reproduced all three findings before the repairs. A fresh macOS
Wails development home opened Create account. Account creation opened Setup,
and WebKit Reload kept the session and returned the three open steps. Computer
Use captured the reloaded frame inline. The
[desktop receipt](../../../docs/desktop-acceptance.md#wu-24-reconnect-repair)
records the native dimensions.

Both release selections built all six core targets. The full validator, Go
suite, type checks, lint, desktop lifecycle, Bash syntax, and whitespace checks
passed. Svelte passed 90 unit tests and 76 Playwright tests. React passed 67
unit tests and 13 Playwright tests on macOS arm64 and kAI Linux amd64. Chromium
recaptured the dark and light sign-in gates and frames for both builds.
Gateway, Codex, and Embeddings stayed active on kAI. Native Windows,
macOS amd64, and Linux arm64 lacked live runs.

## Review round 3

**CHANGES_REQUESTED.** Reviewed `c0174a1` against `287d52b`.

### Open finding

1. **P2 · Offline and Landing.** An outage after the initial `/state`
   response can leave Setup stuck after the connection returns. In two
   Chromium runs against the embedded release, the initial state request
   passed. A transport fault then blocked the three Setup inventory reads
   and the initial event connection. After transport returned, the event
   stream reconnected and the frame showed Service connected. The page
   stayed at `/` with Checking setup steps and Retry setup checks. None
   of the three inventory requests ran again. The manual retry opened
   Setup for the same session. Retry the failed initial inventory reads
   after a successful probe and test the outage after the state response.
   Successful probe (`ui/src/App.tsx:121`) ·
   Setup inventory reads (`ui/src/App.tsx:170`) ·
   Snapshot-only retry (`ui/src/queries.ts:163`) ·
   Query defaults (`ui/src/main.tsx:13`)

### Independent verification

- All three round 2 reproductions passed after the repairs. An outage at
  the first state read recovered Setup and the event stream. A completed
  task in a newer snapshot still triggered one runtime inventory refresh
  from its completion event. Both function-level opt-outs reported the
  conditional hook with its source location. The compiler recorded 55
  successful transformations with no skip or error on the app components.
- The default and React releases built all six core targets and returned
  their expected HTML markers. The validator, Go suite, root type checking,
  Bash syntax, whitespace, and default desktop lifecycle passed.
  Svelte passed 90 unit and 76 browser tests. React passed 67 unit tests
  and 13 browser tests each on macOS arm64 and kAI Linux amd64.
  No kAI services were stopped. Gateway and Codex stayed active.
  Embeddings was inactive before and after.
- The browser suites covered gates, session loss, offline restart,
  addresses, redirects, rail visibility, the account menu, connection
  checks, the event cursor, and the status refetch. A separate run verified
  the actual Chromium clipboard and Copy toast. Complete Setup inventory
  and degraded and fatal health responses used fixtures.
- Inspected eight fresh browser captures of the sign-in gates and frames
  in dark and light at 1920×1080 and 1×. The theme and Peony accent carried
  from Svelte to React at the same origin.
- On macOS arm64, Wails development mode opened Create account in a fresh
  home. The WebKit inspector showed the React marker and a cleared URL
  fragment. Account creation opened Setup with three steps. Check
  connection passed. Runners opened from the rail, and WebKit Reload
  returned to Setup. Appearance stayed open after an authenticated
  reload. Computer Use captured the empty account form and the reloaded
  Setup frame inline. The logical display was 2560×1440. The usable area
  was 2477×1410. The webview bounds were 1280×820 at 2× with the inspector
  closed. Cmd+Q released the core listener. Native Windows, macOS amd64,
  and Linux arm64 lacked live runs.
- The unit changed no API, Go core, Wails Go, embed source, or Svelte
  application source. A count-only scan found no credential matches
  in the candidate commits, the spec, or the review logs.

WU-24 remains active. The execution loop stopped at the third review
with the Setup recovery finding open. WU-25 remains in the inbox.

### Implementer repairs and recheck

The user authorized a fourth WU-24 review. A successful connection probe
retries the active startup snapshot and Setup inventory reads that failed
before loading data. Recovery waits for each pending read before deciding
whether to retry it. The unit test covers a late failure and two overlapping
recovery calls.

The browser regression let the initial state response succeed and then
interrupted all three inventory reads and the event stream. The old release
stayed on Checking setup steps after transport returned. The repaired
release reopened Setup with three open steps and resumed the event stream
without a manual retry.

The native fault test exposed a second timing case. A probe that failed
immediately could return to Offline before React rendered Reconnecting.
The repaired timer now schedules the next probe after each failed attempt.
A separate browser regression reproduced the failure with the old timer
and confirmed that automatic recovery resumed with the repair.

Wails recovered from an 8.5-second injected outage after the initial state
response. Reload from Runners landed on Setup with three open steps.
Computer Use captured the recovered frame inline. The
[native receipt](../../../docs/desktop-acceptance.md#wu-24-post-state-outage)
records the setup and dimensions.

Both release selections built all six core targets. The validator, Go
suite, type checks, lint, desktop lifecycle, Bash syntax, and whitespace
checks passed. Svelte passed 90 unit tests and 76 browser tests. React
passed 68 unit tests and 15 browser tests on macOS arm64. The candidate
also passed all 15 tests on kAI Linux amd64 before a test-only change
isolated cookie resets from the open page in the theme test. No kAI
services were stopped.

## Review round 4

**ACCEPTED.** Reviewed `2a68a65` against `56daa6b`. All findings are closed.

- The release recovered Setup after an outage following the first state
  response. All three inventory reads recovered without user input. Setup
  showed three open steps and the event stream resumed. The second
  regression verified continued polling after an immediate probe failure.
  An independent query observer confirmed one refetch per failed read
  across overlapping reconnect calls.
  Startup recovery (`ui/src/queries.ts:165`) ·
  Retry timer (`ui/src/App.tsx:143`) ·
  Release regressions (`ui/e2e/foundation.spec.ts:197`)
- Both UI selections built all six core targets and served the expected
  HTML markers. The validator, Go suite, root type check, Bash syntax,
  whitespace, and default desktop lifecycle passed. Svelte passed 90 unit
  and 76 browser tests. React passed 68 unit tests and 15 browser tests
  each on macOS arm64 and kAI Linux amd64 against the final candidate.
  Gateway and Codex stayed active on kAI. Embeddings was inactive before
  and after. No services were stopped.
- The browser suites covered the gates, session loss, restart, rail,
  connection, account menu, address and redirect tables, and event cursor
  and status refetch. A separate Chromium run checked the actual clipboard
  and Copy toast. The completed inventory, degraded health, and fatal
  health cases used fixtures. Inspected eight browser captures at
  1920×1080 and 1×. Both themes and the Peony accent carried from Svelte
  to React at the same origin.
- In macOS arm64 Wails development mode, a fresh account opened Setup.
  A temporary Vite transform rejected core API requests for 15 seconds
  after the state response on reload from Runners. The window showed
  Offline and Checking setup, then opened Setup with three steps without
  intervention. Appearance stayed open after an authenticated reload.
  The WebKit inspector showed the React marker and a cleared fragment.
  The logical display was 2560×1440. The usable area was 2477×1410.
  The webview bounds were 1280×820 at 2×. Computer Use captured the empty
  account form and recovered Setup inline. Quit released the core listener.
- The unit changed no API, Go core, Wails Go, embed source, or Svelte
  application source. A count-only scan found no credential matches in
  the reviewed commits, spec, or review logs. Windows, macOS amd64, and
  Linux arm64 were cross-built. Live checks covered macOS arm64 and Linux
  amd64.

## Out of scope

- The content of any destination.
- The Activity panel, the command palette, and toasts for other actions. WU-25 owns them.
- Removal of Svelte, TypeScript 6, or any Svelte file.
- A change to the Go server, an API route, or `API.md`.
- A change to the Svelte UI, except the one meta tag.
- A new colour, font, or radius.

## Commit and push authority

I authorized this on November 19:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I accepted the target layout and the React rebuild on November 19.
I accepted TanStack Query for data that the server owns.
Claude owns the UI plan and wrote this spec from the accepted layout.
The directory name `ui/`, the variable name `G0LITELLAMA_UI`, the shared `web/dist` output, and `react-router` are Claude's choices as the owner of the plan. Treat them as decided.
