# Fable Review — g0liteLLaMa

Deep architecture + code review, 2026-07-19. Fix-oriented, priority sorted.
Scope: `internal/store` (+sqlite), `internal/server`, `internal/supervisor`,
`internal/proxy`, `cmd/g0litellama`, spot checks elsewhere. `go vet ./...` clean.

Overall: layering is sound (cmd → server/tui → control → supervisor, redux-style
store with event log + snapshots). The problems are concentrated in dispatch
hot-path cost, unbounded persistence growth, blocking HTTP handlers, and
lock choreography complexity in the supervisor.

---

## P0 — Correctness / hangs

- **HTTP handlers block forever on operations.**
  `internal/server/server.go:557` (`runRunnerOperation`) does `result := <-op.Done`
  with no `ctx.Done()` select; `handleModelDownload` (~line 746) same pattern —
  a whole model download runs inside one HTTP request.
  - Fix: `select { case result := <-op.Done: ...; case <-ctx.Done(): return ctx.Err() }`
    in `runRunnerOperation`; make model download an async task (return task ID,
    poll/WS for progress — task infra already exists in `internal/store/task.go`).

- **Event-log revision check does a SQLite SELECT per event, per dispatch, under the CommandBus lock.**
  `internal/store/sqlite/store.go:352-376` (`rejectEventRevisionCollisionsLocked`)
  runs `SELECT revision FROM events WHERE revision = ?` for every dispatched
  action plus an O(buffer) linear scan — all while `CommandBus.mu` is held
  (`command_bus.go:126-137`). Every dispatch pays a disk read; the whole app
  state is frozen during it.
  - Fix: load `MAX(revision)` once at store open, keep an in-memory watermark,
    reject `event.Revision <= watermark`, advance on buffer append. Delete the
    per-append SELECT and the buffer scan. The PRIMARY KEY stays as backstop.

- **Background flush stalls every Dispatch.**
  `sqlite/store.go:108-145` (`flushBufferedLocked`) holds `evtMu` across the
  entire SQLite transaction (the deferred-unlock/requeue trick). `AppendEvents`
  / `AppendActionAndEvents` — called from `Dispatch` under `CommandBus.mu` —
  block on `evtMu`, so every 2 s flush freezes dispatch (and all state reads
  queued behind the bus mutex) for the flush duration.
  - Fix: swap `evtBuf` out under the lock (like `evBuf` already is), release
    `evtMu`, run the transaction lock-free, requeue on failure via the existing
    `requeue` helper. The ordering guarantee is preserved by `ioMu`.

- **Silent subscriber gaps.**
  `store/command_bus_persistence.go:134` (`publishStoredAction`) drops actions
  for slow subscribers (64-buffer, non-blocking send) with no signal. TUI/WS
  consumers can miss state transitions and never know.
  - Fix: revisions are monotonic — make every consumer detect a revision jump
    on receive and resync via `State()` / `EventsSince(lastSeen)`. Audit the
    subscribers in `internal/tui` and `internal/server/websocket_api.go` and add
    the gap check where missing; document the contract on `Subscribe`.

## P1 — Performance (dispatch hot path)

- **≥3 full deep clones of AppState per Dispatch.**
  `store/command_bus.go:110-139`: `cloneAppState(b.state)` before reduce,
  `cloneAppState(b.state)` on return, plus clone on every snapshot save and on
  every `State()` call. `cloneAppState` (`store/store.go:298`) deep-copies all
  runners, registry, model catalog entries, and the chat-session map. Proxy
  observation actions (`observe.go:102,120,165` — three per proxied request) and
  chunk actions pay this on the streaming path.
  - Fix (cheapest first):
    1. Most callers discard Dispatch's returned state — change signature to
       return `(StateRevision, error)`; callers that need state call `State()`.
       Removes one clone per dispatch immediately.
    2. Make `RootReduce` copy-on-write: reducers already return new sub-structs
       for the slices they touch; enforce "never mutate input" per reducer
       (unit-testable) and drop the pre-reduce clone.
    3. Longer term: keep chat message bodies out of `AppState` (store IDs +
       metadata; bodies in the store) so clones stay O(runners).

- **Every action becomes a persisted event row — including proxy observation traffic.**
  `command_bus_persistence.go:15-31`: `plan.events` is built for *all* action
  types when an event log is configured. `isProxyObservation` only skips
  snapshot triggering. High-traffic chat/proxy use writes 3+ rows per request
  forever.
  - Fix: decide whether proxy observations need durability. If not (they are
    ephemeral UI signal), skip event-log append for `isProxyObservation` types
    and exclude them from replay expectations. If yes, see P1 retention fix below.

## P1 — Unbounded growth

- **`events` table never pruned; startup replay slows forever.**
  Snapshots exist (`snapshots` table) but nothing deletes events at
  `revision <= snapshot.Revision`. `Since()` (`sqlite/store.go:379`) loads the
  whole tail into memory; `ReplayFromStore` re-reduces it at every boot.
  - Fix: after a successful snapshot flush in `flush()` (`sqlite/store.go:268-279`),
    run `DELETE FROM events WHERE revision <= ?` (snapshot revision) in the same
    transaction. Same for the `actions` table (see next).

