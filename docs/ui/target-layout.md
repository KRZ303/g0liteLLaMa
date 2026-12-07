# Target Layout

This document defines the target structure, wording and behaviour of the g0liteLLaMa web UI.
I accepted it on November 19 as the reference for the UI rebuild.
WU-31 made this React layout the default on November 20, 2026.
I tested the result on Windows on November 20. Claude reviewed WU-28 to WU-31 the same day. The items marked WU-34 and WU-35 come from both.

- Use this file as the reference. `target-layout.html` shows the same content with wireframes.
- When the two files differ, this file is correct.
- The look stays as it is today. This document does not define colours, type or spacing. The rules `LK-1` to `LK-5` are the exception.
- Model and runner names in the examples are examples.
- Cite an item by its identifier, for example `R-3` or `M-14`.

## Principles

- **Pages follow jobs.** Run models, use them, manage what is installed, change settings.
- **One home per thing.** Change each thing in exactly one place. Other places can show it and link to it.
- **Act where the need appears.** Fetch a missing model or runtime from the place that needs it. New runner remembers its originating workspace.
- **Every click answers.** Show a toast for each result. Show progress on the control that started a task.
- **One word per action.** Use one name for each action. Write a control that only navigates as a link.

## Addresses

| Address | Shows | Note |
| --- | --- | --- |
| `/` | Runners | Home page |
| `/runners/new` | New runner | Launch configuration |
| `/api-explorer` | API explorer | Live requests and access information |
| `/chat` | Chat |  |
| `/tools/embeddings` | Tools, Embeddings | /tools opens this tab |
| `/tools/rerank` | Tools, Rerank |  |
| `/tools/decisions` | Tools, Decisions |  |
| `/tools/benchmark` | Tools, Benchmark |  |
| `/library/models` | Library, Models | /library opens this tab |
| `/library/suggestions` | Library, Suggestions | Built-in model downloads |
| `/library/runtimes` | Library, Runtimes |  |
| `/settings/account` | Settings, Account and API key | /settings opens this section |
| `/settings/storage` | Settings, Storage |  |
| `/settings/appearance` | Settings, Appearance |  |
| `/settings/maintenance` | Settings, Maintenance |  |
| `/settings/about` | Settings, About this machine |  |
| `/setup` | Setup | Landing page while a setup step is open |

New runner keeps its launch draft when the user leaves the page.
Keep each address of today as a redirect.

| Address of today | Leads to |
| --- | --- |
| `/runners` | / |
| `/launch` | /runners/new |
| `/benchmarks` | /tools/benchmark |
| `/resources` | /library/models |
| `/system` | /settings/account |

## Screens

Each screen lists its structure and then its notes.
A note states what changes against the UI of today.
The kinds are new, moved, merged, renamed, kept and removed.

### Frame

The persistent frame around every page.

- Replaces: The global inspector and the Activity & Logs drawer toggle.

Structure:

- **Rail**
  - Setup. Show it only while a setup step is open. Show the count of open steps.
  - Runners.
  - Chat.
  - Tools.
  - API explorer.
  - Library.
  - Settings.
  - Show no other item.
- **Top bar, left to right**
  - Page title.
  - API address with a Copy button.
  - Search and run. Ctrl K or Cmd K opens the command palette.
  - Connection pill. A click opens a popover with the state and Check connection.
  - Account menu: Account and API key and Appearance. Show Sign out in the browser.
  - Place the llama and product name at the left of the desktop title bar. Keep the window controls at the right.
  - In the browser, show the llama beside the product name on the account form and above the rail.
  - Place the rail and workspace below the desktop title bar.
  - Draw a continuous themed border around the desktop window. Keep window controls accessible before sign-in.
- **Workspace**
  - Show one destination.
  - Keep the service banner on top while the core is not online.
  - Show a slim rounded scrollbar in each scrolling pane. Hide it when scrolling stops.
- **Toasts**
  - Show each toast at the bottom right of the workspace.
- **Activity panel**
  - Place it at the bottom. Keep it closed by default.
  - Tab Tasks and events: task rows with state, progress and Cancel, then server events.
  - Place the source, stream, level, search, Pause, and Clear controls beside the tabs when Logs is active.
  - The sources are runners, runtime candidates, backend probes, and system helpers.
- **Activity bar** (WU-35)
  - One line at the bottom of the workspace. Show it on every page.
  - Left: the word Activity, the count of running tasks, and the mark of a failed task.
  - Middle: the source and the text of the latest log line. Show "No output yet." before the first line.
  - Expand the content upward from the ticker within one surface. Click the ticker again to collapse it.
  - A drag of the bar upward opens the panel and sets its height.
