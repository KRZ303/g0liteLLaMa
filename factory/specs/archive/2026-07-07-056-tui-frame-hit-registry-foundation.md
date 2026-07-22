---
id: tui-frame-hit-registry-foundation
title: TUI frame and hit registry foundation
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Frame And Hit Registry Foundation

## Review Source

The review identifies production hit testing that re-renders or scans rendered
strings as the main source of mouse bugs. The repo already has `Component`,
`HitRegistry`, `ButtonGroup`, `ButtonPlacement`, `buttonHit`, and
`shapes.Rect`; this slice should make those primitives the shared frame source
without rewriting every page at once.

## Grill Gate

- Decision: extend the existing same-package primitives rather than adding a
  second component framework or new package tree.
- Decision: first convert root shell surfaces that already have explicit
  placement data, then let later specs migrate pages.
- Decision: visible behavior should remain unchanged except for fixing hit
  bounds that are currently wrong.

## Goal

Introduce one explicit frame/hit source that root render and mouse routing can
reuse, starting with the shell/footer and overlay aggregation.

## Scope

Relevant files:

- `internal/tui/component.go`
- `internal/tui/hits.go`
- `internal/tui/render.go`
- `internal/tui/shell.go`
- `internal/tui/popover.go`
- `internal/tui/shapes/rect.go`
- `internal/tui/*_test.go`

## Requirements

- WHEN the root TUI renders shell controls, THE SYSTEM SHALL retain explicit
  hit metadata from the same placement code that rendered those controls.
- WHEN mouse routing checks the footer, global menu, palette menu, or overlay
  shell controls, THE SYSTEM SHALL use frame/hit metadata rather than scanning
  `Model.View().Content`.
- WHEN a view is recomputed, THE SYSTEM SHALL avoid extra render passes solely
  to discover shell hit targets.
- WHEN a future page provides explicit hit targets, THE SYSTEM SHALL be able to
  merge those targets with shell and overlay hits.
- WHEN old page hit paths still exist, THE SYSTEM SHALL keep them isolated so
  later migration can delete them without changing shell behavior.

## Acceptance Criteria

- Add or extend a `Frame`/frame-like struct that carries content, width, height,
  and hit targets, using existing `buttonHit` or a mechanically compatible
  adapter.
- Shell/footer/global-menu hit generation comes from stored render placement
  data or equivalent layout metadata, not rendered text search.
- `buttonHitRegistry()` must not call `m.viewContent()` for shell/footer,
  global-menu, or palette hits.
- Mouse routing consumes frame/hit metadata produced by the same render/layout
  pass for shell/footer/global-menu/palette surfaces.
- Tests cover footer app switching, footer action clicks, global menu clicks,
  and palette menu clicks through the new frame/hit path.
- Existing Dashboard, Chat, Launch, Setup, and Runners keyboard and mouse E2E
  scenarios remain passing.
- No public HTTP, WebSocket, store, or OpenAPI changes.

## Out Of Scope

- Migrating every page hit target.
- Removing `lineNumberContainingText` from production.
- Visual redesign.
- Moving TUI code into new packages.
