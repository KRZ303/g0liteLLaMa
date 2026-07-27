# Opus Review — Post-Fix Whole-Project Assessment

Date: 2026-07-26. Baseline `f1345bb`; head at review time `ddf3e07`.

This document has two halves. **Part 1** reports the post-review fix set
(F1–F5) that was implemented, verified, and pushed this session. **Part 2** is a
consolidated whole-project review, assembled from eight per-area Opus reviews
(`pkg/apiclient`, composition roots, `internal/server` + proxy,
`internal/supervisor`, `internal/store` + `internal/control`, the `tui/` module,
`web/`, and the build/guardrail/E2E harness) and reconciled against the code by
the main thread.

Severity: **P1** = release blocker or silent-failure bug on a default path.
**P2** = real bug or robustness gap. **P3** = maintainability or latent hole.

---

# Part 1 — Fix set delivered

| ID | Item | Commit | State |
| --- | --- | --- | --- |
| F4 | SSE reconnect backoff never resets | `558ed2f` | Done (prior session) |
| F1 | Sidecar startup ordering + stdout protocol | `6e5f07f`, `d12c343` | Done |
| F2+F3 | Async bounded refresh, mirror listener, connection lifecycle | `7c9ff22`, `ddf3e07` | Done |
| F5 | Root module dependency cleanup | `4cca89b` | Done |
| — | Ignore generated release artifacts | `543c217` | Done |

## F1 — boot ordering and the readiness protocol

Readiness-emitting boots now order listener → `Serve` goroutine →
`writeReadiness` → `StartRunner` (deferred to a goroutine, still non-fatal), and
tee managed-runtime stdout to stderr so stdout carries the readiness record
alone. `pkg/coreboot` gained its first test file.

Two things are worth recording because they departed from the written plan:

1. **The deferral is keyed to the readiness protocol, not applied
   unconditionally.** Unconditional deferral broke three real-runtime smoke
   tests: `scripts/real-runtime-smoke.sh` polls `/g0litellama/v1/status` for
   `available`, and pre-change the listener simply did not answer until the
   runtime was up. The foreground path therefore keeps its synchronous ordering.
   This is a correct fix for the reported defect but it leaves the underlying
   status-reporting weakness in place — see P2-3 below.
2. **The fix initially landed in only one of the two composition roots.** The
   subagent applied the ordering fix to `cmd/g0litellama/main.go` but not the
   stdout tee, so that root still multiplexed runtime output onto the readiness
   pipe. The `internal/server` reviewer caught it; fixed in `d12c343`. This is
   direct evidence for why A1 (composition-root dedup) matters.

## F2+F3 — async refresh and connection lifecycle

`refresh()` is now construction-time only; ticks emit `tea.Cmd`s producing
`refreshMsg` / `setupDataMsg` / `launchDiscoveryMsg`, each family single-flighted
with a `refreshPending` replay for mutations. The mirror listener — dead code
since it was written — is finally wired, connection state moves through all four
documented banner states, and the owned sidecar is supervised during the session
rather than only after `tui.Run` returns.

All four traps flagged in the handoff were checked in the code, not just in the
test output:

- **Streaming does not inherit the new timeout.** No production code sets
  `HTTPClient` anywhere, so SSE selects the untimed `defaultStreamingHTTPClient`,
  WebSocket dials with `net.Dialer`, and chat streaming uses `http.DefaultClient`
  directly. Verified by grep across both modules.
- **Single-flight drops rather than queues.** `dataCmds(false)` from a tick never
  sets `refreshPending`; only `invalidateData()` does.
- **Attach mode never blames the remote.** `handleSidecarExit` returns without
  `tea.Quit` when `!connectionIsSidecar`.
- **Diagnostics print after teardown.** `fatalErr` is returned from `Run` after
  `program.Run()` completes.

Two defects the work exposed were also fixed: the header notice width budget
omitted the separator, so a full-width notice wrapped and shifted every panel
below it; and `selectOverviewRunner` silently no-opped when the runner had not
reached the snapshot yet.

**A P1 that this work introduced and the review caught:** the events channel used
one non-blocking send for every external message. That is right for superseded
mirror updates and wrong for the sidecar exit, which is sent exactly once — a
chatty runner fills the 64-slot buffer through the per-log-line listener and the
one message with no successor is discarded, leaving the TUI frozen with no
diagnostics. Split into `send` / `sendTerminal` in `ddf3e07`. The first version of
the regression test passed against the broken code because of a goroutine
ordering race; it was rewritten to be deterministic and re-proven.

## F5 — root module cleanup

`go mod tidy` removed the entire Charm stack and its transitives; the root module
is now `golang.org/x/sys` + `modernc.org/sqlite` and their indirects.
`go mod tidy -diff` is empty. `tui/go.mod` untouched.

## Verification

