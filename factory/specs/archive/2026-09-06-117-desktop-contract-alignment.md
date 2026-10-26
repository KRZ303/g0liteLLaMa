---
id: desktop-contract-alignment
title: Align Chat choices and desktop support contracts
status: accepted
agent: codex
work-unit: WU-15
depends-on:
  - request-correctness
verification:
  - scripts/validate.sh
  - bun run e2e:tui
  - bun run web:check
  - bun run web:test
  - bun run web:build
  - bun run web:e2e
  - bun run desktop:check
  - cargo test --manifest-path desktop/src-tauri/Cargo.toml
  - git diff --check
---
# Desktop Contract Alignment

## Goal And Dependencies

Complete WU-15 after WU-14 is independently accepted and archived.
Follow `docs/roadmap.md`, `AGENTS.md`, and `docs/tauri-mcp-debugging.md`.
Live Tauri MCP must be callable before visible UI implementation starts.

## Scope

Chat target choices and legacy session recovery across desktop and TUI.
Native window defaults/bounds, Full-HD verification, documentation, and affected screenshots.
Inspect current source; the September 6 baseline offers non-main Chat roles but disables desktop Send for those roles.
Its Tauri window defaults to 1280x820 and permits 760x560 despite the Full-HD support rule.

## Requirements

- WHEN a user selects a Chat generation target, THE SYSTEM SHALL offer compatible main runners only.
- WHEN a legacy session targets another role, THE SYSTEM SHALL preserve its history and provide explicit main-runner reselection.
- THE SYSTEM SHALL NOT silently reassign a legacy session or delete its saved data.
- THE SYSTEM SHALL keep embedding and reranking workflows in their existing dedicated tools.
- THE SYSTEM SHALL preserve keyboard and mouse access in both supported interfaces.
- THE SYSTEM SHALL align native window behavior and support claims with the approved FHD-equivalent landscape display requirement.
- WHEN native evidence is captured, THE SYSTEM SHALL record display size, logical viewport, chrome, and device scale.
- THE SYSTEM SHALL NOT introduce mobile, portrait, tablet, or narrower acceptance work.
- WHEN visible behavior changes, THE SYSTEM SHALL refresh every affected canonical screenshot through live Tauri MCP.

## Design Decisions

Keep the existing Chat transport and runner compatibility rules.
Prefer removing unsupported options over implementing new inference workflows.
Do not equate physical panel resolution with content size without accounting for native chrome and scaling.
The user corrected the interpretation on September 26: Full HD means an FHD-equivalent display.
The current Retina MacBook qualifies at 1512x982 logical pixels, 3024x1964 physical pixels, and 2x scale.
Use its native logical work area and account for OS chrome and reserved areas.
Resolve window bounds through live Full-HD evidence before finalizing configuration.
If native constraints require changing the established support rule, obtain a product decision before that change.
Keep the Qwen production embedding default established by the catalog and corrected agent instructions.

## Acceptance Criteria

- New and existing main Chat sessions remain usable in desktop and TUI.
- Legacy non-main sessions retain history and expose a clear, usable recovery action.
- No advertised Chat target produces an unavoidable disabled-Send state.
- Native startup and resizing satisfy the recorded Full-HD interpretation without inaccessible primary controls.
- Browser tests reflect the supported scope; historical narrow receipts remain dated historical evidence.
- Affected screenshots and `g0litellama_ui_analysis_report.md` accurately describe the result.
- Visible TUI changes include a rendered screenshot and pass the rendered TUI suite.
- Required checks and independent review pass; temporary application processes are closed.

## Out Of Scope

TUI retirement, new embedding/reranking Chat tools, visual redesign, runtime changes, publication, and WU-13.

# Grill Gate

The user approved main-only Chat generation and preserving the Full-HD direction in the September 6 roadmap.
Native chrome and scaling must be evidenced, not guessed from numeric window bounds.
Stop if live Tauri verification is unavailable; browser fixtures cannot substitute for it.
When later execution is explicitly authorized, reuse that scope; ask only for missing authority.

## September 26 Execution Receipt

WU-14 was accepted and committed as `c9202c56b3506de37e3c6b4416ac1fbe0cebb6f6` before this unit started.
Implementation and verification used the same `main` checkout.
No push occurred.

