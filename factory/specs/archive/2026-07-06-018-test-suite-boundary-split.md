---
id: test-suite-boundary-split
title: Split oversized server and TUI tests by behavior
status: archived
agent: codex
verification:
  - go test ./internal/server ./internal/tui/... -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Split Oversized Server And TUI Tests By Behavior

## Grill Gate

- Decision: full hotspot pass includes test hotspots, not only production
  files.
- Decision: risk-first means split tests only after behavior contracts are
  locked by earlier specs.
- Assumption: same-package test file moves are enough; no new test framework.

## Goal

Make review of future architecture work cheaper by splitting oversized server
and TUI test files into behavior-focused files without changing assertions.

## Scope

This slice owns test file organization after the production boundaries are in
place.

Relevant files:

- `internal/server/server_test.go`
- `internal/server/server_websocket_test.go`
- `internal/server/native_contract_test.go`
- new `internal/server/*_test.go` files as needed
- `internal/tui/model_test.go`
- new `internal/tui/*_test.go` files as needed
- `e2e/*tui*`

## Acceptance Criteria

- Move native route contract tests into a focused server test file.
- Move WebSocket tunnel tests into a focused server test file if they still live
  in broad server tests.
- Move multimodal limit/error tests into a focused server test file.
- Move chat TUI behavior tests out of broad model tests into chat-focused test
  files.
- Keep test helper names local when possible; do not add a new test harness.
- No assertion is weakened or deleted unless it tests behavior intentionally
  removed by a prior clean-break spec.
- Rendered TUI E2E still passes after TUI test organization changes.

## Out Of Scope

- Adding snapshot testing.
- Rewriting E2E harnesses.
- Refactoring production code.
