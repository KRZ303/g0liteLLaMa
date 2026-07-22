---
id: chat-runner-selection-persistence
title: Chat runner selection survives restart or becomes global
status: archived
agent: codex
verification:
  - go test ./internal/tui/store/sqlite -run TestReplayChatSessionRunnerIDFromEvents -count=1
  - go test ./...
  - bun run e2e:tui
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Chat Runner Selection Survives Restart Or Becomes Global

## Grill Gate

- Decision: treat this as `P3-6` from the verified TUI/store review.
- Decision: choose the smaller consistent behavior: persist per-chat runner
  selection or remove the per-chat map and make selection explicitly global.
- Assumption: current in-memory-only `chatRunnerIDs` behavior is accidental.

## Goal

Eliminate restart-only loss of chat runner selection.

## Scope

This slice owns chat session runner selection in the TUI model/store and any
visible UI text/state that exposes the selected runner.

Relevant files:

- `internal/tui/model.go`
- `internal/tui/store/*`
- `internal/tui/page_components.go`
- `e2e/*`

## Acceptance Criteria

- The implementation has one consistent source of truth for selected chat
  runner: either persisted per-session state or documented global selection.
- Restart/replay does not silently reset a visible per-chat runner choice.
- Store actions and reducers cover the chosen behavior with tests.
- If visible TUI behavior changes, rendered TUI E2E is updated and passes.
- No duplicate state remains where UI and persisted store can disagree.

## Out Of Scope

- Multi-runner chat routing redesign.
- New chat session UI layout.
- New model catalog features.
