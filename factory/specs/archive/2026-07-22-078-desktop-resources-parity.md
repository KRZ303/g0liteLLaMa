---
id: desktop-resources-parity
title: Desktop phase 8 - Host configuration and Resources parity
status: archived
agent: codex
verification:
  - go test ./internal/platform ./internal/control ./internal/server ./internal/runtimeinstaller ./internal/catalog ./internal/store/... ./internal/tui/... -count=1
  - go test -race ./internal/control ./internal/server ./internal/store/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - python3 scripts/check-architecture.py
  - bun run web:check
  - bun run web:test
  - bun run web:e2e
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 8 - Host Configuration And Resources Parity

## Review Source

The TUI Install workspace owns application-home/model-folder choices and
combines them with runtime installation and model catalog/download controls.
Most runtime/model APIs already exist, but saved path/source/override behavior
is not a complete browser-safe service. The accepted GUI groups this capability
under `Resources`.

## Grill Gate

- Decision: phase 7 must be accepted first.
- Decision: promote existing application-root/config logic; do not create a
  desktop-only settings store or move data.
- Decision: path changes save next-start defaults, existing files stay put,
  and active flag/environment overrides remain authoritative and visible.
- Decision: browser users may enter a validated path; Tauri adds only the
  approved directory dialog from phase 3 and then submits the same Go API.
- Decision: runtime/model install, update, select, download, cancel, delete,
  integrity, and task behavior reuse existing application operations.
- Decision: no generic renderer filesystem API and no model/runtime binaries in
  the application bundle.

## Goal

Deliver complete Resources parity for storage locations, runtime installations,
and model management while keeping filesystem and download ownership in Go.

## Dependencies

- `desktop-benchmark-parity`

## Scope

Relevant files:

- existing application-root/config resolution and `internal/platform/`
- `internal/control/`, `internal/server/`, and store actions only where needed
- existing runtime installer and model catalog/download services
- small TUI Install adapter changes where shared operations move
- approved frontend Tauri directory-dialog bridge
- `web/src/features/resources/`
- `README.md`, `API.md`, and OpenAPI

## Requirements

### Host Configuration

- WHEN host configuration is read, THE SYSTEM SHALL return effective
  application home/model folder, saved next-start defaults, source/precedence,
  active override status, derived database/runtime paths, and restart need.
- WHEN a saved path changes, THE SYSTEM SHALL normalize and validate it,
  reject empty/relative/unsafe/unwritable values with recovery guidance,
  atomically update the existing external config location, and never move or
  delete current files.
- WHEN a flag/environment override wins, THE SYSTEM SHALL save only the future
  default and clearly report that the override still controls this process.
- The renderer SHALL NOT submit generic file contents, a config blob, shell
  command, or unrestricted filesystem operation.

### Runtime And Model Resources

- THE UI SHALL list runtime candidates with platform/backend/version,
  installed/selected/update/prerequisite state, task progress, and Install,
  Update, Select, Cancel, and confirmed Delete controls as applicable.
- THE UI SHALL list the model catalog with runtime/role/variant, required,
  source, target path, size/integrity/state evidence, download progress, Cancel,
  retry, and confirmed Delete.
- Nextcloud source configuration, clear source, defaults/required selection,
  and Hugging Face environment-only credentials SHALL preserve current
  security and precedence behavior.
- Duplicate operations SHALL be disabled/rejected by the existing in-flight
  guards and converge from task/SSE state after reconnect.
- Destructive actions SHALL name the exact managed artifact/root and remain
  bounded to configured managed directories.

### Resources Workspace

- THE workspace SHALL group `Storage`, `Runtimes`, and `Models` with clear
  readiness summary rather than reproducing terminal panels.
- Path controls SHALL show Current, Saved next start, Source, active override,
  and restart-required state. Native Browse is present only in Tauri; browser
  entry remains functional without shell IPC.
- Long downloads SHALL remain visible in the global task drawer when the user
  navigates away or hides the window.

## Acceptance Criteria

- One transport-free host-configuration service is shared by HTTP and existing
  TUI actions; `internal/server` does not import `internal/tui`.
- Path tests cover default/saved/flag/environment precedence, launch directory,
  Unicode/spaces, nonexistent parent, permission/atomic-write failure, same
  path, restart need, and no data movement/loss.
- Tauri dialog cancellation/selection and browser manual entry produce the same
  validated API mutation; the renderer cannot enumerate/read/write arbitrary
  paths through IPC.
- Browser E2E covers runtime install/update/select/cancel/delete, model source,
  filter/default/required, download/progress/cancel/retry/integrity/delete,
  duplicate rejection, reconnect, and destructive confirmations.
- Active tasks continue through navigation/hide and converge after Show; errors
  remain actionable near the resource and in the global drawer.
- API/OpenAPI document host configuration read/update and any corrected
  runtime/model fields/errors. Architecture guards prevent direct transport/TUI
  config-file mutation.
- Existing Install rendered TUI E2E stays green. Fresh wide/narrow Resources
  screenshots include storage override/restart state and active download; they
  are not committed.

## Out Of Scope

- Moving/migrating app-home or model data, arbitrary file manager behavior,
  model conversion, runtime compilation, or credential storage in the app.
- Bundling models, LiteRT-LM, llama.cpp installs, or GPU drivers.
- Remote download service or background operation after full app Quit.