- **Gates before the shell**
  - On first desktop launch, show the application home picker beside the account credentials.
  - Keep **Override the other storage folders** unchecked by default.
  - When selected, show pickers for the model folder, runtime folder, LiteRT-LM cache, and llama.cpp cache.
  - Create the account and open the workspace with the chosen paths in the same window.

Notes:

- `F-1` (new) The API address sits in the top bar with Copy. Today it is shown only inside System.
- `F-2` (moved) One Activity control replaces the drawer toggle. It shows the count of running tasks and marks a failure. WU-25 built it as a button in the top bar. WU-35 moves it to the Activity bar (`F-8`).
- `F-3` (moved) The connection pill opens a small popover with the state and Check connection. Today that control is in the global inspector.
- `F-4` (new) The account menu opens Account and API key and Appearance. In a browser, Sign out ends the login session.
- `F-5` (new) Every action answers with a toast that names the result and links to the detail.
- `F-6` (merged) The Activity panel has two tabs. The Local feedback column is gone, because toasts and task rows carry that information.
- `F-7` (removed) The global inspector, the Accent and Theme selects in the top bar, and the narrow layout below 900 px.
- `F-8` (new, WU-35) The Activity bar is the one control that opens the Activity panel. The user pulls the panel up from the bottom. The top bar has no Activity button.
- `F-9` (new, WU-35) The Logs tab shows the output of each helper process: a runtime install, a runtime check, a backend probe, a hardware scan. The app opens no window for such a process (`PR-1`).
- `F-10` (kept, WU-34) The command palette offers Start, Stop, and Restart for the selected runner. The search matches the name, role, runtime, backend, and model of a runner.

### Runners

The home page. It shows what is serving and which runner answers each role.

- Address: `/`
- Replaces: Dashboard.

Structure:

- **API routes**
  - Show one cell for each role: Main, Embedding, Reranking, and Decision.
  - Cell with a route: a runner picker that lists the runners of that role, and the state of the routed runner.
  - Show Start in the cell when the routed runner is stopped.
  - Cell without a runner: the text "No runner" and a Launch button. Launch opens the New runner page with the role set.
  - A pick in the runner picker sets the route.
  - In service file mode, show a stopped or unavailable pin and the **No active route** state.
- **Header**
  - Heading Runners.
  - Primary button New runner.
- **Runner list**
  - One row for each runner: name, role, runtime, backend, state, a routed mark, and the reason of a failure.
  - Show one primary action by state: Stop for a running or starting runner, Start for every other managed runner.
  - Row menu: Restart, Edit, Set as route, Remove.
  - External runner: show no lifecycle action. Keep Set as route and Remove in the menu.
  - Do not list a runner that the core marks `implicit` while its health is not `healthy`. No picker and no palette entry lists it.
  - When the core hides the text of an error, show the sentence "The core hid the detail of this error."
  - No runner: show one sentence and the New runner button.
- **Runner detail, beside the list**
  - Show it when a runner is selected.
  - Header: name, state and health.
  - Buttons: Start or Stop by state, Restart, Edit, Remove. Show Set as route when the runner is not the route of its role.
  - Overview shows each time as a local time. It shows no internal counter.
  - Tabs: Overview, Configuration, Logs, and Capabilities when the runner reports them.
  - Logs tab: Level, a text filter and Pause. Show the lines of this runner only.
  - Configuration tab: a read view and an Edit form.
  - Mark file-sourced runners in the list and detail, including stopped and unavailable runners.
  - Show their file definition in a locked Configuration tab.
  - Confirm the runner ID, source path, and save destination before unlocking.
  - Keep lifecycle and role actions available while locked.
  - After successful Save or Cancel, show the locked preview. Keep the draft if Cancel fails.
  - Offer a fresh read when the file changes or the server has revoked the unlock.

Notes:

- `R-1` (merged) One picker per role, listing the runners of that role. It replaces the runtime and model pickers, "Use" in the role row and "Route" in the inspector.
- `R-2` (merged) One "New runner" button. It replaces "Start" on a role row, "Launch llama.cpp", "Launch LiteRT-LM" and both "Install" buttons.
- `R-3` (renamed) One primary action per row, chosen by the state. Restart, Edit, Set as route and Remove are in the row menu. A failed action shows its reason on the row.
- `R-4` (moved) The detail panel sits beside the list. It replaces the runner inspector below the table. Start is disabled for a running runner and Stop for a stopped one.
- `R-5` (merged) The Logs tab has the filters and Pause. It is the one log view for a runner. Selecting a runner changes no other filter.
- `R-6` (moved) This machine and the two runtime tiles leave this page. They live in Library.
- `R-7` (removed) The name Dashboard and the alias /runners. This page is the home at /.
- `R-8` (new) The core keeps one implicit runner for an older setup. A new installation shows no runner until the user launches one. The implicit runner appears when it answers health checks.

