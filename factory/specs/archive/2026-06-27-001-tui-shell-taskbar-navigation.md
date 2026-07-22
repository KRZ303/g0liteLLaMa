---
id: tui-shell-taskbar-navigation
title: TUI shell taskbar navigation
status: active
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# TUI Shell Taskbar Navigation

## Grill Gate

- Decision: implement a real `activeApp` navigation model, but keep existing `activeTab` helpers as an internal compatibility adapter during this slice.
- Decision: bottom taskbar apps are `G0!`, `Dash`, `Launch`, `Setup`, `Runners`, `Chats`.
- Decision: mouse must work for every taskbar app and every inner tab introduced by this slice.
- Decision: keyboard app shortcuts remain `1 Dash`, `2 Launch`, `3 Setup`, `4 Runners`, `5 Chats`.
- Decision: remove global top tabs from default shell rendering.
- Decision: move notices into the top status bar after `Viewport: WxH`, truncated to fit.
- Decision: Runners app opens an overview by default and shows all known runners as inner tabs.
- Decision: Runners overview includes three role-default dropdowns for `main`, `embedding`, and `rerank`.
- Decision: shell chrome gets Windows 98 style first; full app palette migration is a later spec.
- Decision: right-click taskbar/app menus are deferred.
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

Replace the global top-tab shell with a Windows 98 style bottom taskbar and explicit app navigation while preserving existing TUI behavior through a compatibility adapter.

## Scope

This slice owns TUI shell navigation, header notice placement, taskbar rendering/click handling, and first-pass Runners/Chats app containers. It must not implement right-click menus, thinking streams, or full palette restyling.

## Requirements

- WHEN the TUI renders any app, THE SYSTEM SHALL show the bottom taskbar with `G0!`, `Dash`, `Launch`, `Setup`, `Runners`, and `Chats`.
- WHEN the TUI renders default shell chrome, THE SYSTEM SHALL NOT render the old global top tab row.
- WHEN the user clicks a taskbar app, THE SYSTEM SHALL switch `activeApp` to that app.
- WHEN the user presses `1`, `2`, `3`, `4`, or `5`, THE SYSTEM SHALL switch to Dash, Launch, Setup, Runners, or Chats respectively.
- WHEN `G0!` is clicked, THE SYSTEM SHALL open the existing menu behavior.
- WHEN a notice exists, THE SYSTEM SHALL render compact notice text in the top status bar after `Viewport: WxH`, truncating it before it breaks layout.
- WHEN a runner action creates or updates a notice, THE SYSTEM SHALL NOT render a separate green notice row.
- WHEN Runners is active, THE SYSTEM SHALL render an overview by default and runner inner tabs for all known runners.
- WHEN Runners overview renders, THE SYSTEM SHALL include `main`, `embedding`, and `rerank` role-default selectors using existing route update behavior.
- WHEN Chats is active, THE SYSTEM SHALL render chat sessions as inner tabs inside Chats content.

## Acceptance Criteria

- Add `activeApp` state and route app navigation through it while keeping old `activeTab` compatibility where needed.
- Remove visible global top tabs from normal TUI rendering.
- Bottom taskbar app buttons are styled like Windows 98 taskbar buttons and show selected state.
- Mouse clicks work for each taskbar app and inner runner/chat tab.
- Number shortcuts select apps without depending on old global tab indexes.
- Header includes existing status plus compact notice text; no separate notice row appears after runner creation.
- Runners app overview shows all known runners and does not auto-focus a single runner by default.
- Runners overview role-default selectors can update main, embedding, and rerank routes.
- Chats app owns the chat-session tab row; no chat session tabs appear globally.
- Rendered TUI E2E covers taskbar mouse navigation, number-key app navigation, notice-in-header behavior, Runners overview role selector visibility, and Chats inner session tabs.
- Capture fresh screenshot evidence of the new shell and remove temporary screenshot tests before finishing.

## Out Scope

- Right-click context menus.
- Chat runner switching.
- Thinking stream display.
- Full app-wide Windows 98 palette migration.
- API changes unless existing route update actions require documentation correction.
