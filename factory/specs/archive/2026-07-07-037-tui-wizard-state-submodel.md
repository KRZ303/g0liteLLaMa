---
id: tui-wizard-state-submodel
title: Move Launch Wizard TUI state behind a focused submodel
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Move Launch Wizard TUI State Behind A Focused Submodel

## Review Source

`fable-last-words.md` reports that `Model` still owns a flat Launch Wizard
cluster after the submodel seam was introduced.

## Grill Gate

- Decision: move wizard state as one focused domain slice after chat state work
  or in a separate reviewable diff.
- Decision: keep wizard behavior and command preview output byte-for-byte unless
  an existing test expects a deliberate correction.
- Decision: do not mix this with the queued explicit-hit-target migration unless
  that spec has already landed.

## Goal

Reduce root `Model` coupling by moving Launch Wizard state, command preview
state, and modal state behind a focused wizard model.

## Scope

Relevant files:

- `internal/tui/model.go`
- `internal/tui/page_wizard.go`
- `internal/tui/wizard_spec.go`
- `internal/tui/signals.go`
- `internal/tui/hits.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN wizard runtime, backend, role, model, option, command-preview, dropdown,
  or modal state changes, THE SYSTEM SHALL route that mutation through the
  focused wizard state owner.
- WHEN wizard command preview is rendered, THE SYSTEM SHALL preserve the
  existing command construction and option override behavior.
- WHEN wizard controls are clicked, THE SYSTEM SHALL preserve mouse and keyboard
  behavior and use explicit hit targets where the prior spec has migrated them.

## Acceptance Criteria

- Root `Model` no longer exposes the moved wizard state as separate top-level
  `wizard*` fields; the state is grouped behind a `wizardModel` field or
  equivalent focused owner.
- Wizard tests cover runtime/backend/role/model selection, option editing,
  command preview, modal save/reset/sample controls, pagination, and start.
- Rendered TUI E2E covers a wizard selection and a command preview edit.
- A fresh Launch Wizard screenshot is captured in the implementation response
  for visible movement; screenshots are not committed.
- No runner launch API or command semantics change.
- No palette, copy, or layout redesign.

## Out Of Scope

- Moving chat, runner, setup, or dashboard state.
- Replacing the TUI component system.
- Adding new wizard features.