### New runner page

Use the workspace width for the launch form. Place model selection beside runtime configuration and review.

- Replaces: The Launch modal and the port recovery dialog.

Structure:

- **Opened by**
  - New runner on Runners.
  - Launch in an API routes cell.
  - Launch another in Chat.
  - Launch one in Tools.
  - Change in Setup.
  - The palette command New runner.
- **Model**
  - Role select.
  - Model list for the role: name, runtime, state. Show the default model of the role first, with the mark Recommended. Show six rows before the list scrolls.
  - A model that is not downloaded has a Download button. Show the progress on its row.
  - While a model downloads, show the progress and Cancel on a second line of the row. Hide Download.
  - A downloaded model whose checksum differs has the mark Unverified. The user can select it.
- **Runtime and backend**
  - Runtime select. The user can change it.
  - Offer each compatible runtime candidate, including candidates for a different backend. Show installation progress on the selected candidate.
  - Backend select with the state of each backend and the recommended mark.
  - Device select.
  - Port: automatic or a manual number. While the port is automatic, the field is disabled and shows the word Automatic.
  - Advanced options, collapsed.
- **Review**
  - The command line with Copy.
  - Warnings and blockers of the plan. An Unverified model gives a warning, not a blocker.
  - Busy port: the buttons Free the port and Use another port.
  - Route line. Role without a route and without a selected runner: the sentence "This runner becomes the <role> route when it is ready." and no checkbox.
  - Route line, every other case: the checkbox Route <role> to this runner. It is on when no usable runner serves the role, and off otherwise.
  - Primary button Launch.
  - Buttons Save as default and Discard.
- **After Launch**
  - Show the task progress and Cancel on the page.
  - If the user is still on New runner, return to the originating workspace after launch. Select the launched runner on Runners.
  - Keep the launch draft and show the reason for a failure.

Notes:

- `N-1` (kept) Show Model, Runtime, and Review together on the page.
- `N-2` (new) A model that is not downloaded can be downloaded in the list. The row shows progress during the download.
- `N-3` (new) The runtime can be changed here, and a missing runtime installs here. The backend is prefilled from the saved default or from the recommendation rule of WU-23.
- `N-4` (kept) The plan appears by itself, as today. A busy port is handled inside Review with two buttons, and Back returns to the originating workspace.
- `N-5` (new) A route line. The core routes the first ready runner of a role that has no route, so that case shows a sentence and no checkbox. Every other case shows a checkbox that is on only when no usable runner serves the role. A route that a hidden runner holds (`R-8`) counts as no route. Today the user must find "Use" afterwards.
- `N-6` (new) The draft survives leaving the page and a server discovery update. It ends on Launch or Discard. Opening the page with a role, a runtime, or a model changes that field only, and clears a field that the change makes invalid.
- `N-7` (new, WU-34) A model with a checksum mismatch stays usable. The row and the Review part show the mark Unverified with one sentence that states the cause.
- `N-8` (new, WU-34) The page shares the workspace frame. Advanced options opens with the same chevron row as Download source in Library.

### Library, Runtimes

Each runtime section groups its candidates and backends.

- Address: `/library/runtimes`
- Replaces: The Runtimes section of Resources and the readiness sections of System.

Structure:

- **Tabs**
  - Models, Suggestions, and Runtimes share one tab row. Runtimes shows the installed candidate count.
- **Hardware line**
  - CPU, core count, accelerators, NPU.
  - Details opens Settings, About this machine.
- **Runtime section**
  - LiteRT-LM and llama.cpp have separate headings in the workspace.
  - Each candidate has a row with its state and actions. Long diagnostic paths wrap within the row.
  - Name, platform, and state: Installed, Not installed, or Unavailable with the reason.
  - The version beside the platform. llama.cpp shows the stable version and build tag, for example `v1.1.0 (b12774)`.
  - The recommended mark.
  - Install or Update, and Remove.
  - Select, when more than one candidate of the runtime is installed.
  - Task progress and Cancel on the candidate row.
  - A missing prerequisite with the action that resolves it.
  - The LiteRT-LM heading shows the `uv` state.
- **Backend rows**
  - Backend name and effective state.
  - The detected state and the probe result in words.
  - Evidence and recovery expands the reason, sources, and diagnostic messages.
  - Probe, on a backend that the core can probe. Today that is LiteRT-LM CPU and GPU.
  - Override menu: Use detected state, Force on, Force off. Give each entry one line that states its effect.
  - Runtime not installed: state that the backends are checked after the install.
  - Show output in the failure toast and inline error for a runtime install, update, removal, check, or probe.
  - Show output opens the Logs tab filtered to that runtime candidate or backend.

