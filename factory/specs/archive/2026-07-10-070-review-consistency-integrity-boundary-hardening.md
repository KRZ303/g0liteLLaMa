---
id: review-consistency-integrity-boundary-hardening
title: Review follow-up - consistency, integrity, and boundary hardening
status: archived
agent: codex
verification:
  - go test ./cmd/g0litellama ./internal/catalog ./internal/control ./internal/server ./internal/supervisor ./internal/supervisoradapter ./internal/store/... ./internal/tui/... ./scripts -count=1
  - go test -race ./internal/server ./internal/supervisor ./internal/supervisoradapter ./internal/store/... ./internal/tui/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - python3 scripts/check-architecture.py
  - python3 -m unittest tests.test_architecture_contract
  - bash -n scripts/real-runtime-smoke.sh
  - scripts/runtime-backend-e2e.sh
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - scripts/validate.sh
  - git diff --check
---

# Review Follow-up - Consistency, Integrity, And Boundary Hardening

## Review Source

The July 10 code and architecture review, followed by a focused review of
archived specs 066-069, found seven remaining correctness gaps in failure and
alternate-entry paths. The live runner registry can diverge from persistence,
an invalid model file can be re-advertised as present, global runner shortcuts
bypass task-backed operations, invalid proxy configuration leaks startup
resources, model downloads still have parallel TUI and HTTP paths, the public
registry action accepts port zero although restore rejects it, and backend
probe requests bypass the native request-body cap.

Runtime inspection also found historical orphan processes from interrupted
real-runtime smoke tests. The current validation run did not create them, but
the harness still needs ownership-safe cleanup and regression evidence.

## Grill Gate

- Decision: fix all verified findings in this one spec, in the implementation
  sequence below. Do not split them into new queue items.
- Decision: reuse `control.Operations`, the command bus, supervisor, catalog,
  and store. Add no framework, second task system, event bus, dependency
  injection container, or transport-specific application service.
- Decision: durable runner registry is desired state; live supervisor mutation
  and persistence form one compensatable application operation. A reported
  failure must not silently leave a different durable registry from the
  supervisor registry. Compensation errors must be joined and observable.
- Decision: start, stop, and restart are transient lifecycle operations. They
  do not rewrite an unchanged desired registry and their result reports the
  actual lifecycle outcome.
- Decision: `present` means checksum-verified for catalog-managed files.
  Successful verification may be cached by stable file metadata; large model
  files are not rehashed on every TUI refresh.
- Decision: all production runner actions and model downloads enter through
  the existing application operations boundary. Transport adapters may wait
  for an operation result where required to preserve the documented response.
- Decision: preserve current HTTP response shapes unless a contract correction
  is unavoidable. Every public behavior or error change updates `API.md` and
  `docs/openapi/g0litellama.openapi.json` in the same change.
- Decision: smoke cleanup owns only processes started by that smoke run. Do not
  use broad `pkill`, names, ports, or hard-coded PIDs that could kill an
  unrelated user process.
- Decision: existing historical orphan processes are operator cleanup, not an
  implementation action or acceptance dependency for this spec.

## Goal

Make failure paths truthful and recoverable, route equivalent entry points
through one application path, and ensure tests leave no process or listener
residue.

## Scope

Relevant files:

- `cmd/g0litellama/main.go` and focused startup tests
- `internal/supervisoradapter/adapter.go` and adapter tests
- `internal/supervisor/` only for the smallest registry compensation seam
- `internal/catalog/catalog.go` and catalog tests
- `internal/control/operations.go` and operation tests
- `internal/tui/input.go`, `internal/tui/commands.go`, and focused TUI tests
- `internal/server/actions.go`, `internal/server/backend_probe.go`, model
  download handlers, and focused server tests
- `internal/store/` only where operation/task or registry persistence tests
  require it
- `scripts/real-runtime-smoke.sh` and
  `scripts/real_runtime_smoke_test.go`
- `scripts/check-architecture.py` and
  `tests/test_architecture_contract.py`
- `tests/tui/g0litellama.tui.spec.ts`
- `API.md` and `docs/openapi/g0litellama.openapi.json`

## Requirements

### Runner Registry Consistency

- WHEN create, update, route, or close changes durable runner intent, THE
  SYSTEM SHALL complete the live mutation and registry persistence as one
  coordinated operation or compensate back to one stable desired state.
- IF registry persistence or compensation fails, THE SYSTEM SHALL return an
  error containing each failure, keep the runner definition inspectable, and
  SHALL NOT report a false success snapshot.
- WHEN create, update, route, or close is retried after an injected persistence
  failure, THE SYSTEM SHALL avoid duplicate runners, lost definitions, stale
  routes, and unrecoverable conflicts.
- WHEN start, stop, or restart succeeds, THE SYSTEM SHALL return the actual
  runner snapshot without persisting an unchanged registry.
- WHEN start, stop, or restart fails, THE SYSTEM SHALL report the lifecycle
  failure and SHALL NOT mask it with an unrelated registry write.

### Model Integrity

- WHEN an existing catalog-managed file has not been verified for its current
  size and modification metadata, THE SYSTEM SHALL verify its pinned SHA-256
  before returning `present`.
- IF an existing file fails checksum verification and replacement download
  also fails or is cancelled, THE SYSTEM SHALL keep the entry in `error` with
  actionable checksum/download evidence and SHALL NOT clear the error merely
  because a regular file exists at the target path.
- WHEN replacing an existing valid model, THE SYSTEM SHALL download and verify
  a temporary file before atomic replacement so a failed attempt preserves the
  valid final file.
- WHEN cached verification metadata still matches, THE SYSTEM SHALL reuse it
  instead of hashing a multi-gigabyte file during each catalog refresh.

