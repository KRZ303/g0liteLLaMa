---
id: release-setup-boundary-and-probes
title: Release setup boundary and backend probes
status: archived
agent: codex
verification:
  - go test ./internal/... -count=1
  - go test ./...
  - bun run e2e:tui
  - scripts/build-release.sh dist
  - git diff --check
---

# Release Setup Boundary And Backend Probes

## Goal

Define the release/dev setup boundary and move user-facing backend probe
workflow into the Setup page, inside the single release executable.

## Grill Gate

- Decision: release setup lives in Go inside the app; shell and PowerShell setup
  scripts remain dev-environment helpers only.
- Decision: the release TUI should not expose dev-only Go test/build buttons.
- Decision: backend probes are user-triggered and cancellable; they must not run
  on launch.
- Decision: reuse `runtime-config/backends.json` semantics so existing Setup
  toggles and Launch Wizard filtering keep working.
- Decision: backend probes must not require `configure.sh` or `configure.ps1`
  to be present in a release bundle.

## Scope

Relevant files:

- `install.sh`
- `install.ps1`
- `configure.sh`
- `configure.ps1`
- `README.md`
- `internal/runtimeconfig/`
- `internal/backendreadiness/`
- `internal/tui/page_setup.go`
- `internal/server/`
- `internal/store/task.go`
- `API.md`

## Requirements

- WHEN a release user opens Setup, THE SYSTEM SHALL provide user setup actions
  from the app itself: runtime install/select/delete, model downloads, backend
  probes, factory reset, and artifact deletion.
- WHEN a developer needs Git, Go, curl, uv, tests, or release artifact builds,
  THE SYSTEM SHALL leave that workflow in `install.sh` and `install.ps1` or
  related dev scripts, not in the release TUI.
- WHEN README or setup docs describe installation, THE SYSTEM SHALL distinguish
  release-user setup inside the single executable from dev-environment setup
  scripts.
- WHEN the user asks to run backend probes, THE SYSTEM SHALL test selected
  LiteRT and llama.cpp runtime/backend combinations and write results to
  `runtime-config/backends.json`.
- WHEN a backend probe fails, THE SYSTEM SHALL let the user mark it not working
  or retry with adjusted command/options without corrupting previous successful
  results.
- WHEN external tools are still unavoidable for a runtime path, THE SYSTEM SHALL
  surface them as missing runtime prerequisites, not as instructions to run the
  repo setup scripts.

## Acceptance Criteria

- Release Setup page contains no Git/Go/test/build checklist intended for dev
  environment setup.
- Dev setup scripts remain present and documented as source checkout helpers.
- Runtime/model/probe/reset/delete release setup actions do not shell out to
  `install.sh`, `install.ps1`, `configure.sh`, or `configure.ps1`.
- Backend probe code is implemented in Go or another release-bundled path and
  is covered by tests so shell and TUI paths do not drift on runtime/backend
  names.
- Probe output written to `runtime-config/backends.json` still loads through
  `runtimeconfig.Load` and affects backend visibility immediately.
- Long-running probes create task/progress records and can be cancelled.
- Tests cover release/dev setup boundary text, no-script invocation for release
  actions, successful probe write, failed probe write, retry/mark-not-working
  behavior, and immediate Setup/Wizard visibility refresh.
- Rendered TUI E2E covers the release Setup page and a fake backend probe task.
- Release build verification proves setup/probe code is compiled into the
  single `g0litellama` executable.
- Fresh Setup screenshot evidence is captured in the implementation response
  when visible layout changes land.

## Out Of Scope

- Installing GPU drivers or OS package-manager packages directly.
- Running real hardware backend probes in CI.
- Removing the shell/PowerShell scripts.
- Adding release TUI buttons for Go tests or release artifact builds.