- **`actions` table is write-only.**
  Actions are inserted (`sqlite/store.go:222`) but never queried at runtime and
  never pruned — a second unbounded copy of the event stream.
  - Fix: either drop the table (events already carry action ID/type/source/payload)
    or prune it with the events. Prefer dropping — one durable stream is enough.

## P2 — API / server behavior

- **`/v1/*` proxy 501 vs fallback inconsistency.**
  `server.go:702` gates on `proxy.HasTargetForPath` (resolver miss ⇒ 501), but
  `proxy.go:128-148` (`targetForRequest`) falls back to the static target on
  resolver miss. Requests that pass the gate for one reason get routed for
  another; behavior differs depending on which check fires.
  - Fix: single source of truth — make `ServeHTTP` return the same "no route"
    error the gate produces (drop the static fallback once a resolver is set),
    and delete `HasTargetForPath` from the handler path.

- **`Proxy.lastErr` is one global string across all runners.**
  `proxy.go:27,177-189`. With multiple routed runners, `/status` shows the last
  error from *any* upstream against the wrong context.
  - Fix: key errors by resolved target (small `map[string]string` with the same
    mutex) or drop the field and surface per-runner health from the supervisor,
    which already tracks it.

- **`samePersistenceBackend` uses reflect pointer comparison.**
  `command_bus_persistence.go:166-174`.
  - Fix: `any(eventLog) == any(snapshotStore)` guarded by a comparability check,
    or simpler: have the caller that wires the same `*sqlite.Store` into both
    pass `WithSharedBackend()` and delete the reflection.

- **`Server.New` grows Operations construction fallback + god options struct.**
  `server.go:58-116,176-186`: 17-field `Options`, silent default construction
  of `Operations`/`CommandBus`/`LogBroadcaster` inside `New`.
  - Fix: keep the defaults but move them into a `options.withDefaults()` method
    so `New` reads as wiring only. No behavior change; readability.

## P2 — Supervisor complexity

- **Two-mutex ad-hoc state machine.**
  `internal/supervisor/supervisor.go` (1526 lines) manages runner lifecycle with
  `opMu` + `mu`, `startSeq` generation counters, and ~15 tiny helpers
  (`markRecordRestarting`, `publishStartCancel`, `clearStartCancel`,
  `updateStartingRecord`, `beginRecordStart`, …) whose correctness depends on
  callers holding the right lock (documented only in the `recordForUpdate`
  comment, line 1088). This is the highest-risk file for future deadlocks and
  the hardest to review.
  - Fix (incremental, no big rewrite):
    1. Extract a `runnerLifecycle` struct owning *one* mutex plus the
       start/stop/restart flags and `startSeq`; move the helper zoo onto it so
       lock discipline is local to one type.
    2. Split file: types/config, lifecycle, llama start, litert start,
       registry/snapshot — 4-5 files, no API change.
    3. Add a `-race` E2E of concurrent start/stop/restart on one runner ID if
       not already covered (the seq/flag machinery exists to survive exactly
       that; pin it with a test).

## P3 — Simplification / ponytail

- **Hand-rolled WebSocket server.**
  `websocket.go` + `websocket_frame.go` + `websocket_api.go` +
  `websocket_subscriptions.go` ≈ 1000 lines of custom hijack/frame/keepalive
  code plus ~1500 lines of tests. It works (fuzz-tested), but it's permanent
  maintenance surface for what `github.com/coder/websocket` (single small dep)
  gives for free.
  - Fix: only if you're willing to take the dep — swap frame/handshake layer,
    keep the message protocol and keepalive semantics. If zero-dep is a hard
    project value, keep as is; don't extend it further.

- **God files in TUI/server.**
  `tui/page_wizard.go` 1336, `server/actions.go` 1016, `tui/page_setup.go` 980,
  `tui/render.go` 951. None is broken; all resist review.
  - Fix opportunistically: split along existing seams (wizard steps, action-type
    groups) next time each file is touched. Don't do a dedicated refactor pass.

- **Dispatch log copy on read.** `CommandBus.Log()` deep-copies up to 4096
  stored actions per call. Check callers — if only debug/inspect endpoints use
  it, fine; if anything polls it, return a paginated slice instead.

---

## Suggested order of attack

1. P0 handler-hang fixes (small, isolated: `runRunnerOperation` ctx select; async download).
2. P0 revision watermark + flush lock scope in `sqlite/store.go` (pure perf/correctness win, well-tested area).
3. P1 Dispatch signature change + clone reduction.
4. P1 event/actions retention (one transaction change + migration note).
5. P2 proxy routing consistency + lastErr.
6. P2 supervisor lifecycle extraction, file split.

Verification per AGENTS.md after each: `go test ./...`; TUI-visible changes
also need `bun run e2e:tui`. None of the above changes the API surface, so
`API.md`/OpenAPI stay untouched unless the model-download endpoint goes async
(that one **does** require an `API.md` + OpenAPI update).