Every gate below was run by the main thread, not accepted from a subagent:

```
go build ./... && (cd tui && go build ./...)          OK
go vet ./...   && (cd tui && go vet ./...)            OK
go test ./...                                         967 passed / 28 packages
(cd tui && go test ./...)                             71 passed / 6 packages
go test -race ./... ; (cd tui && go test -race ./...) clean
python3 scripts/check-architecture.py                 ok
python3 scripts/check-openapi.py                      ok
scripts/validate.sh                                   OK (10 tests)
scripts/build-release.sh dist                         OK
scripts/runtime-backend-e2e.sh                        OK
go mod tidy -diff                                     empty
bun run e2e:tui                                       36/36
```

Screenshot evidence for the visible TUI change (the connection banner in
`reconnecting` and `lost`, with the notice clipped to a single header row) was
rendered from `Model.View().Content` at 140x40 and inspected. No API surface
changed, so `API.md` and the OpenAPI document were not touched.

---

# Part 2 — Whole-project review

## Headline

The codebase is in good shape structurally: the concurrency design in the server
broadcasters, the supervisor's start-sequence generation checks, the store's
single-transaction flush, and the web transport layer's byte-bounding are all
better than average and were written deliberately. The problems concentrate in
three places: **process-tree ownership across the TUI/core/runtime boundary**,
**work still being done synchronously on the Bubble Tea event loop**, and
**guardrails that report `ok` without checking what they claim to check**.

The last of these is the most consequential finding in this document, because it
determines whether every other rule in `AGENTS.md` is actually enforced.

## P1 findings

**P1-1 — `scripts/check-architecture.py` only scans top-level files.**
`server_shared_contract_violations`, `operation_bypass_violations`, and
`launch_ownership_violations` all use non-recursive `glob("*.go")`
(`scripts/check-architecture.py:164,180,194`). `tui/` has `apidata/`,
`clientstate/`, `shapes/`, and `cmd/` subpackages, none of which are scanned.
Concretely: putting a `catalog.Download` call in `tui/clientstate/downloads.go`
passes the guard that `AGENTS.md` designates as the enforcement mechanism. I
verified there are no live violations today — this is a latent hole, not a
current breach. Fix: `rglob("*.go")` with an explicit exclude list.

**P1-2 — `scripts/check-openapi.py` compares docs to docs.** It parses tables out
of `API.md` and diffs them against `docs/openapi/g0litellama.openapi.json`. It
reads no Go source at all (verified: the script contains no reference to any
`.go` path). The real route table is `nativeRouteSpecs()` in
`internal/server/routes.go`. Add a route there and document nothing, and the gate
prints `ok`. The comparison is also one-directional, so stale OpenAPI paths
accumulate silently. Fix: emit the route table from Go and diff both documents
against that.

**P1-3 — the managed runtime is orphaned on every TUI exit.** Managed runtimes
are started with `context.WithoutCancel` in their own process group
(`internal/supervisor/supervisor.go:1019`, `process_unix.go:15`), while TUI
shutdown SIGKILLs the core's group (`tui/cmd/g0litellama-tui/main.go:157`). The
core dies instantly and never reaches `lifecycle.Close` → `closeManagedRunners`,
so a multi-GB `litert-lm` survives every quit and the runner registry is never
flushed. `sidecar_unix_test.go:112-115` actually reproduces this — the fake
`sleep 120` outlives the test — but asserts nothing about it. On Windows the
teardown is `cmd.Process.Kill()` on a single process, so the grandchild always
leaks. Fix: SIGTERM the child group, wait bounded on `sp.wait()` (the child's
`signal.NotifyContext` already drives graceful teardown), then SIGKILL as a
fallback; use a Job Object or `taskkill /T /F` on Windows.

**P1-4 — synchronous HTTP remains on the Bubble Tea `Update` path.** F2 converted
`refresh()` but not the rest. `setActiveTab` (`tui/shell.go:372`) does a blocking
`apiDispatchAction` POST *on every tab switch*, reachable from both key and mouse
handlers. The same pattern survives in `tui/task_projection.go:194`,
`tui/setup_api.go:361`, `tui/chat_sessions.go:302,399,526,578`, and
`tui/page_install.go:271,294`. Against a hung core these stall the render loop for
the full client timeout, which is precisely the failure mode F2 set out to
eliminate. `cancelRunnerTask` additionally uses `context.Background()`, so Ctrl-C
cannot interrupt it. F2's acceptance criterion is met for the tick path only; the
finding is not fully closed.

**P1-5 — duplicate concurrent chat sends in the web UI.** The send guard in
`web/src/features/chat/Chat.svelte` is set only after an awaited network round
trip, so a second Enter during that window starts a second completion against the
same session; the first stream's `AbortController` is overwritten and leaks, and
both race on `expectedRevision`. Fix: set a synchronous sending flag as the first
statement of `sendMessage` and gate the control on it.