Notes:

- `LR-1` (moved) The hardware summary wraps to the available width. The full inventory is in Settings.
- `LR-2` (moved) Each runtime section shows its install state and which backends work.
- `LR-3` (renamed) Override on each backend row, and Probe on each row that the core can probe. Today that is LiteRT-LM CPU and GPU. The Override menu has three entries: Use detected state, Force on, Force off. Each has one line that says what it does. They replace "Disable", "Enable with warning", "Clear override" and "Run and mark failed".
- `LR-4` (kept) Install acts here, as today. A missing prerequisite shows what to do about it. The recommended mark comes from WU-23.
- `LR-5` (removed) The summary cards Ready, Needs evidence and Blocked, and the second runtime list on System.

### Library, Models and Suggestions

Models lists the files in the active model folder. Suggestions lists the built-in downloads.
The filters and table sit directly in the workspace. The model and state columns resize with the window.

- Models opens at `/library/models`. Suggestions opens at `/library/suggestions`.
- Replaces: The Models section of Resources.

Structure:

- **Inventory**
  - Show the effective folder, a link to Storage, and Rescan. Refresh while visible.
  - Include local models with unknown formats or no compatible runtime. Show file paths and sizes.
  - Expand a grouped model to see its files.
  - Wrap long names, file paths, runner IDs, and diagnostics. Keep the action column visible at the minimum desktop width.
- **Download from Hugging Face**
  - Resolve a model repository or file link. Select files at the resolved revision and follow the download task.
- **Suggestions**
  - The count of missing models of the default set.
  - Primary button Download recommended. Hide the row when no model is missing.
  - Offer Dismiss on each suggestion. Keep dismissed suggestions out of Library and Setup across restarts.
  - Keep downloaded files available in Models and existing runners available in Runners.
- **Filters**
  - Find, Role, Runtime, State.
- **Model row**
  - Name, role, runtime, and size when the core reports it.
  - State: Downloaded, Downloading with percent, Not downloaded, or Failed with the reason.
  - Mark a suggested model Unverified when its checksum differs. Offer Delete only for files the application manages.
  - The runner that uses the model.
  - One action by state: Download, Cancel, Retry, or Delete.
- **Download source, collapsed**
  - Hugging Face by default, or a Nextcloud share URL.

Notes:

- `LM-1` (merged) One button downloads the default set. It replaces Select defaults, Select required, the checkboxes and Download selected.
- `LM-2` (kept) One state word and one action per row. A finished task note clears by itself.
- `LM-3` (new) The row names the runner that uses the model. Delete warns when a runner uses it.
- `LM-4` (moved) The source URL becomes a collapsed row. A failed gated download names the token variable to set.
- `LM-5` (removed) The three summary cards at the top of Resources and the Storage section, which moves to Settings.
- `LM-6` (new, WU-34) A checksum mismatch is a warning. The file stays, and a runner can use it. The row states that the file differs from the pinned checksum and that the publisher can have replaced it. A download that ends before the last byte is still a failure.

### API explorer

Open `/api-explorer` for inference examples, live model IDs, runner routes, and the complete core API.
Select an operation to inspect its method, address, access requirements, and editable request.
Send the request against the current listener. Inspect the response or stop a stream.
Choose credentials explicitly when testing inference keys or public access.

### Tools

Embeddings, Rerank, Decisions, and Benchmark appear as sibling tabs.

- Addresses: `/tools/embeddings`, `/tools/rerank`, `/tools/decisions`, `/tools/benchmark`
- Replaces: Benchmarks.

Structure:

- **Tabs**
  - Embeddings, Rerank, Decisions, and Benchmark.
- **Runner picker, the same in each tab**
  - List the runners of the matching role that are running, and healthy or degraded.
  - No such runner: one sentence and the button Launch one.
- **Embeddings**
  - Text input.
  - Add files. Accept the file types of the selected runner.
  - Create embedding and Cancel.
  - Result: dimensions, a vector preview, Copy JSON.
- **Rerank**
  - Query input.
  - Document list.
  - Rerank.
  - Result: the documents in rank order with scores.
- **Decisions**
  - Select a managed Decision runner.
  - Enter one state as text or JSON.
  - Add Choice, Yes/No, and Score questions to the same request.
  - Show the answer, probabilities, and any supplied confidence for each question.
  - Offer Cancel while the request runs.
- **Benchmark**
  - Role, Runner, Run benchmark, Cancel.
  - Progress, metrics, and ranks for each query, as today.
  - For Embedding, show Plain text and Retrieval formats.
  - For Retrieval, offer Auto-detect, Qwen, and Gemma model families.
  - Show the effective format and family in the result.

Notes:

