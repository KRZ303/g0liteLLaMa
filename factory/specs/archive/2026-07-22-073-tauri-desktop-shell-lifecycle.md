---
id: tauri-desktop-shell-lifecycle
title: Desktop phase 3 - Tauri sidecar, window, tray, and lifecycle
status: archived
agent: codex
verification:
  - bun install --frozen-lockfile
  - bun run web:check
  - bun run desktop:check
  - cargo test --manifest-path desktop/src-tauri/Cargo.toml
  - go test ./cmd/g0litellama -count=1
  - scripts/desktop-lifecycle-e2e.sh
  - go test ./...
  - git diff --check
---

# Desktop Phase 3 - Tauri Sidecar, Window, Tray, And Lifecycle

## Review Source

The accepted flow is `g0litellama --desktop` launching a Tauri companion, which
starts `g0litellama --desktop-service`, validates its readiness envelope, then
loads the Go-served Svelte URL. Closing hides the window; tray Quit gracefully
stops Go and every managed runtime.

## Grill Gate

- Decision: phases 1-2 must be accepted first.
- Decision: use stable Tauri 2 with a small Rust shell. Do not substitute Wails,
  Electron, Neutralino, Muon, Fyne, or a custom WebView wrapper.
- Decision: Tauri owns window, tray, single instance, approved directory
  dialogs, optional native notifications, sidecar lifecycle, and packaging
  hooks only. Domain operations stay on the Go API.
- Decision: the renderer cannot supply an executable or arbitrary shell
  command. Tauri starts only the packaged target-specific Go sidecar.
- Decision: closing the window hides it and keeps Go alive. Explicit tray Quit
  is the only normal full-application exit.
- Decision: tray phase-one commands are `Show`, `Hide`, and `Quit`; do not add
  speculative runner controls.
- Decision: restrictive capabilities/CSP and minimal plugins are required.
- Decision: a hidden WebView must keep an active chat stream alive; add no
  durable server-owned chat task unless the lifecycle test disproves this.

## Goal

Deliver a reliable native shell that owns exactly one Go child, behaves like a
single desktop application, and cannot orphan the controller or its runtime
process tree.

## Dependencies

- `svelte-desktop-ui-foundation`

## Scope

Relevant files:

- new `desktop/` Tauri 2 project and `src-tauri/`
- root Bun scripts and target-sidecar build helpers
- `cmd/g0litellama/` companion discovery only where phase 1 needs completion
- lifecycle integration fixtures/scripts
- approved shell bridge modules in `web/`
- `README.md` and desktop developer documentation

## Requirements

- WHEN the app icon starts, Tauri SHALL launch the packaged Go sidecar directly
  with `--desktop-service`, capture but never log its capability, validate
  protocol/PID/base URL, exchange the capability once, and navigate only after
  authenticated health succeeds.
- WHEN `g0litellama --desktop` starts the companion, the first instance SHALL
  show/focus its window and the launcher SHALL exit without becoming the Go
  service parent.
- WHEN a second desktop instance starts, THE SYSTEM SHALL signal the existing
  instance, restore/show/focus its window, and exit without starting another
  Go service.
- WHEN the window close control is used, THE SYSTEM SHALL prevent process exit,
  hide the window, keep the WebView/service running, and expose Show/Hide/Quit
  through the tray on macOS and Windows; Linux is secondary.
- WHEN tray Quit is selected, Tauri SHALL send the documented graceful quit,
  wait a bounded interval, then terminate only its owned child/process tree if
  still alive. It SHALL wait/reap and leave no listener or runtime orphan.
- WHEN Tauri crashes/exits, closed sidecar stdin SHALL cause Go to run its own
  cleanup path.
- WHEN service startup/version/authentication fails, THE window SHALL show a
  native-feeling recoverable state with Retry, diagnostic detail/copy, and Quit
  rather than a blank WebView.
- WHEN the renderer needs a directory, Tauri SHALL expose only approved folder
  selection. It SHALL NOT expose generic shell, filesystem, process, or raw
  HTTP commands.
- Platform window decorations, standard keyboard conventions, theme changes,
  DPI scaling, and accessibility SHALL remain native/system-compatible.

## Acceptance Criteria

- Tauri configuration declares only required plugins/capabilities, pins
  dependencies, denies renderer-controlled shell execution, and permits IPC
  only from the intended window/route.
- Rust tests cover readiness parsing, protocol mismatch, secret redaction,
  child ownership, duplicate quit, timeout escalation, and platform path
  resolution.
- Native lifecycle E2E covers first launch, second-instance focus, close-to-hide,
  tray Show/Hide/Quit, sidecar early exit, invalid readiness, port collision,
  shell crash, graceful timeout, and no owned-process/listener residue.
- A long streaming fixture continues while the window is hidden and completes
  after Show; no chat task API is added if this passes.
- Directory-dialog IPC returns a selected/cancelled path only and cannot read,
  write, enumerate, or execute arbitrary renderer-supplied targets.
- `bun run desktop:check` verifies Tauri config/capability drift and frontend
  bridge types without requiring a release bundle.
- macOS receives a fresh window+tray screenshot. Windows-native lifecycle and
  tray validation is required before phase 10 release acceptance; Linux gaps
  are documented without blocking macOS/Windows work.

## Out Of Scope

- Domain operations through Tauri IPC.
- Tray runner lifecycle shortcuts, custom title bars, global hotkeys,
  autostart, updater, signing credentials, or storefront publication.
- Bundling models or inference runtimes.
- Replacing browser development with a Tauri-only frontend.
