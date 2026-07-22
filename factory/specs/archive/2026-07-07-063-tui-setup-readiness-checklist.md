---
id: tui-setup-readiness-checklist
title: TUI Setup readiness checklist
status: archived
agent: codex
verification:
  - go test ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Setup Readiness Checklist

## Review Source

The review recommends simplifying Setup into a readiness checklist after task
projection exists, while keeping the current runtime, model, probe, source, and
maintenance operations.

## Grill Gate

- Decision: Setup becomes checklist/readiness oriented, not a new installer
  backend.
- Decision: no Launch changes in this slice.
- Decision: use existing task projection and setup actions from earlier specs.

## Goal

Make Setup's first screen show whether the local workbench is ready, and keep
all existing setup actions reachable.

## Scope

Relevant files:

- `internal/tui/page_setup.go`
- `internal/tui/input.go`
- `internal/tui/hits.go`
- `internal/tui/model.go`
- `internal/tui/*_test.go`
- `tests/tui/g0litellama.tui.spec.ts`

## Requirements

- WHEN Setup renders at `80x24`, THE SYSTEM SHALL prioritize a readiness
  checklist for hardware detection, runtime selection/install, required model
  presence, backend probe state, and maintenance warnings.
- WHEN runtime install/select/delete, model download/delete, backend probe,
  source selection, or maintenance actions are available, THE SYSTEM SHALL keep
  them reachable from Setup.
- WHEN a checklist item has running, failed, or cancelled task state, THE SYSTEM
  SHALL show that state inline using the task projection.
- WHEN a checklist item is already satisfied, THE SYSTEM SHALL avoid presenting
  duplicate primary actions for that item.

## Acceptance Criteria

- Setup first screen reads as a readiness checklist at `80x24` without hiding
  the footer.
- Setup still exposes runtime install/select/delete, model download/delete,
  backend probe, source selection, and maintenance actions.
- Go tests cover at least one ready, one missing, one running, and one failed
  checklist item.
- Mouse and keyboard access remain covered for the existing Setup actions.
- Bun rendered E2E covers the Setup checklist.
- Fresh Setup screenshot evidence is captured and not committed.

## Out Of Scope

- Command palette.
- Launch default-path redesign.
- New server capabilities or routes.
- Broad visual restyling.