### Shared Application Operations

- WHEN keyboard, mouse, page-button, or command-palette runner actions are
  invoked, THE SYSTEM SHALL use one application-owned helper and task path.
- WHEN runner start or restart can block, THE SYSTEM SHALL expose a visible,
  cancellable task with exactly one terminal state instead of blocking a TUI
  command for the lifecycle timeout.
- WHEN the TUI or native HTTP API downloads a model, THE SYSTEM SHALL use one
  application-owned operation for catalog invocation, task creation,
  cancellation, progress, and terminal-state dispatch.
- WHEN an HTTP request disconnects or a TUI task is cancelled, THE SYSTEM SHALL
  propagate cancellation without leaving a download marked in flight.
- WHEN transport adapters return results, THE SYSTEM SHALL preserve documented
  response and error envelopes unless the API and OpenAPI are updated together.

### Startup And Native Request Boundaries

- WHEN proxy configuration is invalid, THE SYSTEM SHALL reject it before
  acquiring long-lived resources where practical; otherwise every acquired
  command bus, SQLite store, supervisor runner, and goroutine SHALL be closed
  exactly once before startup returns.
- WHEN startup fails at any step after resource acquisition, THE SYSTEM SHALL
  run the same bounded cleanup ordering used by normal shutdown and report
  cleanup errors without hiding the primary startup error.
- WHEN public `runner.registry.set` validation sees port zero, a negative port,
  or a port above 65535, THE SYSTEM SHALL return structured `400` before
  dispatch, revision advance, or event append. Valid ports are 1-65535.
- WHEN backend probe JSON exceeds the shared native 1 MiB request cap through
  direct HTTP or WebSocket native re-entry, THE SYSTEM SHALL return `413` and
  SHALL NOT start a probe task or mutate state.
- WHEN backend probe JSON is malformed, has a trailing value, or has unknown
  fields, THE SYSTEM SHALL preserve the shared native decoder behavior.

### Real-runtime Smoke Cleanup

- WHEN the real-runtime smoke script exits successfully, fails, times out, or
  receives an interrupt, THE SYSTEM SHALL terminate and reap the application
  process plus every child runtime process started by that invocation.
- WHEN cleanup runs, THE SYSTEM SHALL target an invocation-owned process group
  or equivalent explicit child identity, wait for bounded graceful shutdown,
  then escalate only for still-owned processes.
- WHEN the smoke harness completes, THE SYSTEM SHALL prove that no process or
  listener created by that test remains. It SHALL NOT require or remove
  unrelated pre-existing processes.

## Implementation Sequence

1. Add injected-failure tests and implement the runner registry consistency
   boundary; remove registry writes from transient lifecycle operations.
2. Make catalog refresh integrity-aware and cover invalid-existing-file,
   replacement failure, cancellation, atomic preservation, and cache reuse.
3. Route every TUI runner action and both model-download adapters through
   `control.Operations`; add an architecture regression guard for direct
   production bypasses.
4. Close startup acquisition gaps, align public port validation, and reuse the
   shared bounded native JSON decoder for backend probes.
5. Harden real-runtime smoke process ownership and cleanup, then add residue
   checks for success, failure, timeout, and interrupt paths.
6. Update API/OpenAPI where public validation or errors changed, run targeted
   checks after each slice, then run the broad verification gates once.

## Acceptance Criteria

- Adapter tests inject persistence failure into create, update, route, and
  close, then assert live registry, persisted registry, retry behavior, and
  returned errors remain consistent. Start, stop, and restart tests prove no
  registry write is attempted.
- Catalog tests prove a corrupt final file is never returned as `present`, its
  error survives refresh, failed replacement preserves a previously valid
  final file, and unchanged verified files use the metadata cache.
- No production TUI shortcut invokes `runnerActionCmd` or a controller directly
  around the application operation path. Keyboard and mouse runner actions
  produce the same cancellable task lifecycle.
- Native HTTP and TUI model downloads share application operation code; tests
  cover success, progress, cancellation, duplicate in-flight rejection, and
  exactly one completed, failed, or cancelled terminal state.
- Startup tests inject invalid proxy configuration after resource construction
  and prove every acquired closer and supervisor lifecycle is released once,
  with primary and cleanup errors both preserved.
- Direct HTTP and WebSocket tests prove an oversized backend probe returns
  `413` with no task/revision side effect.
- Public action tests prove runner registry ports 0, negative, and above 65535
  fail before dispatch while ports 1 and 65535 remain valid.
- Smoke tests prove invocation-owned application/runtime processes and
  listeners are gone after success, failure, timeout, and interrupt without
  killing an unrelated sentinel process.
- `API.md` and OpenAPI describe the corrected port bounds, native body-limit
  behavior, and any changed model-download/task errors.
- Architecture checks prevent TUI/server code from regaining direct mutation
  paths that bypass `control.Operations` while allowing read-only projections.
- Rendered TUI E2E passes. Capture and show a fresh screenshot only if the
  implementation changes visible output; do not commit screenshot artifacts.
- All verification commands in the frontmatter pass from a clean repository
  root, and temporary processes, listeners, logs, and screenshot tests are
  removed before review.

## Out Of Scope

- Killing the historical orphan processes found during review.
- New user-visible features, TUI styling, or navigation redesign.
- Authentication, remote administration, reverse-proxy, VPN, or LAN support.
- A new persistence engine, task system, event bus, router, or framework.
- Rehashing verified model files on every catalog refresh.
- Removing deprecated public runtime routes.
- Broad supervisor, store, catalog, server, or TUI refactors beyond the seams
  required by these verified findings.
- CI configuration.