## P2 findings

**P2-1 — the SSE/WebSocket backoff reset is too optimistic, partially undoing
F4.** `attempt` is cleared the moment `EventConnected` fires — i.e. on response
headers (`pkg/apiclient/sse.go:196-200`), and immediately after the WS upgrade
(`websocket.go:168`). A core that returns 200 and immediately EOFs, or whose
events the handler always rejects, therefore reconnects at the 250 ms floor
forever with no escalation. The F4 test codifies exactly this shape as "healthy".
Fix: reset only after the connection has been open past a threshold or has
committed at least one event.

**P2-2 — the streaming client has no header bound.** `defaultStreamingHTTPClient`
correctly omits a whole-response timeout, but it inherits a transport with no
`ResponseHeaderTimeout`. A core that accepts and never writes headers parks
`hc.Do` forever: no reconnect, no state transition, no error. This is the
blackholed-core scenario F2 was written to fix, left open on the streaming path.
The WebSocket handshake has the same problem and is worse — the upgrade write and
header reads run on the raw `net.Conn` with no deadline, and the ctx watchdog only
starts after dial returns, so `Stop()` cannot interrupt a stalled handshake.

**P2-3 — runner state maps to `available` too eagerly.** `isUnavailableRuntimeState`
(`internal/server/capabilities.go:119`) matches only `unavailable` and `exited`;
`created`, `starting`, `stopped`, and `external` all report the core as
`available`. It also disagrees with `platform.BackendEvidenceForRuntime`, which
does treat `stopped` as unavailable. Post-F1 this has a new consequence: between
readiness and first successful runner start the TUI paints a ready core, and a
chat send in that window fails with an upstream error rather than a "runtime
starting" state. Fix: use an explicit ready-state allowlist and report a distinct
`starting` state.

**P2-4 — supervisor lifecycle gaps.** `RestartAttempts` is incremented but never
reset (`internal/supervisor/health.go:191-201`), so a runner that recovers still
burns its lifetime restart budget and auto-restart silently dies after three
crashes however far apart. `restoreRegistry` (`registry.go:102`) replaces
`s.runners` wholesale without stopping live children or cancelling their health
monitors, leaking both. Process-group kill is issued *after* the child is reaped
(`process.go:126`), so `kill(-pid)` can hit a recycled pgid. There is no shutdown
latch, so a `StartRunner` in flight during teardown can spawn a child that
shutdown's snapshot never sees. And `stopStartedProcess` gives up 1 s after
SIGKILL without re-reaping, wedging the record so every later lifecycle op returns
"is stopping".

**P2-5 — store persistence hardening.** No schema version or migration table, so
an older binary silently opens a newer DB and fails only at flush time
(`internal/store/sqlite/db.go:15-59`). The flush error is sticky and permanent —
one transient `SQLITE_BUSY` disables all future appends, snapshots, *and* `Reset`,
which is the operator's escape hatch (`store.go:494-516`). `snapshots` grows
unbounded: one full-AppState JSON row per snapshot revision, never pruned, and
only the newest is ever read. `internal/control/operations.go:581` discards the
dispatch error, so with persistence degraded a task stays `running` forever while
its goroutine has already exited. And `evtMu` is held across the entire SQLite
transaction while the caller holds the global `CommandBus.mu`, serializing every
dispatch in the process behind disk I/O.

**P2-6 — unbounded `/v1/rerank`.** `internal/server/rerank.go:58` does
`io.ReadAll` on the request body with no `MaxBytesReader` — the only OpenAI-surface
route that buffers an unbounded body. Line 125 additionally uses
`http.DefaultClient` with no timeout and no response cap on the main-model path,
while the targeted path correctly uses a bounded client.

**P2-7 — the rendered E2E fixture cannot test the shipped topology.** The fixture
runs the core in-process via `httptest`, but the product re-execs itself as a
sidecar child and also supports `--connect` attach mode. No spec can kill a
sidecar, stall the core, or drop an attached connection, because no separate
process exists — so the degraded paths deferred as A2 are structurally
untestable today. The fixture's `serveChat` also ignores the request path,
absorbing the exact routing decision the chat specs claim to cover. Separately,
`go run` plus Ctrl-C teardown leaks fixture processes between specs (the repo's
own session notes record needing `pkill`).

**P2-8 — TUI reprojection cost and error surfacing.** The mirror fires its
listener per log line, and each one triggers a full deep state clone plus a
complete reprojection inside `Update`. Meanwhile `m.dataError` and
`launchDiscoveryError` are written but read by no view — confirmed by grep — so an
API-level error (deliberately excluded from the connection banner) is silently
swallowed. An in-flight `refreshMsg` carrying a pre-mutation `Settings.ActiveTab`
can also revert a tab the user just selected.

