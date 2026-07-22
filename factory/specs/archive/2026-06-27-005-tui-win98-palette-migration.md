---
id: tui-win98-palette-migration
title: TUI Windows 98 palette migration
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Windows 98 Palette Migration

## Grill Gate

- Decision: build after shell taskbar navigation lands.
- Decision: the shell should remind users of Windows 98: teal workspace, grey bars, raised and pressed controls.
- Decision: this spec migrates the broader app styling after behavior specs avoid mixing visual churn with state changes.
- Decision: keep accessibility basics: selected states and disabled states must remain visually distinct.
- Open question: none.

## Execution Protocol

- The supervisor MUST stage and execute this spec through Loop Factory.
- The supervisor MUST delegate implementation to a scoped implementer subagent.
- The implementer subagent prompt MUST require using `caveman` and `ponytail` skills.
- The supervisor MUST delegate review/validation to an independent reviewer-validator subagent after implementation.
- The reviewer-validator subagent prompt MUST require using `caveman` and `ponytail` skills.
- The supervisor owns scope control, verification commands, git staging/commit/push decisions, and final reporting.
- Subagents MUST NOT widen scope beyond this spec or edit unrelated files.

## Goal

Migrate the TUI visual baseline to a restrained Windows 98 inspired palette while preserving readability, viewport bounds, and existing behavior.

## Scope

This slice owns colors, borders, and control styling across TUI views after the shell architecture exists. It should not change navigation semantics, API behavior, runner state, or chat streaming logic.

## Requirements

- WHEN the TUI renders shell chrome, THE SYSTEM SHALL use teal workspace and grey taskbar/menu bars.
- WHEN a button, tab, dropdown, or taskbar app is clickable, THE SYSTEM SHALL render it with raised/pressed/disabled styling as appropriate.
- WHEN a panel renders, THE SYSTEM SHALL use Win98-compatible grey or muted surfaces instead of the current mixed neon palette unless a status color is needed.
- WHEN status colors render, THE SYSTEM SHALL keep errors, warnings, active, and idle states distinguishable.
- WHEN selected state renders, THE SYSTEM SHALL be visible without relying only on hue.
- WHEN the terminal is narrow, THE SYSTEM SHALL preserve text clipping and viewport bounds.

## Acceptance Criteria

- Centralize default palette values enough to avoid one-off color drift, without introducing a large theme engine.
- Update shell, taskbar, inner tabs, panels, popovers, transcript box, input box, option modal, and dropdown styling to the Windows 98 baseline.
- Keep semantic status colors for running/active/error but adapt them to the new palette.
- Ensure all clickable controls remain visibly styled.
- Existing rendered text assertions continue to work after ANSI stripping.
- Add or update focused Go tests for selected/disabled/clickable rendering where helpers exist.
- Rendered TUI E2E passes without weakening behavior assertions.
- Capture screenshots for Dashboard, Launch, Runners, and Chats at normal size and remove temporary screenshot tests before finishing.

## Out Scope

- New navigation behavior.
- Context action popovers beyond styling them if already implemented.
- Chat thinking feature.
- API changes.
