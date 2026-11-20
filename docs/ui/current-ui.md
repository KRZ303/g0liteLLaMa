# Current UI Inventory

This historical inventory records the Svelte UI removed on November 20, 2026.
Six reader agents produced it from the working tree on November 19, while WU-22 was in progress.
It does not cover the recommended-set section that WU-23 added to Setup.
File and line references apply to that state. Read the source at commit `425feddde854` for the exact behaviour.

- The WU-31 control ledger records which behaviour carried over. [target-layout.md](target-layout.md) states what changes.
- Cite a control by its identifier, for example `dashboard.5`.
- The published view with captures is the UI Map: https://claude.ai/artifact/HgJFKRxwbvsHxycJwoVozd

## Views

### Application shell (`shell`)

The frame around every page: rail, top bar, workspace, inspector, Activity & Logs drawer, command palette, launch modal.

- File: `web/src/App.svelte, web/src/app.css`
- Reached from: Always present after sign-in

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `shell.1` | Skip link | Skip to workspace | on keyboard focus | Jump focus to main workspace |  | focus moves to main#main-content (tabindex -1) |
| `shell.2` | Service connection gate | One-time development capability | import.meta.env.DEV && serviceState==='unauthorized' && VITE_G0LITELLAMA_ORIGIN set | Enter one-time desktop capability string |  | none until submit |
| `shell.3` | Service connection gate | Exchange capability | same as input | Exchange capability for session cookie then re-probe | `POST /g0litellama/v1/desktop/session {capability}`<br>`then probeService(true): GET /g0litellama/v1/account, GET /g0litellama/v1/health` | banner text 'Exchanging the one-time development capability.' then probe result |
| `shell.4` | Service banner (snippet) | serviceActionLabel(): 'Retry session' (unauthorized) / 'Reload shell' (fatal) / 'Check co… | serviceState not loading/reconnecting, and not (nativeDesktop && fatal) | fatal: reload page; otherwise re-run probeService(true) | `GET /g0litellama/v1/account`<br>`GET /g0litellama/v1/health` | banner shows reconnecting; on success banner disappears |
| `shell.5` | Service banner (snippet) | Copy diagnostics | nativeDesktop && serviceState==='fatal' | Copy serviceDetail to clipboard |  | inline status 'Diagnostics copied.' or 'Copy is unavailable. Select the diagnostic text above.' |
| `shell.6` | Service banner (snippet) | Quit | nativeDesktop && serviceState==='fatal' | Quit the desktop application | `POST /g0litellama/v1/desktop/native/quit` | app exits; no UI feedback |
| `shell.7` | Navigation rail | Dashboard / Chat / Benchmarks / Setup / Resources / System (one button each) | always; group headings 'Operate' (Dashboard, Chat, Benchmarks) and 'Manage' (Setup, Resources, System) | Switch destination, pushState path |  | Goes to clicked destination. active item highlighted, chevron icon, aria-current=page, topbar title/description change |
| `shell.8` | Top bar | h1: 'Checking setup' while landingPending else activeDestination; p: destination descript… | always (p hidden <=1120px by css) | display only |  |  |
| `shell.9` | Top bar | Service pill: 'Service connected' when online, else the raw serviceState word; tooltip=se… |  | display only (role=status) |  |  |
| `shell.10` | Top bar | Search workspaces and actions [Ctrl K] | always (icon-only <=620px) | Open command palette |  | modal palette dialog, input focused |
| `shell.11` | Top bar | Accent (Bone / Iris / Peony) |  | Choose accent colour |  | UI recolours; activity row 'Accent set to X.' |
| `shell.12` | Top bar | Theme (System / Dark / Light) |  | Choose colour scheme |  | UI recolours; activity row 'Theme set to X.' |
| `shell.13` | Top bar | Open inspector / Close inspector (icon PanelRightOpen/Close, aria-expanded) |  | Toggle inspector panel |  | right column animates 200ms open/closed |
| `shell.14` | Top bar | Open Activity & Logs / Close Activity & Logs (icon PanelBottomOpen/Close, aria-expanded) |  | Toggle bottom activity drawer |  | bottom row animates 200ms |
| `shell.15` | Workspace (main) | 'Checking setup steps…' (aria-live) | landingPending | display only; replaces every non-Chat destination while true |  |  |
| `shell.16` | Workspace (main) | Open command palette (in 'X parity is not implemented yet' panel) | activeDestination not one of the six names (unreachable) | Open palette |  |  |
| `shell.17` | Launch runner modal | Close launch modal (X) | launchModalOpen | Close modal, URL back to /, restore focus |  | dialog closes, focus returns to opener |
| `shell.18` | Launch runner modal | Escape (dialog cancel) | modal open | Same as close |  | dialog closes |
| `shell.19` | Contextual inspector | Resize inspector, N pixels (left edge handle, 44px hit area) | !narrow | Drag to resize width, clamp 280..min(480, innerWidth-560) |  | live width change |
| `shell.20` | Contextual inspector | ArrowLeft / ArrowRight on handle | handle focused | Widen (+16) / narrow (-16) |  | aria-label shows new px |
| `shell.21` | Contextual inspector | Close inspector (X) | inspector open | Close inspector |  | panel collapses |
| `shell.22` | Contextual inspector | Check connection | inspector open | Re-run service probe | `GET /g0litellama/v1/account`<br>`GET /g0litellama/v1/health`<br>`then full snapshot (6 GETs)` | status word and topbar pill change; banner appears while not online |
| `shell.23` | Activity & Logs drawer | Resize Activity & Logs, N pixels (top edge handle) | logsOpen | Drag to resize height, clamp 160..min(360, innerHeight-360) |  | live height |
| `shell.24` | Activity & Logs drawer | ArrowUp / ArrowDown on handle | handle focused | Taller (+16) / shorter (-16) |  | aria-label px |
| `shell.25` | Activity & Logs drawer | Clear activity (ListX icon) | drawer open | Clear local feedback AND durable activity AND selected event |  | both lists show empty state |
| `shell.26` | Activity & Logs drawer | Clear logs (FileX2 icon) | drawer open | Empty raw log buffer and pending buffer |  | 'No buffered raw logs match these filters.' |
| `shell.27` | Activity & Logs drawer | Pause logs / Follow logs (N pending) (Pause/Play icon) | drawer open | Pause appends into pending buffer; resume merges pending (cap 500) and scrolls to end |  | icon swap; announce 'Following live logs.' on resume |
| `shell.28` | Activity & Logs drawer | Close Activity & Logs (X) | drawer open | Close drawer |  | drawer collapses |
| `shell.29` | Activity & Logs drawer | Local feedback: time + tone dot + message rows (max 50), empty text 'No local feedback ye… | drawer open | Display addActivity() messages (aria-live polite) |  |  |
| `shell.30` | Activity & Logs drawer | Cancel / 'Cancelling…' (per pending/running task card) | task.status pending or running; card shows kind · status, detail, progress bar if percent | Request task cancellation | `POST /g0litellama/v1/tasks/{id}/cancel` | 'Task X: cancellation requested.' (warning) + announcement; button text Cancelling… |
| `shell.31` | Activity & Logs drawer | Per durable event row: time, type, rN | durableActivities non-empty (cap 200, replayed SSE events) | Select event to show detail (Action id, Source, Revision, Payload JSON sanitized) |  | detail list appears under list; row .active |
| `shell.32` | Activity & Logs drawer | Show/Hide raw log filters (Search icon + chevron) | drawer open | Expand filter row |  | filters visible |
| `shell.33` | Activity & Logs drawer | Source (All + sources seen + current selection) | logFiltersOpen | Filter raw logs by source; also set to runner:<id> by selectRunner |  | list filters |
| `shell.34` | Activity & Logs drawer | Stream (All + streams seen) | logFiltersOpen | Filter by stream |  | list filters |
| `shell.35` | Activity & Logs drawer | Level (All, trace, debug, info, warn, error, fatal, Unlabeled) | logFiltersOpen | Filter by leading severity label |  | list filters |
| `shell.36` | Activity & Logs drawer | Text (placeholder 'Filter raw logs') | logFiltersOpen | Case-insensitive substring filter on line |  | list filters |
| `shell.37` | Activity & Logs drawer | Raw log rows: 'source · stream · severity' + line; scroll-pinned autoscroll | drawer open | Tail of up to 500 WS log lines; autoscroll while scrolled within 24px of bottom | `ws:logs.subscribe` | empty text 'No buffered raw logs match these filters.' |
| `shell.38` | Command palette | Close command palette (X) | palette open | Close |  | dialog closes; focus restored to trigger element |
| `shell.39` | Command palette | Click on dialog backdrop | palette open | Close when event.target === dialog |  |  |
| `shell.40` | Command palette | Search workspaces, actions, and loaded entities | palette open | Type to filter; ArrowUp/Down move, Enter run, Escape close |  | list refilters; active item scrolls into view |
| `shell.41` | Command palette | Each result row (label, detail, chevron) | matches filter | Hover sets active; click closes palette then runs item.run | `depends on item` | Goes to depends on item. see paletteItems |
| `shell.42` | Command palette | Clear search | no results | Reset query |  | full list returns |

Regions without controls:

- **Account gate (SignIn component)**: features/account/SignIn.svelte rendered with create flag, api=sessionClient (no 401 interceptor), onComplete re-probes service
- **Screen-reader announcer**: statusAnnouncement text set via announce()

States:

