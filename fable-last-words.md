# g0liteLLaMa — Code Review & Architecture Critique

~48.6k lines of Go across 13 internal packages; test volume is impressive (test:source ≈ 2.5:1). Overall a well-disciplined codebase with clear contracts, but there are real hot-path performance problems and a few boundary violations.

## What's good

| Area | Why it works |
|---|---|
| Layering contract | Supervisor owns typed state, server owns the string JSON contract; conversion is explicit in `cmd/g0litellama/main.go:561` with a comment stating intent |
| DI via small interfaces | `RuntimeController`, `RunnerController`, `LogSink`, `BackendReporter` — server never imports supervisor; everything mockable, and the test suites prove it |
| Start/stop race handling | `startSeq` generation counters (`supervisor.go:1092`) correctly kill stale starts after stop/update; `context.WithoutCancel` for child processes is the right call |
| Security posture | Loopback-bind guard with explicit `-allow-unsafe-bind` (`main.go:212`), native request size caps, CORS allowlist, WS origin check, env-only HF tokens, `redact` package |
| Persistence design | Event log + throttled snapshots with replay, clean degradation to in-memory when SQLite fails — good failure story |
| Proxy | Per-request target resolution via context key instead of rebuilding the ReverseProxy — small, correct, well-validated (`ValidateTarget`) |

## High-impact problems

### 1. Command bus on the token-streaming hot path
`ObservingRoundTripper` dispatches an action **per `Read()` call** (`observe.go:121`). Each `Dispatch` (`command_bus.go:105`):
- takes the global bus mutex,
- runs `cloneAppState` **twice** (in + out) plus `RootReduce`'s copies,
- **synchronously writes the event to SQLite** (`command_bus_persistence.go:17-26` — proxy actions skip only the *snapshot*, not the event append),
- appends to the in-memory `b.log` **forever** (`command_bus_persistence.go:101`).

Consequences: per-token-chunk lock contention between the proxy stream and the TUI/WS clients, O(state) copies per chunk, one SQLite transaction per chunk, and unbounded memory growth in `b.log` over a long session. Fix candidates: don't event-log proxy chunks (aggregate to start/end + byte count), ring-buffer or cap `b.log`, and batch/async the observation dispatches.

### 2. `internal/tui/store` is not a TUI package
The command bus, reducers, and SQLite store are imported by `server`, `cmd`, and `tui` alike. The server depending on a `tui/` subpackage inverts the stated architecture ("clarify architecture boundaries" was a recent commit — this is the biggest remaining smear). Move to `internal/store`.

### 3. TUI `Model` is a god struct
~100 flat fields on one struct (`tui/model.go:42-136`): chat state (40+ fields), wizard state (15+), dashboard, zombie prompts, palette. A `submodels` mechanism exists but nearly all state stayed flat. Value-receiver `Update` copies this entire struct per message. The chat and wizard clusters are begging to be `chatModel` / `wizardModel` structs (the file names `chat_*.go`, `page_wizard.go` already draw the seams).

### 4. Per-second file I/O in the render loop
`Model.refresh()` (`model.go:431`) runs every tick and every action message: `loadBackendStatus` reads a config file and `discoverLlamaRuntimeVariants` walks directories — synchronously, inside `Update`, once per second. Cache with mtime checks or refresh on demand.

### 5. Supervisor lifecycle serialization + duplication
- `opMu` is held across `stopRecord` (grace-period wait) and across `applyDefaultLiteRTPatch` — one slow stop blocks lifecycle ops on **all** runners. Per-runner op locks would fix it.
- `StartDefaultLiteRT`/`RestartDefaultLiteRT` (`supervisor.go:643-731`) are ~90% copies of each other and of `StartRunner`/`RestartRunner`; `startLiteRTRunner`/`startLlamaRunner` share ~80% of their bodies (publish → wait-ready → mark-running). Extract the common start pipeline.
- The two-lock scheme (`opMu` + `mu`) with live `*runnerRecord` pointers escaping locks is documented (`supervisor.go:979`) but fragile — every new helper must remember the discipline; nothing enforces it.

## Medium

