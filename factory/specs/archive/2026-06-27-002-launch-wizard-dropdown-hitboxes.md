---
id: launch-wizard-dropdown-hitboxes
title: Launch Wizard dropdowns and click hitboxes
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Launch Wizard Dropdowns And Click Hitboxes

## Goal

Fix Launch Wizard mouse behavior and model selection UX so runtime, role, and model choices behave like real dropdown controls with correct click bounds.

## Evidence

- Screenshot shows runtime, backend, and role controls drawn as text with large ambiguous highlighted areas.
- User reports clicking near runtime or role text opens the CLI Options popup unless the click is exactly on the text.
- User wants three top-row dropdowns side by side and true dropdown popups with available models.

## Scope

This slice owns Launch Wizard UI layout, dropdown rendering, hit testing, and model list presentation in `internal/tui`. Reuse existing `Popover`, component hit-test rectangles, and model catalog/projection data already present in the app. Do not add dependencies.

## Requirements

- WHEN the Launch Wizard renders, THE SYSTEM SHALL show runtime, role, and model selector controls on the top row side by side when width allows.
- WHEN width is too narrow for one row, THE SYSTEM SHALL wrap controls predictably without overlap.
- WHEN the user clicks inside the runtime selector box, THE SYSTEM SHALL open only the runtime dropdown.
- WHEN the user clicks inside the role selector box, THE SYSTEM SHALL open only the role dropdown.
- WHEN the user clicks inside the model selector box, THE SYSTEM SHALL open only the model dropdown for the selected role/runtime.
- WHEN the user clicks outside selector boxes and outside CLI option rows, THE SYSTEM SHALL not open the CLI Options popup.
- WHEN a dropdown is open, THE SYSTEM SHALL show available choices in a bounded popup anchored to the clicked selector.
- WHEN role changes, THE SYSTEM SHALL refresh model choices to models valid for that role.
- WHEN a role has no available model, THE SYSTEM SHALL show a disabled empty state in the model dropdown instead of a fake selection.
- WHEN CLI Options is clicked, THE SYSTEM SHALL open CLI options only from its own panel or rows.

## Acceptance Criteria

- Runtime, role, and model selectors are visually distinct boxed controls.
- The three selectors render on the top row side by side at a 150x44 viewport.
- Dropdown popups look and behave like dropdowns, not modal command editors.
- Runtime dropdown lists available runtimes.
- Role dropdown lists `main`, `embedding`, and `reranking`.
- Model dropdown lists available models for the selected role/runtime using existing app model data.
- Mouse hit tests use component rectangles, not rendered text matching.
- Clicking whitespace near runtime/role/model does not open CLI Options.
- Clicking CLI option rows still opens the CLI editor.
- Add Go hit-test tests for each selector, adjacent whitespace, and CLI options.
- Rendered TUI E2E covers opening each dropdown with mouse and selecting a model.
- Capture a fresh visible TUI screenshot before finishing implementation and remove temporary screenshot test files.

## Out Scope

- New model download or import flows.
- New runner command flags.
- API schema changes unless existing model state schemas must change.