- **loading** (accountUsername undefined, accountForm undefined, serviceState 'loading' (initial; or after SignIn complete / dev exchange)): gate-connection with banner 'loading: Checking the local core.' (no buttons)
- **desktop-token-handoff** (URL fragment #g0token=<43 base64url> (consumed and stripped at module load via isNativeSession during script init)): nothing visible; connectService POSTs token as Bearer to /g0litellama/v1/desktop/session to receive HttpOnly cookie before probe
- **offline** (network error from probe (no ApiError)): banner 'offline: Local service cannot be reached. Automatic reconnect is scheduled.' + 'Retry service' button
- **degraded** (ApiError status >= 500 from account or health): banner 'degraded: Service responded with HTTP N. Retry when local recovery completes.' + 'Retry service'
- **fatal** (invalid account response, health body.ok !== true, other ApiError (4xx non-401), or desktop session failure): banner 'fatal: <detail>'; native: Copy diagnostics + Quit; browser: 'Reload shell' button
- **unauthorized-native** (401 with nativeDesktop and accountUsername undefined): banner 'unauthorized: Desktop session expired. Retry after the companion restores access.' + 'Retry session'; plus dev-only capability form when DEV and VITE_G0LITELLAMA_ORIGIN set
- **account-create** (GET /account returns configured:false AND nativeDesktop AND no accountUsername): SignIn with create=true (full page)
- **account-login** (401 on probe, !nativeDesktop, accountUsername undefined): SignIn with create=false (full page)
- **unconfigured-browser** (configured:false but NOT nativeDesktop): falls through to fatal 'The core returned an invalid account response. Reload the shell or restart the core.' (no create form in browser)
- **session-lost** (any workspaceFetch (apiClient/SSE) 401 while signed in, probe 401 while signed in, bfcache pageshow restore, probe reports config…): full page reload
- **landing-check** (landingPending after sign-in at '/'): 'Checking setup' title + 'Checking setup steps…' placeholder in place of workspace

### Sign in / Create account (`signin`)

Full-page form to create the first account (desktop) or sign in (browser)

- File: `web/src/features/account/SignIn.svelte`
- Reached from: Replaces the whole app shell (no rail, topbar) when App accountForm is set, App.svelte:1251-1252
- Reached from: 'create': GET /g0litellama/v1/account returns configured=false AND nativeDesktop true and no signed-in user, App.svelte:927-933
- Reached from: 'login': GET /account fails with 401, user not yet signed in AND not nativeDesktop, App.svelte:973-980
- Reached from: Browser with configured=false: no create form; falls to fatal 'The core returned an invalid account response. Reload the shell or restart the core.' (App.svelte:935-939). Browser users must run 'g0li…
- Reached from: After session loss (401 from any workspace request) endWorkspaceSession reloads the page, App.svelte:384, 388-393

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `signin.1` | Gate card | Username |  | Type username (required, no length rule in UI) |  |  |
| `signin.2` | Gate card | Password |  | Type password; on create must be >= 8 code points; no confirm field, no show toggle |  | Hint under field on create; becomes red alert if violated |
| `signin.3` | Gate card | Create account / Sign in / 'Creating account…' / 'Signing in…' |  | Submit; password cleared immediately; on success run probeService which loads the workspace | `POST /g0litellama/v1/account (create)`<br>`POST /g0litellama/v1/account/login (sign in)`<br>`then GET /account, GET /health, workspace snapshot` | Goes to Dashboard, or /setup when setup incomplete (App.svelte:897-…. Shell appears |

States:

- **create mode** (create true): h1 'Create account', password hint, autocomplete new-password
- **login mode** (create false): h1 'Sign in', no hint
- **pending** (pending true): Inputs and button disabled, button text 'Creating account…' / 'Signing in…'
- **error** (error non-empty): Red alert under fields

### Service connection gate and banner (`service-gate`)

Context for how Account and SignIn are reached: shows connection state, retry, desktop diagnostics, and a development capability exchange.

- File: `web/src/App.svelte`
- Reached from: Shown instead of the shell while accountUsername is undefined and accountForm undefined, App.svelte:1253-1272
- Reached from: The same banner is also shown on top of every workspace when serviceState is not online, App.svelte:1391, 1225-1249

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `service-gate.1` | Service banner | Retry session / Reload shell / Check connection / Retry service (by state) | state not loading/reconnecting and not (native + fatal) | fatal: reload page; others: probeService(true) | `GET /g0litellama/v1/account`<br>`GET /g0litellama/v1/health` | Banner changes |
| `service-gate.2` | Service banner | Copy diagnostics | native desktop and fatal | Copy serviceDetail text to clipboard |  | 'Diagnostics copied.' |
| `service-gate.3` | Service banner | Quit | native desktop and fatal | Quit the desktop app | `POST /g0litellama/v1/desktop/native/quit` | Goes to app exits. App closes |
| `service-gate.4` | Development capability exchange | Exchange capability | see region | Exchange a one-time capability for a desktop session cookie, then reprobe | `POST /g0litellama/v1/desktop/session` | Goes to shell or sign-in. 'Exchanging the one-time development capability.' |

States:

- **unauthorized desktop** (401 on first probe in native shell): 'Desktop session expired. Retry after the companion restores access.' with Retry session
- **offline** (network error): 'Local service cannot be reached. Automatic reconnect is scheduled.' retry after 1500 ms
- **degraded** (HTTP 5xx): 'Service responded with HTTP N. Retry when local recovery completes.'
- **fatal** (invalid account/health response or session setup failure): 'The desktop session could not be established. Restart the desktop shell.' or invalid account/health text

### Setup (`setup-page`)

First-run page: set storage folders, see host checks (uv, hardware, runtime candidates), and a 3-step checklist linking to Resources and Launch.

- File: `web/src/features/setup/Setup.svelte (+ setup.ts; embeds web/src/features/resources/Storage.svelte)`
- Reached from: Rail item 'Setup' (group Manage, path /setup, App.svelte:167-173)
- Reached from: Automatic redirect on first connection at '/' when setup is incomplete: no present model, OR no runner, OR no installed runtime (App.svelte:897-913)
- Reached from: Command palette 'Setup' (App.svelte:1054-1061)
- Reached from: Reload at /setup

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `setup-page.1` | Load error | Retry | loadError | Reload setup data | `GET /g0litellama/v1/host-configuration`<br>`GET /g0litellama/v1/runtime-installs`<br>`GET /g0litellama/v1/models` | Content replaces error |
| `setup-page.2` | Storage (shared Storage component) | '<Field label> path' input | each card | Edit path |  |  |
| `setup-page.3` | Storage (shared Storage component) | Browse… | onBrowse provided (native desktop only) | Open native directory picker; if a path is chosen, save it immediately | `PATCH /g0litellama/v1/host-configuration` | Activity '<Label> saved for next start.' + announce 'Storage path saved for next start. Existing files stay in place.' |
| `setup-page.4` | Storage (shared Storage component) | Save next start / Saving… | each card | Persist the path for next start | `PATCH /g0litellama/v1/host-configuration` | as browse |
| `setup-page.5` | Storage (shared Storage component) | Quit | restartRequired AND onQuit provided (native desktop only) | Quit the desktop application so new paths apply on restart | `native bridge quitApplication` | App exits |
| `setup-page.6` | Checks | Install uv | missingUV | Open https://docs.astral.sh/uv/getting-started/installation/ in a new tab |  | Goes to external site.  |
| `setup-page.7` | Steps | Open Resources (steps 1 and 2) |  | Navigate to Resources page |  | Goes to Resources page. page changes |
| `setup-page.8` | Steps | Open Launch (step 3) |  | Open the Launch modal (over Dashboard) | `GET /g0litellama/v1/launch/discovery` | Goes to Launch modal over Dashboard (leaves Setup). modal opens |

States:

- **loading** (resources undefined and no loadError): 'Loading setup…'
- **load error** (loadError): alert + Retry
- **hardware loading** (snapshot undefined): 'Loading hardware inventory…' in Checks; steps 2-3 computed as not done
- **no hardware inventory** (hardwareSummary empty): 'No hardware inventory reported.'
- **reload on task change** (task id:status signature changes): Silent refetch of host-configuration, runtime-installs, models
- **restart required** (any storage setting restartRequired): Notice and (desktop) Quit button; 'Restart required' badge per card

### Dashboard (command center) (`dashboard`)

Single operations page: show host hardware, runtime install/backend readiness, per-role route selection, and the runner table with inspector.

- File: `web/src/features/command-center/CommandCenter.svelte`
- Reached from: Rail item 'Dashboard' (App.svelte:1298-1305, path '/')
- Reached from: Default landing destination after sign-in when setup is complete (App.svelte:212, 944-947, 897-913)
- Reached from: Command palette 'Dashboard' / runner entity / task entity (App.svelte:1054-1061, 1133-1151)
- Reached from: navigatePath('/runners') and URL /runners both redirect here (App.svelte:509-529, 856-859)
- Reached from: URL /launch also sets activeDestination=Dashboard and opens the Launch modal over it (App.svelte:511-516, 540-550)
- Reached from: After a launched runner is ready (App.svelte:869-873)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `dashboard.1` | Routes by role (Main agent / Embeddings / Reranki… | '<Role> runtime' select (options 'Choose runtime' + runtimes) | always per role | Sets selection.runtime; if exactly one present model matches runtime+role it is auto-chosen, else model cleared. |  | Custom overlay span shows chosen label (or 'Choose runtime' placeholder) |
| `dashboard.2` | Routes by role (Main agent / Embeddings / Reranki… | '<Role> model' select (options 'Choose model' + models) | always per role | Sets selection.modelId and also overwrites runtime with the model's runtime. |  | Overlay span shows raw model id (not the filename shown in the option list) |
| `dashboard.3` | Routes by role (Main agent / Embeddings / Reranki… | X button (aria-label 'Clear <Role> selection') beside runtime select | selection.runtime non-empty | Clears both runtime and model for the role. |  | Selects reset to placeholders; action button disappears |
| `dashboard.4` | Routes by role (Main agent / Embeddings / Reranki… | X button (same aria-label 'Clear <Role> selection') beside model select | selection.modelId non-empty | Identical to the runtime clear button: clears both runtime and model. |  | same as above |
| `dashboard.5` | Routes by role (Main agent / Embeddings / Reranki… | 'Start' / 'Use' / 'Active' | selection.runtime AND selection.modelId both set | 'Use': re-route the role to the matching runner. 'Start': opens the Launch modal pre-seeded with {role, runtime, modelId}; it does NOT start anything by itself. | `POST /g0litellama/v1/runners/{id}/route (Use)`<br>`GET /g0litellama/v1/launch/discovery (Launch mounts and discovers, Start)` | Goes to Start: Launch modal (URL /launch); Use: stays. Use: activity 'Runner <id>: route accepted.' + screen-reader announcement; header 'Route:' updates after refresh; Start: modal opens |
| `dashboard.6` | Runners header with runtime buttons | 'Launch llama.cpp' / 'Install llama.cpp' / 'Launch LiteRT-LM' / 'Install LiteRT-LM' | always (two buttons) | Installed: open Launch modal with {runtime}. Not installed: leave Dashboard and go to Resources page with that runtime focused. | `Launch: GET /g0litellama/v1/launch/discovery (inside modal)`<br>`Install: none here (Resources page performs install)` | Goes to Launch modal / Resources page. Modal opens or page changes; activity 'Opened Resources.' |

Regions without controls:

- **Loading placeholder**: Text 'Loading dashboard evidence…' (aria-live polite)
- **This machine**: Header 'This machine' + 'Local hardware inventory'. Definition list of 4 rows: OS (os + osVersion, detail=architecture), CPU (cpu.model, detail '<n> logical cores'), GPUs (names joined ' · ', detail vendors), NPUs (accelerators whose id/name/kind contains npu…
- **Runtime readiness (llama.cpp, LiteRT-LM)**: Header with runtime label and badge: 'Checking' (discovery not loaded, no error, and not installed per readiness), 'Installed', or 'Missing'. List of backends for that runtime from readiness: backend name + state text; row class available/muted/unsupported; t…
- **Runners table + inspector (embedded component)**: Renders Runners.svelte with snapshot, selectedID, logs, busy/error/task maps; full detail in views runners-table and runner-inspector.

States:

- **loading** (snapshot undefined): 'Loading dashboard evidence…'
- **landing check** (App landingPending true (first connection at '/')): App replaces the page with 'Checking setup steps…' and heading 'Checking setup'; may redirect to /setup
- **runtime badge Checking** (discovery not loaded, no discovery error, runtime not installed by readiness): badge 'Checking'
- **discovery failed** (discoveryError non-empty): No inline message. Only activity log entry 'Dashboard runtime discovery failed: ...' (warning); badges use readiness fallback; buttons enabled
- **no backend evidence** (no readiness backends for a runtime): 'No backend evidence' / 'unknown'
- **no active route** (snapshot.routes[role] empty): 'No active route'
- **partial hardware** (hardware fields missing): 'N/A' (dimmed)

### Runner table (`runners-table`)

Sortable list of all runners with quick restart/stop/delete and selection for the inspector.

- File: `web/src/features/runners/Runners.svelte`
- Reached from: Embedded in Dashboard runners ledger (CommandCenter.svelte:289). Runners.svelte is used nowhere else in my slice (no standalone Runners page; /runners redirects to Dashboard, App.svelte:520-525).

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `runners-table.1` | Runner table | Column header buttons: State, Role, Runner ID, Model, Runtime, Backend, Health |  | Sort by that column; click again toggles ascending/descending; arrow shown via CSS ::after. 'Actions' header is not sortable. |  | aria-sort + arrow glyph |
| `runners-table.2` | Runner table | Runner ID button (text = runner id) | each row | Select runner: opens/updates inspector, resets edit mode, falls back to overview tab if current tab unavailable; ALSO sets the global Activity & Logs source filter to this runner. |  | Row highlight (accent bar), inspector content swaps |
| `runners-table.3` | Runner table | Restart (aria-label 'Restart <id>') | runner.launch (managed runner) | Restart runner. Does not select the row. | `POST /g0litellama/v1/runners/{id}/restart` | Activity 'Runner <id>: restart accepted.' + SR announce; button disabled while in flight/task active |
| `runners-table.4` | Runner table | Stop (aria-label 'Stop <id>') | runner.launch AND state in running/starting/restarting | Stop managed runner | `POST /g0litellama/v1/runners/{id}/stop` | Activity 'Runner <id>: stop accepted.' |
| `runners-table.5` | Runner table | Delete (aria-label 'Delete <id>') | shown INSTEAD of Stop whenever the runner is not live-managed (includes external runners, stopped, created, e… | Open the close-confirmation dialog; on confirm calls the 'close' action (same as the inspector 'Close' button). | `POST /g0litellama/v1/runners/{id}/close (after confirm)` | Dialog opens |

States:

- **loading** (snapshot undefined): 'Loading runner projection…'
- **empty** (no runners): table row 'No runners.' (colspan 8; table has 8 columns)
- **row busy** (busyByRunner[id] set or active task for runner): Row action buttons disabled (no spinner or text on row)

### Runner inspector (selected runner) (`runner-inspector`)

Per-runner lifecycle controls, task progress, overview, configuration/edit, capabilities and runner-scoped logs.

- File: `web/src/features/runners/Runners.svelte`
- Reached from: Click a Runner ID in the table (Runners.svelte:205)
- Reached from: Command palette runner entity -> selectRunner + navigate Dashboard (App.svelte:1139-1142)
- Reached from: After a launch completes (App.svelte:869-873)
- Reached from: Auto-cleared if the selected runner disappears (App.svelte:674-681)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `runner-inspector.1` | Lifecycle controls | Start |  | Start the runner | `POST /g0litellama/v1/runners/{id}/start` | '<action> request in progress…' note; task card; activity 'Runner <id>: start accepted.' |
| `runner-inspector.2` | Lifecycle controls | Stop |  | Stop the runner | `POST /g0litellama/v1/runners/{id}/stop` | as insp-start |
| `runner-inspector.3` | Lifecycle controls | Restart |  | Restart the runner | `POST /g0litellama/v1/runners/{id}/restart` | as insp-start |
| `runner-inspector.4` | Lifecycle controls | Route |  | Make this runner the active route for its own role | `POST /g0litellama/v1/runners/{id}/route` | activity 'Runner <id>: route accepted.' |
| `runner-inspector.5` | Lifecycle controls | Edit |  | Switch inspector to Configuration tab in edit mode; prefill model, backend, device, host, port, restart policy; command line left blank |  | Goes to Configuration tab. Form appears |
| `runner-inspector.6` | Lifecycle controls | Close |  | Open close-confirmation dialog | `POST /g0litellama/v1/runners/{id}/close (after confirm)` | Dialog opens |
| `runner-inspector.7` | Runner task card | Cancel task / Cancelling… | task status pending/running | Cancel the runner task | `POST /g0litellama/v1/tasks/{id}/cancel` | activity 'Task <id>: cancellation requested.' (warning) |
| `runner-inspector.8` | Tab strip | overview / configuration / capabilities / logs | capabilities tab only when non-empty | Switch panel. ArrowLeft/Right wrap, Home/End jump, focus follows. |  | underline on active tab |
| `runner-inspector.9` | Configuration tab (edit form) | Model ID | editing | text |  | aria-invalid when error mentions Model |
| `runner-inspector.10` | Configuration tab (edit form) | Backend | editing | text |  | aria-invalid |
| `runner-inspector.11` | Configuration tab (edit form) | Device | editing | text |  |  |
| `runner-inspector.12` | Configuration tab (edit form) | Host | editing | text |  |  |
| `runner-inspector.13` | Configuration tab (edit form) | Port | editing | text |  | aria-invalid |
| `runner-inspector.14` | Configuration tab (edit form) | Restart policy | editing | select |  |  |
| `runner-inspector.15` | Configuration tab (edit form) | Command-line override | editing | Optional argv replacement string (sent as commandLine only if non-blank) |  |  |
| `runner-inspector.16` | Configuration tab (edit form) | Save changes | editing | Validate, then PATCH the runner and leave edit mode immediately (does not wait for result) | `PATCH /g0litellama/v1/runners/{id}` | 'patch request in progress…', activity 'Runner <id>: patch accepted.' |
| `runner-inspector.17` | Configuration tab (edit form) | Cancel | editing | Leave edit mode |  | read view returns |

Regions without controls:

- **No selection**: 'Select a runner for real configuration and control evidence.'
- **Header**: Eyebrow 'Selected runner', runner id (h2), right text '<state> · <health or 'unknown health'>'
- **Operation note, error, external-runner restriction**: '<action> request in progress…' (role=status); '<error> Check the runner detail and resources, then retry the control.' (role=alert); 'External runner: lifecycle and configuration controls are unavailable. Route and Close remain available.'
- **Overview tab**: Definition list: Endpoint ('External endpoint hidden' / 'Managed port N' / 'Managed port not reported'), PID, Health check (lastHealthCheck or 'Not reported'), Health failures, Restart ('<policy/not reported> · N attempts'), Log sequence, Detail (detail / las…
- **Configuration tab (read view)**: Model, Command (redacted argv joined by spaces; or 'Server did not expose a local command.' / 'External endpoint; no local command applies.'), Endpoint.
- **Capabilities tab**: key/value definition list of runner.capabilities
- **Logs tab**: List '<stream> <line>' for global log buffer entries with source === 'runner:<id>'. Empty: 'No buffered logs for this runner.' No filter, search, clear, pause or follow controls here.

States:

- **no selection** (selected() undefined): 'Select a runner for real configuration and control evidence.'
- **external runner** (runner.launch false): Start/Stop/Restart/Edit disabled; note about restrictions; table shows Delete instead of Stop and no Restart
- **busy** (busyByRunner[id] or active task): All controls disabled, 'N request in progress…', task card with Cancel task
- **action error** (actionErrors[id]): Red alert line; cleared when the next action for that runner starts
- **edit validation error** (validationError): Inline alert in form

### Close runner confirmation (`runner-close-dialog`)

Confirm removal of a runner (route removed, managed process stopped).

- File: `web/src/features/runners/Runners.svelte`
- Reached from: Row 'Delete' button
- Reached from: Inspector 'Close' button

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `runner-close-dialog.1` | Dialog | Close runner | dialog open | Dismiss dialog, restore focus to trigger, then call close action | `POST /g0litellama/v1/runners/{id}/close` | Activity 'Runner <id>: close accepted.'; row disappears; activity 'Runner X is no longer present. Selection cleared.' |
| `runner-close-dialog.2` | Dialog | Keep runner | dialog open | Dismiss |  | Dialog closes, focus returns |
| `runner-close-dialog.3` | Dialog | Escape key | dialog open | Dismiss (same as Keep runner) |  |  |

States:

- **open** (closeID set): modal with two buttons

### Launch runner modal + wizard (`launch-modal`)

Guided 3-step launch of a runner: choose role+model, choose runtime/backend/variant/device/port/options, review server plan and launch, with profile save/reset and port-recovery.

- File: `web/src/features/launch/Launch.svelte (wrapper dialog in web/src/App.svelte:1508-1532)`
- Reached from: Dashboard role action 'Start' (preset role/runtime/model) CommandCenter.svelte:191
- Reached from: Dashboard 'Launch llama.cpp'/'Launch LiteRT-LM' buttons (preset runtime) CommandCenter.svelte:284
- Reached from: Command palette action 'Launch runner' (App.svelte:1095-1102)
- Reached from: Setup step 'Open Launch' (navigatePath('/launch'), App.svelte:851-855) - note this also switches the page behind the modal to Dashboard
- Reached from: Direct URL /launch (App.svelte:511-516); also reachable via popstate
- Reached from: Chat onNavigate (App.svelte:1413) and System onNavigate (1484) may pass '/launch' (not read here)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `launch-modal.1` | Modal header | X (aria-label 'Close launch modal') | modal open | Close modal, reset preset, URL back to '/', focus returns to the opener. No confirm even if a plan/launch is in progress. |  | Goes to Dashboard. Modal closes |
| `launch-modal.2` | Modal header | Escape | modal open | Same as X |  |  |
| `launch-modal.3` | Loading / fatal error / inline error / discovery… | Retry discovery | selection or discovery undefined after load | Reload discovery | `GET /g0litellama/v1/launch/discovery` | Loading text |
| `launch-modal.4` | Step 1: Choose a role and local model | Role |  | Set role; clear model if not valid for role; re-apply stored profile for runtime/backend/device/role; discard plan | `(auto) POST /g0litellama/v1/launch/plans once step 2 complete` | Model hint updates; review section re-plans |
| `launch-modal.5` | Step 1: Choose a role and local model | Runtime (read-only output) |  | Display only. Runtime cannot be changed inside the wizard; to change it the user must close the modal and use a Dashboard runtime button or pick a model from a different runtime when select… |  |  |
| `launch-modal.6` | Step 1: Choose a role and local model | Local model |  | Set modelId; if model's runtime differs from the selection runtime (only possible when runtime is empty) switch runtime and clear backend/variant/device; reveals step 2 | `(auto) POST /g0litellama/v1/launch/plans` | Hint: 'No downloaded <role> models are available.' or 'Only service-discovered compatible local models are listed.' |
| `launch-modal.7` | Step 2: Choose runtime and device | Backend | step 2 | Set backend; clear variant/device; reapply profile; discard plan | `(auto) POST /g0litellama/v1/launch/plans when complete` |  |
| `launch-modal.8` | Step 2: Choose runtime and device | Installed variant | selection.runtime === 'llamacpp' | Set variant; auto-pick first verified device; reapply profile | `(auto) POST /g0litellama/v1/launch/plans` | Red field-error text under the select when the variant has an error |
| `launch-modal.9` | Step 2: Choose runtime and device | Device | selected variant has >=1 device (litert has no variant select; devices() reads variant() which requires selec… | Set device; reapply profile | `(auto) POST /g0litellama/v1/launch/plans` |  |
| `launch-modal.10` | Step 2: Choose runtime and device | Offload | step 2 (all runtimes) | Set offloadMode and discard plan | `(auto) POST /g0litellama/v1/launch/plans` |  |
| `launch-modal.11` | Step 2: Choose runtime and device | Choose an available port automatically | step 2 | Toggle automatic port; enables/disables manual port input | `(auto) POST /g0litellama/v1/launch/plans` |  |
| `launch-modal.12` | Step 2: Choose runtime and device | Manual port (aria-label) | step 2 | Set port; replan debounced 300ms | `(auto, debounced) POST /g0litellama/v1/launch/plans` | Step 3 shows 'Preparing launch plan…' |
| `launch-modal.13` | Step 2: Choose runtime and device | Advanced options (disabled button) | selection.backend === '' | Placeholder until a backend is chosen |  |  |
| `launch-modal.14` | Step 2: Choose runtime and device | Save profile | step 2 | Persist current choices (without port) as the profile for runtime+backend+device+role; local profile list updated; plan discarded and replanned | `POST /g0litellama/v1/launch/profiles` | Inline live text 'Selected profile saved.' + activity success |
| `launch-modal.15` | Step 2: Choose runtime and device | Reset selected profile | step 2 | Delete stored profile for runtime+backend+device+role; reload discovery; selection reapplied from remaining profiles | `POST /g0litellama/v1/launch/profiles/reset`<br>`GET /g0litellama/v1/launch/discovery` | 'Selected profile reset to server defaults.' + activity success |
| `launch-modal.16` | Advanced options disclosure | Filter flags… (aria-label 'Filter advanced options') | more than 3 applicable options | Filter cards by long/short/id/description substring |  | '<n> of <m> options shown.' (sr-only); empty: 'No advanced options match "<q>".' |
| `launch-modal.17` | Advanced options disclosure | <option.id> select: Use default / On / Off | option.kind === 'bool' and id not vision-on-cpu/audio-on-cpu | Set override 'true'/'false' or clear | `(auto) POST /g0litellama/v1/launch/plans` |  |
| `launch-modal.18` | Advanced options disclosure | <option.id> select: Use default + enum values | option.kind === 'enum' | Set override | `(auto) POST /g0litellama/v1/launch/plans` |  |
| `launch-modal.19` | Advanced options disclosure | <option.id> input (number for int, text for string) | option.kind int/string | Set override on each keystroke; replan debounced 300ms; empty clears override | `(auto, debounced) POST /g0litellama/v1/launch/plans` | Step 3 shows preparing text |
| `launch-modal.20` | Advanced options disclosure | <option.description> checkbox (vision-on-cpu, audio-on-cpu) | options vision-on-cpu / audio-on-cpu applicable | Set override 'true' or clear | `(auto) POST /g0litellama/v1/launch/plans` |  |
| `launch-modal.21` | Advanced options disclosure | Remove catalog default | option.defaultText non-empty AND selection.runtime === 'llamacpp' | Add/remove option id in removedDefaults; removing also clears any override | `(auto) POST /g0litellama/v1/launch/plans` |  |
| `launch-modal.22` | Step 3: Review the server plan | Copy command | plan exists | Copy plan.displayCommand to clipboard |  | 'Command copied.' |
| `launch-modal.23` | Step 3: Review the server plan | Launch Runner / Launching… | plan exists | Submit the opaque plan id; verify returned runnerId equals planned spec.id; track the returned task; refresh workspace | `POST /g0litellama/v1/launches` | Goes to On task completed and runner present: closes modal, selects…. Activity 'Launch accepted for <id>.'; Launch task card; later 'Runner <id> launched.' + announcements |
| `launch-modal.24` | Launch task card | Cancel launch / Cancelling… | task undefined, pending or running | Cancel launch task | `POST /g0litellama/v1/tasks/{id}/cancel` | activity warning 'Task <id>: cancellation requested.' |
| `launch-modal.25` | Launch task card | Review and plan again | task failed or cancelled | Clear launch mutation and plan; auto-replan | `(auto) POST /g0litellama/v1/launch/plans` |  |

Regions without controls:

- **Progress list (Role & model / Runtime & device / Review & l…**: Ordered list 3 steps with check marks; active/complete states.

States:

- **loading** (loading true): 'Discovering installed runtimes, models, and verified devices…'
- **api missing** (api undefined): error 'Launch discovery is unavailable until the local service connects.' with Retry discovery
- **discovery error** (discover() throws): error message or 'Launch discovery failed.' + Retry discovery
- **no models** (models() empty): 'No downloaded <role> models are available.'
- **step 2 hidden** (modelId empty): Only Step 1 card
- **step 3 hidden** (step 2 incomplete): Only steps 1-2
- **planning** (planning or planQueued): 'Preparing launch plan from current server evidence…'
- **plan blocked** (plan.blockers non-empty): blocker list; Launch Runner disabled
- **plan warnings** (plan.warnings non-empty): warning list; launch still allowed
- **plan error** (planning failed): red alert with message or 'Launch planning failed.'; auto-replan suppressed while error non-empty
- **launch pending/running** (launchMutation set, task pending/running): task card with Cancel launch; Launch Runner disabled
- **launch completed** (task completed AND runner present in snapshot): Modal auto-closes and Dashboard selects the new runner
- **launch failed/cancelled** (task failed/cancelled): Task error text + 'Review and plan again'

### Restricted port recovery dialog (`launch-recovery-dialog`)

Ask for confirmation to free a busy port by cleaning up a recognized stale runner process, or skip to another port.

- File: `web/src/features/launch/Launch.svelte`
- Reached from: Plan response with recovery candidate; plan with blockedPort that matches GET /launch/recovery candidate; plan error body containing recovery/candidate (Launch.svelte:305-324, 450-464)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `launch-recovery-dialog.1` | Recovery dialog | Confirm cleanup | recovery.killable | Ask server to clean up the recognized process on that port, then replan | `POST /g0litellama/v1/launch/recovery/{confirmationId}`<br>`POST /g0litellama/v1/launch/plans` | Activity warning 'Confirmed cleanup for port N.' + announce |
| `launch-recovery-dialog.2` | Recovery dialog | Skip and choose another port |  | If plan already has a safe fallback port keep it; else set portAuto=true, port=0 and replan | `POST /g0litellama/v1/launch/plans (unless fallback already in plan)` | announce 'Kept the server-selected fallback port N.' when applicable |
| `launch-recovery-dialog.3` | Recovery dialog | Escape | dialog open | Blocked: oncancel preventDefault; no close button either |  |  |

States:

- **killable** (candidate.killable): Confirm cleanup + Skip
- **not killable** (!killable): Only Skip; evidence text 'Not eligible for cleanup' if no reason

### Chat (`chat`)

Runner-targeted text conversations. Sessions are stored by the core; the browser orchestrates each completion by calling the runner chat route and persisting progress back with PATCH.

- File: `web/src/features/chat/Chat.svelte`
- Reached from: Left rail button 'Chat' (group Operate, path /chat) -> navigate('Chat') App.svelte:145-159,1297-1305,531
- Reached from: Command palette 'Navigate > Chat' App.svelte:1054-1062
- Reached from: Direct URL /chat -> setDestinationFromPath App.svelte:509-529
- Reached from: Chat is mounted lazily on first visit, then kept mounted with display:none + inert while another page is active (generation survives navigation) App.svelte:307,1399-1415

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `chat.1` | Conversation tabs | <session label> (aria-label = label) | one per session | Switch to that session locally, scroll transcript to bottom, tell the server it is the active session | `POST /g0litellama/v1/chat/sessions/{id}/select` | aria-current on tab; no toast |
| `chat.2` | Conversation tabs | Rename <label> (pencil icon, no visible text) | per tab | Open Rename dialog prefilled with the label |  | Goes to chat-rename-dialog. modal |
| `chat.3` | Conversation tabs | Close <label> (trash icon, no visible text) | per tab | Open Close confirmation dialog |  | Goes to chat-close-dialog. modal |
| `chat.4` | Conversation tabs | New chat (plus-message icon, no visible text) | always in tabs bar | Create a session named 'Chat N' (N = session count + 1), inheriting the current thinking flag; make it active | `POST /g0litellama/v1/chat/sessions` | onActivity 'Created a chat session.' (success) + announce 'Chat session created.' |
| `chat.5` | Target attention banner | Start chosen runner | state is stopped or unready AND runner.launch | Start the session's runner | `POST /g0litellama/v1/runners/{id}/start` | App activity 'Runner X: start accepted.' + announce; banner stays until snapshot shows healthy |
| `chat.6` | Target attention banner | Choose a compatible runner | state is unselected, missing, incompatible, or stopped/unready without launch | Focus the 'Concrete main runner' select in the settings panel |  | focus moves |
| `chat.7` | Target attention banner | Open Runners | same branch as 'Choose a compatible runner' | Navigate away to the Dashboard (the '/runners' path is mapped to Dashboard; there is no Runners page) |  | Goes to dashboard (other slice). App activity 'Opened Dashboard.' |
| `chat.8` | Transcript | Transcript (role=log, focusable) | always when selected | Auto-scroll while streaming only if user is within 24px of bottom; no jump-to-latest control |  | aria-live polite |
| `chat.9` | Transcript | Thinking / 'Reasoning details' or 'No reasoning tokens received' | (selected.thinking // thinkingText !== '') and on the latest assistant message only | Expand a <details> showing the session-level reasoning text in a monospace box (max 180px, scrolls) |  |  |
| `chat.10` | Composer | Message | selected | Edit draft; saved to server (debounced 300ms, retried once after 1s on failure) | `PATCH /g0litellama/v1/chat/sessions/{id}` |  |
| `chat.11` | Composer | Enter / Shift+Enter | textarea focused | Enter sends; Shift+Enter inserts newline | `see send` |  |
| `chat.12` | Composer | Send | no request in flight (else Abort replaces it) | Flush pending PATCH; append user + empty partial assistant bubble; persist; POST the completion (stream or not per setting); append deltas every 50ms; persist every 300ms; finalize and pers… | `PATCH /g0litellama/v1/chat/sessions/{id} (several: pre-send, every ~300ms while streaming…`<br>`POST /g0litellama/v1/runners/{runnerId}/chat/completions` | bubble with 'partial' status pulse; on success activity 'Chat response completed on <runner>.' + announce 'Assistant response completed.' |
| `chat.13` | Composer | Abort | a request is in flight (replaces Send) | Abort the fetch; partial bubble becomes 'interrupted' |  | requestError 'Generation aborted; partial output is marked interrupted.' (red error line, tone warning in activity) |
| `chat.14` | Composer | Clear | always in composer | Delete all messages and thinking text of the session | `PATCH /g0litellama/v1/chat/sessions/{id}` | activity 'Cleared chat transcript.' (warning) + announce |
| `chat.15` | Session settings ('Generation') | System prompt | selected | Set system message prepended to every request (trimmed, omitted if empty) | `PATCH /g0litellama/v1/chat/sessions/{id}` |  |
| `chat.16` | Session settings ('Generation') | Concrete main runner | selected | Pick which runner serves this session; also sets targetRole 'main' (cures legacy role); for llamacpp clears reasoningEffort; blank allowed only if targetRole is main | `PATCH /g0litellama/v1/chat/sessions/{id}` | header pill and banner update |
| `chat.17` | Session settings ('Generation') | Temperature | selected | number 0-2 step 0.05; clamped silently; empty sends null (unset) | `PATCH /g0litellama/v1/chat/sessions/{id}` |  |
| `chat.18` | Session settings ('Generation') | Top P | selected | number 0-1 step 0.05; clamped; empty = unset | `PATCH /g0litellama/v1/chat/sessions/{id}` |  |
| `chat.19` | Session settings ('Generation') | Top K | selected | positive integer; invalid text keeps the draft and shows 'Top K must be a positive integer.' without saving | `PATCH /g0litellama/v1/chat/sessions/{id}` | inline field-error |
| `chat.20` | Session settings ('Generation') | Seed | selected | non-negative integer; error 'Seed must be a non-negative integer.' | `PATCH /g0litellama/v1/chat/sessions/{id}` | inline field-error |
| `chat.21` | Session settings ('Generation') | Max tokens | selected | positive integer; invalid input silently becomes unset (no message, unlike Top K / Seed) | `PATCH /g0litellama/v1/chat/sessions/{id}` |  |
| `chat.22` | Session settings ('Generation') | Stream response (sub-label 'Renderer-owned token flow') | selected | Toggle token streaming vs single JSON response | `PATCH /g0litellama/v1/chat/sessions/{id}` |  |
| `chat.23` | Session settings ('Generation') | Reasoning effort (sub-label 'LiteRT-LM · non-none enables thinking') | assigned runner runtime is litert | Set reasoning_effort; any non-empty value also sets thinking = value !== 'none' | `PATCH /g0litellama/v1/chat/sessions/{id}` |  |
| `chat.24` | Session settings ('Generation') | Enable thinking (sub-label 'Preserve llama.cpp template control') | runtime is not litert (llamacpp, or no runner chosen) | Send thinking flag and chat_template_kwargs.enable_thinking | `PATCH /g0litellama/v1/chat/sessions/{id}` |  |

Regions without controls:

- **Target header**: Eyebrow 'Concrete runner', H2 = session label (not runner name), line '<availability.detail> · N messages', and a state pill (ready/stopped/unready/incompatible/missing/unselected) colored success/warning
- **Request error line**: Red text of the last error/abort message. Cleared on next send, select, clear. Also used for save-failure and rename failure messages.

States:

- **loading** (loading && no sessions): Centered card 'Loading canonical chat sessions…' (aria-live)
- **load-error** (loadError && no sessions): Card 'Chat unavailable', error text (default 'Chat sessions could not be loaded.'), button Retry -> refreshFromServer
- **no-sessions** (sessions empty after load): Tabs 'No canonical sessions.' plus welcome 'No chat selected / Create a canonical session to begin.' with 'New chat' button; settings panel body empty
- **empty-transcript** (selected has no messages): Welcome 'Start with this exact runner'
- **target-not-ready** (availability.state != ready): Warning banner with recovery buttons, Send disabled (Enter shows detail text as error)
- **streaming** (requestController defined): Assistant bubble status 'partial' with pulsing left bar, 'Waiting for first token…' until first delta; composer disabled; Send replaced by Abort; Clear disabled; this session's Close disabled
- **interrupted** (Abort pressed): Bubble status 'interrupted' (red bar); error line 'Generation aborted; partial output is marked interrupted.'
- **failed** (generation error): Bubble status 'error' with error message as content if empty; error line
- **runner-gone-before-first-token** (ApiError 404/503/runner_not_found and no tokens): Pending user+assistant bubbles removed, prompt returned to draft, error line with server message
- **runner-stops-mid-stream** (connection ends without [DONE] after tokens): Partial text kept, bubble status 'error', message 'Chat stream ended before [DONE]; partial output was retained.'. Runner health change separately flips banner to stopped/unready via snapshot
- **revision-conflict** (409 revision_conflict/chat_revision_conflict): Activity warning 'Chat changed in another client; refreshed and preserved local draft work.' and list refetch
- **hidden-while-away** (another page active): Component stays mounted, display:none and inert, generation continues

### Rename chat dialog (`chat-rename-dialog`)

Edit a session label.

- File: `web/src/features/chat/Chat.svelte`
- Reached from: Chat tab pencil icon

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `chat-rename-dialog.1` | Rename form | Session label | dialog open | Edit label; Enter submits (form) |  |  |
| `chat-rename-dialog.2` | Rename form | Save name | dialog open | PATCH label then close dialog and refocus the trigger | `PATCH /g0litellama/v1/chat/sessions/{id}` | announce 'Chat renamed to X.' (no visible toast) |
| `chat-rename-dialog.3` | Rename form | Cancel / Escape | dialog open | Close without saving |  |  |

States:

- **open** (renameID set): modal with backdrop blur; backdrop click does not close

### Close chat confirmation dialog (`chat-close-dialog`)

Confirm removal of a session.

- File: `web/src/features/chat/Chat.svelte`
- Reached from: Chat tab trash icon

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `chat-close-dialog.1` | Close confirmation | Close chat | dialog open | Delete the session on the server, drop local drafts, refetch list (server picks next active session) | `DELETE /g0litellama/v1/chat/sessions/{id}` | activity 'Closed chat <id>.' (warning, shows the raw id not label) + announce 'Chat session closed.' |
| `chat-close-dialog.2` | Close confirmation | Keep chat / Escape | dialog open | Dismiss |  |  |

States:

- **open** (closeID set): modal

### Benchmarks (`benchmarks`)

Page with two tools: a built-in retrieval benchmark and (as a sibling button) the Embeddings tester. Unmounted when leaving the page (unlike Chat), so tool choice resets to Retrieval and Embeddings inputs are lost.

- File: `web/src/features/benchmarks/Benchmarks.svelte`
- Reached from: Left rail button 'Benchmarks' (group Operate, path /benchmarks) App.svelte:160-166
- Reached from: Command palette 'Navigate > Benchmarks' App.svelte:1054-1062
- Reached from: Direct URL /benchmarks

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `benchmarks.1` | Benchmark tools switch | Retrieval benchmark |  | Show retrieval benchmark body (Embeddings component is destroyed, its input lost and in-flight request aborted) |  | Goes to benchmarks-retrieval. aria-pressed |
| `benchmarks.2` | Benchmark tools switch | Embeddings |  | Show the Embeddings tool; this is the ONLY entry point to Embeddings |  | Goes to embeddings. aria-pressed |

States:

- **default** (mount): Retrieval tab; loads last benchmark via GET /g0litellama/v1/benchmarks

### Retrieval benchmark (`benchmarks-retrieval`)

Run the built-in 24-document / 12-query retrieval benchmark against a running runner and inspect the most recent result.

- File: `web/src/features/benchmarks/Benchmarks.svelte`
- Reached from: Benchmarks page default
- Reached from: tool-retrieval toggle

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `benchmarks-retrieval.1` | Retrieval benchmark control card | Role |  | Choose benchmark mode; filters Runner choices; main -> chat rerank adapter, embedding -> asymmetric retrieval prefixes, reranking -> native rerank (per copy) |  | runner list refreshes |
| `benchmarks-retrieval.2` | Retrieval benchmark control card | Runner |  | Choose runner under test |  |  |
| `benchmarks-retrieval.3` | Retrieval benchmark control card | Run benchmark / Starting… | no active task | Start benchmark task; clears displayed result; refresh workspace so the task appears; poll via snapshot until terminal, then fetch result | `POST /g0litellama/v1/benchmarks`<br>`GET /g0litellama/v1/state (+5 more, full snapshot reload)`<br>`GET /g0litellama/v1/benchmarks/{taskId} (on terminal)` | activity + announce 'Benchmark started for <runner>.' (neutral); task block with progress |
| `benchmarks-retrieval.4` | Retrieval benchmark control card | Cancel / Cancelling… | selected task status pending or running (replaces Run) | Request cancellation of the benchmark task | `POST /g0litellama/v1/tasks/{id}/cancel` | App activity 'Task X: cancellation requested.' (warning) + announce; button text Cancelling… |
| `benchmarks-retrieval.5` | Per-query relevant ranks | Filter (placeholder 'Query or rank') | result shown | Case-insensitive match on query text or rank ('miss' or number substring) |  | rows update |
| `benchmarks-retrieval.6` | Per-query relevant ranks | Query (column header button) | result shown | Sort by query; repeat toggles ascending/descending |  | aria-sort on th |
| `benchmarks-retrieval.7` | Per-query relevant ranks | Rank (column header button) | result shown | Sort by rank; repeat toggles |  | aria-sort |

Regions without controls:

- **Task status block**: Status word (pending/running/completed/failed/cancelled), message/summary/task id, native <progress> 0-100, 'N of M queries complete' when total present
- **Benchmark notices and errors**: Notice (role=status) and error (role=alert). The 'retry' suffix is appended to every error including task failure or load failure.
- **Exact result card**: Header '<runnerId> · <role>' and duration (ms or s). 2x2 tiles Hit@1, Recall@3, MRR, nDCG@10 (3 decimals + bar). Rows Throughput '<n> <unit>', p50 latency, p95 latency. Metric-meaning paragraph.
- **Benchmark Guide**: 'Retrieval & Latency Evaluation' with hardcoded 'Dataset: 24 docs · 12 queries'; 4 metric explainer tiles; 'Evaluation Dataset Overview' and 'Service-Lifetime Persistence' paragraphs (says results survive reloads while the Go daemon stays active and tells use…

States:

- **loading** (initial GET pending): target card only; no guide yet; aria-busy
- **no-ready-runner** (candidates empty for role): 'No managed, running, healthy <role> runner is ready.', Run disabled, Runner select disabled and empty
- **idle-no-result** (no result, not active): controls + guide card
- **running** (task pending/running): Role/Runner disabled, Cancel button, status block with progress bar; previous result hidden (current cleared on run)
- **completed** (task completed and result parsed): metrics + ranks table; role/runner selects set to the result's
- **failed-or-cancelled** (task terminal without parsable result): status block ('failed'/'cancelled'), error text + 'Select a ready runner and retry.', guide card
- **start-error** (POST /benchmarks fails): inline error and activity danger

### Embeddings (`embeddings`)

Create one joint embedding vector from optional text plus local image/audio/video files using a running embedding runner, and show/copy the JSON.

- File: `web/src/features/embeddings/Embeddings.svelte`
- Reached from: Benchmarks page -> 'Embeddings' toggle button (Benchmarks.svelte:123,125-126). No nav rail entry, no palette entry, no route.

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `embeddings.1` | Inputs column | Embedding runner |  | Choose runner; changes supported input types. Already selected files are NOT re-validated until Create. |  | 'Supported inputs' line updates |
| `embeddings.2` | Inputs column | Embedding text |  | Textarea (5 rows) text part of the joint input; counted in the 20 MiB / 16-part limits |  |  |
| `embeddings.3` | Inputs column | Embedding files |  | Appends chosen files to the list (selections accumulate); validates whole set; resets input so same file can be re-picked. If validation fails none of the new files are added and an error i… |  | file list; error line; announce |
| `embeddings.4` | Inputs column | Remove (aria 'Remove <file>') | files.length > 0, one per file (name + size in KiB) | Remove that file from the list |  |  |
| `embeddings.5` | Inputs column | Create embedding / Creating embedding… |  | Validate; read files as data URLs; POST one embedding request; show result | `POST /g0litellama/v1/runners/{id}/embeddings` | status 'Creating one embedding…' then 'Created one embedding with N dimensions.'; activity success; announce |
| `embeddings.6` | Inputs column | Cancel embedding | busy | Abort file reading / the request |  | status line + announce |
| `embeddings.7` | Inputs column | Clear files | not busy and files exist | Empty the file list (text is kept) |  |  |
| `embeddings.8` | Result column | Copy JSON | result exists | Write result JSON to clipboard |  | announce 'Embedding JSON copied.' only (no visible confirmation) |

Regions without controls:

- **Header and intro**: 'Local model input' / H2 'Embeddings' / right 'One joint vector'; copy 'Combine optional text and local files into one embedding. Files stay in memory and go only to the selected local runner.'
- **Support and limit notes**: 'No managed, running embedding runner has healthy or degraded health. Launch an embedding runner first.'; 'Supported inputs: text, image, ... Images: PNG, JPEG. Audio: WAV. Video: MP4.'; 'MP4 input uses video frames. Its audio is excluded.'; 'Up to 20 MiB com…

States:

- **no-runner** (no eligible embedding runner): notice; select, create disabled; supported inputs 'none'? no: modalities default ['text'] so 'text.'
- **busy** (request in flight): aria-busy, inputs disabled, Cancel embedding shown, status 'Creating one embedding…'
- **cancelled** (user cancels): 'Embedding request cancelled.'
- **runner-vanished** (runner no longer eligible while busy): abort with generic Error -> error line 'The selected embedding runner is no longer available.'
- **success** (one finite vector): Model, Dimensions, JSON
- **error** (validation or request failure): alert text, status cleared

### Resources (`resources-page`)

Manage managed runtime installs and the verified model catalog, and edit storage folders that apply on next start. Despite the title, no backend readiness and no hardware appear here (those are on System).

- File: `web/src/features/resources/Resources.svelte`
- Reached from: Rail button 'Resources' (group Manage), App.svelte:1298-1305 navigate('Resources') pushes /resources
- Reached from: Command palette Navigate > Resources, App.svelte:1054-1061
- Reached from: Direct URL /resources, App.svelte:526-527 setDestinationFromPath
- Reached from: Dashboard CommandCenter onInstall(runtime) -> installRuntime(), App.svelte:563-566, sets resourceRuntimeFocus then navigate('Resources', 'Install <runtime>'); Resources scrolls to and focuses the car…
- Reached from: System page button 'Open Resources', System.svelte:149 -> onNavigate('/resources') -> navigatePath, App.svelte:851-862
- Reached from: Setup page 'Open Resources' (e2e hint, shell.spec.ts:967; Setup owned by another slice)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `resources-page.1` | Loading and fatal-error states | Retry | resources undefined and loading false | Reload all three resource endpoints with loading state | `GET /g0litellama/v1/host-configuration`<br>`GET /g0litellama/v1/runtime-installs`<br>`GET /g0litellama/v1/models` | Panel replaced by page on success |
| `resources-page.2` | Refresh failed banner | Retry refresh | refresh error present | Reload resources without loading spinner | `GET host-configuration`<br>`GET runtime-installs`<br>`GET models` | Banner disappears on success; new failure text also sent to Activity (danger) and screen-reader announce |
| `resources-page.3` | Runtimes | Install (not installed) / Update (installed) / 'Working…' while busy | no active task for the runtime and candidate.unavailableReason is empty | Start install or update of the managed runtime as a background task | `POST /g0litellama/v1/runtime-installs/{key}/install` | Activity (neutral) '<label> install accepted.' / 'update accepted.'; task block appears on card; progress bar when percent present |
| `resources-page.4` | Runtimes | Cancel / 'Cancelling…' | task for card is pending or running | Request cancellation of the install task | `POST /g0litellama/v1/tasks/{id}/cancel` | Activity warning 'Task <id>: cancellation requested.' + announce |
| `resources-page.5` | Runtimes | Select | candidate.installed and not candidate.selected | Mark this installed runtime as the selected one for its kind | `POST /g0litellama/v1/runtime-installs/{key}/select` | Badge becomes 'Selected'; Activity success '<label> selected.' |
| `resources-page.6` | Runtimes | Delete… | candidate.installed | Open confirm dialog for deleting the managed install |  | Goes to dialog resources-runtime-delete. Modal opens |
| `resources-page.7` | Model source row | Nextcloud public share URL | always in models section | Chooses the download source for every model download started afterwards |  | Header label switches |
| `resources-page.8` | Model source row | Clear source |  | Empty the URL so downloads use Hugging Face |  | Header label reverts |
| `resources-page.9` | Model filters | Find |  | Filter cards by text |  | Cards filter live |
| `resources-page.10` | Model filters | Role |  | Filter by model role |  | Cards filter |
| `resources-page.11` | Model filters | Runtime |  | Filter by model runtime |  | Cards filter |
| `resources-page.12` | Model filters | State |  | Filter by model state |  | Cards filter |
| `resources-page.13` | Selection actions | Select defaults |  | Replace selection with the three default models |  | Checkboxes tick; button count updates |
| `resources-page.14` | Selection actions | Select required |  | Replace selection with required models |  | Checkboxes tick |
| `resources-page.15` | Selection actions | Download selected (N) |  | Start downloads one after another for each selected model that has no active task; it also re-downloads models already present | `POST /g0litellama/v1/models/download (once per model, sequential)` | Activity '<id> download accepted.' per model; selection is kept afterwards |
| `resources-page.16` | Model catalog cards | Select <id> (checkbox, no visible text) | each card | Toggle model in the batch selection |  | Count in 'Download selected (N)' |
| `resources-page.17` | Model catalog cards | Download / Retry (state error) / 'Starting…' while busy | no active task and model.state is not 'present' | Start downloading the model as a task from the chosen source | `POST /g0litellama/v1/models/download` | Activity neutral '<id> download accepted.'; task block with status, message, progress bar |
| `resources-page.18` | Model catalog cards | Cancel / 'Cancelling…' | active task | Cancel download task | `POST /g0litellama/v1/tasks/{id}/cancel` | Activity warning |
| `resources-page.19` | Model catalog cards | Delete… | model.state is 'present' or 'error' | Open confirm dialog for deleting the model file |  | Goes to dialog resources-model-delete. Modal opens |

Regions without controls:

- **Resource readiness summary**: Storage: 'Restart pending' / 'Current' and 'Active override' / 'Saved defaults effective' with meter fixed at 100%. Runtimes: 'N/M installed', 'K selected', meter = installed/total. Models: 'N/M ready' (state present), 'K required missing', meter = ready/tota…
- **Storage (embedded component)**: See view resources-storage; rendered with showDerived so derived-path list is on

States:

- **loading** (loading && resources undefined): 'Loading host, runtime, and model resources…' in .workspace-empty
- **api missing** (api undefined): loading false, resources undefined: 'Resources unavailable' with empty message and Retry
- **load error** (first load fails): h2 'Resources unavailable', error text (fallback 'Resources could not be loaded.'), Retry
- **refresh error** (later load fails): Banner 'Resource refresh failed.' + '... Existing data remains visible.' + Retry refresh
- **restart required** (any storage setting.restartRequired): Summary card 'Restart pending'; Storage header notice and badges
- **override active** (any storage setting.overrideActive): Summary small text 'Active override'; per-card Source suffix ' · active override'
- **runtime unavailable** (candidate.unavailableReason set): Badge 'Unavailable', line 'Update: <state> · <reason>', no Install button
- **runtime missing prerequisites** (missingPrerequisites non-empty and no unavailableReason): Badge 'Available', line '... · needs <list>', Install button disabled without explanation of how to fix
- **task running** (task pending/running): Task block (status, detail, optional progress); Cancel replaces Install; Select and Delete disabled
- **task finished or failed** (latest task for statePath exists with other status): Task block stays on the card showing last status and detail (no dismiss)
- **model error** (model.state 'error' or lastError): Badge 'error', button 'Retry', Delete…, red paragraph with lastError
- **model list empty after filter** (visibleModels() empty): 'No catalog models match these filters.'

### Storage (`resources-storage`)

Edit five folder paths in host configuration. Changes are saved for the next start only. Shows environment overrides and a restart notice.

- File: `web/src/features/resources/Storage.svelte`
- Reached from: Embedded in Resources page, Resources.svelte:297 (showDerived on)
- Reached from: Also embedded in Setup page, setup/Setup.svelte:64 (showDerived off; Setup owned by another slice)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `resources-storage.1` | Header and restart notice | Quit | restart required AND native desktop shell (onQuit defined) | Quit the desktop application so saved paths apply when the user starts it again | `POST /g0litellama/v1/desktop/native/quit` | Goes to app exits. App closes |
| `resources-storage.2` | Path cards | <Label> path | each card | Edit the path to save |  |  |
| `resources-storage.3` | Path cards | Browse… | native desktop shell only (onBrowse defined) | Open native directory picker, then immediately save the chosen path for next start (picker and save are one step; cancel does nothing) | `POST /g0litellama/v1/desktop/native/select-directory`<br>`PATCH /g0litellama/v1/host-configuration` | Activity success '<Label> saved for next start.'; announce 'Storage path saved for next start. Existing files stay in place.'; pill turns 'Restart re… |
| `resources-storage.4` | Path cards | Save next start / 'Saving…' | each card | Save the typed path as the next-start value; Enter in the input also submits | `PATCH /g0litellama/v1/host-configuration` | Same as Browse; saved value displayed under 'Saved next start' |

Regions without controls:

- **Description**: 'Saved paths apply on the next start. Existing files stay in place.'
- **Derived paths list**: Database, LiteRT runtimes, llama.cpp runtimes, Backend config: each shows path code and small '<source>' plus ' override' when overrideActive

States:

- **restart required** (any setting.restartRequired): Header notice and Quit (desktop); pills 'Restart required' on affected cards
- **environment override** (setting.overrideActive): Source line '<source> · active override'; derived list '<source> override'
- **saving** (busy === field): Save button 'Saving…'; every Save and Browse disabled
- **save error** (errors[field]): Red paragraph under the card form
- **headless browser** (onBrowse and onQuit undefined): No Browse, no Quit; notice 'Restart the core to apply.'; extra 'Run g0litellama set-password' line on Application home

### Delete runtime confirm dialog (`resources-runtime-delete`)

Confirm deletion of a managed runtime install folder

- File: `web/src/features/resources/Resources.svelte`
- Reached from: Runtime card 'Delete…' (Resources.svelte:311)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `resources-runtime-delete.1` | Dialog body | Delete runtime | dialog open | Delete the managed runtime folder as a task | `DELETE /g0litellama/v1/runtime-installs/{key}` | Activity warning 'Delete accepted for <targetFolder>.' |
| `resources-runtime-delete.2` | Dialog body | Keep runtime | dialog open | Close without deleting; also Esc and backdrop click |  | Focus returns to Delete… trigger |

States:

- **open** (deleteRuntimeKey set and showModal called): Modal

### Delete model confirm dialog (`resources-model-delete`)

Confirm deletion of a downloaded model artifact

- File: `web/src/features/resources/Resources.svelte`
- Reached from: Model card 'Delete…' (Resources.svelte:331)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `resources-model-delete.1` | Dialog body | Delete model | dialog open | Delete the model file | `POST /g0litellama/v1/models/delete` | Activity warning 'Deleted <targetPath>.' |
| `resources-model-delete.2` | Dialog body | Keep model | dialog open | Close without deleting; also Esc and backdrop click |  | Focus returns to trigger |

States:

- **open** (deleteModelID set): Modal

### System (`system-page`)

Account section on top, then backend readiness evidence and overrides, probes, local paths, and maintenance (stale runner recovery, factory reset). No logs, appearance, quit or connection panel here.

- File: `web/src/features/system/System.svelte`
- Reached from: Rail button 'System' (group Manage), App.svelte:1298-1305
- Reached from: Command palette Navigate > System; and Entities > 'Desktop service' (only when serviceState is online) which also opens the inspector and sets context 'Desktop service connection', App.svelte:1118-11…
- Reached from: Direct URL /system, App.svelte:526-527
- Reached from: Playwright: shell.spec.ts:994, headless-core.spec.ts:281

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `system-page.1` | Loading and fatal error | Retry | system undefined after failure | Reload system evidence | `GET host-configuration`<br>`GET runtime-installs`<br>`GET launch/recovery` | Page renders on success |
| `system-page.2` | Refresh error and action error | Retry refresh | loadError with data | Reload system evidence silently | `GET host-configuration`<br>`GET runtime-installs`<br>`GET launch/recovery` | Banner disappears |
| `system-page.3` | Backend readiness matrix | Disable | each backend card | Set operator override to disable: hides the backend from Launch | `PATCH /g0litellama/v1/backend-overrides` | Activity warning '<rt>/<be> override disabled.'; card Override row and warning note appear |
| `system-page.4` | Backend readiness matrix | Enable with warning | each backend card | Force-enable backend despite evidence | `PATCH /g0litellama/v1/backend-overrides` | Activity warning '<rt>/<be> override enabled.'; note 'Operator override changes Launch visibility. It does not prove this backend works.' |
| `system-page.5` | Backend readiness matrix | Clear override | each backend card | Remove operator override | `PATCH /g0litellama/v1/backend-overrides` | Activity warning '<rt>/<be> override cleard.' (string built as action + 'd', typo) |
| `system-page.6` | Backend readiness matrix | Evidence and recovery | each card | details/summary toggle showing reason, sources, doctor messages |  |  |
| `system-page.7` | Backend probes | Run probes | no active probe task | Start probe task; failures are recorded normally | `POST /g0litellama/v1/backend-probes` | Activity neutral 'Backend probe accepted: <taskId>' + announce; task block appears |
| `system-page.8` | Backend probes | Run and mark failed | no active probe task | Start the same probe task with markFailed true (probe failures are recorded as failed evidence; meaning not explained in UI) | `POST /g0litellama/v1/backend-probes` | same |
| `system-page.9` | Backend probes | Cancel probe / 'Cancelling…' | probe task pending or running (replaces both Run buttons) | Cancel the running probe task | `POST /g0litellama/v1/tasks/{id}/cancel` | Activity warning |
| `system-page.10` | Runtime and persistence paths | Open Resources |  | Go to Resources page |  | Goes to resources-page. Page switches |
| `system-page.11` | Maintenance (danger zone) | Inspect and recover… | candidate.killable | Open recovery confirmation for that process |  | Goes to dialog system-recovery. Modal opens, focus on Skip |
| `system-page.12` | Maintenance (danger zone) | Factory Reset… |  | Open factory reset confirmation (not blocked when runners are active; only text advice) |  | Goes to dialog system-reset. Modal opens, focus on Cancel |

Regions without controls:

- **Account section wrapper**: h2 'Account' then Account component (see view account-section)
- **Readiness checklist**: Ready (count, 'effective available'); Needs evidence (count, 'unknown / likely / degraded'); Blocked (count, 'missing / unsupported / override'); Persistence (value of status.persistence or 'unknown'; small text status.persistenceError or 'database projection…
- **Hardware inventory**: Header: eyebrow 'Host evidence', h2 'Hardware inventory', right '<os> · <architecture>' (unknown fallback). Rows: CPU '<model> · <logicalCores> logical cores'; GPUs each '<id> · <name> · <vendor> · <accelerators> [· driver CUDA x · toolkit CUDA y]' or 'No GPU…

States:

- **loading** (loading && system undefined): 'Loading System evidence…' (role status); Account section already visible
- **fatal** (system undefined after load failure): 'System unavailable' + error + Retry
- **refresh error** (loadError with data): banner with Retry refresh
- **persistence error** (snapshot.status.persistenceError non-empty): Persistence card with red inset edge and the error text
- **no backends** (readiness.backends empty): empty matrix with no text
- **override active** (operatorOverride not 'default'): card note 'Operator override changes Launch visibility. It does not prove this backend works.'; Clear override enabled
- **probe running** (probe task pending or running): header status text, task block, Cancel probe only
- **no stale runners** (recovery empty): 'No configured/default runner ports currently need recovery.'
- **stale runner not killable** (candidate.killable false): 'Not killable · <reason/restricted evidence failed>'

### Account (`account-section`)

Show username and API address, change password, sign out (browser only), reveal, copy and replace the API key.

- File: `web/src/features/account/Account.svelte`
- Reached from: Only path: top section 'Account' of the System page, System.svelte:105-110 (no rail item, no palette entry, no topbar menu)
- Reached from: Not rendered when api is undefined

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `account-section.1` | Primary actions | Change password | form closed | Open inline password form and focus the current password field |  | Form appears |
| `account-section.2` | Primary actions | Sign out | not desktop shell (browser only) | Log out and return to the sign-in form | `POST /g0litellama/v1/account/logout` | Goes to signin (after reload GET /account returns 401 -> accountFor…. Page reloads to Sign in |
| `account-section.3` | Change password form | Current password | form open | Type current password |  |  |
| `account-section.4` | Change password form | New password | form open | Type new password (>= 8 code points, checked client side) |  | No confirm-password field |
| `account-section.5` | Change password form | Save password | form open | Submit change; fields are cleared immediately; desktop: close form and show status; browser: sign out | `PATCH /g0litellama/v1/account/password` | Goes to browser: signin after reload with no explanation. Desktop: 'Password changed.' (green status) |
| `account-section.6` | Change password form | Cancel | form open | Close form and clear fields |  | Focus returns to Change password |
| `account-section.7` | API key | Show API key / Hide API key |  | Show: fetch the current key. Hide: clear it from memory | `GET /g0litellama/v1/account/api-key` | Readonly field appears |
| `account-section.8` | API key | Copy API key | key revealed | Copy key to clipboard |  | 'API key copied.' |
| `account-section.9` | API key | Replace API key | always (even when key hidden) | Generate a new key, revoke the old one, show the new key | `POST /g0litellama/v1/account/api-key` | 'API key replaced.' and the new key is shown |

Regions without controls:

- **Identity**: Username <name>; API address <code>{origin}/v1</code>
- **Error and status line**: Red role=alert error or green role=status message

States:

- **desktop shell** (desktop true): No Sign out; password change keeps the session and shows 'Password changed.'
- **browser** (desktop false): Sign out present; successful password change signs the user out (reload to sign-in)
- **busy** (busy true): All buttons and inputs disabled; no spinner text
- **key visible** (apiKey non-empty): Readonly field, Hide + Copy buttons

### Recover stale runner dialog (`system-recovery`)

Confirm terminating one exact stale runner process

- File: `web/src/features/system/System.svelte`
- Reached from: System > Maintenance > 'Inspect and recover…' (System.svelte:157)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `system-recovery.1` | Dialog body | Recover exact process / 'Recovering…' / 'Retry exact process' after an error | dialog open | Terminate the exact process by confirmation id | `POST /g0litellama/v1/launch/recovery/{confirmationId}` | Activity success 'Released stale runner on port N.' |
| `system-recovery.2` | Dialog body | Skip and keep process | dialog open | Close dialog (Esc also closes; backdrop click does not) |  | Focus returns to trigger |

States:

- **error after attempt** (recoveryError set): red box plus button relabeled 'Retry exact process'

### Factory Reset dialog (`system-reset`)

Clear database state and backend probe config after typed confirmation

- File: `web/src/features/system/System.svelte`
- Reached from: System > Maintenance > 'Factory Reset…' (System.svelte:158)

| ID | Region | Control | Shown when | Does | Calls | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `system-reset.1` | Dialog body | Type RESET APP STATE | dialog open | Unlocks the reset button |  |  |
| `system-reset.2` | Dialog body | Clear database state and probe config / 'Resetting…' | dialog open | Run the reset; then reconnect (stops streams, clears durable activity, re-probes the account) and reload system evidence | `POST /g0litellama/v1/maintenance/reset`<br>`GET /g0litellama/v1/account (probeService)`<br>`GET /g0litellama/v1/health` | Goes to If the account was cleared the probe finds configured=false…. Dialog stays open showing 'Completed: <list> cleared.'; Activity warning 'Factory reset completed.' |
| `system-reset.3` | Dialog body | Cancel | dialog open | Close dialog (Esc also; backdrop click does not) |  | Focus returns to trigger |

States:

- **completed** (resetResult starts 'Completed'): status paragraph; confirm button stays enabled while phrase matches (can be rerun)
- **failed** (resetResult starts 'Failed'): status paragraph 'Failed: ...'

## Shell details

### Command palette items

- **Navigate**: Dashboard / Chat / Benchmarks / Setup / Resources / System (6 items). navigate(destination.name)
- **Actions**: Open inspector / Close inspector. toggleInspector (persists inspector-open)
- **Actions**: Open Activity & Logs / Close Activity & Logs. toggleLogs (persists log-open)
- **Actions**: Cycle theme (detail 'Current choice: X'). cycleTheme system->dark->light
- **Actions**: Cycle accent (detail 'Current accent: X'). cycleAccent bone->iris->peony
- **Actions**: Launch runner. openLaunchModal() (forces Dashboard underneath, URL /launch)
- **Actions**: Start <id> / Stop <id> / Restart <id> (3 items). runRunnerAction(action, id) without body
- **Entities**: Desktop service. inspectorOpen=true (not persisted) + navigate('System','Desktop service connection')
- **Entities**: <runner.id> (one per runner; detail 'role · state · runtime'). selectRunner(id) (sets logSource runner:<id>) + navigate('Dashboard', id)
- **Entities**: <task.id> (one per task; detail 'kind · status'). navigate('Dashboard', task.id) only

### Keyboard

- `Ctrl+K / Cmd+K` (window, only when accountUsername defined): Open command palette (preventDefault); no toggle-close, openPalette no-ops if already open
- `ArrowDown / ArrowUp / Enter / Escape` (palette input): move / run / close
- `Escape` (launch dialog): closeLaunchModal (default cancel prevented)
- `ArrowLeft / ArrowRight` (focused inspector resize handle): width +16 / -16
- `ArrowUp / ArrowDown` (focused log resize handle): height +16 / -16
- `Tab to skip link + Enter` (page): Skip to #main-content

### Stored in the browser

- `g0litellama.shell.inspector-size.v1` (localStorage): JSON {value, viewportWidth, viewportHeight, dpr}; ignored when viewport differs >34% or dpr differs >0.05 or out of range
- `g0litellama.shell.log-size.v1` (localStorage): same JSON shape for drawer height
- `g0litellama.shell.inspector-open.v2` (localStorage): 'true'/'false'
- `g0litellama.shell.log-open.v2` (localStorage): 'true'/'false'
- `g0litellama.shell.theme.v1` (localStorage): 'system'/'dark'/'light'
- `g0litellama.shell.accent.v1` (localStorage): 'bone'/'iris'/'peony'
- `g0litellama.desktop.origin` (sessionStorage): baseOrigin marker meaning 'this webview has a desktop session'; non-secret
- `g0token URL fragment` (URL (transient)): 43-char desktop token; read once, stripped with history.replaceState; held in module memory only
- `session cookie` (HttpOnly cookie (set by server, credent…): authenticated session; JS never reads or writes it
- `document attributes` (DOM (not persisted)): html[data-theme], html[data-accent], html style color-scheme, meta theme-color (#09090b dark / #f3f5fd light)
- `(other storage in features)` (web/src/lib/session.ts and App.svelte a…): n/a

### Data at startup

- `POST /g0litellama/v1/desktop/session (Bearer g0token)`: exchange fragment token for cookie; only when a #g0token was present
- `GET /g0litellama/v1/account`: configured/username; drives create/login/shell
- `GET /g0litellama/v1/health`: ok flag gates 'online'
- `GET /g0litellama/v1/status, /state, /hardware, /backend-readiness, /state/runners, /state/models (parallel)`: full WorkspaceSnapshot
- `GET /g0litellama/v1/runtime-installs`: landing decision (installed runtime?) at '/' only
- `GET /g0litellama/v1/events/stream?after=0 (SSE)`: durable activity + invalidations; started after first snapshot
- `WS /g0litellama/v1/ws then {type:'status.get'} and {type:'logs.subscribe'}`: raw logs + status pushes
- `Chat session request`: deliberately deferred until Chat first opened (comment)

### Status words

-  `running`: plain text in State column and inspector header; live() and isLiveManaged() true; row shows Stop
-  `starting`: plain text; counted live; row shows Stop
-  `external`: plain text; counted live for role matching; row shows Delete (no Stop/Restart)
-  `stopped`: plain text; row shows Restart + Delete
-  `exited`: plain text; Restart + Delete
-  `created`: plain text; Restart + Delete
-  `unavailable`: plain text
-  `restarting`: Not a value the Go supervisor defines (no 'restarting' constant); dead branch in UI
-  `unknown`: plain text
-  `health: unknown/healthy/degraded/failed`: plain text in Health column and 'state · health' in inspector header; no color coding in markup
-  `task status: pending/running/completed/failed/cancelled`: '<kind> · <status>' text with class task-<status>; Cancel shown for pending/running
-  `backend readiness: available/likely/missing/unsupported/unknown/degraded/blocked`: Dashboard backend row: small raw state text; class available (available/likely), unsupported (unsupported, or unknown with reason lacking 'requires a…
-  `runtime badge Checking/Installed/Missing`: bold badge in runtime header; 'installed' class green
-  `setup step Done/Open`: text, 'done' class colored
-  `storage badge Current/Restart required`: pill; warning color when restart required
-  `launch model state`: option text '<name> · present'
-  `device verified/unverified`: option suffix; unverified options disabled
-  `variant ready/<error>/unavailable`: option suffix; not-ready options disabled
- backend readiness `available`: Card text '● available' in green with green left edge
- backend readiness `likely`: '● likely', neutral edge
- backend readiness `unknown`: '● unknown', neutral edge
- backend readiness `degraded`: amber edge
- backend readiness `missing`: red edge
- backend readiness `unsupported`: red edge
- backend readiness `blocked`: red edge
- backend readiness `detectedState / probeState`: Plain text in Detected and Probe rows with detail; empty becomes 'unknown'
- backend readiness `operatorOverride`: Override row text; warning note when not default
- task `pending / running`: Raw word in bold in task block
- task `failed`: Raw word; detail text from error
- task `cancelled and any other status`: Raw word
- runtime `Selected / Installed / Unavailable / Available`: Uppercase pill on card (only Selected is colored green)
- runtime `updateState`: 'Update: <value>'
- runtime `System page runtime wording`: Inline text in Paths section
- model `missing / downloading / present / error`: Raw word in uppercase pill; no color variant
- model `required missing`: Summary card 'K required missing'
- storage `Restart required / Current`: Pill on each path card; summary 'Restart pending' / 'Current'
- storage `source + overrideActive`: '<source> · active override'
- persistence `status.persistence`: Persistence card

## Findings

The findings that the target layout answers.

### `P-01` One job is spread over several pages

Pages are cut by data type, not by task. Most real tasks cross three or more of them.

- `P-01.1` From a fresh install to a first reply takes 13 steps in 7 places, with 10 changes of place. See Flows. (setup.ts:6-8; App.svelte:897-913)
- `P-01.2` A runtime is shown on Dashboard, Setup, System and in the Launch modal. Only Resources can install it. The other four only link there. (CommandCenter.svelte:284; System.svelte:149)
- `P-01.3` Whether a backend works is decided in three places: install on Resources, probe and override on System, pick in the Launch modal. (System.svelte:118-147; Launch.svelte:505-520)
- `P-01.4` The five storage cards are on Setup and on Resources. System shows the same paths a third time, read-only. (Setup.svelte:64; Resources.svelte:297; System.svelte:149-152)
- `P-01.5` Account, password and API key sit at the top of System. No rail item, top bar entry or palette command leads there. (System.svelte:105-110)
- `P-01.6` Embeddings is a toggle inside Benchmarks. It has no URL, rail item or palette entry. (Benchmarks.svelte:121-127)
- `P-01.7` There is no Runners page. /runners and "Open Runners" both mean Dashboard. (App.svelte:520-525; Chat.svelte:770)

### `P-02` Labels promise something else

The user learns what a button does by pressing it.

- `P-02.1` "Start" on a Dashboard role opens the launch wizard. It starts nothing. (CommandCenter.svelte:191)
- `P-02.2` "Install llama.cpp" navigates to Resources. It installs nothing. (CommandCenter.svelte:284)
- `P-02.3` One action has three names: "Delete" in the table row, "Close" in the inspector, "Close runner" in the dialog. (Runners.svelte:208, 228, 298)
- `P-02.4` "Browse…" on a storage card saves the chosen folder at once. (Storage.svelte:41-47)
- `P-02.5` "Reload shell" is shown in a plain browser, where there is no shell. (App.svelte:1014-1019)
- `P-02.6` Roles are "Main agent / Embeddings / Reranking" on Dashboard and "Main / Embedding / Reranking" in Launch. (CommandCenter.svelte:101; Launch.svelte:95)
- `P-02.7` Two panels are called inspector: the global one on the right and the runner inspector inside Dashboard. (App.svelte:1536-1597; Runners.svelte:220)
- `P-02.8` Internal wording reaches the screen: "Concrete main runner", "canonical sessions", "Renderer-owned token flow", "Truth stays separated", "Durable Activity", "Go-owned filesystem operations". (Chat.svelte:737-823; System.svelte; Resources.svelte)

### `P-03` Results are hidden

The app has no toast and no inline confirmation for most actions.

- `P-03.1` Every "it worked" or "it failed" message goes to the Local feedback column of the Activity drawer, which is closed by default. (App.svelte:635-650)
- `P-03.2` A failed Restart, Stop or Use on a runner shows only in that runner's inspector, and only when the runner is selected. (App.svelte:801-826; Runners.svelte:231)
- `P-03.3` A failed runtime discovery on Dashboard shows nothing on the page. The badges fall back silently. (CommandCenter.svelte:86-94)
- `P-03.4` The runner edit form closes on Save. A failed save reports later and the typed values are gone. (Runners.svelte:130-131)
- `P-03.5` A failed chat rename shows behind the open dialog. A chat reload error shows only when no session exists. (Chat.svelte:739, 120-122)
- `P-03.6` Event stream and log stream state exist only as data attributes. Nothing visible says a stream is reconnecting, except a drawer row. (App.svelte:776-786)
- `P-03.7` Finished task blocks stay on Resources cards with no time and no dismiss. (resources.ts:150-154)

### `P-04` The same control exists several times

Duplicates differ in small ways, so the user cannot know which one is the real one.

- `P-04.1` Routing a role: "Use" in the role row and "Route" in the inspector. Route is enabled for a stopped runner. (CommandCenter.svelte:188; Runners.svelte:226)
- `P-04.2` Stop and Close: once per table row, again in the inspector. The inspector enables Start on a running runner and Stop on a stopped one. (Runners.svelte:208, 223-228)
- `P-04.3` Runner logs: a plain tab in the runner inspector, and the filtered view in the drawer, over the same 500-line buffer. (Runners.svelte:289; App.svelte:1650-1690)
- `P-04.4` Cancel task: Resources cards, System probes, Benchmarks, Launch, the runner inspector and the drawer. (App.svelte:1640-1648)
- `P-04.5` Theme and accent: two selects in the top bar and two Cycle commands in the palette. (App.svelte:1079-1094, 1347-1360)
- `P-04.6` Check connection: the banner button, the inspector button, and a palette entity that opens System, where no such control exists. (App.svelte:1126-1129, 1242, 1579)
- `P-04.7` Each role row has two clear buttons with the same label and the same effect. (CommandCenter.svelte:265, 269)

### `P-05` Risky actions have no guard

Some destructive actions confirm, others next to them do not.

- `P-05.1` "Replace API key" revokes the current key at once. It works even while the key is hidden. (Account.svelte:166)
- `P-05.2` "Quit" in the storage notice exits the app without asking. (Storage.svelte:73)
- `P-05.3` Stop on a runner has no confirmation. Delete has one. The palette can stop and restart the selected runner too. (Runners.svelte:208; App.svelte:1106-1115)
- `P-05.4` Backend overrides apply on click. "Enable with warning" and "Run and mark failed" are not explained. (System.svelte:118, 136)
- `P-05.5` "Clear" in Chat deletes the transcript without asking. (Chat.svelte:524-538)
- `P-05.6` Factory Reset only advises stopping runners first. The dialog stays open after success. (System.svelte:158-162)
- `P-05.7` The password form clears both fields before the request, so every failure means typing both again. (Account.svelte)

### `P-06` State changes behind the user's back

Several controls reset or change things the user did not touch.

- `P-06.1` The Launch wizard resets the backend to empty on every open, even with a saved profile. The runtime is read-only inside it. (Launch.svelte:156-158)
- `P-06.2` A discovery event from the server resets the Launch form while it is open. Closing the modal during a launch drops the auto-select of the new runner. (Launch.svelte:104-114, 132-165; App.svelte:552-561)
- `P-06.3` Selecting a runner changes the source filter of the global log drawer. (App.svelte:864-867)
- `P-06.4` Chat adopts the server's active session on refresh, so another client's click moves this client's tab. (Chat.svelte:118)
- `P-06.5` While one chat generates, the composer is disabled in every chat. Sending in another chat aborts the first. (Chat.svelte:793; chat.ts:286-300)
- `P-06.6` Embeddings loses its text, files and result when the user toggles to Retrieval or leaves the page. (Benchmarks.svelte:123-127)
- `P-06.7` Benchmarks keeps one result and cuts it to 12 cases without saying so. (benchmarks.ts)
- `P-06.8` Who counts as a usable runner differs: Chat and Embeddings accept degraded, Benchmarks requires healthy. (embeddings.ts:21-24; benchmarks.ts:59-64; chat.ts:170)

### `P-07` The UI reloads everything, often

Refresh is not targeted, so small events cost six requests on every open client.

- `P-07.1` Chat saves the draft and the streamed text every 300 ms. Each save is a chat:update-session event, which the UI maps to a full six-request reload plus the session list. (Chat.svelte; sse.ts:226-231; connection.ts:47-52)
- `P-07.2` Each of those events carries the whole message list, so the event log grows with every token batch. (restful_shim.go:181)
- `P-07.3` Every WebSocket status frame triggers the same full reload. The payload is ignored. (App.svelte:781)
- `P-07.4` The event stream starts at revision 0 on every page load and replays the whole history. (sse.ts:97-104; App.svelte:755)
- `P-07.5` Resources and System each fetch host configuration and runtime installs on their own, in addition to the shared snapshot. (resources.ts:97-108; system.ts)
- `P-07.6` Offline retry is a fixed 1.5 s loop. An HTTP 5xx never retries by itself. (App.svelte:987-1002)

### `P-08` Dead weight in the UI

Code and controls that can never show or never do anything.

- `P-08.1` A full narrow layout below 900 px (icon rail, drawer inspector) exists, although the project rules exclude narrow layouts. (App.svelte:447-458; app.css:3826-3947)
- `P-08.2` The "parity is not implemented yet" panel cannot render. (App.svelte:1488-1503)
- `P-08.3` The Launch stepper is rendered and hidden by CSS. One Launch banner is unreachable. (Launch.svelte:468-476, 502-505; app.css:473-475)
- `P-08.4` The "Measured estimates" block never renders, because the plan response has no estimates. (Launch.svelte:576; internal/server/launch.go:20-40)
- `P-08.5` customArgs travels in every launch request and no control edits it. (launch.ts:14, 229)
- `P-08.6` The UI handles a runner state "restarting" that the supervisor never produces. (Runners.svelte:80; supervisor.go:68-76)
- `P-08.7` Chat fields showThinking, source and busy are parsed and never shown. The error code chat_revision_conflict is never sent. (chat.ts:19, 35; Chat.svelte:644)
- `P-08.8` A first three-column Chat grid rule is overridden by a later two-column rule. (Chat.svelte:839-840)

### `P-09` Dead weight in the backend

Surface kept for the removed terminal UI and Tauri shell, or duplicated by a newer route.

- `P-09.1` No UI caller: GET launch/profiles, POST runners/{id}/rerank, GET chat/sessions/{id}, GET state/chat/sessions/{id}, POST actions, GET events, GET and PATCH settings. (routes.go; no match in web/src)
- `P-09.2` Used only by scripts or tests: POST multimodal, GET runners, POST runners. (headless-core.spec.ts:228)
- `P-09.3` WebSocket runtime.start, runtime.stop, runtime.restart, api.request and api.cancel have no sender in the UI or in the Go client. (websocket.go:222-235)
- `P-09.4` Actions ui:select-tab and system:prepare-interactive are never dispatched. proxy:response-chunk has no emitter. (reducers.go:11-14; store.go:112-114)
- `P-09.5` 53 of the 126 listed state fields and field groups are read by no UI code: viewport (always 0 by 0), wizard, ui.activeTab, settings, runtime, runnerRegistry. (store.go:163-166, 279-327)
- `P-09.6` The source tag "tui" is still the default for new chat sessions created without a source. (reducers.go:250)
- `P-09.7` settings.chatDefaults.thinking is stored and never applied. (reducers.go:171-205, 524)

### `P-10` The backend can do it, the UI cannot

Capabilities with no control.

- `P-10.1` Chat is text only. The core accepts image and audio parts, and Embeddings already sends media. (chat.ts:178-203; multimodal.go:166-200)
- `P-10.2` No rerank tool, although a rerank route exists per runner. (runner_inference.go:94-120)
- `P-10.3` Probes are fixed to LiteRT-LM CPU and GPU. llama.cpp backends and the NPU cannot be probed from the UI. (system.ts:50-57; backendprobe/probe.go:57-84)
- `P-10.4` No way to register an external runner, or to edit a runner's role, runtime, executable or model path. (control_mapping.go:33-72; Runners.svelte:111-131)
- `P-10.5` No model import from a local file and no place to see why a gated download failed. The token note is static text. (Resources.svelte:321, 332)
- `P-10.6` No server-side settings screen. Theme, accent and panel sizes live in the browser only. (actions.go:737-760; App.svelte:204-205)
- `P-10.7` No benchmark history, export or delete. No bulk model delete. (benchmark.go:29-50; resources.ts:143-148)

## Tasks today

### `FL-01` First start to first reply (desktop)

1. Before the shell: Create account: username and password.
2. Before the shell: "Checking setup steps…" The app moves to Setup by itself.
3. Setup: Optional: change a folder, Save next start, Quit.
4. Outside the app: Start the app again so the folders apply.
5. Setup: Step 1, Install a runtime: press Open Resources.
6. Resources: Find the runtime card. Press Install. Wait for the task.
7. Setup: Back through the rail. Step 2, Download a model: press Open Resources.
8. Resources: Scroll to Models. Select defaults, Download selected. Wait.
9. Setup: Back through the rail. Step 3, Launch a runner: press Open Launch.
10. Launch modal: Pick role and model, then backend and variant. Wait for the plan. Press Launch Runner.
11. Dashboard: The modal closes. The page is now Dashboard with the new runner selected.
12. Dashboard: The first runner of a role becomes its route by itself. If the role already had a route: press Use in the role row.
13. Chat: Open Chat in the rail. New chat. Type and send.

- Setup lists the steps and cannot do any of them. Each step is a round trip.
- Step 3 counts as done when any runner exists, including a failed one.
- WU-23 will add one "Install recommended" button to Setup. The launch step stays manual.

### `FL-02` Launch one more runner

1. Dashboard: Press Launch llama.cpp, or pick runtime and model in a role row and press Start.
2. Launch modal: Step 1: role and local model. The runtime cannot be changed here.
3. Launch modal: Step 2: backend, installed variant, device, offload, port. The backend is empty every time.
4. Launch modal: Optional: Advanced options, Save profile.
5. Launch modal: Step 3: the plan appears by itself. Read command and warnings. Press Launch Runner.
6. Dashboard: The runner is selected in the table.
7. Dashboard: The role keeps its old route. Press Use in the role row, or Route in the inspector, to switch.

- A model that is not downloaded cannot be fetched from the wizard, and there is no link to Resources.
- Closing the modal at any point wipes the form.
- A busy port opens a second dialog that Escape cannot close.

### `FL-03` The runtime is not installed yet

1. Dashboard: The button reads Install llama.cpp. Press it.
2. Resources: The page scrolls to the runtime card. Press Install. Wait.
3. Dashboard: Back through the rail. The button now reads Launch llama.cpp.

- A missing prerequisite disables Install with only the text "needs uv". There is no remedy on the card.

### `FL-04` Make a backend usable

1. Resources: Install the runtime.
2. System: Read the backend readiness matrix.
3. System: Press Run probes. Only LiteRT-LM CPU and GPU are probed.
4. System: Optional: Enable with warning, Disable, or Clear override.
5. Launch modal: Open the wizard and pick the backend. Unverified devices are disabled.

- The readiness of a runtime is on a different page from the runtime.
- The override applies on click, with no confirmation.

### `FL-05` Chat when the runner is down

1. Chat: The banner says "Target attention required".
2. Chat: If the chat has a runner: Start chosen runner. No progress is shown on the banner.
3. Chat: If it has none: Open Runners.
4. Dashboard: Arrive on Dashboard. Launch or start a runner.
5. Chat: Back through the rail. Send.

- "Open Runners" lands on a page that is not called Runners.
- The result of Start is written only to the closed Activity drawer.

### `FL-06` Create an embedding

1. Benchmarks: Open Benchmarks. Press the Embeddings toggle.
2. Benchmarks: Pick a runner. If none qualifies, the page shows a sentence and no link.
3. Dashboard: Go to Dashboard and launch an embedding runner.
4. Benchmarks: Come back. The toggle is on Retrieval again and the earlier input is gone.
5. Benchmarks: Enter text, add files, Create embedding, Copy JSON.

- Nothing in the rail or the palette says that Embeddings exists.
- Which file types a runner accepts is decided by model name in the UI.

### `FL-07` Read the logs of one runner

1. Dashboard: Click the runner ID in the table. This also changes the log filter of the drawer.
2. Dashboard: Open the Logs tab of the runner inspector: plain lines, no filter, no pause.
3. Top bar: Or press the Activity & Logs toggle.
4. Activity drawer: Raw logs: filter by source, stream, level and text, pause, clear.

- Two log views over one buffer of 500 lines, with different tools.

### `FL-08` Find out whether a click worked

1. Dashboard: Press Restart on a runner row. Nothing visible changes at once.
2. Top bar: Press the Activity & Logs toggle.
3. Activity drawer: Read the Local feedback column.

- There is no toast. A screen-reader announcement exists, a visible one does not.

### `FL-09` Change a storage folder

1. Resources: Storage card: type a path and press Save next start. Browse saves at once. The same cards are on Setup.
2. Resources: The notice says "Start the app again to apply." Press Quit.
3. Outside the app: Start the app again. In a browser: restart the core, and run set-password for a new home.

- Quit has no confirmation. No file is moved, and the card says so only as "No data movement".

### `FL-10` Copy or replace the API key

1. System: Open System. The account is the first section.
2. System: Show API key, Copy API key.
3. System: Replace API key: the old key stops working at once.

- Nothing outside System points to the account.

## Backend operations

`…` stands for `/g0litellama/v1`. The call sites are in `web/src`.

| Operation | Verdict | UI call sites | Accepted, never sent | Returned, never read |
| --- | --- | --- | --- | --- |
| `GET …/health` | used-by-ui | App.svelte:949 |  |  |
| `GET …/host-configuration` | used-by-ui | features/resources/resources.ts:95; features/system/system.ts:42 |  | configPath |
| `PATCH …/host-configuration` | used-by-ui | features/resources/resources.ts:108 | multi-field update (all five in one PATCH) |  |
| `GET …/status` | used-by-ui | lib/workspace.ts:97; lib/connection.ts:68; features/system/System.svelte:37-38 |  | state; backends[]; detail; runtime.*; capabilities.multimodal.* |
| `GET …/ws` | used-by-ui | lib/api/websocket.ts:4,70 |  |  |
| `POST …/maintenance/reset` | used-by-ui | features/system/system.ts:70 |  |  |
| `GET …/events` | external-client-api |  |  |  |
| `GET …/events/stream` | used-by-ui | lib/api/sse.ts:13,104 | after (UI always starts at its in-memory cursor 0 on page load, so fu… | X-G0LiteLLaMa-Event-Stream-Mode header (onMode option exists but App.…; event: error frame (falls through to parse failure then recovery) |
| `POST …/actions` | external-client-api |  | everything (UI never calls it) |  |
| `GET …/chat/sessions` | used-by-ui | features/chat/Chat.svelte:103 |  | version; sessions[].scrollOffset; sessions[].scrollPinned; sessions[].assistantIndex (sent, never parsed); sessions[].source (parsed, not displayed) |
| `POST …/chat/sessions` | used-by-ui | features/chat/Chat.svelte:133 |  |  |
| `GET …/chat/sessions/{id}` | unused |  |  |  |
| `PATCH …/chat/sessions/{id}` | used-by-ui | features/chat/Chat.svelte:357 | scrollOffset; scrollPinned |  |
| `DELETE …/chat/sessions/{id}` | used-by-ui | features/chat/Chat.svelte:237 |  |  |
| `POST …/chat/sessions/{id}/select` | used-by-ui | features/chat/Chat.svelte:172 |  | response body (UI ignores it) |
| `GET …/state` | used-by-ui | lib/workspace.ts:98; lib/api/sse.ts:90 |  | viewport; runnerRegistry; models; runtime; chat; wizard |
| `GET …/state/runners` | used-by-ui | lib/workspace.ts:101; lib/connection.ts:74 |  | runners[].executable; runners[].version; runners[].verbose; runners[].litert |
| `GET …/state/models` | used-by-ui | lib/workspace.ts:102; lib/connection.ts:78 |  | models[].repo; models[].revision; models[].filename; models[].targetPath; models[].variant; models[].source |
| `GET …/state/chat/sessions/{id}` | unused |  |  |  |
| `GET …/settings` | external-client-api |  |  |  |
| `PATCH …/settings` | external-client-api |  | all |  |
| `GET …/account` | used-by-ui | App.svelte:923 |  |  |
| `POST …/account` | used-by-ui | features/account/SignIn.svelte:33 |  |  |
| `POST …/account/login` | used-by-ui | features/account/SignIn.svelte:33 |  |  |
| `POST …/account/logout` | used-by-ui | features/account/Account.svelte:109 |  |  |
| `PATCH …/account/password` | used-by-ui | features/account/Account.svelte:54 |  |  |
| `GET …/account/api-key` | used-by-ui | features/account/Account.svelte:82 |  |  |
| `POST …/account/api-key` | used-by-ui | features/account/Account.svelte:82 |  |  |
| `POST …/desktop/session` | used-by-ui | lib/session.ts:66; App.svelte:1035 |  |  |
| `POST …/desktop/native/select-directory` | used-by-ui | lib/native.ts:35 |  |  |
| `POST …/desktop/native/quit` | used-by-ui | lib/native.ts:39 |  |  |
| `GET /* (SPA static host)` | used-by-ui |  |  |  |
| `GET,HEAD,POST,... OPTIONS preflight` | used-by-ui |  |  |  |
| `GET /v1/models` | external-client-api |  |  |  |
| `POST /v1/rerank` | external-client-api |  |  |  |
| `POST /v1/embeddings` | external-client-api |  |  |  |
| `POST /v1/chat/completions` | external-client-api |  |  |  |
| `ANY /v1 and /v1/*` | external-client-api |  |  |  |
| `GET …/hardware` | used-by-ui | lib/workspace.ts:99; features/command-center/CommandCenter.svelte:104; features/system/System.svelte:124 |  | gpus[].kind; gpus[].cuda.driverSupportedMajor/toolkitMajor/driverSupportedSource/t…; accelerators[].source (CommandCenter only; System reads it) |
| `GET …/backend-readiness` | used-by-ui | lib/workspace.ts:100; lib/connection.ts:13,70; lib/api/sse.ts:210 |  | report.doctorMessages (projected in workspace.ts:readinessProjection;… |
| `PATCH …/backend-overrides` | used-by-ui | features/system/system.ts:60; features/system/System.svelte:72 |  | override, runtime, backend, stateRevision (UI reads only revision typ… |
| `POST …/backend-probes` | used-by-ui | features/system/system.ts:50; features/system/System.svelte:62 | diagnostics; probes; managed[] with backend=npu | actionId, revision (UI reads taskId and tracks task via state) |
| `GET …/benchmarks` | used-by-ui | features/benchmarks/benchmarks.ts:53; features/benchmarks/Benchmarks.svelte:73 |  | task.parentId, task.events, task.createdAt, task.updatedAt (benchmark…; report cases beyond 12 (array() slices to 12) |
| `POST …/benchmarks` | used-by-ui | features/benchmarks/benchmarks.ts:45; features/benchmarks/Benchmarks.svelte:104 |  | actionId, revision |
| `GET …/benchmarks/{id}` | used-by-ui | features/benchmarks/benchmarks.ts:55; features/benchmarks/Benchmarks.svelte:69 |  | task.parentId, events, createdAt, updatedAt |
| `GET …/launch/discovery` | used-by-ui | features/launch/launch.ts:157; features/launch/Launch.svelte:142; features/command-center/CommandCenter.svelte:89 |  | discovery.backendReadiness; runtimes[].executable, variants[].executable; models[].repo, revision, source, sizeBytes, bytesDownloaded, sha256,… |
| `POST …/launch/plans` | used-by-ui | features/launch/launch.ts:162; features/launch/Launch.svelte:303 | customArgs (always [] from normalizeSelection; no control sets it) | plan.argv (UI shows displayCommand); plan.upstream; plan.requestedPort; plan.spec.host, plan.spec.litert |
| `GET …/launch/profiles` | unused |  |  |  |
| `POST …/launch/profiles` | used-by-ui | features/launch/launch.ts:166; features/launch/Launch.svelte:344 | customArgs (always empty) |  |
| `POST …/launch/profiles/reset` | used-by-ui | features/launch/launch.ts:169; features/launch/Launch.svelte:339 |  |  |
| `GET …/launch/recovery` | used-by-ui | features/launch/launch.ts:176; features/launch/Launch.svelte:310; features/system/system.ts:44 |  |  |
| `POST …/launch/recovery/{confirmationId}` | used-by-ui | features/launch/launch.ts:179; features/launch/Launch.svelte:369; features/system/system.ts:66 |  | port, pid (System reads released/escalated only) |
| `POST …/launches` | used-by-ui | features/launch/launch.ts:164; features/launch/Launch.svelte:404 |  | actionId, revision (UI uses taskId, runnerId) |
| `POST …/multimodal` | used-only-outside-ui |  |  |  |
| `GET …/models` | used-by-ui | features/resources/resources.ts:97; features/resources/Resources.svelte:107 |  | revision, inputModalities, companions, filename (displayed via target… |
| `POST …/models/download` | used-by-ui | features/resources/resources.ts:135; features/resources/Resources.svelte:177 |  | actionId, revision |
| `POST …/models/delete` | used-by-ui | features/resources/resources.ts:143; features/resources/Resources.svelte:200 | ids with more than one element (bulk delete) | models (response ignored beyond reload) |
| `GET …/runtime-installs` | used-by-ui | features/resources/resources.ts:103; features/system/system.ts:43; App.svelte:903 |  | sourceUrl, sha256, diagnostic; sourcePackage (typed in resources.ts but not rendered) |
| `POST …/runtime-installs/{key}/install` | used-by-ui | features/resources/resources.ts:116; features/resources/Resources.svelte:131 |  | actionId, revision |
| `POST …/runtime-installs/{key}/select` | used-by-ui | features/resources/resources.ts:120; features/resources/Resources.svelte:146 |  | candidate (UI reloads list instead) |
| `DELETE …/runtime-installs/{key}` | used-by-ui | features/resources/resources.ts:124; features/resources/Resources.svelte:162 |  | actionId, revision |
| `GET …/runners` | used-only-outside-ui |  |  |  |
| `POST …/runners` | used-only-outside-ui |  |  |  |
| `PATCH …/runners/{id}` | used-by-ui | features/runners/Runners.svelte:130; App.svelte:809-818 | runtime; role; executable; modelPath; launch; upstream |  |
| `POST …/runners/{id}/start` | used-by-ui | App.svelte:809-818; features/runners/Runners.svelte:223; App.svelte:1414 |  | actionId, taskId, revision (UI ignores the body and refreshes the wor… |
| `POST …/runners/{id}/stop` | used-by-ui | features/runners/Runners.svelte:224; App.svelte:809-818 |  | runner (UI refreshes workspace instead) |
| `POST …/runners/{id}/restart` | used-by-ui | features/runners/Runners.svelte:208,225; App.svelte:1113 |  |  |
| `POST …/runners/{id}/close` | used-by-ui | features/runners/Runners.svelte:183 |  |  |
| `POST …/runners/{id}/route` | used-by-ui | features/runners/Runners.svelte:226; features/command-center/CommandCenter.svelte:188 |  |  |
| `POST …/runners/{id}/chat/completions` | used-by-ui | features/chat/Chat.svelte:430 | image_url / input_audio content parts (UI sends string content only); n, stop, frequency_penalty, presence_penalty, tools, response_format,… | usage, finish_reason, tool_calls (parseChatCompletion reads content a… |
| `POST …/runners/{id}/embeddings` | used-by-ui | features/embeddings/embeddings.ts:81 | dimensions, user, batched array input | usage, index, object |
| `POST …/runners/{id}/rerank` | unused |  |  |  |
| `GET …/tasks/{id}` | used-by-ui | lib/connection.ts:81-82; lib/api/sse.ts:220,234 |  |  |
| `POST …/tasks/{id}/cancel` | used-by-ui | App.svelte:837 | message | actionId, taskId, revision |

### WebSocket messages

- `status.get` (client->server): used-by-ui
- `logs.subscribe` (client->server): used-by-ui
- `runtime.start` (client->server): unused
- `runtime.restart` (client->server): unused
- `runtime.stop` (client->server): unused
- `api.request` (client->server): used-only-outside-ui
- `api.cancel` (client->server): used-only-outside-ui
- `status` (server->client): used-by-ui
- `log` (server->client): used-by-ui
- `error` (server->client): used-by-ui
- `api.error` (server->client): used-only-outside-ui
- `api.response.start` (server->client): used-only-outside-ui
- `api.response.chunk` (server->client): used-only-outside-ui
- `api.response.end` (server->client): used-only-outside-ui
- `control frames ping/pong/close` (server->client): used-by-ui

### Action types

- `chat:new-session`: used-by-ui. Creates session id=action id, active, defaults from settings.chatDefaults (targetRole, stream), source=action source.
- `chat:select-session`: used-by-ui. Sets chat.activeSessionId if session exists.
- `chat:rename-session`: used-only-outside-ui. Sets label; revision++.
- `chat:close-session`: used-by-ui. Deletes session; if none left creates a replacement with Source tui; re-picks active.
- `chat:update-session`: used-by-ui. Merges only present fields; revision++ (reducers.go:268-345).
- `ui:select-tab`: legacy-unused. Sets state.ui.activeTab and settings.ui.activeTab (if settings v2).
- `wizard:state`: used-by-ui. Upserts or removes a launch profile, sets settings.wizardDefaults and state.wizard.
- `settings:update`: used-only-outside-ui. Patches settings. chatDefaults.thinking is stored but no reducer consumes it.
- `system:prepare-interactive`: legacy-unused. Resets runners, models, runtime, tasks; wizard=settings.wizardDefaults; ui.activeTab=settings.ui.activeTab.
- `projection:refresh`: internal-only. Replaces projections; emitted by refreshStateProjections before state reads (actions.go:1041).
- `runners:registry-set`: internal-only. Replaces durable runner registry.
- `backend:override`: internal-only. Observation only: RootReduce has no case, so only revision++ and an event row.
- `proxy:request-start`: internal-only. For non-targeted /v1/chat/completions creates an openai-proxy chat session.
- `proxy:response-chunk`: legacy-unused. No-op; deprecated replay compat only.
- `proxy:response-end`: internal-only. No state change; event row.
- `proxy:response-error`: internal-only. No state change; event row.
- `runner:start`: used-by-ui. Creates a runnerStart task and schedules start via operations service.
- `task:create`: used-by-ui. Creates a task item.
- `task:progress`: used-by-ui. Updates task progress.
- `task:complete`: used-by-ui. Completes a task.
- `task:fail`: used-by-ui. Fails a task.
- `task:cancel`: used-by-ui. Cancels a task via operations service.

### Leftovers from the removed terminal UI and Tauri shell

- **action ui:select-tab**: Terminal-UI tab selection; sets state.ui.activeTab and settings.ui.activeTab. Valid tab IDs include install, wizard, setup, models, runner:<id> that no current UI has.
- **action system:prepare-interactive**: Reset-for-interactive-session reducer; nothing dispatches it, public API rejects it, not documented.
- **action wizard:state legacy fields**: Top-level runtime/backend/role/optionOverrides form is a TUI wizard compat form; profile form is still used by launch profiles.
- **state.wizard**: Wizard last-state mirror from TUI; written by wizard:state, prepare-interactive.
- **state.ui.activeTab and settings.ui.activeTab**: TUI tab persistence; UI uses URL routes.
- **state.viewport**: Terminal width/height; never written; always 0x0 in JSON.
- **SourceTUI ("tui")**: Accepted as public action source; used as default source in reduceChatNewSession (empty source), in chat close-last replacement session, in normalizeOperationRequest default, and listed in API.md/Ope…
- **ws runtime.start / runtime.stop / runtime.restart**: Compat control for single default runtime (RuntimeController, wired in appboot.go:394). Docs mark deprecated.
- **ws api.request / api.cancel**: HTTP-over-WS tunnel for clients that could not use HTTP; the web UI uses fetch instead. Go client pkg/apiclient also does not use it.
- **GET /status runtime, backends, capabilities**: "compatibility runtime" and probe summary superseded by runner routes and /backend-readiness.
- **settings.chatDefaults.thinking**: Stored and validated but not applied by any reducer.
- **chat targetRole embedding/reranking**: UI marks non-main sessions as legacy-incompatible (chat.ts:runnerAvailability); backend still accepts them.
- **chat_revision_conflict error code**: UI accepts both revision_conflict and chat_revision_conflict; backend only emits revision_conflict.
- **proxy:response-chunk**: Deprecated replay-compat action, no emitter.
- **Tauri**: No Tauri references remain in core server or web/src; only a guard script and a tray icon comment.

### The backend can do it, the UI cannot

- No UI to register an external runner or create a runner without the launch wizard (launch=false, upstream, custom executable/command/commandLine, huggingfaceToken, verbose, litert settings).
- Runner edit exposes only modelId, backend, device, host, port, restartPolicy, commandLine. Role, runtime, executable, modelPath, upstream, launch, verbose, huggingfaceToken and litert settings cannot be edited.
- Chat cannot send image or audio, though the backend accepts them on chat completions and on POST /multimodal (16 attachments, 7 MiB each). Only the Embeddings tool sends media.
- No ad hoc rerank tool in the UI (query plus documents against a reranking or main runner).
- Backend probes: UI only runs managed litert cpu+gpu. It cannot probe litert npu, run custom diagnostic or command probes, or run llama.cpp probes.
- Launch plans: customArgs (free-form extra flags validated against the option catalog) have no UI control.
- Model delete is single-id in the UI; backend deletes many in one call. Model download has no per-model cancel except via the task Cancel button.
- Route button always pins a runner to its own role; no control to choose a role.
- Task cancel carries an optional message the UI never sends. No benchmark history: backend keeps results in memory only and exposes latest or by id.
- No UI to read or change server settings (chat defaults, wizard defaults, profiles list, active tab). Per-device look settings stay in localStorage so they do not sync across clients.
- No UI for event history beyond an in-memory list of the last 200 events from the current session, and no control over `after`, event type filter, or replay mode.
- Chat sessions created by external /v1 callers (source openai-proxy) are listed with no source badge or filter and are not pushed live (proxy:* has no invalidation).
- No UI for the multimodal capability status reported in /status.capabilities.
- Host configuration: UI cannot show configPath or save several folders in one request.
- No UI for per-session chat `scrollOffset`/`scrollPinned` persistence, nor for session `GET` by id, nor for explicit rename action (only PATCH label).
- Runner snapshot fields executable, version, verbose and litert settings are returned but not displayed from state projection.
- Event stream health (replayable vs best-effort) is exposed by header but not shown.
