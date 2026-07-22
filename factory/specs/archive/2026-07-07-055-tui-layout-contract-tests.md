---
id: tui-layout-contract-tests
title: TUI workspace layout contract tests
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Workspace Layout Contract Tests

## Review Source

The stabilization review calls out recurring rendering regressions and asks for
a formal width/height contract across the primary workspaces. The repo already
has line-width and rendered TUI tests, but the contract is not centralized
across the intended five workspace sizes.

## Grill Gate

- Decision: add tests before broad layout rewrites so later specs can refactor
  with a stable safety net.
- Decision: assert generic invariants instead of fragile full-screen golden
  snapshots.
- Decision: keep screenshots as implementation evidence for visible changes,
  not committed fixtures.

## Goal

Define a reusable TUI layout contract for the five primary workspaces and common
terminal sizes.

## Scope

Relevant files:

- `internal/tui/model_test.go`
- `internal/tui/page_components_test.go`
- `internal/tui/render.go`
- `internal/tui/shell.go`
- `tests/tui/g0litellama.tui.spec.ts`
- `skills/tui-model-screenshot/SKILL.md`

## Requirements

- WHEN any primary workspace is rendered at `60x20`, `80x24`, `100x30`,
  `140x40`, or `220x40`, THE SYSTEM SHALL keep every ANSI-rendered line within
  the terminal width.
- WHEN managed screen rendering is enabled, THE SYSTEM SHALL keep rendered
  content within the terminal height and keep the footer visible.
- WHEN a workspace has a selected or focused control, THE SYSTEM SHALL keep the
  selected or focused region visible.
- WHEN mouse hit targets are generated for a rendered workspace, THE SYSTEM
  SHALL keep each hit target inside the viewport bounds.
- WHEN ANSI styling is used, THE SYSTEM SHALL not leak unterminated escape
  sequences into subsequent lines.

## Acceptance Criteria

- Add a table-driven Go test that renders Dashboard, Chat, Runners, Launch, and
  Setup at `60x20`, `80x24`, `100x30`, `140x40`, and `220x40`.
- The test asserts maximum line width, managed-screen height, visible footer,
  and no hit target outside the viewport.
- The test defines footer visibility as one visible bottom action bar row within
  the final two terminal rows.
- The test validates ANSI balance/reset behavior per rendered line, or uses a
  helper that proves each line can be measured independently without style
  bleed.
- The test uses existing fake runner/catalog/runtime helpers where possible and
  avoids new dependencies.
- Narrow-terminal failures print the offending workspace, size, line number,
  and stripped line content.
- Rendered Bun TUI E2E remains passing.
- Any visible layout adjustment made to satisfy the contract includes fresh
  screenshot evidence in the implementation response and no committed
  screenshot artifacts.

## Out Of Scope

- Pixel-perfect golden screen snapshots.
- Major workspace redesign.
- Removing rendered-text hit discovery; later specs own that migration.
