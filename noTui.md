# noTUI: browser and desktop UI architecture research

> Research snapshot: 2026-07-22
>
> Scope: replace the terminal UI with a polished cross-platform UI while keeping
> the Go runtime, API, supervisor, stores, installers, and model processes.
>
> Priority: macOS and Windows; Linux is secondary.
>
> Status: historical research, superseded by the October 2026 Wails v3 port.
> The current desktop contract is [docs/desktop.md](docs/desktop.md).
> The Tauri recommendation below describes the July decision, not current authority.
> The [README](README.md) describes the current web UI and core targets.

## Decision

Build one independent **Svelte 5 + strict TypeScript + Vite + Tailwind**
frontend against the existing local HTTP API. Keep it runnable in a normal
browser for development and optional local access, and package it with
**Tauri 2** for the product. Tauri should own only desktop concerns: starting
and stopping the Go executable, window and tray behavior, single-instance
handling, autostart, updates, and native file dialogs.

This is a **greenfield UI in every option**. No presentation code is available
for reuse outside the TUI. “Browser first” means the newly built UI can serve
both browser and desktop targets; it is not a migration of an existing web UI.
The reusable project assets are the Go services, control seam, persistence,
supervisor, and API contracts.

Keep the Go server as the canonical product boundary:

- REST for reads and mutations;
- the existing replayable SSE stream for state/event updates;
- streaming `fetch` against `/v1/*` for generated tokens;
- the existing WebSocket only where it already adds value, chiefly logs and
  live status;
- Tauri IPC only for shell functions, not a second copy of the domain API.

The smallest robust production layout is for Go to embed and serve the compiled
SPA on its own loopback listener. A browser and the Tauri WebView then load the
same URL. This avoids a production CORS/custom-protocol matrix and keeps a real
browser deployment viable.

**Wails 3 is the strongest future alternative**, especially if one Go-hosted
executable becomes more important than framework maturity. Its architecture now
includes the required tray, single-instance, autostart, updater, WebView, and
TypeScript binding features. It is still officially **alpha**, however, while
Wails 2 lacks a first-class system-tray story. Re-evaluate Wails 3 after a stable
release; do not make an alpha framework the application shell today.

Do not choose Muon for this product. It is a thin, stale Ultralight experiment,
not a maintained desktop application framework.

## Why this fits the project

The original shared-backbone goal has largely succeeded. The TUI is not the
only owner of the runtime. Current startup code constructs shared Go services
and then exposes them through both TUI controllers and the HTTP server. The
server already covers substantially more than a thin status API.

```mermaid
flowchart LR
    UI["Svelte/Vite frontend"]
    Browser["Normal browser"]
    Shell["Tauri desktop shell"]
    API["Go loopback server"]
    Services["Command bus, stores, controllers"]
    Runtime["Supervisor, model and runtime processes"]

    Browser --> UI
    Shell --> UI
    UI -->|"REST, SSE, streaming fetch, limited WebSocket"| API
    Shell -->|"start, monitor, stop"| API
    API --> Services
    Services --> Runtime
```

Relevant live contracts:

- [README.md](README.md) documents the loopback server, headless mode, app-home
  persistence, runtime/model policy, and the command-execution trust boundary.
- [API.md](API.md) defines control routes for runners, runtime and model
  installation, tasks, settings, sessions, hardware/readiness, persisted state,
  SSE events, WebSocket subscriptions, and the OpenAI-compatible `/v1/*` proxy.
- [cmd/g0litellama/main.go](cmd/g0litellama/main.go) composes the command bus,
  SQLite stores, supervisor, controllers, installer services, proxy, HTTP
  server, and optional TUI.
- [internal/control](internal/control) is already the transport-free operation
  seam. Architecture checks require both TUI and server mutations to pass
  through it, so a Go-native UI can become another adapter without reaching
  into supervisor/store internals.
- [internal/server/server.go](internal/server/server.go) contains the HTTP router
  and current browser-development origin policy.
- [internal/server/websocket.go](internal/server/websocket.go) implements the
  WebSocket request tunnel and subscriptions.
