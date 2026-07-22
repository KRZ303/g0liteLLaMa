---
id: tui-launch-default-and-advanced-options
title: TUI Launch default path and Advanced options
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Launch Default Path And Advanced Options

## Review Source

The review recommends making Launch feel like a default runner creation path
instead of a dense command editor, while preserving existing runtime, model,
backend, command preview, and CLI option controls.

## Grill Gate

- Decision: Launch opens on the simple runner creation path.
- Decision: advanced command and CLI editing remain available behind an
  Advanced options control.
- Decision: no Setup checklist changes in this slice.

## Goal

Make the common Launch path obvious while preserving full advanced runner
configuration for users who need it.

## Scope

Relevant files:

- `internal/tui/page_wizard.go`
- `internal/tui/wizard_options.go`
- `internal/tui/wizard_spec.go`
- `internal/tui/input.go`
- `internal/tui/hits.go`
- `internal/tui/model.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN Launch opens, THE SYSTEM SHALL present the default runner creation path
  first.
- WHEN the default path renders, THE SYSTEM SHALL keep runtime, role, model,
  backend/offload selection, command preview, and START reachable.
- WHEN a user needs direct command or CLI option editing, THE SYSTEM SHALL make
  it available behind an Advanced options control.
- WHEN Advanced options are hidden, THE SYSTEM SHALL keep existing saved command
  and option behavior unchanged.

## Acceptance Criteria

- Launch renders the default path at `80x24` without hiding the footer.
- Advanced command/CLI editing is hidden from the default path and reachable by
  an explicit Advanced options control.
- Existing runtime, role, model, backend/offload selection, command preview,
  START, and CLI option editing behavior remains covered by Go tests.
- Mouse and keyboard access are covered for opening and closing Advanced
  options.
- Bun rendered E2E covers the Launch default path and Advanced options.
- Fresh Launch screenshot evidence is captured and not committed.

## Out Of Scope

- Command palette.
- Setup checklist redesign.
- New server capabilities or routes.
- Broad visual restyling.