### Implementation

- Desktop and TUI Chat offer managed main runners with Chat capability.
- Legacy roles retain saved history and draft until explicit main-runner selection.
- TUI selection narrowly patches the target and preserves concurrent server messages and locally edited draft text.
- The compact TUI picker handles keyboard selection without sending the draft.
- Desktop Chat accepts the healthy and degraded states accepted by the production resolver.
- Current browser checks use landscape displays, including the measured Retina content sizes at DPR 2.
- Native startup maximizes within the OS work area and prevents overflow.
- The minimum window is 1280x800 logical pixels.
- Paired sampling fields shrink within their grid instead of clipping in WebKit.
- Desktop startup applies its existing no-autostart rule before selected-runtime resolution.

Independent source review found keyboard, health-state, and concurrent-history defects.
The same reviewer verified all three repairs before final native verification.

### Required Checks

The pinned Bun 1.3.14 ran through a task-local executable path.
Package versions and lockfiles did not change.
The final source passed every required command:

- `PYTHONDONTWRITEBYTECODE=1 scripts/validate.sh`: exit 0, including root and TUI Go checks, race checks, OpenAPI, architecture, and 20 Python tests.
- `bun run e2e:tui`: 47/47 passed.
- `bun run web:check`: zero errors and warnings.
- `bun run web:test`: 65/65 passed.
- `bun run web:build`: exit 0.
- `bun run web:e2e`: 60/60 passed, including the Retina sampling-field regression.
- `bun run desktop:check`: exit 0, including six bridge tests, configuration validation, and TypeScript.
- `cargo test --manifest-path desktop/src-tauri/Cargo.toml`: 20/20 passed.
- `git diff --check`: exit 0.

The browser screenshot test now writes to `/tmp/g0litellama-litert-015`.
Historical tracked LiteRT images retain their original committed bytes.
TUI screenshots render actual `Model.View().Content` at 140x40; both were inspected.

### Live Native Evidence

The [native receipt](../../../docs/desktop-acceptance.md) records the exact measurements and automation limits.
The Retina display measured 1512x982 logical pixels, 3024x1964 physical pixels, and 2x scale.
The startup window occupied its 1440x949 work area at top-left (72,33).
Its content viewport measured 1440x917, including 32 logical pixels of native chrome outside the viewport.
MCP resizing to 1280x800 produced a 1280x768 content viewport.
Both sizes kept Chat recovery, composer, Send, and sampling controls accessible without horizontal overflow.
MCP can bypass native minimum bounds; this receipt does not claim an OS drag-clamp check.

The live legacy session retained its two messages and draft after explicit main-runner selection.
The recovery button focused the selector, which offered only the eligible main fixture.
A focused value/change event exercised selection because MCP does not implement native select keyboard defaults.
MCP Enter sent the preserved draft through the Go transport and produced a final assistant response.
A new session also completed a mouse-triggered Send and retained both final messages.
Console inspection found no errors or warnings during these checks.

All 18 canonical desktop screenshots were refreshed through live Tauri MCP.
Three stable captures cover legacy recovery, explicit recovery completion, and the minimum window.
The UI report, screenshot manifest, debugging guide, and support documentation describe the changed behavior.
Temporary rendered-text redaction removed personal paths without changing persisted data.
Finite CSS animations were finished for stable captures because the locked host suspended their progress.
The isolated HTTP fixture proves UI behavior, not native model inference.
Native OS controls, tray behavior, animation timing, and VoiceOver remain WU-16 acceptance work.

### Final Review And Cleanup

The independent screenshot check passed all 18 final captures.
The application, owned sidecar, managed fixture, and MCP session were closed.
Four orphan test helpers from existing supervisor tests were identified by exact command and stopped.
Their PIDs and listeners exited; desktop ports 5173 and 9223 and fixture port 57555 were also clear.
Final independent review accepted WU-15 on September 26 with no blocking findings.
The reviewer checked source, required gate receipts, all final screenshots, documentation, and cleanup.
This unit is accepted and archived.
WU-16 has not started; WU-13 and WU-17 retain their recorded blocks.
