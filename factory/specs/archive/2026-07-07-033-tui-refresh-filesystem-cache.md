---
id: tui-refresh-filesystem-cache
title: Cache filesystem reads out of the TUI refresh tick
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Cache Filesystem Reads Out Of The TUI Refresh Tick

## Review Source

`fable-last-words.md` reports that `Model.refresh()` runs on ticks and action
messages while synchronously loading `runtime-config/backends.json` and walking
llama runtime directories.

## Grill Gate

- Decision: keep the one-second refresh loop unless there is evidence that a
  broader push model is needed.
- Decision: cache file-backed data with simple mtimes or explicit invalidation;
  do not add watchers or a new event system.
- Decision: keep controller snapshots and log snapshots in the existing refresh
  path because they are in-process reads.

## Goal

Avoid synchronous filesystem work on every TUI refresh while preserving backend
visibility and runtime variant behavior.

## Scope

Relevant files:

- `internal/tui/model.go`
- `internal/tui/runtime_discovery.go`
- `internal/tui/page_setup.go`
- `internal/tui/page_wizard.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN the TUI refreshes without backend config changes, THE SYSTEM SHALL reuse
  cached backend status instead of rereading the config file.
- WHEN the backend config file mtime changes, THE SYSTEM SHALL reload backend
  status on the next refresh or explicit setup action.
- WHEN llama runtime directories have not changed, THE SYSTEM SHALL reuse cached
  variants instead of walking the runtime root each tick.
- WHEN setup actions can change local runtime visibility, THE SYSTEM SHALL
  invalidate or refresh the cache deliberately.

## Acceptance Criteria

- `Model.refresh()` no longer calls `runtimeconfig.Load` and `os.ReadDir` on
  every tick when inputs are unchanged.
- Backend status cache tests cover unchanged mtime, changed mtime, missing file,
  and load error fallback behavior.
- Llama variant cache tests cover unchanged root, changed mtime or explicit
  invalidation, and missing root.
- Wizard and Setup runtime/backend option behavior stays unchanged.
- No new file watcher dependency is added.
- Rendered TUI E2E passes. If visible option behavior changes, fresh Wizard and
  Setup screenshots are captured in the implementation response and not
  committed.

## Out Of Scope

- Replacing the refresh loop with push subscriptions.
- Changing backend readiness semantics.
- Changing runtime install or discovery locations.
