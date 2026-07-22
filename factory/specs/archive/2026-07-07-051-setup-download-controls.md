---
id: setup-download-controls
title: Setup page runtime and model download controls
status: archived
agent: codex
verification:
  - go test ./internal/tui ./internal/server -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Setup Page Runtime And Model Download Controls

## Goal

Wire the Setup page to the runtime installer and model catalog so release users
can do runtime and model setup from the single executable with real buttons,
keyboard access, progress, and errors.

## Grill Gate

- Decision: this slice is TUI wiring; installer and catalog source behavior
  live in earlier slices.
- Decision: use existing button, select-list, task, and notice patterns.
- Decision: no new modal framework unless the current popover/editor patterns
  cannot handle source input and confirmation.
- Decision: Setup controls call Go services/APIs, not shell or PowerShell setup
  scripts.

## Scope

Relevant files:

- `internal/tui/page_setup.go`
- `internal/tui/model.go`
- `internal/tui/commands.go`
- `internal/tui/input.go`
- `internal/tui/page_common.go`
- `internal/tui/model_catalog.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN Setup renders, THE SYSTEM SHALL show runtime install candidates with
  installed, selected, missing prerequisite, downloading/installing, and error
  states.
- WHEN a runtime candidate is installable, THE SYSTEM SHALL expose a visible
  button to install it.
- WHEN a local runtime is installed, THE SYSTEM SHALL expose a visible button to
  select it.
- WHEN models are missing or errored, THE SYSTEM SHALL expose buttons to
  download one model, download default setup models, and download all missing
  required models.
- WHEN the user provides a Nextcloud share URL, THE SYSTEM SHALL apply it to
  model downloads from Setup until changed or cleared.
- WHEN downloads or installs are running, THE SYSTEM SHALL show task progress or
  at least an in-progress row and block duplicate same-target operations.
- WHEN runtime or model state changes, THE SYSTEM SHALL refresh Setup and Launch
  Wizard choices without requiring a process restart.
- WHEN controls are visible, THE SYSTEM SHALL make them mouse-compatible and
  keyboard-accessible.
- WHEN running from a release build, THE SYSTEM SHALL keep these setup flows
  usable without the repo setup scripts present.

## Acceptance Criteria

- Setup page includes sections for hardware/recommendations, runtimes, models,
  backend toggles/probes, and maintenance without cards nested inside cards.
- Runtime buttons call the runtime installer API/service and surface task
  result notices.
- Model buttons call the catalog download path with the selected source and
  surface task/result notices.
- No Setup button calls `install.sh`, `install.ps1`, `configure.sh`, or
  `configure.ps1`.
- Newly installed llama.cpp runtimes invalidate cached runtime discovery so the
  Launch Wizard can use them immediately.
- Newly downloaded models refresh catalog state so Dashboard, Setup, and Launch
  Wizard show them immediately.
- Go tests cover keyboard install/select/download actions, mouse hit targets,
  duplicate in-progress blocking, source input redaction in view text, and
  managed viewport bounds.
- Rendered TUI E2E covers a Setup download flow using fake/local installer and
  model services.
- A fresh Setup screenshot is captured in the implementation response and is
  not committed.

## Out Of Scope

- Implementing runtime installer internals.
- Implementing Nextcloud catalog internals.
- Running real multi-GB model downloads in CI.
