---
id: tui-popover-overlay-render-cleanup
title: TUI popover and overlay rendering cleanup
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Popover And Overlay Rendering Cleanup

## Goal

Remove ugly dark orphan blocks/glitches around G0! menus, popovers, and CLI argument editors while preserving Win98-style borders and readable content.

## Evidence

- User screenshot shows dark blocks behind or beside CLI option editor and G0! global menu.
- User reports G0! popover or CLI arguments have ugly black glitches.

## Grill Gate

- Question: Are aligned shadows allowed?
  Recommended answer: no dark orphan blocks; keep only deliberate borders/backgrounds that stay inside the popover geometry.
- Question: Should this change the palette?
  Recommended answer: no, fix overlay composition and clipping before changing colors.
- Question: Should all overlays share the same rendering primitive?
  Recommended answer: yes if existing `Popover`/overlay helpers can cover it with less code; do not add a new overlay framework.

## Requirements

- WHEN the G0! global menu opens, THE SYSTEM SHALL render a coherent bounded menu without dark blocks outside its intended rect.
- WHEN a wizard CLI option editor opens, THE SYSTEM SHALL render a coherent bounded editor without dark blocks outside its intended rect.
- WHEN a command preview/CLI argument editor opens, THE SYSTEM SHALL not leak background color beyond its panel or overlay rect.
- WHEN overlays are near the viewport edge, THE SYSTEM SHALL clamp or place them without truncating borders into orphan blocks.
- WHEN overlays close, THE SYSTEM SHALL leave the underlying screen fully repainted.
- WHEN multiple overlay-capable states exist, THE SYSTEM SHALL preserve click isolation so clicks inside overlay do not activate underlying controls.

## Acceptance Criteria

- Add Go render tests that strip/inspect screen rows around G0! menu and CLI option editor for bounded overlay width.
- Add Go tests for overlay clamping at 150x44 and narrower widths.
- Add rendered TUI E2E screenshots/tests for G0! menu, wizard CLI option editor, and command editor.
- Existing palette tests and popover tests still pass.
- Fresh screenshots show no black orphan blocks around menus/editors.

## Out Scope

- Full theme redesign.
- Replacing Bubble Tea/lipgloss.
- New menu items or settings.
