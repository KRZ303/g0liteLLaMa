---
id: desktop-packaging-cross-platform-acceptance
title: Desktop phase 10 - Packaging and cross-platform parity acceptance
status: archived
agent: codex
verification:
  - bun install --frozen-lockfile
  - bun run web:check
  - bun run web:test
  - bun run web:build
  - bun run web:e2e
  - bun run desktop:check
  - cargo test --manifest-path desktop/src-tauri/Cargo.toml
  - scripts/desktop-lifecycle-e2e.sh
  - scripts/build-desktop.sh dist
  - go test ./...
  - bun run e2e:tui
  - scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 10 - Packaging And Cross-Platform Parity Acceptance

## Review Source

Phases 1-9 deliver the secure Go service, shared Svelte UI, Tauri lifecycle,
and all seven workspaces. The project still needs repeatable native bundles,
one-install entrypoints, cross-platform lifecycle proof, screenshots,
accessibility/performance evidence, and honest release documentation before the
desktop app can be called a TUI replacement.

## Grill Gate

- Decision: phases 1-9 must be accepted and archived first; this spec integrates
  and hardens them but does not redesign accepted contracts.
- Decision: preserve current thin Go CLI releases and default TUI/headless
  behavior. Desktop becomes the preferred daily GUI, not the removal of TUI/API.
- Decision: package Tauri plus a target-named Go sidecar. One installation,
  app icon, and `g0litellama` command do not imply one physical executable.
- Decision: macOS arm64 is first, with an amd64 path; Windows amd64 is first;
  Linux is secondary.
- Decision: create real unsigned development bundles when signing credentials
  are absent. Never claim notarization, signing, updater, or store readiness
  without actual credentials and verification.
- Decision: models and inference runtimes remain external application data.
- Decision: all screenshots and measurements are fresh evidence, not committed
  test debris or fabricated targets.
- Decision: no push, CI mutation, release publication, or deletion of the TUI
  occurs unless separately requested.

## Goal

Produce reproducible desktop installers/bundles and prove that the complete
application works, looks, performs, and shuts down correctly on priority native
platforms.

## Dependencies

- `desktop-system-parity`

## Scope

Relevant files:

- Tauri bundle configuration, capabilities, original vector app identity, and
  generated platform icon assets
- target-specific Go sidecar build/naming helpers
- `scripts/build-desktop.sh`, PowerShell equivalent, and release integration
- browser and native lifecycle E2E/measurement helpers
- current Go release scripts preserved for CLI artifacts
- README, install/release/security/design documentation
- no model/runtime binaries or generated `dist` artifacts committed

## Requirements

### Packaging And Entry Points

- WHEN a native desktop build runs, THE SYSTEM SHALL build the Svelte assets,
  embed them into the Go sidecar, compile the correct target-named sidecar, and
  bundle it with Tauri using one version source or a tested synchronization
  check.
- macOS SHALL have arm64 and amd64 build paths and produce a runnable `.app`
  plus the appropriate development distribution artifact. Windows amd64 SHALL
  produce a runnable installer; Linux packaging is implemented/tested as a
  secondary target where its native dependencies are available.
- Installation SHALL provide an app icon/launcher and a supported way to invoke
  `g0litellama`, `--desktop`, and `--headless` without a source checkout. PATH
  changes/elevation must be explicit and platform-appropriate.
- The installed desktop application SHALL contain only its controller sidecar
  and UI assets; models, downloaded runtimes, backend evidence, databases, and
  user settings live under existing application data rules and survive update.
- Existing `scripts/build-release.*` thin CLI output SHALL remain supported and
  shall not accidentally include WebView/framework/model artifacts.

### Native Lifecycle Acceptance

- Native tests SHALL cover app-icon and CLI desktop launch, one service per
  app, second-instance focus, close-to-hide, tray Show/Hide/Quit, long task/chat
  while hidden, service crash/retry, port collision, shell crash, explicit
  Quit, graceful timeout escalation, update/relaunch-compatible cleanup, and no
  controller/runtime/listener orphan.
- macOS behavior SHALL be run natively on arm64 and exercised for the amd64
  build path. Windows behavior SHALL be run in a native Windows environment;
  cross-compilation alone is not tray/process proof. Linux limitations are
  recorded without being presented as macOS/Windows evidence.
