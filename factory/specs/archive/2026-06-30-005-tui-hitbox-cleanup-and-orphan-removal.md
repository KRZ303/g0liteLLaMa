---
id: tui-hitbox-cleanup-and-orphan-removal
title: TUI hitbox cleanup and orphan renderer removal
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Hitbox Cleanup And Orphan Renderer Removal

## Goal

Finish the component rewrite by deleting stale text-search hitbox plumbing and
unrouted page renderers after all routed pages own their controls.

## Grill Gate

- Decision: if `modelsView`, `logsView`, or `settingsView` remain unrouted, they
  are removed instead of kept as dead UI.
- Decision: production clickable controls must use explicit component hit
  rectangles.
- Decision: test helpers may search rendered text for assertions and simulated
  clicks; production code may not use rendered text to discover controls.

## Requirements

- WHEN all routed pages are component-owned, THE SYSTEM SHALL remove
  `buttonHitRegistry()` or reduce it to a small compatibility-free aggregator
  of component hit targets.
- WHEN production TUI code handles mouse clicks, THE SYSTEM SHALL not call
  rendered-text hit discovery for controls.
- WHEN orphan renderers are not routed from `tabs()` or `activeContentView()`,
  THE SYSTEM SHALL delete them with their stale input paths and tests.
- WHEN a control needs a hitbox, THE SYSTEM SHALL get it from the component that
  rendered the control.
- WHEN tests need to click visible text, THE SYSTEM MAY keep rendered text
  helpers in test files only.
- WHEN the cleanup removes code, THE SYSTEM SHALL preserve all current routed
  workflows and tests.

## Acceptance Criteria

- Delete or retire production helpers: `renderedTextHit`,
  `renderedTextHitOnRow`, `renderedTextHitInRect`, `renderedPointHitsText`,
  `renderedTokenHit`, `renderedTokenHitOnRow`, and direct production callers.
- Delete unreachable `modelsView`, `logsView`, `settingsView`,
  `runtimeEditorView`, and their stale update branches unless user explicitly
  asked to restore them before this slice starts.
- Add a Go guard test or static check that fails if production TUI files add new
  rendered-text hit discovery for mouse controls.
- Keep test-only rendered text helpers in `_test.go` files if useful.
- `internal/tui/model.go` shrinks materially and page/component files hold the
  relevant code.
- `go test ./...` and `bun run e2e:tui` pass.
- Capture final screenshots of Chat, Wizard, Runners, and Dashboard after
  cleanup.

## Out Scope

- New features.
- Store schema rewrites.
- Visual redesign beyond preserving componentized controls.
