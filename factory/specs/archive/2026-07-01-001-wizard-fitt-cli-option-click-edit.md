---
id: wizard-fitt-cli-option-click-edit
title: Wizard fitt CLI option click and edit
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Wizard Fitt CLI Option Click And Edit

## Goal

Fix Launch Wizard CLI option mouse editing for `fitt` and nearby memory-fitting rows so each visible row opens the intended editor and saves the intended option.

## Evidence

- User reports `fitt` cannot be clicked or edited.
- Screenshot shows CLI Options rows `fit`, `fitt`, and `fitc`.
- Screenshot shows an editor opened for `fitc`; `fitt` must behave the same when clicked.

## Grill Gate

- Question: Is `fitt` the exact CLI option ID from the visible row, not `fit-to-memory`?
  Recommended answer: yes, target the exact `fitt` row and also guard adjacent `fit`/`fitc` row hitboxes.
- Question: Should `fitt` open the same CLI option editor as other numeric options?
  Recommended answer: yes, open editor with current value, samples if configured, Save, Reset, and X.
- Question: Should offload mode buttons change in this spec?
  Recommended answer: no, leave `fit-to-memory` and `offload-all` behavior unchanged unless their hitboxes overlap `fitt`.

## Requirements

- WHEN the Launch Wizard renders CLI option page containing `fitt`, THE SYSTEM SHALL expose a mouse hit target for the full visible `fitt` row.
- WHEN the user clicks the `fitt` row label, value, or row body, THE SYSTEM SHALL open the CLI option editor for `fitt`.
- WHEN the user edits and saves `fitt`, THE SYSTEM SHALL update the command preview with the saved `--mifit`/`fitt`-mapped value using existing option mapping.
- WHEN the user clicks `fit` or `fitc`, THE SYSTEM SHALL open those exact options, not `fitt`.
- WHEN CLI option rows are paginated, THE SYSTEM SHALL keep row hitboxes aligned with visible rows after Prev/Next.
- WHEN a CLI option editor is open, THE SYSTEM SHALL keep Save, Reset, sample value, input, and X controls mouse-clickable.

## Acceptance Criteria

- Add Go tests for `fitt`, `fit`, and `fitc` row hit targets and editor payload identity.
- Add Go test proving saved `fitt` value changes the command preview.
- Add rendered TUI E2E mouse test for clicking `fitt`, editing value, saving, and seeing command preview update.
- Existing keyboard CLI option editing still works.
- No production rendered-text hit discovery is reintroduced.

## Out Scope

- Changing CLI option catalog defaults.
- Changing offload mode semantics.
- Changing runner creation API behavior.