- `T-1` (moved) Give each tool its own URL and palette entry.
- `T-2` (merged) One runner picker and one rule for a usable runner in Chat and in every tool: running, and healthy or degraded. "Launch one" opens the New runner page with the role set.
- `T-3` (new) Each tool keeps its input and result while the app is open.
- `T-4` (kept) Benchmark keeps progress, metrics, and ranks. Embedding results record the format and model family.
- `T-5` (new, WU-34) A tool never changes the runner by itself. When the chosen runner is not usable, the tool keeps the choice, disables its action, and names the state of that runner. Rerank has Cancel, like Embeddings.

### Chat

Chat keeps its structure.

- Address: `/chat`
- Replaces: Chat.

Structure:

- **Session tabs**
  - Select, rename, close, new chat.
  - Without a session: one sentence and a New chat button in the page.
- **Header**
  - Runner picker for the session and the state of that runner.
- **Banner, when the runner is not usable**
  - State the cause.
  - Start. Show the progress on the banner.
  - Launch another. It opens the New runner page from Chat. It reads Launch a runner when no Main runner exists.
- **Transcript**
  - Messages and thinking details.
- **Composer**
  - Message, Send, Abort while a reply is generated, Clear.
- **Generation panel**
  - System prompt, temperature, top P, top K, seed, max tokens, streaming, reasoning effort, thinking.

Notes:

- `C-1` (moved) The runner picker sits in the header beside its state. Today it is "Concrete main runner" in the side panel. It lists every Main runner with its state, so that the banner can start a stopped one. A session without a runner takes the runner of the Main route when that runner is usable. The entry "Choose runner" is a placeholder; the user cannot select it.
- `C-2` (renamed) Start shows its progress on the banner. "Launch another" opens the New runner page from Chat. It replaces "Open Runners", which leads to Dashboard.
- `C-3` (new) Clear asks before it deletes the transcript.
- `C-4` (kept) Tabs, transcript, composer and the Generation panel stay. Internal wording is replaced: Runner, Streaming, Thinking.

### Settings

Account, folders, appearance and maintenance.

- Addresses: `/settings/account`, `/settings/storage`, `/settings/appearance`, `/settings/maintenance`, `/settings/about`
- Replaces: System, and the Storage section of Resources and Setup.

Structure:

- **Section list**
  - Account and API key, Storage, Appearance, Maintenance, About this machine.
- **Account and API key**
  - Username.
  - Change password.
  - Sign out in the browser.
  - API address with Copy.
  - API key, hidden by default: Show, Copy, Replace.
- **Storage**
  - Five folders: application home, model folder, runtime folder, LiteRT-LM cache folder, llama.cpp cache folder.
  - For each folder: the current value, the value for the next start, the source, Choose, Save.
  - On desktop, Choose fills the field with the selected parent's `.g0litellama` subfolder. Typing sets an exact path.
  - A notice that changes apply at the next start.
  - Desktop: Quit, with the sentence "Start the app again to apply." Browser: the sentence "Restart the core to apply."
  - Keep the sentences of WU-22 for a change of the application home.
- **Appearance**
  - Theme: System, Dark, Light.
  - Accent: Bone, Iris, Peony.
- **Maintenance**
  - Stale runner processes with Recover.
  - Factory Reset with a typed confirmation.
  - A link that opens Setup.
- **About this machine**
  - The full hardware inventory.
  - The derived paths: database, runtimes, probe results.
  - The persistence state.

Notes:

- `S-1` (renamed) Settings replaces System. Each section has a URL, and the account menu in the top bar opens the first one.
- `S-2` (new) Replace asks first and says that the current key stops working at once.
- `S-3` (merged) Storage has one home. "Choose" fills the field and Save applies it at the next start. Quit asks first. The app does not start again by itself. Setup links here.
- `S-4` (moved) Appearance holds theme and accent from the top bar. Maintenance holds stale processes and Factory Reset. About holds the full hardware inventory and the paths.
- `S-5` (removed) Backend readiness and probes leave this page for Library, Runtimes.

### Setup

The first-run page. Every step acts in place.

- Address: `/setup`
- Replaces: Setup as built by WU-22 and WU-23.

Structure:

- **Folders line**
  - State the application home in one line.
  - Change folders opens Settings, Storage.
- **Checks**
  - Keep the checks of WU-22 and WU-23.
- **Step 1, Install**
  - List each item of the recommended set with its state.
  - Primary button Install recommended.
  - Show progress, the failure reason and a retry on each item.
  - Show output on a runtime failure opens Logs filtered to that runtime candidate.
- **Step 2, Launch the first runner**
  - State the recommended model, runtime and backend.
  - Primary button Launch.
  - Change opens the New runner page.
- **Step 3, First message**
  - Open Chat.
