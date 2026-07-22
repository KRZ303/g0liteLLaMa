---
id: tui-component-primitives-shell
title: TUI component primitives and shell registry
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Component Primitives And Shell Registry

## Goal

Create the real reusable component foundation and migrate the shell action
surfaces first: bottom action bar, global menu, palette menu, and shared button
rendering. This slice must remove the broadest class of fake button and
misaligned hitbox bugs without changing page workflows.

## Grill Gate

- Decision: keep Bubble Tea and existing controllers.
- Decision: no new dependency.
- Decision: component hitboxes are explicit rectangles.
- Decision: root `Model` still dispatches commands during migration.

## Requirements

- WHEN a clickable control renders, THE SYSTEM SHALL render it through a shared
  `Button` or `ButtonGroup` component.
- WHEN a button renders, THE SYSTEM SHALL expose a matching `HitTarget` rectangle
  from the same component that rendered it.
- WHEN a button is disabled, selected, pressed, or focused, THE SYSTEM SHALL use
  one shared visual state model.
- WHEN the footer action bar renders, THE SYSTEM SHALL use `ButtonGroup` and
  keep hit targets aligned with visible button cells.
- WHEN the global menu or palette menu renders, THE SYSTEM SHALL use `Popover`
  and explicit hit targets, not text search.
- WHEN the viewport changes, THE SYSTEM SHALL recompute shell and footer layout
  before rendering.
- WHEN terminal width is tight, THE SYSTEM SHALL hide or truncate lower-priority
  footer actions without overlap.

## Acceptance Criteria

- Add component primitives for `Button`, `ButtonGroup`, and shell-level hit
  aggregation.
- Existing `renderActionButton` callers either use the new component path or
  are clearly marked as temporary bridges for later page specs.
- Footer actions keep existing commands: `G0!`, app selection, tab next/prev,
  quit, chat actions, runner actions.
- Global menu and palette menu are mouse-clickable through component-owned
  hitboxes.
- `buttonHitRegistry()` no longer owns footer/global menu hitboxes.
- Add Go tests for button width, selected/pressed/disabled states, footer
  hitbox alignment, narrow width clipping, and global menu action hits.
- Rendered TUI E2E still passes startup, tab switching, global menu, and footer
  click tests.
- Capture fresh screenshots of dashboard footer and global menu.

## Out Scope

- Page-specific rewrites.
- Chat composer or Wizard option migration beyond shell bridge compatibility.
- API or store schema changes.
