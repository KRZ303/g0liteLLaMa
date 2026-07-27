---
id: desktop-service-security-static-host
title: Desktop phase 1 - Service lifecycle, session security, and SPA host
status: archived
agent: codex
verification:
  - go test ./cmd/g0litellama ./internal/server ./internal/store/... ./internal/supervisor ./internal/supervisoradapter -count=1
  - go test -race ./internal/server ./internal/store/... ./internal/supervisor ./internal/supervisoradapter
  - go test ./...
  - python3 scripts/check-openapi.py
  - python3 scripts/check-architecture.py
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 1 - Service Lifecycle, Session Security, And SPA Host

## Review Source

The accepted product direction is a Svelte 5 browser-capable UI packaged by
Tauri 2 while Go remains the application/runtime owner. The current executable
has TUI and headless modes, a fixed default port, incomplete hostile-origin
rejection, no desktop bootstrap/session contract, and no static SPA host.

## Grill Gate

- Decision: this is phase 1 of 10. Later specs start only after their declared
  dependencies are accepted and archived.
- Decision: implementation starts on `codex/svelte` from the then-current
  `main`; spec authoring itself does not switch branches.
- Decision: `g0litellama` with no mode flag keeps the current TUI behavior and
  `--headless` keeps the current automation behavior.
- Decision: `g0litellama --desktop` starts the installed Tauri companion and
  exits. Internal `--desktop-service` is started only by the companion.
- Decision: one installation and one user-facing CLI/app icon may contain two
  internal executables; one physical executable is not a requirement.
- Decision: desktop-service uses loopback, an ephemeral port, a one-time
  capability, and a same-origin session. It does not create remote or LAN
  administration.
- Decision: every non-empty disallowed `Origin` is rejected before route
  handling, including CORS-simple requests.
- Decision: Go serves the production SPA from the same listener. Vite remains
  a development-only origin.
- Decision: Go owns all domain behavior. No Tauri/renderer duplicate API,
  second event bus, router framework, or durable chat-generation task is added.
- Decision: preserve user-dirty files; no worktrees, broad staging, push, or CI
  mutation is part of this spec series unless separately requested.

## Goal

Create the secure, testable Go-side contract that a browser and Tauri shell can
bootstrap, reconnect to, and shut down without changing existing TUI/headless
behavior or leaving processes behind.

## Dependencies

- None.

## Scope

Relevant files:

- `cmd/g0litellama/`
- focused desktop bootstrap/session helpers under `internal/`
- `internal/server/` HTTP, CORS, WebSocket, SSE, CSP, and static asset handling
- existing supervisor/store/server close ordering
- application-root/executable-relative discovery
- launch/build scripts where desktop companion discovery needs them
- `README.md`, `API.md`, and OpenAPI

## Requirements

### Mode And Lifecycle

- WHEN no desktop flag is supplied, THE SYSTEM SHALL preserve current TUI and
  headless startup, restoration, default-runner, persistence, and shutdown
  semantics.
- WHEN `--desktop` is supplied, THE SYSTEM SHALL locate the companion relative
  to the executable/application bundle before consulting `PATH`, launch it
  without recursion, and exit with an actionable error if unavailable.
- WHEN `--desktop-service` starts, THE SYSTEM SHALL not initialize Bubble Tea,
  start a default runner, or run the interactive TUI state reset.
- WHEN desktop state restores, THE SYSTEM SHALL preserve settings, wizard
  profiles, chat history, and runner definitions; managed definitions restore
  stopped and valid external definitions remain external.
- WHEN desktop-service binds, THE SYSTEM SHALL require loopback and allow
  `127.0.0.1:0` only for this internal mode.
- WHEN ready, THE SYSTEM SHALL emit exactly one bounded JSON record containing
  protocol version, service PID, exact base URL, and a fresh one-time
  capability before ordinary service logs.
- WHEN stdin reaches EOF or receives the documented quit command, THE SYSTEM
  SHALL run the existing graceful close order for tasks, managed runners, HTTP,
  command bus, and SQLite. Forced termination is a parent-only timeout fallback.

### Origin And Desktop Session

- WHEN any HTTP request has a non-empty unapproved `Origin`, THE SYSTEM SHALL
  reject it before reading a mutation body, dispatching, starting a task, or
  proxying upstream. WebSocket upgrades follow the same rule.
- WHEN the readiness capability is exchanged once in a bounded POST body or
  authorization header, THE SYSTEM SHALL create a random host-only,
  `HttpOnly`, `SameSite=Strict` session cookie and invalidate the capability.
- WHEN desktop-service REST, SSE, streaming `/v1/*`, or WebSocket routes are
  called without that session, THE SYSTEM SHALL return a stable unauthorized
  response without revealing capability validity.
- WHEN normal TUI/headless modes serve the existing API, THE SYSTEM SHALL keep
  the documented localhost compatibility contract.
- WHEN Vite development is enabled, THE SYSTEM SHALL require an explicit dev
  flag and exact origins; no wildcard or arbitrary localhost port is allowed.
- Capability/session values SHALL NOT appear in a query string, URL, normal
  log, persisted state, browser storage, crash report, or compiled asset.

### Static SPA Host

- WHEN compiled UI assets are registered, THE SYSTEM SHALL serve immutable
  assets and the SPA entry from the same listener with correct content types,
  cache policy, compression compatibility, and CSP.
- WHEN a UI navigation path is requested, THE SYSTEM SHALL use index fallback
  only for safe UI `GET`/`HEAD` routes. Missing API, `/v1`, SSE, WebSocket, and
  non-GET paths SHALL retain their native errors and never return HTML.
- WHEN no compiled UI is present in a developer Go-only build, THE SYSTEM SHALL
  fail the UI route clearly without breaking the API or requiring committed
  build output.

## Acceptance Criteria

- Mode tests prove default TUI and `--headless` are unchanged and incompatible
  flag combinations fail before acquiring resources.
- Companion discovery tests cover app-bundle/release-relative paths, spaces,
  Unicode, missing companion, and arbitrary current working directories.
- Desktop-service tests bind an ephemeral listener, parse one readiness record,
  reach its health endpoint, and prove managed definitions do not auto-start.
- EOF, explicit quit, startup failure, occupied-address, and parent
  interruption tests leave no listener, goroutine, managed runtime, or SQLite
  handle.
- Hostile-origin tests cover simple `GET`/form `POST`, JSON mutation,
  preflight, SSE, WebSocket, and `/v1/*`, proving no handler/task/revision or
  upstream side effect occurs.
- Capability tests cover entropy, one use, expiry, replay, concurrent exchange,
  wrong value, restart invalidation, and secret-free logs/errors.
- Session tests cover REST, SSE replay/reconnect, streaming fetch, WebSocket,
  and shutdown invalidation in desktop-service mode while legacy mode tests
  remain green.
- Static-host tests cover index/assets/history fallback, conditional/cache
  headers, CSP, missing assets, traversal attempts, API 404 preservation, and
  non-GET rejection using injectable fixture assets.
- `README.md`, `API.md`, and OpenAPI document the four modes, bootstrap/session
  behavior, same-origin host, and two-internal-executable model.

## Out Of Scope

- Creating the Svelte project or real compiled assets; phase 2 owns them.
- Tauri window/tray implementation; phase 3 owns it.
- Accounts, remote users, TLS termination, VPN/reverse proxy, or LAN exposure.
- Automatically starting restored managed runners in desktop mode.
- Updater, autostart, or signing infrastructure.