- **Rail**
  - Hide the Setup item when every step is done.
  - Step 2 is done when a Main runner has passed one health check. It stays done while that runner exists.
  - Keep Setup visible while the first Main runner starts or after its launch fails.
  - A runner of another role does not complete step 2.

Notes:

- `SU-1` (moved) The folder choice is one line at the top, because it decides where step 1 writes. The five cards live in Settings.
- `SU-2` (kept) This is the "Install recommended" button of WU-23. It runs here, with one progress row per item.
- `SU-3` (new) The launch runs here, with the recommended choice filled in. "Change" opens the New runner page. Today this step opens a modal and moves the user to Dashboard.
- `SU-4` (new) Setup leaves the rail when every step is done. It stays reachable by URL and from Settings.
- `SU-5` (kept) The landing rule of WU-22 stays: the app opens Setup while a step is open.
  A browser waits for runner state before choosing the landing page. A file-driven service opens Runners.
- `SU-6` (new, WU-34) The core records the first health check that a managed runner passes. Step 2 reads that fact. A later Start, Stop, or failure of that runner does not reopen Setup.

## Moves

Each section and frame part of today has one line.

| ID | Today | Target | Change |
| --- | --- | --- | --- |
| `M-01` | Frame: Rail: Dashboard | Runners, the home page | renamed |
| `M-02` | Frame: Rail: Benchmarks | Tools | renamed |
| `M-03` | Frame: Rail: Setup | Shown only while a setup step is open | kept |
| `M-04` | Frame: Rail: Resources | Library | renamed |
| `M-05` | Frame: Rail: System | Settings | renamed |
| `M-06` | Frame: Top bar: Accent and Theme selects | Settings, Appearance, and the account menu | moved |
| `M-07` | Frame: Top bar: inspector toggle and the global inspector | Removed. Check connection moves to the connection pill | removed |
| `M-08` | Frame: Drawer: Local feedback | Toasts | removed |
| `M-09` | Frame: Drawer: Durable Activity and task cards | Activity panel, Tasks and events | moved |
| `M-10` | Frame: Drawer: Raw logs | Activity panel, Logs, for all sources | moved |
| `M-11` | Frame: Command palette | Stays. Gains New runner, Account, Embeddings, Rerank, Benchmark. A task entry opens the Activity panel. The selected runner keeps Start, Stop, and Restart (`F-10`) | kept |
| `M-12` | Dashboard: This machine | Library, Runtimes (summary) and Settings, About (full) | moved |
| `M-13` | Dashboard: llama.cpp and LiteRT-LM tiles | Library, Runtimes | moved |
| `M-14` | Dashboard: Role rows: runtime and model pickers, Start, Use, two clear buttons | Runners, API routes: one runner picker per role | merged |
| `M-15` | Dashboard: Runners header: Launch and Install per runtime | One New runner button | merged |
| `M-16` | Dashboard: Runner table | Runners list | kept |
| `M-17` | Dashboard: Runner inspector | Runner detail panel beside the list | moved |
| `M-18` | Dashboard: Close runner dialog | Remove runner confirmation | renamed |
| `M-19` | Dashboard: Launch modal | New runner page at `/runners/new` | moved |
| `M-20` | Dashboard: Port recovery dialog | Inside Review on New runner | merged |
| `M-21` | Chat: Session tabs, transcript, composer, Generation panel | Stay | kept |
| `M-22` | Chat: "Concrete main runner" select | Runner picker in the header | moved |
| `M-23` | Chat: "Open Runners" | "Launch another", which opens New runner and remembers Chat | renamed |
| `M-24` | Benchmarks: Retrieval benchmark | Tools, Benchmark, at /tools/benchmark | moved |
| `M-25` | Benchmarks: Embeddings toggle | Tools, Embeddings, at /tools/embeddings | moved |
| `M-26` | Benchmarks: No rerank tool | Tools, Rerank, at /tools/rerank | new |
| `M-27` | Setup: Storage cards | Settings, Storage. Setup keeps one line and a link | moved |
| `M-28` | Setup: Checks | Stay. The uv check goes away with WU-23 | kept |
| `M-29` | Setup: Steps that open other pages | Steps that act in place | merged |
| `M-30` | Resources: Summary cards | Removed. The tabs carry the counts | removed |
| `M-31` | Resources: Storage | Settings, Storage | moved |
| `M-32` | Resources: Runtimes | Library, Runtimes | moved |
| `M-33` | Resources: Models | Library, Models | moved |
| `M-34` | System: Account | Settings, Account and API key, and the account menu | moved |
| `M-35` | System: Summary cards | Removed | removed |
| `M-36` | System: Hardware inventory | Settings, About this machine | moved |
| `M-37` | System: Backend readiness matrix | Library, Runtimes, under each runtime heading | moved |
| `M-38` | System: Backend probes | A Probe button on each backend row that the core can probe | moved |
| `M-39` | System: Runtime and persistence paths | Settings, Storage and About | merged |
| `M-40` | System: Maintenance and Factory Reset | Settings, Maintenance | moved |