- [internal/tui](https://github.com/KRZ303/g0liteLLaMa/tree/9bcdc12304b943ff5f1afb40d3408172669b4a0f/internal/tui) still contains some product behavior that has not
  yet been promoted into a reusable service/API.

### What a web frontend can already do

| Capability | Current backend suitability |
|---|---|
| Dashboard and health | Ready: health, status, hardware, backend readiness, state projections, and events exist. |
| Runner lifecycle | Ready: create/update/start/restart/stop/close/routing actions and task cancellation exist. |
| Runtime and model management | Largely ready: catalog, download/delete, install/select/delete, probes, and task progress exist. |
| Settings | Ready through native settings routes and persisted projections. |
| Chat | Mostly ready: OpenAI-compatible streaming and persisted chat-session operations exist. Generation orchestration is still client-owned. |
| Logs | Ready through the existing WebSocket log subscription. |
| Reconnection | Strong base: persisted state plus replayable event revisions are better than reconstructing state from transient WebSocket messages. |
| Browser development | Ready for the shell: desktop-service accepts one exact configured Vite origin, rejects other actual/preflight origins, and exchanges a one-time capability for a bounded session. |

### Gaps before full TUI retirement

Desktop phases 1 and 2 closed the launch/security/host foundation: explicit
`--desktop-service` mode binds an ephemeral loopback port, publishes a bounded
readiness record, enforces exact origins and session credentials, and serves the
embedded Svelte SPA with history fallback. The remaining backend/product gaps
are not reasons to abandon the API architecture:

1. **Benchmark ownership.** Benchmark orchestration currently lives in
   `internal/tui/benchmark.go`, but it is client logic over existing runner and
   `/v1` calls and can be ported to the SPA for parity. Promote it to a
   backend-owned task/result contract only if benchmarks must survive window
   hide, reload, or disconnect. Do not create an API merely to mirror a screen.

2. **Runtime discovery and launch planning.** The TUI scans installed runtime
   folders, invokes `llama-server --list-devices`, validates OpenVINO targets,
   and constructs complete runner commands. Existing runtime-install routes do
   not expose all discovered variants/devices. Add one read-only discovery and
   launch-plan surface rather than reimplementing backend command rules in
   TypeScript.

3. **Long-lived chat ownership.** A browser can stream `/v1/chat/completions`
   and persist the resulting session today. For a tray application, a hidden or
   reloaded WebView should not own a critical long-running generation. The
   durable version is a Go-owned generation task that survives UI lifecycle and
   exposes stream/reconnect/cancel semantics.

4. **Host operations missing from HTTP.** Application-home/model-folder updates,
   manual backend enable/disable, and restricted zombie port/process inspection
   are TUI-local filesystem/OS operations. Expose narrow validated operations;
   never offer a generic process-kill or file-write API. Native path dialogs are
   valid narrow Tauri IPC, followed by a backend settings mutation.

5. **Desktop packaging.** Current release scripts emit macOS and Windows Go
   executables with the embedded SPA, not native application bundles. They do
   not build `.app`, DMG, MSI/NSIS, icons, signing, notarization, autostart, or
   an updater. Linux is not currently in the release target matrix.

6. **Process ownership.** Closing the window should hide it and keep the Go
    process alive. Explicit **Quit** must stop managed jobs, shut down Go
    cleanly, and leave no orphan. Crash recovery and existing-daemon attachment
    need deterministic behavior.

7. **Selected-runner inference.** TUI chat/benchmark code can call a chosen
    runner upstream directly. A browser may be blocked by that runner's CORS,
    while the public `/v1/*` proxy routes by global role. Add a narrowly scoped
    runner tunnel only if per-session runner selection without changing global
    routing is a retained product requirement.

8. **Live runner projection.** Polling `/runners` works now. Command-bus state
    is refreshed during reads rather than on every supervisor transition, so a
    dedicated live runner feed is optional polish, not a phase-one blocker.

9. **Chat-history convergence.** The API contract states that API-observed chat
    sessions are separate from local TUI chat sessions. Decide whether old TUI
    history is disposable, exportable, or migrated before calling the web UI a
    replacement.

## Transport and integration decision

### REST should remain the main command/query API

The app already has documented HTTP resources, action types, error behavior,
tasks, and OpenAPI coverage. Local REST overhead is insignificant beside model
loading and inference. Replacing it with generated Tauri commands or Wails
bindings would create a second contract, prevent normal-browser use, and force
two frontends to solve the same lifecycle and error semantics.

Use REST for:

- initial state and individual resource reads;
- runner/runtime/model/settings/session mutations;
- task creation and cancellation;
- health/readiness checks;
- non-streaming OpenAI-compatible requests.

Generate TypeScript types from
[docs/openapi/g0litellama.openapi.json](docs/openapi/g0litellama.openapi.json),
or keep a small typed `fetch` client until generation pays for itself. Do not add
Redux, a repository layer, and an event abstraction before the first vertical
slice proves they are needed.

### SSE is the right state-change feed

The native event stream already maps the durable action bus into a browser
primitive with revision replay. One `EventSource` connection can trigger
targeted state refreshes after reconnect. This is simpler and more resilient
than making one transient WebSocket connection the sole source of truth.

If desktop authentication uses an `HttpOnly`, same-origin session cookie,
native `EventSource` works without putting credentials in URLs. If bearer
headers are required, consume the SSE response with `fetch` instead because
`EventSource` cannot set arbitrary request headers.

### Keep token generation on streaming HTTP

Browsers and WebViews can consume `/v1/chat/completions` through streaming
`fetch`. This preserves compatibility with OpenAI clients and avoids wrapping
an already-streaming protocol inside another WebSocket protocol. Cancellation
maps naturally to `AbortController` plus the existing task-cancel surface where
app-owned tasks are used.

### Use the existing WebSocket selectively

The project WebSocket supports request tunnelling, streaming response chunks,
status subscriptions, and logs. It is useful for the capabilities that already
exist only there, especially live logs. It should not become the default for
ordinary request/response work merely because a desktop WebView is involved.

The implementation is deliberately small: JSON text frames, ping/pong, and
close handling, without binary messages, continuation frames, or extensions.
That is adequate for normal browser-generated JSON frames, but another reason
not to invent a larger application protocol on top of it.

### Reserve native IPC for shell-only capabilities

Appropriate native calls:

- show/hide/focus window;
- open file/folder dialogs;
- tray commands and notifications;
- autostart and updater controls;
- open external links;
- retrieve the child endpoint/readiness result during bootstrap.

Inappropriate native calls:

- duplicate runner, task, model, settings, chat, and event APIs;
- expose raw Go objects directly to the renderer;
- let a renderer spawn arbitrary processes.

This narrow split allows Tauri, a browser, Electron, or a future Wails shell to
host the same application UI.

## Frontend recommendation

### Svelte 5 + TypeScript + Vite

Svelte 5 is the accepted renderer. It keeps the static shell lean while
supporting strict TypeScript, Tailwind, selected Bits UI/shadcn-svelte
primitives, and Lucide. Native controls remain first choice; add copied
components only when they solve an accessibility or interaction gap. Do not
maintain parallel framework experiments.

Choose Vite first:

- the current server already permits its conventional port `5173`;
- both Tauri and Wails document Vite-oriented templates;
- this is a static local SPA with no SEO or server-rendering need;
- Rsbuild can replace it later if measured build performance warrants a move.

Suggested minimum frontend layers:

```text
web/
  src/lib/api/   typed HTTP, SSE, WebSocket adapters
  src/features/  dashboard, runners, chat, install, benchmark, settings
  src/lib/       selected shared shell components when repetition warrants them
  src/           shell, routing, layout, and theme
```

Server state should come from the API and event stream. Keep only view state in
Svelte. No query framework or Redux-style store is needed for the foundation;
add one only after measured endpoint coordination makes the native client
insufficient.

Tailwind and selected accessible primitives make a polished interface faster; the wrapper itself does
not make an app beautiful. System WebViews affect rendering consistency, not
the design system. Test the finished UI on both WKWebView and WebView2.

## Approach comparison

| Approach | Maturity on 2026-07-22 | Greenfield UI stack | Same new UI can run in browser | Uses current API | First-class tray | Backend shape | Product verdict |
|---|---|---|---:|---:|---:|---|---|
| Browser/PWA | Production web platform | TypeScript web | Yes | Yes | No | Separately started local Go daemon | Fastest API/UI proof, not final standalone app |
| **Tauri 2** | Stable, active | TypeScript web | Yes | Yes | Yes | Bundled Go sidecar | **Best production choice now** |
| Wails 2 | Stable | TypeScript web | Yes, if HTTP boundary stays | Yes | Not first-class in v2 docs | Go host/in-process | Stable base, wrong feature set for this goal |
| **Wails 3** | Officially alpha | TypeScript web | Yes, if HTTP boundary stays | Yes | Yes | Go host/in-process | Best future challenger; wait for stable |
| Muon | No releases; repository last pushed in 2023 | HTML/CSS/JS with Ultralight limits | Partly | Possible | No complete shell framework | Go + Ultralight | Reject |
| Electron | Mature, active | TypeScript web | Yes | Yes | Yes | Bundled Go child | Strong compatibility fallback, heavier |
| Neutralinojs | Active | TypeScript web | Yes | Yes | Yes | Go child or extension | Credible lightweight experiment, weaker product tooling |
| Fyne | Mature Go toolkit | Go widgets/canvas | No | Optional | Yes | In-process Go | Best pure-Go candidate, poor fit for preferred UI stack |
| Gio | Active low-level Go UI | Go immediate mode | No | Optional | No first-class tray API | In-process Go | Too much UI/platform work |
| Flutter | Mature desktop toolkit | Dart/Flutter | No | Yes | Third-party plugin | Go sidecar | Capable, but adds Dart without solving a current gap |
| DIY WebView + tray | Components exist | TypeScript web | Yes | Yes | Assemble it | Go host or child | Reinvents a desktop framework |

## Detailed option analysis

### 1. Browser SPA or installable PWA

#### Integration

Compile the Svelte SPA and serve it from the Go listener. Users open a local URL
such as `http://127.0.0.1:9379/`. Development keeps Vite on `5173`; production
uses one origin for UI, REST, SSE, WebSocket, and streamed completions. Fix the
actual-request Origin check before exposing this page as a supported product.

#### Strengths

- Smallest proof of the original API-first architecture.
- Zero native-shell code and fastest frontend iteration.
- One newly built UI codebase serves both browser and later Tauri targets.
- Useful as an advanced local admin page even after desktop packaging exists.
- Browser accessibility and developer tools are excellent.

#### Limits

- A PWA can appear in the launcher, dock/taskbar, task switcher, and support app
  shortcuts, but the web platform has no general app-owned system-tray API.
- Service workers are event-driven and may be stopped. They cannot be treated
  as a continuously running local daemon or model supervisor.
- The Go backend still needs installation, startup, shutdown, and updates.
- A remotely hosted page controlling localhost is a poor design. Chrome's Local
  Network Access rollout prompts when a public site reaches loopback/local
  addresses, and the command-execution API should not be opened to broad web
  origins anyway.
- Browser close/reload interrupts UI-owned generation unless generation is
  promoted to a server task.

#### Verdict

Use this as the **first development host**, not as a separate frontend project
or mandatory shipped PWA. The final product remains the tray application.

Primary references:
[PWA installation](https://web.dev/learn/pwa/installation),
[service-worker background limits](https://developer.mozilla.org/en-US/docs/Web/Progressive_web_apps/Guides/Offline_and_background_operation),
[Chrome Local Network Access](https://developer.chrome.com/blog/local-network-access),
[EventSource](https://developer.mozilla.org/en-US/docs/Web/API/EventSource), and
[WebSocket](https://developer.mozilla.org/en-US/docs/Web/API/WebSockets_API).

### 2. Tauri 2 with the Go executable as a sidecar

#### Integration

Package the platform-specific `g0litellama` binary as a Tauri sidecar. On app
startup, the Rust shell:

1. enforces single-instance behavior;
2. starts or attaches to the Go backend;
3. receives its endpoint and readiness result;
4. opens the WebView at the Go-served SPA URL;
5. creates tray commands for Show, Hide, Start/Stop service as appropriate, and
   Quit;
6. keeps the backend alive when the window is hidden;
7. performs graceful shutdown only on explicit Quit or update.

Tauri officially supports external binaries in any language. Sidecars must be
provided per target triple, which aligns with the repo's existing per-platform
Go release binaries.

#### Strengths

- Stable current release line and active maintenance. The checked release was
  [Tauri 2.11.5](https://github.com/tauri-apps/tauri/releases/tag/tauri-v2.11.5).
- Official tray APIs, single-instance, autostart, updater, process/shell, dialog,
  notification, and distribution support.
- Uses WKWebView on macOS, WebView2 on Windows, and WebKitGTK on Linux instead of
  bundling Chromium with every app.
- Keeps the Go backend almost unchanged and preserves normal-browser access.
- Tauri's capability model can limit which windows may invoke shell functions.
- Fits gradual migration: browser UI first, shell second, TUI retained until
  parity.

#### Costs and risks

- Adds Rust and Tauri tooling to a Go/TypeScript repo.
- Produces an application bundle containing a shell and a Go sidecar, not one
  executable. This is operationally normal, but process ownership must be
  correct.
- System WebViews can render slightly differently. macOS and Windows need
  target-native UI tests.
- Linux WebKitGTK and tray behavior varies by desktop environment; Tauri's tray
  documentation also notes Linux event limitations. This is acceptable only
  because Linux is explicitly secondary.
- Windows distribution must account for WebView2 availability; Tauri supports
  bootstrapper, offline, and fixed-runtime strategies with different installer
  sizes and offline behavior.
- Code signing, notarization, Windows signing, updater signatures, and native
  installers remain real release work.
- Tauri permissions must not expose a generic renderer-controlled shell command.

#### Project suitability

High. The current Go build is already a small, `CGO_ENABLED=0` process that
owns all important runtime resources. Tauri does not need to understand model
processes or reimplement the supervisor. Current external model runtimes and
models remain external app data; wrapping the controller does not make GPU
dependencies self-contained.

#### Verdict

**Recommended production shell.** It requires the least backend refactor while
meeting every important desktop requirement today.

Primary references:
[sidecars](https://v2.tauri.app/develop/sidecar/),
[system tray](https://v2.tauri.app/learn/system-tray/),
[process model and system WebViews](https://v2.tauri.app/concept/process-model/),
[capabilities](https://v2.tauri.app/security/capabilities/),
[distribution](https://v2.tauri.app/distribute/), and
[Windows installers/WebView2](https://v2.tauri.app/distribute/windows-installer/).

### 3. Wails

Wails deserves separate v2 and v3 decisions because their desktop feature sets
and maturity differ materially.

#### Wails 2

Wails 2 is stable; the checked release was
[v2.13.0](https://github.com/wailsapp/wails/releases/tag/v2.13.0). It embeds a
web frontend in a Go application and generates JavaScript/TypeScript bindings
to Go methods. This removes the Rust shell and can yield a single Go-hosted app
bundle.

The problem is the stated requirement, not basic windowing: system tray is not
a documented first-class Wails 2 facility. It can be assembled with another Go
tray library and window show/hide calls, but then lifecycle and platform behavior
become application-owned. That erodes Wails' simplicity exactly where this app
needs a reliable shell.

**Verdict:** stable but not the best fit. Do not choose Wails 2 merely to avoid a
small Rust shell.

Reference: [Wails v2 menus](https://wails.io/docs/reference/menus/).

#### Wails 3

Wails 3 adds the desired architecture:

- official system tray and menus;
- single-instance handling;
- autostart manager;
- updater support;
- React/Vue/Svelte TypeScript templates with Vite;
- generated type-safe Go-to-TypeScript bindings;
- native WebViews on each platform.

It is a very natural match for a Go backend. A mature Wails 3 version could move
the application composition currently in `cmd/g0litellama` into a reusable Go
package, start the HTTP server in-process, and host the same SPA. It could also
bind only shell helpers directly.

Directly binding every controller is tempting but wrong for this project. It
would bypass the original shared API backbone, duplicate browser behavior, and
make Wails difficult to replace. Even under Wails, retain REST/SSE/streaming HTTP
as the domain boundary.

The blocker is maturity. Wails' own status page said **Alpha** on 2026-07-07;
the checked prerelease was
[v3.0.0-alpha2.117](https://github.com/wailsapp/wails/releases/tag/v3.0.0-alpha2.117).
Alpha shell, updater, and lifecycle behavior is not the right base for a signed,
auto-updating tray product.

**Verdict:** re-evaluate when stable. If Wails 3 becomes stable before desktop
implementation starts, run a one-week lifecycle spike against the same SPA and
API before final shell commitment.

Primary references:
[Wails 3 status](https://v3.wails.io/status/),
[architecture](https://v3.wails.io/concepts/architecture/),
[system tray](https://v3.wails.io/features/menus/systray/),
[bindings](https://v3.wails.io/features/bindings/methods/),
[single instance](https://v3.wails.io/guides/single-instance/),
[manager/autostart API](https://v3.wails.io/concepts/manager-api/), and
[first application/templates](https://v3.wails.io/quick-start/first-app/).

### 4. Muon

[Muon](https://github.com/ImVexed/muon) is approximately 300 lines of Go around
Ultralight. Its README demonstrates JavaScript-Go interop, GPU rendering, live
reload, and small example output compared with Electron. That is an interesting
proof of concept, not enough product surface for this application.

#### Problems

- No GitHub releases; only 79 commits; repository last pushed 2023-03-15 when
  checked.
- No maintained tray, single-instance, autostart, updater, installer, signing,
  permission, or child-process lifecycle framework.
- README pins an old Ultralight 1.1 prerelease and notes incomplete browser
  compatibility and adjacent native libraries.
- Ultralight is proprietary software. Current terms offer a limited free tier;
  Pro is listed at $3,000/year/application for qualifying companies, with
  enterprise licensing above that.
- Native SDK and CGO packaging create more platform risk than the current
  pure-Go controller.

Muon would require building the missing desktop framework around a less common
renderer while accepting commercial licensing and stale integration code.

**Verdict:** reject.

Primary references:
[Muon repository](https://github.com/ImVexed/muon),
[Ultralight pricing](https://ultralig.ht/pricing/), and
[Ultralight terms](https://ultralig.ht/terms).

### 5. Electron

Electron packages Chromium and Node.js. Its main process can spawn the existing
Go executable; its renderer can use the exact Svelte/Vite SPA; and its tray,
window lifecycle, packaging, signing, and update paths are mature.

#### Strengths

- Most consistent rendering across macOS, Windows, and Linux.
- Mature tray and multi-window behavior.
- Large packaging, updater, testing, and native-module ecosystem.
- Straightforward Go child-process supervision.
- Best fallback if WKWebView/WebView2 differences cause real product problems.

#### Costs

- Bundled Chromium and Node make install and idle-runtime overhead materially
  larger than system-WebView shells.
- Node adds a privileged dependency and supply-chain surface.
- Renderer security needs strict context isolation, sandboxing, narrow preload
  APIs, and no Node integration.
- It does not improve reuse of the Go backend compared with Tauri.

Model files and external inference runtimes will dwarf shell disk size in many
installations, so package size alone is not decisive. Idle memory, update size,
attack surface, and release maintenance still matter.

**Verdict:** strong second-choice production shell. Choose it only after a
measured Tauri/WebView problem or an Electron-only requirement appears.

Primary references:
[Electron process model](https://www.electronjs.org/docs/latest/tutorial/process-model),
[Tray API](https://www.electronjs.org/docs/latest/api/tray/),
[application distribution](https://www.electronjs.org/docs/latest/tutorial/application-distribution/),
[Forge packaging](https://www.electronjs.org/docs/latest/tutorial/tutorial-packaging), and
[updates](https://www.electronjs.org/docs/latest/tutorial/updates).

### 6. Neutralinojs

Neutralino uses the operating system WebView, runs a built-in local static
server, exposes native APIs including tray and process spawning, and supports
extensions over an authenticated WebSocket protocol. It was active when
checked; current release was
[v6.8.0](https://github.com/neutralinojs/neutralinojs/releases/tag/v6.8.0).

It can either spawn the Go binary or treat Go as a Neutralino extension. The
former preserves the current API cleanly; the latter adds a second WebSocket
protocol with little benefit.

#### Advantages

- Small system-WebView shell.
- Supports the preferred TypeScript web stack and a browser-portable new UI.
- Built-in tray, dialogs, process functions, and resource embedding.
- No Rust toolchain.

#### Disadvantages

- Sidecar naming, discovery, process trees, graceful shutdown, signing, update
  orchestration, and target packaging remain more application-owned than in
  Tauri.
- Extensions add another process and IPC layer; developers package extension
  binaries themselves.
- Smaller desktop ecosystem and fewer high-assurance lifecycle primitives.
- Generic command-string spawning deserves extra care for this application's
  existing command-execution trust boundary.

**Verdict:** credible lightweight experiment, but Tauri is the safer product
shell for a long-lived tray service.

Primary references:
[Neutralino documentation](https://neutralino.js.org/docs/),
[OS APIs](https://neutralino.js.org/docs/api/os/),
[extensions](https://neutralino.js.org/docs/how-to/extensions-overview/),
[custom APIs and packaging responsibility](https://neutralino.js.org/docs/api/custom/), and
[CLI/build](https://neutralino.js.org/docs/cli/neu-cli/).

### 7. Fyne: strongest Go-native option

[Fyne](https://github.com/fyne-io/fyne) is the only Go-native candidate in this
review that already covers the critical tray requirement across macOS, Windows,
and Linux. The checked release was
[v2.8.0](https://github.com/fyne-io/fyne/releases/tag/v2.8.0). It has packaging
tools, desktop/mobile/WebAssembly targets, and APIs that can associate a window
with a tray icon.

#### Integration

Extract current startup composition from `cmd/g0litellama` into a reusable Go
application package, then implement Fyne as another adapter over
`internal/control`. The HTTP server may remain for external clients and a future
web UI, but Fyne does not need to call it internally. It must not mutate the
supervisor or stores directly because that would bypass shared task, event,
validation, and error behavior.

#### Strengths

- One language and potentially one main process.
- Direct reuse of Go types, controllers, stores, and cancellation.
- First-class tray support.
- No browser JavaScript security boundary.
- Mobile and WebAssembly options exist if their limitations are acceptable.

#### Costs

- All candidates require a new UI. Choosing Fyne commits that new work to Fyne
  widgets/canvas instead of the preferred Svelte, Tailwind, shadcn-svelte, and browser
  component/accessibility ecosystems; it cannot produce the same browser UI.
- Fyne draws its own Material-inspired UI rather than exposing native platform
  controls. Achieving a distinctive, premium UI needs custom themes, layouts,
  and canvas work.
- Current release builds use `CGO_ENABLED=0`; Fyne desktop builds require C and
  graphics toolchains, making cross-compilation and CI more complex.
- Browser deployment would be a separate Fyne/WebAssembly product rather than
  the same HTML SPA.
- Direct integration can let the HTTP contract drift unless API parity remains
  an explicit product gate.

**Verdict:** choose Fyne only if “Go-only, one process” outranks frontend design
velocity and access to the shadcn/Tailwind ecosystem. It is not the recommended
route to the stated beautiful web-style UI.

Primary references:
[system tray](https://docs.fyne.io/explore/systray/),
[desktop tray driver API](https://pkg.go.dev/fyne.io/fyne/v2/driver/desktop),
[packaging](https://docs.fyne.io/started/packaging/),
[cross-compiling](https://docs.fyne.io/started/cross-compiling/), and
[WebAssembly](https://docs.fyne.io/started/webapp/).

### 8. Gio

[Gio](https://gioui.org/) is a GPU-accelerated immediate-mode Go GUI for desktop,
mobile, and WebAssembly. It gives full rendering control and few high-level
constraints, but that is also the problem here.

- No first-class system-tray facility appears in its public `app` API.
- Navigation, data widgets, accessibility, design system, and polished product
  behavior require much more custom work than Svelte/Tailwind or Fyne.
- It shares none of the desired TypeScript frontend stack.
- Platform graphics dependencies complicate the current pure-Go release path.

**Verdict:** wrong abstraction level for this application.

Primary references: [Gio overview](https://gioui.org/),
[app package](https://pkg.go.dev/gioui.org/app), and
[platform installation](https://gioui.org/doc/install).

### 9. Flutter

Flutter officially supports Windows, macOS, and Linux desktop and can produce a
very polished, consistent custom-rendered UI. It would still run the Go backend
as a sidecar and consume REST/SSE/WebSocket. Tray support comes from a third-party
plugin such as `tray_manager`, not Flutter's core desktop contract.

This adds Dart, Flutter build tooling, a second widget ecosystem, and another
native plugin boundary while choosing against the preferred TypeScript/shadcn
stack.
It becomes attractive only if mobile clients become a primary product and the
team deliberately standardizes on Flutter.

**Verdict:** capable but no present advantage over Tauri + Svelte.

Primary references:
[Flutter desktop support](https://docs.flutter.dev/platform-integration/desktop)
and [tray_manager](https://github.com/leanflutter/tray_manager).

### 10. DIY and legacy combinations

#### `webview_go` + a Go tray library

[`webview_go`](https://github.com/webview/webview_go) provides a small CGO
binding around native WebViews. Combining it with `fyne.io/systray` could create
a tiny Go-hosted shell. It would also make this project responsible for window
lifecycle, navigation security, IPC, tray behavior, single-instance locking,
autostart, updates, installers, signing, crash recovery, and dev tooling.

That is a framework-maintenance project. Wails and Tauri already exist to avoid
it.

#### Lorca

[Lorca](https://github.com/zserge/lorca) controls an installed Chrome instance,
requires Chrome 70+, and does not provide the complete window/tray/product
shell. It is useful for local tools, not a standalone cross-platform app.

#### Qt/QML Go bindings

The commonly cited [`therecipe/qt`](https://pkg.go.dev/github.com/therecipe/qt)
module has no current tagged release and its Go module publication dates to
2020. Qt adds a large native toolchain, binding maintenance, packaging, and
licensing analysis without matching the preferred frontend stack.

**Verdict for all DIY/legacy paths:** reject unless maintaining a desktop
framework becomes an explicit project goal.

## Recommended target architecture

### Repository boundaries

```text
web/                 Svelte 5/TypeScript/Vite application
desktop/             small Tauri 2 shell and capabilities
cmd/g0litellama/     current CLI/TUI entry point during migration
internal/app/        reusable application composition and lifecycle (extract)
internal/server/     canonical REST/SSE/WebSocket/static UI server
```

`internal/app/` is a proposed seam, not a request for a large framework. Extract
only the composition and lifecycle currently trapped in `main` when the desktop
entry point needs it. With Tauri sidecar launch, even this extraction can wait;
the existing executable is already reusable.

### Startup contract

A robust desktop-specific contract should be explicit:

1. Shell obtains single-instance ownership.
2. Shell starts the Go executable directly, never through terminal launcher
   scripts.
3. Go binds loopback on an available port and writes one machine-readable
   readiness record to a dedicated pipe or stdout before normal logs.
4. Readiness includes protocol version, PID, base URL, and a session/bootstrap
   capability—not model secrets.
5. Shell loads the Go-served SPA.
6. Window close hides; tray Show restores and focuses.
7. Tray Quit asks Go to shut down, waits with a bound, then terminates the owned
   process tree if graceful shutdown fails.
8. An updater stops the child before replacing the application bundle.

A lock/metadata file under the application home can support attach and crash
recovery, but do not add one until single-instance and port behavior are fully
specified. A random port solves collisions, not authentication.

### Local security contract

Keep the existing hard boundary: loopback only by default. Never solve desktop
origin friction by permitting arbitrary origins or LAN binds.

Before the first supported browser build, make CORS enforcement symmetrical:
every request with a non-empty unapproved `Origin` must be rejected, not only
`OPTIONS` preflight. Keep the existing explicit development origins and test a
simple cross-origin mutation as a regression case. This closes a browser attack
path; it does not replace daemon authentication.

Recommended session design:

- generate a high-entropy capability for each desktop launch;
- establish a same-origin, `HttpOnly`, `SameSite=Strict` session cookie through
  a one-time bootstrap flow, or use a comparably narrow Tauri-mediated setup;
- require it across control REST, SSE, WebSocket, and proxied `/v1/*` routes;
- never put a reusable secret in a query string, renderer bundle, log, or
  updater metadata;
- retain explicit unsafe opt-in for non-loopback operation, with a separate
  remote-auth design if remote access is ever required.

This is protection against accidental cross-origin control and opportunistic
local callers, not a sandbox against malware already running as the same user.

### Distribution contract

Tauri should build platform-native bundles; Go sidecars should be built for the
same target and included through `externalBin`.

- **macOS:** separate arm64/x86_64 packages initially or a deliberate universal
  build; sign all nested executables, notarize the app, test tray behavior and
  “hide on close.”
- **Windows:** x64 first, arm64 when supported end-to-end; select WebView2
  installer strategy; sign executable and installer; test tray, single-instance,
  autostart, child process cleanup, and updates on native Windows.
- **Linux:** add only after macOS/Windows lifecycle is stable; choose supported
  distro/WebKitGTK baseline and document tray variation.

Inference runtimes and models remain managed external artifacts under the app
home. The desktop bundle can include the controller sidecar; it should not claim
to be a fully self-contained GPU inference distribution.

## Delivery sequence

The accepted Loop Factory sequence is narrower and independently reviewable:

1. secure desktop-service lifecycle, session, and static host;
2. Svelte command shell, typed transports, themes, and browser E2E;
3. Tauri sidecar, native window, tray, and lifecycle;
4. Command Center and Runners parity;
5. runner-targeted Chat parity;
6. shared Launch Runner planning and parity;
7. Benchmarks parity;
8. Resources parity;
9. readiness, backend controls, and System parity;
10. packaging plus macOS/Windows/Linux acceptance.

Each phase keeps unfinished workspaces labeled unavailable. Every API surface
change still updates [API.md](API.md) and
[docs/openapi/g0litellama.openapi.json](docs/openapi/g0litellama.openapi.json)
and passes `python3 scripts/check-openapi.py`. Remove or demote the TUI only
after parity, accessibility, installer recovery, native lifecycle, and release
gates pass.

## Re-evaluation triggers

Revisit this choice only with evidence:

- **Choose Wails 3** if it reaches stable before shell work and a spike proves
  tray, updater, signing, single-instance, hidden-window streaming, and process
  lifecycle on both priority platforms with less total code than Tauri.
- **Choose Electron** if measured WKWebView/WebView2 differences break required
  UI behavior or a Chromium-only capability becomes essential.
- **Choose Fyne** if the priority changes to Go-only/single-process and the team
  wants to build the greenfield UI in Fyne rather than a browser-capable stack.
- **Stay browser-only** if tray, autostart, native dialogs, and lifecycle control
  stop being product requirements.

## Final recommendation

The project now has a browser-capable Svelte shell plus explicit sidecar service
security and static hosting. It is **not** suitable for deleting the TUI because
workspace parity, the Tauri lifecycle, and native packaging remain unfinished.

Use this order:

1. independent Svelte 5/TypeScript/Vite SPA;
2. existing REST + SSE + streaming HTTP, WebSocket only for selective live
   subscriptions;
3. Go-served same-origin production assets;
4. Tauri 2 shell around the current Go executable;
5. Wails 3 re-evaluation only after stable.

This path preserves the original shared-backbone design, delivers browser value
early, meets system-tray requirements with a stable framework, and avoids
building two domain APIs or a custom desktop framework.

## Source index

All framework/version/status claims above were checked against primary project
documentation or repositories on 2026-07-22.

- Project: [README.md](README.md), [API.md](API.md),
  [OpenAPI](docs/openapi/g0litellama.openapi.json),
  [main composition](cmd/g0litellama/main.go),
  [server](internal/server/server.go),
  [WebSocket](internal/server/websocket.go),
  [release build](scripts/build-release.sh), and
  [runtime installer](internal/runtimeinstaller/installer.go).
- Tauri: [repository](https://github.com/tauri-apps/tauri),
  [sidecars](https://v2.tauri.app/develop/sidecar/),
  [tray](https://v2.tauri.app/learn/system-tray/),
  [process model](https://v2.tauri.app/concept/process-model/),
  [capabilities](https://v2.tauri.app/security/capabilities/), and
  [distribution](https://v2.tauri.app/distribute/).
- Wails: [repository](https://github.com/wailsapp/wails),
  [v3 status](https://v3.wails.io/status/),
  [v3 architecture](https://v3.wails.io/concepts/architecture/),
  [v3 tray](https://v3.wails.io/features/menus/systray/), and
  [v3 bindings](https://v3.wails.io/features/bindings/methods/).
- Muon/Ultralight: [Muon](https://github.com/ImVexed/muon),
  [pricing](https://ultralig.ht/pricing/), and
  [terms](https://ultralig.ht/terms).
- Alternatives: [Electron](https://www.electronjs.org/docs/latest/),
  [Neutralinojs](https://neutralino.js.org/docs/),
  [Fyne](https://docs.fyne.io/), [Gio](https://gioui.org/),
  [Flutter desktop](https://docs.flutter.dev/platform-integration/desktop),
  [webview_go](https://github.com/webview/webview_go), and
  [Lorca](https://github.com/zserge/lorca).