| Location | Issue |
|---|---|
| `main.go` (748 lines) | Adapter types + business logic (`reportBackends`, `runMultimodal`, `modelsEndpoint`, command-bus wiring) live in `main`. The ~150 lines of hand-written field-by-field converters are drift-prone; a reflect-based parity test (like the one in `actions.go`) would guard them |
| `main.go:259` vs `tui/model.go:223` | `newSharedCommandBus` and `newCommandBusWithSQLite` are near-identical copies |
| Legacy dual API | `RuntimeController`/`LegacyStatus`/default-runner path coexists with the generic runner API; `handleModels` has three branches (commandBus / catalog / unavailable). No visible deprecation plan — this tax compounds |
| `server.go:269` | `Handler()` lazily mutates the proxy transport — side effect in a getter-shaped method, race-prone if called twice concurrently (check-then-set is not atomic across the proxy lock) |
| `server.go:584` | `/v1/models` errors return `text/plain` — OpenAI clients expect JSON error envelopes |
| Hand-rolled WebSocket | Handshake + frame codec + idle-deadline juggling in `websocket*.go`. Consistent with the no-deps bias and tested, but no ping/pong keepalive and every RFC 6455 edge case is now yours to own. Worth a deliberate note in API.md |
| `server.go:759` | CORS `Allow-Headers`/`Allow-Methods` sent unconditionally, and OPTIONS returns 204 even for disallowed origins — harmless on loopback, but sloppy |

## Minor
- `withCORS` origin match trims trailing `/` from the request origin but not from configured origins.
- `observe.go`: `ProxyResponseChunkPayload.Truncated` is hardcoded `true` — dead field or misleading name.
- `RestartRunner` rejects while `StateStarting`, so a hung startup (3-min timeout) can't be interrupted by restart, only by stop.
- Repo root has `handoff.md`, `tui-traces/`, `.worktrees/` — verify they're ignored/intended.

## Priority recommendation
1. Decouple proxy observation from the synchronous SQLite/clone path and cap `b.log` (correctness + perf).
2. Move `tui/store` → `internal/store` (boundary).
3. Split `Model` into chat/wizard submodel structs; take file I/O out of the tick.
4. Collapse the four supervisor start/restart variants into one pipeline.
5. Schedule the legacy runtime-controller API for removal in API.md.

---

# Fix instructions — high-impact problems

**Fix 1 — hot-path dispatch (`observe.go` + `command_bus.go`)**
- Stop per-chunk `Dispatch`. In `observingBody.Read`: accumulate `bytes += n`, `chunks++` in plain fields
- Dispatch only `ProxyRequestStart` + one `ProxyResponseEnd` (with totals) on `Close`
- Delete `ActionTypeProxyResponseChunk` from event log path; keep type for replay compat
- Skip event-log append for proxy actions in `newDispatchPersistencePlan` (mirror snapshot skip at `command_bus_persistence.go:27`)
- Cap `b.log`: ring buffer or `maxLog = 4096`, drop oldest in `commitDispatchLocked` (`:101`)
- Optional: `Dispatch` return state only when caller asks — add `DispatchNoState`, skip second `cloneAppState`

**Fix 2 — store package location**
- `git mv internal/tui/store internal/store` (incl. `sqlite/`)
- Repo-wide import rewrite `g0litellama/internal/tui/store` → `g0litellama/internal/store`
- Sweep docs: API.md, AGENTS.md mentions. Run `go test ./...`

**Fix 3 — TUI god struct (`tui/model.go`)**
- Extract `chatModel` struct: all `chat*` fields (~40) → `m.chat.X`. Mechanical rename, one file at a time (`chat_model.go`, `chat_render.go`, `chat_request.go`, ...)
- Same for `wizard*` fields → `wizardModel`
- No behavior change; `go test ./...` + `bun run e2e:tui` after each extraction

**Fix 4 — tick file I/O (`model.go:431 refresh()`)**
- `loadBackendStatus`: cache by config-file mtime; re-read only when mtime changes
- `discoverLlamaRuntimeVariants`: run once at startup + on setup-tab actions, not per tick
- Keep controller/log polls (in-process, cheap)

**Fix 5 — supervisor duplication + lock scope**
- Extract one `startPipeline(record, startSeq, config)`: resolve exe → updateStartingRecord → spawn → publishStartedProcess → waitForRunnerReady → mark running. LiteRT/llama differ only in command build + import step → pass as funcs
- Collapse `StartDefaultLiteRT`/`RestartDefaultLiteRT` into `StartRunner`/`RestartRunner` + patch arg
- Per-runner lock: move `opMu` into `runnerRecord` (`record.opMu`), keep `s.mu` for map/routes. One stopping runner no longer blocks others
- Allow stop during `StateStarting` hang: already works via `startSeq`; just relax `RestartRunner` starting-state guard to stop-then-start

**Order:** 1 → 4 → 2 → 5 → 3 (perf first, cheap wins, then refactors). Each step: `go test ./...`; TUI steps also `bun run e2e:tui`.

---

# Fix instructions — afterwards