**P2-9 — web transport and lifecycle.** `workspaceRefreshQueue` chains every
refresh with no coalescing while a chatty WebSocket `status` push triggers a full
snapshot load per frame, so the queue can grow without bound and the UI drifts
arbitrarily far behind. `Chat` is mounted behind `{#if}`, so navigating away
aborts an in-flight generation with no warning.

**P2-10 — no Linux release target.** `build-release.sh` builds only darwin and
windows, and `scripts/release_artifacts_test.go` ratifies that list, while
`install.sh` has apt/dnf/pacman branches and ends by calling the release script —
so a Linux user gets a successful run and no binary.

## P3 findings

Recorded in the per-area specs rather than enumerated here: SSE connect errors
swallowed into an empty `if` body with no `OnError` hook; `backoffDuration`
overflow and missing jitter; WS frame allocation before the size check; the
`ServeMux` rebuilt per WebSocket `api.request`; `logWriter.append` unbounded
without a newline; proxy `lastErr` global and racy; encode-failure paths writing
headers twice; `serveUI` forced on under the `webassets` tag; a dead duplicate
spawner in `cmd/g0litellama/sidecar.go`; the sidecar env var string duplicated
rather than shared; `context.Background()` in several `tea.Cmd` closures and in
the mirror's `OnGap` refetch; DB file permissions at `0644` for chat transcripts;
`tasks`/`settings` tables created and reset but never used; orphaned
`hardware-readiness-smoke.sh`; `retries: CI ? 2 : 0` with no CI configuration in
the repo; no version stamping in release binaries; and `validate.sh` omitting
three checks that `AGENTS.md` lists.

## Verdict on the deferred items

**A1 (collapse the duplicated composition roots) should be promoted, not
deferred.** This session produced direct evidence: F1 was applied to one root and
not the other, and the gap survived my own diff review — it took a separate area
review to catch. The `// keep in sync` markers are now load-bearing in two
places. Recommend doing A1 next.

**A2 (degraded-path rendered E2E) is blocked on P2-7.** It cannot be written
against the current fixture; the fixture has to be able to spawn a real
`-headless` child first. Sequence the fixture work ahead of the specs.

**A3 (boot-package test depth) is unchanged** and should follow A1, since the
tests should land against `internal/appboot` rather than being written twice.

**A4 (`App.svelte` split) — the deferral still holds, with a refinement.** The
reviewer's judgment, which I agree with, is that the file's shell
responsibilities remain comprehensible and a three-way split buys churn. The
targeted move worth doing is extracting the transport/refresh logic (~150 lines)
into the connection store, because that is where P2-9's coalescing fix and the
"keep the chat stream alive across navigation" fix both naturally land. Do that
when those bugs are fixed; do not do the full split.

## Recommended order

1. P1-1 and P1-2 — guardrails first. Every other rule depends on them.
2. P1-3 — process-tree ownership; this is the one that leaves multi-GB processes
   on users' machines.
3. P1-4 — finish F2: get the remaining blocking HTTP off `Update`.
4. P1-5 — web duplicate send.
5. A1 — composition-root dedup, which retires the `keep in sync` markers.
6. P2-1/P2-2 — connection robustness; these partially undo F4.
7. P2-3, P2-6 — small, contained server fixes.
8. P2-4, P2-5 — supervisor and store hardening.
9. P2-7 then A2 — fixture first, then the degraded-path specs.
10. A3, and the targeted `App.svelte` extraction from A4.

All of the above are filed as Loop Factory specs `091`–`104` in
`factory/specs/inbox/`, in this order:

| Spec | Covers |
| --- | --- |
| `091-guardrail-enforcement-repair` | P1-1, P1-2 |
| `092-process-tree-ownership` | P1-3 |
| `093-tui-update-path-nonblocking` | P1-4, P2-8 |
| `094-web-chat-send-guard` | P1-5 |
| `095-appboot-composition-root` | A1 |
| `096-apiclient-connection-robustness` | P2-1, P2-2 |
| `097-server-runtime-state-and-rerank-bounds` | P2-3, P2-6 |
| `098-supervisor-lifecycle-hardening` | P2-4 |
| `099-store-persistence-hardening` | P2-5 |
| `100-e2e-fixture-real-sidecar` | P2-7 |
| `101-degraded-path-rendered-e2e` | A2 (blocked on 100) |
| `102-boot-package-test-depth` | A3 (blocked on 095) |
| `103-web-connection-store-extraction` | P2-9, narrowed A4 |
| `104-linux-release-target` | P2-10 |

The P3 list is not filed; it is recorded here and in the per-spec Out Of Scope
sections so it is not lost.

`fixes.md` and `fixes-handoff.md`, the plan-of-record and continuation brief
this work ran from, are removed now that the queue owns the remaining items.
They are recoverable at `558ed2f` if the original evidence and line references
are needed.
