---
id: chat-runner-session-controls
title: Chat runner and session controls
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Chat Runner And Session Controls

## Grill Gate

- Decision: build after `tui-shell-taskbar-navigation`.
- Decision: launching a runner must not create extra chat session tabs when at least one chat session already exists.
- Decision: chat session new button label becomes `+`.
- Decision: chat close action moves out of the session tab row and lives next to the `Stream` setting button.
- Decision: runner display names become human-readable runtime/role names.
- Decision: default routed role runners render the role in caps.
- Decision: chat can target a specific underlying runner, not only a role.
- Decision: chat runner switching must be visible in the bottom action bar in this slice.
- Decision: right-click chat-tab runner switching is deferred to the context actions spec.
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

Make Chat and runner selection predictable: runner launch should not spam chat tabs, runner names should be readable, and a chat session should be able to choose its concrete backend runner.

## Scope

This slice owns chat session controls, runner display labels, launch-to-chat session behavior, and bottom-bar runner switching for Chat. It depends on the taskbar app shell so Chat and Runners already have inner tab areas.

## Requirements

- WHEN a runner launches and at least one chat session exists, THE SYSTEM SHALL NOT auto-create a new chat session tab.
- WHEN a runner launches and no chat session exists, THE SYSTEM MAY create the initial chat session needed for Chat usability.
- WHEN Chat renders session controls, THE SYSTEM SHALL label the new-session action as `+`.
- WHEN Chat renders session controls, THE SYSTEM SHALL NOT render `x Close` next to the session tabs.
- WHEN Chat renders settings, THE SYSTEM SHALL render the close-session action next to the `Stream` setting button.
- WHEN runner tabs or runner labels render, THE SYSTEM SHALL use labels like `liteRT main 1`, `llama main 1`, `llama emb. 1`, and `liteRT rrank 1`.
- WHEN a runner is the default routed runner for its role, THE SYSTEM SHALL capitalize the role segment in its display label, for example `llama MAIN 1`.
- WHEN Chat has multiple runnable candidates for a target role, THE SYSTEM SHALL expose a bottom-bar action to choose the concrete runner.
- WHEN a Chat session selects a concrete runner, THE SYSTEM SHALL send prompts to that runner without changing unrelated role defaults.

## Acceptance Criteria

- Runner launch no longer creates `Chat 2`, `Chat 3`, etc. when an existing session is present.
- Chat session tab row renders active sessions plus `+` only.
- Close-session control appears beside `Stream` and remains mouse-clickable.
- Existing keyboard and mouse session create/switch/close behavior still works after the visual move.
- Runner display label helper covers runtime abbreviations and role abbreviations consistently.
- Default route detection changes role casing in runner display labels without changing runner IDs.
- Chat state records selected concrete runner per session or equivalent scoped state.
- Bottom action bar exposes a Chat runner-select action when Chat is active.
- Runner selection UI lists compatible runners for the current chat target and updates the active chat session.
- Chat send path uses selected concrete runner when present, falling back to role route when not present.
- Go tests cover launch-no-extra-chat-tab, display label casing, close placement, and selected-runner prompt routing.
- Rendered TUI E2E covers `+` session creation, close beside `Stream`, runner label display, and changing Chat runner from the bottom bar.
- Capture fresh screenshot evidence and remove temporary screenshot tests before finishing.

## Out Scope

- Right-click chat-tab context menu.
- Right-click runner-tab actions.
- Thinking stream display.
- Full palette migration.
- Changing native API contracts unless required for persisted chat selected-runner state; if changed, update `API.md` and OpenAPI.