## Words

Use the target word on every button, menu, dialog and toast.

| ID | Action | Today | Target |
| --- | --- | --- | --- |
| `W-01` | Create a new runner and start it | Start (role row), Launch llama.cpp, Launch LiteRT-LM, Launch Runner | Launch |
| `W-02` | Start a runner that exists | Start, Start chosen runner | Start |
| `W-03` | Delete a runner | Delete, Close, Close runner | Remove |
| `W-04` | Send a role's API traffic to a runner | Use, Route | Set as route |
| `W-05` | Install a runtime | Install (acts on Resources, navigates on Dashboard) | Install, and it always acts |
| `W-06` | Go to another page | Open Resources, Open Runners, Install llama.cpp | A link that names the page, used only when the action cannot happen in place |
| `W-07` | The three roles | Main agent, Embeddings, Reranking and Main, Embedding, Reranking | Main, Embedding, Reranking |
| `W-08` | Pick a folder | Browse, which also saves | Choose, which fills the field. Save applies it |
| `W-09` | Force a backend on or off | Enable with warning, Disable, Clear override | Override: Force on, Force off, Use detected state |
| `W-10` | The panel for a runner | Runner inspector, beside a global Inspector | Runner detail. No second inspector exists |

## Behaviour rules

The rules apply to every page.

### Feedback

- `FB-1` Every action ends in a toast that names the object and the result.
- `FB-2` A control that started a task shows the progress on itself until the task ends.
- `FB-3` An error appears beside the control that caused it, and stays until the user acts or dismisses it.
- `FB-4` The Activity control shows running tasks and marks a failure, with the panel closed.
- `FB-5` A form stays open until the server accepts it. A failed save keeps the typed values.
- `FB-6` (WU-34) An error states first what failed, in one sentence of the app. The text of the server follows it. Show at most three lines of server text, with Show more for the rest.
- `FB-7` (WU-34) A task that failed shows its reason on the control that started it, also after the user leaves the page and comes back.
- `FB-8` (WU-34) Show a percent as a whole number, a size with one decimal, and a score with three decimals.

### Confirmation

- `CF-1` Ask before: Replace API key, Remove runner, Delete model, Remove runtime, Clear chat, Quit, Factory Reset.
- `CF-2` Ask before stopping a runner that is the route of a role, and say which role loses its route.
- `CF-3` Stop on a runner without a route needs no question.
- `CF-4` Every dialog closes on Escape and on its Cancel button. While the confirmed request runs, the dialog stays open and its buttons are disabled.

### Look

- `LK-1` (WU-34) A panel that opens over a page is a floating surface. It has the radius, the border, and the gap to the window edge of a page card. Page content does not show through its text.
- `LK-2` (WU-34) Every field shows a border in both themes: a select, a text field, a text area, and a disabled field.
- `LK-3` (WU-34) Buttons, selects, and text fields share one radius. Cards and panels share one radius.
- `LK-4` (WU-34) A row that the user can select has the border of a card. The selected row has the strong border.
- `LK-5` (WU-34) A part that opens and closes uses the chevron row. No part shows the native triangle of the browser.

### Processes

- `PR-1` (WU-34) The app opens no window for a process that it starts. This holds for a runner, an install, a check, a probe, and a hardware scan.
- `PR-2` (WU-34) Stop and Remove report the result after the runner process has ended, or after the wait limit. While the process ends, the row shows the pending text of the action.

### State

- `ST-1` A selection changes only what it names. Selecting a runner changes no filter elsewhere.
- `ST-2` The New runner draft and each tool's input last until the user discards them or the app closes.
- `ST-3` A server update never resets a field the user has changed.
- `ST-4` One rule decides which runners are usable, in Chat and in every tool.
- `ST-5` A page keeps its scroll position and open tab when the user comes back.

## Flows

Each flow is one task on the target layout.
The counts for the target are a design intent. They are not measured.

### `FL-01` First start to first reply (desktop)

- Today: 13 steps, 7 places, 10 changes of place.
- Target: 5 steps, 3 places, 2 changes of place.

1. Choose the application home and any optional folder overrides on Create account. Create the account.
2. The app opens Setup with the selected folders active.
3. Setup: Press Install recommended. Runtimes and default models install here.
4. Setup: Press Launch. The recommended runner starts and becomes the Main route.
5. Chat: Press Open Chat. Type and send.

### `FL-02` Launch one more runner