**Fix 6 — main.go bloat (748 lines)**
- Move `runMultimodal`, `findRuntimeExecutable` → `internal/litert` or new `internal/multimodal`
- Move `reportBackends`, `fetchModelIDs`, `modelsEndpoint` → `internal/backendreadiness` or `internal/platform`
- Move `supervisorRuntimeController`/`supervisorRunnerController` adapters + converters → new `internal/supervisoradapter`
- Add reflect parity test: supervisor↔server snapshot/spec/patch field names match (copy pattern from `actions.go`)

**Fix 7 — command bus ctor duplication**
- One `store.OpenSharedBus(dbPath string)` helper in store package; delete `newSharedCommandBus` (`main.go:259`) + `newCommandBusWithSQLite` (`tui/model.go:223`) bodies, both call helper

**Fix 8 — legacy runtime API**
- Mark `RuntimeController`, `LegacyStatus`, `/g0litellama/v1/runtime/*` deprecated in API.md + OpenAPI
- Route TUI + WS `runtime.*` messages through runner API for `main-litert`
- Delete legacy path in next major; three-branch `handleModels`: drop catalog-only branch once commandBus always present

**Fix 9 — Handler() transport mutation (`server.go:269`)**
- Move ObservingRoundTripper wiring to `New()` or explicit `s.WireProxyObserver()` called once in main
- Delete check-then-set from `Handler()`

**Fix 10 — /v1/models JSON errors (`server.go:584`)**
- Replace `textAPIResponse` with OpenAI error envelope: `{"error":{"message":...,"type":...}}`
- Update `openai_v1_compat_test.go` + API.md

**Fix 11 — WebSocket hardening**
- Add ping/pong: server ping every 30s, drop on missed pong; handle pong frames in `websocket_frame.go`
- Note hand-rolled RFC 6455 scope + limits in API.md

**Fix 12 — CORS sloppiness (`server.go:753`)**
- Set `Allow-Headers`/`Allow-Methods` only inside allowed-origin branch
- OPTIONS without allowed origin → 403
- Trim trailing `/` on configured origins too (`isAllowedOrigin`)

**Fix 13 — small stuff**
- `observe.go`: drop hardcoded `Truncated: true` field or rename `BodyOmitted`
- `RestartRunner` starting-guard: covered in Fix 5
- Root debris: confirm `handoff.md`, `tui-traces/`, `.worktrees/` in `.gitignore`; delete stale ones

**Order:** 9 → 7 → 12 → 10 → 13 (one-liners first) → 6 → 11 → 8 (API change last, needs API.md + OpenAPI + `python3 scripts/check-openapi.py`).
Each: `go test ./...`; 8+10 also contract tests; TUI-touching (8): `bun run e2e:tui`.

---

# Anything else worth doing

**Guardrails — stop regressions**
- CI: `go test -race ./...` — supervisor + bus are lock-heavy, race detector earns its keep
- `golangci-lint` config: `govet`, `staticcheck`, `errcheck`, `gocyclo` on `internal/tui` — see `golang-lint` skill
- Arch check: forbid `server` → `tui/*` imports (simple grep script in CI) — locks in Fix 2
- CI job: `python3 scripts/check-openapi.py` + `git diff --check` — API.md drift caught automatically

**Fuzz — hand-rolled parsers**
- `FuzzSplitCommandLine` (`supervisor/command.go:121`) — quote/escape edge cases
- `FuzzReadClientTextFrame` (`websocket_frame.go`) — malformed frames, length bombs
- Both: `go test -fuzz`, 5 min each, commit corpus

**Perf evidence — before/after Fix 1**
- Benchmark: `BenchmarkDispatchProxyChunk` + stream 10k chunks, measure allocs/op
- Long-session memory test: assert `b.log` bounded after cap lands

**Observability**
- Swap `log.Printf` → `slog` with levels; runner lifecycle events already structured-ish, keep keys
- `/g0litellama/v1/health` cheap liveness (no upstream probe) — status endpoint too heavy for polling

**Hygiene**
- Bump deps quarterly: `go get -u ./... && go mod tidy`; charm v2 pinned per AGENTS.md
- `go vet ./...` + `gofmt -l` as pre-commit or CI
- Delete dead code after Fix 8: `tokensave_dead_code` or `deadcode ./...` sweep

**Skip — not worth it**
- No metrics/tracing stack — localhost tool, logs enough
- No websocket lib migration — hand-rolled works, tested, Fix 11 covers gap
- No generics/DI framework refactor — manual wiring in main is fine once Fix 6 shrinks it

**Order:** race CI + lint first (cheap, catches Fix 1-5 work), fuzz during quiet time, rest opportunistic.
