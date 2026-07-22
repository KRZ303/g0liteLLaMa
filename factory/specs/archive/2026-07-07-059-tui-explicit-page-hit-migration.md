---
id: tui-explicit-page-hit-migration
title: TUI explicit page hit target migration
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Explicit Page Hit Target Migration

## Review Source

The previous explicit-hit cleanup removed older compatibility shims, but current
production code still discovers page hit targets with `lineNumberContainingText`,
`lastLineNumberContainingText`, `renderedPlainRow`, `renderedButtonGroupRow`,
and calls that pass `m.viewContent()` into page hit builders. This preserves the
same class of mouse bugs under different helper names.

This slice intentionally runs after the five-workspace and Runners table/detail
specs so it does not migrate the soon-to-be-deleted per-runner tab UI.

## Grill Gate

- Decision: migrate existing page/component seams instead of replacing Bubble
  Tea or Lip Gloss.
- Decision: keep rendered-text helpers in tests only when they support test
  clicks or assertions.
- Decision: use the frame/hit foundation from the previous specs and migrate
  pages one by one inside this slice only if the diff remains reviewable; split
  the active spec if it becomes too large.
- Decision: do not migrate top-level `RunnerPage` hit targets if the prior
  Runners spec deleted that page or reduced it to a compatibility shim.

## Goal

Remove production page hit discovery that scans rendered strings.

## Scope

Relevant files:

- `internal/tui/hits.go`
- `internal/tui/page_dashboard.go`
- `internal/tui/page_runners.go`
- `internal/tui/page_chat.go`
- `internal/tui/page_wizard.go`
- `internal/tui/page_setup.go`
- `internal/tui/render.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

`internal/tui/page_runner.go` is in scope only if it remains as a compatibility
shim after the Runners table/detail spec.

## Requirements

- WHEN Dashboard route controls are rendered, THE SYSTEM SHALL expose hit
  targets from known row/column layout data rather than searching the rendered
  route label.
- WHEN Runners controls are rendered, THE SYSTEM SHALL expose hit targets from
  table/detail/log layout metadata rather than searching `Terminal / Logs` or
  runner labels.
- WHEN Chat session controls, runner selector, settings, send, cancel, and close
  controls are rendered, THE SYSTEM SHALL expose explicit hit targets.
- WHEN Launch wizard selectors, dropdowns, modal controls, samples, command
  preview, option paging, and START are rendered, THE SYSTEM SHALL expose
  explicit hit targets.
- WHEN Setup action buttons and confirmations are rendered, THE SYSTEM SHALL
  expose explicit hit targets.
- WHEN production TUI code handles mouse clicks, THE SYSTEM SHALL NOT call
  rendered-text search helpers to infer the clicked control.

## Acceptance Criteria

- Production files under `internal/tui/` no longer call
  `lineNumberContainingText`, `lastLineNumberContainingText`,
  `renderedPlainRow`, or `renderedButtonGroupRow` for hit target discovery.
- Those rendered-text helpers are deleted from production, moved to `_test.go`,
  or retained only for non-hit rendering assertions with a guard test that
  prevents production mouse use.
- `buttonHitRegistry()` does not call `m.viewContent()` to discover page hits.
- Existing mouse interactions for Dashboard route selection, Chat controls,
  Launch wizard controls, Setup controls, and Runners controls remain covered by
  Go tests and Bun rendered E2E.
- Duplicate visible labels route by explicit action metadata and bounds.
- Fresh screenshots are captured for Dashboard, Chat, Launch, Setup, and
  Runners after the migration and are not committed.

## Out Of Scope

- Navigation redesign.
- Removing per-runner tabs.
- Command palette.
- Public API or OpenAPI changes.