- Today: 7 steps, 2 places, 2 changes of place.
- Target: 4 steps across Runners and New runner.

1. Runners: Press New runner. The New runner page opens.
2. Runners: Pick role and model. Backend and device are filled in.
3. Runners: Read the plan. Keep or clear the route checkbox. Press Launch.
4. Runners: The Runners page selects the launched runner.

### `FL-03` The runtime is not installed yet

- Today: 3 steps, 2 places, 2 changes of place.
- Target: 3 steps across Runners and New runner.

1. Runners: Press New runner.
2. Runners: New runner shows the available runtime candidates. Press Install there and wait.
3. Runners: Go on with the launch.

### `FL-04` Make a backend usable

- Today: 5 steps, 3 places, 2 changes of place.
- Target: 3 steps, 2 places, 1 changes of place.

1. Open Library, Runtimes. Each backend row shows its state.
2. Library: Press Probe on the row, where the core can probe that backend. Optional: Override.
3. Runners: New runner: pick the backend.

### `FL-05` Chat when the runner is down

- Today: 5 steps, 2 places, 2 changes of place.
- Target: 3 steps, 1 places, 0 changes of place.

1. Chat: The banner says the runner is stopped. Press Start. The banner shows the progress.
2. Chat: Or press Launch another. New runner remembers Chat as its return destination.
3. Chat: Send.

### `FL-06` Create an embedding

- Today: 5 steps, 2 places, 2 changes of place.
- Target: 3 steps, 1 places, 0 changes of place.

1. Tools: Open Tools, Embeddings.
2. Tools: Pick a runner. If none runs, press Launch one. New runner remembers the active tool.
3. Tools: Enter text, add files, Create embedding, Copy JSON.

### `FL-07` Read the logs of one runner

- Today: 4 steps, 3 places, 2 changes of place.
- Target: 2 steps, 1 places, 0 changes of place.

1. Runners: Select the runner.
2. Runners: Open its Logs tab. Filter or pause there.

### `FL-08` Find out whether a click worked

- Today: 3 steps, 3 places, 2 changes of place.
- Target: 1 steps, 1 places, 0 changes of place.

1. Runners: Press Restart. The row shows the progress and a toast reports the result.

### `FL-09` Change a storage folder

- Today: 3 steps, 2 places, 1 changes of place.
- Target: 3 steps, 2 places, 1 changes of place.

1. Settings: Settings, Storage: choose a folder and press Save.
2. Settings: Press Quit and confirm.
3. Outside the app: Start the app again. In a browser: restart the core.

### `FL-10` Copy or replace the API key

- Today: 3 steps, 1 places, 0 changes of place.
- Target: 3 steps, 1 places, 0 changes of place.

1. Settings: Open the account menu and choose Account and API key.
2. Settings: Show, Copy.
3. Settings: Replace: confirm first.

## Decisions

I accepted all six on November 19.

- `D-1` **Is Runners the home page?** Yes. The app exists to serve models, so the first screen shows what is serving and where the API traffic goes.
  - Not chosen: A separate Overview page with hardware and health. It adds a page that changes nothing by itself, which is what Dashboard is today.
- `D-2` **Does Setup stay in the rail?** Only while a step is open. After that it is a link in Settings.
  - Not chosen: Keep it always. It then repeats Library and Settings for the rest of the app's life.
- `D-3` **Is launching a panel or a page?** A full page at `/runners/new` keeps the draft and the originating workspace.
- `D-4` **One Tools page or three rail items?** One destination with three tabs and three URLs.
  - Not chosen: Embeddings, Rerank and Benchmark as rail items. The rail grows to seven for tools that are used rarely.
- `D-5` **Where does backend readiness live?** Under each runtime heading in Library.
  - Not chosen: A separate Readiness tab in Library. It keeps the matrix view and keeps the split between a runtime and its backends.
- `D-6` **Does the global inspector survive?** No. Its three blocks are a page name, a connection check and a colour legend.
  - Not chosen: Keep the panel and give it real content, such as the selected runner. The runner detail panel already does that job.

## Outside this document

- The reload cost: chat saves and WebSocket status frames that reload six requests. It is a data-flow fix and needs its own change.
- The unused backend surface: routes, WebSocket messages, action types and state fields left from the terminal UI.
- New capabilities besides Rerank: image and audio in Chat, external runners, benchmark history, probes for llama.cpp backends.
- Visual style, except `LK-1` to `LK-5`. The wireframes show structure and words. Colours, type and spacing stay as they are.

## Sources

- The inventory of the UI of today is the UI Map: https://claude.ai/artifact/HgJFKRxwbvsHxycJwoVozd
- The published view of this document: https://claude.ai/artifact/V54BYU9zXZP81Ls5eGM8Gg
