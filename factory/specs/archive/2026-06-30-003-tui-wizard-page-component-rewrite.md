---
id: tui-wizard-page-component-rewrite
title: Launch Wizard page component rewrite
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Launch Wizard Page Component Rewrite

## Goal

Move Launch Wizard into `WizardPage` with reusable selectors, button groups,
model lists, CLI option rows, command preview, dropdowns, context menus, and
edit modals. Wizard controls must stop depending on rendered-text hit recovery.

## Grill Gate

- Decision: current wizard workflow and command generation semantics stay.
- Decision: CLI options remain paginated.
- Decision: right-click context menus remain.
- Decision: option editor and command editor use shared popover/text-area
  primitives.

## Requirements

- WHEN Wizard renders runtime, role, and model selectors, THE SYSTEM SHALL use
  reusable select/button components with explicit hit targets.
- WHEN backend choices render, THE SYSTEM SHALL use `ButtonGroup` and support
  selected state, disabled/hidden unavailable backends, and mouse clicks.
- WHEN local model list renders, THE SYSTEM SHALL use a bounded `SelectList`
  layout with selected row state.
- WHEN CLI option rows render, THE SYSTEM SHALL render option name as a button
  and the row as a click target owned by `WizardPage`.
- WHEN CLI option pagination renders, THE SYSTEM SHALL render Prev and Next
  through shared buttons with owned hit targets.
- WHEN command preview is clicked or edited, THE SYSTEM SHALL open the command
  editor through a bounded editor component.
- WHEN option modal opens, THE SYSTEM SHALL use shared `Popover`,
  `TextAreaField`, sample buttons, Save, Reset, and close button hit targets.
- WHEN right-click opens a wizard option context menu, THE SYSTEM SHALL use the
  shared `Popover` and component-owned menu item hit targets.
- WHEN Wizard layout changes size, THE SYSTEM SHALL recompute selector,
  dropdown, option row, and modal geometry before rendering.

## Acceptance Criteria

- Add `WizardPage` and child components for selectors, option table, command
  preview, dropdowns, modals, and context menu.
- Remove wizard selector, dropdown, option row, modal, and context menu hitbox
  entries from `buttonHitRegistry()` or leave only a short-lived bridge with a
  follow-up cleanup item in the same spec.
- Existing keyboard shortcuts still work: runtime toggle, role keys, model
  cycling, command edit, option modal, Enter start.
- Existing mouse behavior still works: selector dropdowns, model selection,
  option modal, sample value, Save, Reset, Prev, Next, Start, right-click menu.
- Existing command preview generation remains unchanged.
- Add Go tests for selector layout, dropdown hit targets, backend buttons,
  option row hits, pagination hits, option modal hits, context menu hits, and
  narrow/wide layout.
- Rendered TUI E2E covers dropdown selection, option modal edit, pagination,
  command editor, and right-click context menu.
- Capture fresh screenshots for Wizard default page, option modal, and context
  menu.

## Out Scope

- Changing CLI option catalog values.
- Changing runner creation API semantics.
- Runtime installation or model download behavior.
