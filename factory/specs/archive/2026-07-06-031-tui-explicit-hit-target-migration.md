---
id: tui-explicit-hit-target-migration
title: Replace remaining production rendered-text TUI hit discovery
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Replace Remaining Production Rendered-Text TUI Hit Discovery

## Grill Gate

- Decision: if a control is clickable only because its rendered label is unique
  today, it is not a real hit target. Duplicate labels, truncation, restyling,
  and wrapping can route clicks to the wrong action.
- Decision: do not rewrite the whole TUI. Migrate the remaining production
  `compatRenderedTextButtonHit` callers to explicit geometry owned by the page
  or control that renders the clicked surface.
- Decision: keep rendered-text search helpers in `_test.go` only when they make
  assertions or simulated clicks easier.
- Decision: use existing page/component seams (`DashboardPage`, `WizardPage`,
  `RunnersPage`, `RunnerPage`, chat helpers, `HitRegistry`, `buttonHit`) rather
  than adding a second component framework.

## Goal

Remove production mouse hit discovery that scans rendered text, so visible TUI
controls expose hit boxes from the same layout code that renders them.

## Scope

This slice owns the remaining production compatibility path for text-discovered
button hits.

Relevant files:

- `internal/tui/hits.go`
- `internal/tui/page_common.go`
- `internal/tui/page_wizard.go`
- `internal/tui/page_runners.go`
- `internal/tui/page_runner.go`
- `internal/tui/page_chat.go`
- `internal/tui/chat_model.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

Current production callers to retire or migrate:

- `buttonHitRegistry()` chat session, chat settings, runner selector, send,
  cancel, close, and dropdown-option discovery.
- `WizardPage.buildHits()` modal, selector, command preview, pagination, and
  option-row discovery where it still calls `compatRenderedTextButtonHit`.
- `runnerTabHits()` and `RunnerPage.buildHits()` calls to
  `compatRenderedTextButtonHit`.
- The production `plainLineButtonHit` / `compatRenderedTextButtonHit` shim once
  all callers are gone.

## Requirements

- WHEN a TUI page renders a clickable control, THE SYSTEM SHALL expose the
  matching hit target from that page or control's layout data.
- WHEN production TUI code handles mouse clicks, THE SYSTEM SHALL NOT search
  rendered text to infer the clicked control.
- WHEN labels repeat or are visually restyled, THE SYSTEM SHALL route clicks by
  explicit row/column bounds and action metadata, not by the first matching
  label string.
- WHEN tests need to click visible text, THE SYSTEM MAY keep rendered-text test
  helpers in `_test.go` files only.
- WHEN the migration changes visible or input behavior, THE SYSTEM SHALL prove
  the behavior with Go tests and rendered Bun TUI E2E.

## Acceptance Criteria

- Production files under `internal/tui/` no longer call
  `compatRenderedTextButtonHit` or `plainLineButtonHit`.
- `plainLineButtonHit` and `compatRenderedTextButtonHit` are deleted from
  production code, or moved to `_test.go` if still useful for tests.
- A guard test fails if production TUI files reintroduce rendered-text hit
  discovery for mouse controls.
- Chat session tabs, close-session X controls, settings cog/dropdowns,
  Thinking toggle, runner selector, send/cancel, and close controls remain
  mouse-clickable and keyboard-accessible.
- Wizard selectors, option rows, modal Save/Reset/X/sample controls, command
  preview, Prev/Next, and START remain mouse-clickable and keyboard-accessible.
- Runner tabs and runner control buttons remain mouse-clickable and
  keyboard-accessible.
- Duplicate visible labels do not cause clicks to dispatch to the wrong action.
- `buttonHitRegistry()` is either removed or reduced to an aggregator of
  explicit hit targets and overlay hits; it must not scan `Model.View().Content`
  for control labels.
- Rendered TUI E2E covers at least one migrated chat click, one migrated wizard
  click, and one migrated runner click.
- Fresh screenshots are captured for Chat, Wizard, Runners, and Dashboard after
  migration and reported in the implementation response; do not commit
  screenshot artifacts.
- Verification commands in the frontmatter pass.

## Out Of Scope

- Auth, rate limiting, CI, or API changes.
- Visual redesign, palette changes, copy changes, or new controls.
- Moving the TUI into new packages.
- Replacing Bubble Tea, Lip Gloss, or the existing page/submodel seams.
- Benchmark work unless a concrete regression appears during implementation.