- Tauri capabilities/CSP, sidecar integrity/location, session secret handling,
  and installer uninstall/data-preservation behavior SHALL receive a focused
  security review.

### Functional And Visual Parity

- Browser E2E SHALL cover Command Center, Chat, Runners, Benchmarks, Launch
  Runner, Resources, System, command palette, inspector, global logs/tasks,
  theme, reconnect/session expiry, empty/degraded/error paths, and the complete
  primary mutation flows from phases 4-9.
- Native smoke SHALL repeat critical runner launch/control, chat stream, model
  task, backend probe, benchmark, hide/show, and Quit flows against the packaged
  app rather than only Vite/Go development servers.
- Fresh evidence SHALL include all seven workspaces, command palette, expanded
  logs, tray menu, critical dialogs, system light/dark themes, and wide/narrow
  layouts on macOS plus representative Windows screenshots.
- Layout acceptance SHALL exercise at least `1440x900` and `1280x800` CSS
  viewport equivalents plus Windows at 150% display scaling. When space is
  constrained, the rail compacts, inspector undocks, and logs collapse before
  body/control text shrinks below its token or page-wide horizontal scrolling
  appears.
- The final UI SHALL match the accepted graphite/cyan/violet direction, use
  meaningful restrained motion, remain readable rather than glass-heavy, and
  contain no terminal/Win98/cyberpunk/card-soup regression.

### Accessibility And Performance

- Keyboard traversal, shortcut conflicts, focus restoration/trapping, screen
  reader names/order/live regions, zoom/text scaling, contrast, non-color state,
  reduced motion, target size, destructive confirmation, and narrow-window
  reflow SHALL pass a documented WCAG 2.2 AA-oriented audit.
- Measure compressed JS+CSS, idle app RAM after stabilization, frontend
  initialization, cold launch-to-interactive, and long-log memory on named
  hardware/build mode. Record methodology and raw results.
- Treat 180-300KB compressed UI, 85-155MB idle UI process footprint, 25-60ms
  frontend initialization, and 0.30-0.65s cold interactive as soft targets.
  Regressions are investigated and explained; numbers are never manufactured
  or labelled passing when platform/tooling makes them unavailable.
- No heavy chart/editor/terminal/state framework is added to solve a final
  polish issue that CSS, SVG, Svelte, or browser primitives already cover.

## Acceptance Criteria

- macOS and Windows build scripts are non-interactive, use explicit target
  triples/sidecar names, clean only owned generated paths, print artifact paths,
  and fail on version/asset/sidecar mismatch. Linux has an honest secondary
  script or documented native prerequisite boundary.
- Unsigned development app/installer artifacts launch on their native platform
  with documented OS warnings; signing/notarization fields remain unset or
  clearly development-only without credentials.
- One installation exposes the app icon and documented CLI access; uninstall
  removes program files but preserves external models/runtime downloads/user
  data unless the user explicitly chooses data deletion.
- Native lifecycle matrices pass on macOS and Windows with PID/listener residue
  checks. Any Linux tray limitation is documented and does not weaken priority
  platform behavior.
- All seven-workspace browser/native flows and the retained TUI/headless/API
  regression suites pass from the packaged source revision.
- The screenshot set covers the declared viewport/DPI matrix and is reviewed
  for hierarchy, real data, panel collapse, platform rendering,
  focus/error/destructive states, and design consistency; temporary evidence is
  cleaned after review unless deliberately adopted into docs.
- Accessibility audit findings are fixed or explicitly accepted with severity
  and follow-up; no critical keyboard, contrast, focus, label, or reduced-motion
  failure remains.
- Performance report includes bundle breakdown, RAM/launch/log measurements,
  comparison to soft targets, and concrete explanations for misses.
- README/install/release/security docs describe modes, browser development,
  desktop lifecycle/tray, application data, platform support, unsigned versus
  signed status, troubleshooting, and the two-internal-executable architecture.
- `python3 bin/loop-factory scan` shows only this spec active during review; all
  temporary artifacts/processes/listeners are removed before archive.

## Out Of Scope

- Deleting the TUI, removing headless/API modes, bundling models/runtimes,
  remote administration, app-store submission, purchasing certificates, or
  claiming signed/notarized release status without credentials.
- Autostart, updater service, crash analytics, telemetry, accounts, cloud sync,
  or speculative tray runner shortcuts.
- CI/push/release publication unless separately authorized.
