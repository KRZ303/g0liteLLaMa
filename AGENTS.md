# AGENTS.md

This is the operating contract for autonomous agents working in `g0liteLLaMa`.
Follow a nearer nested `AGENTS.md` if one is added later.

## Project Description

`g0liteLLaMa` is a native Go TUI/API runner workbench. The repo root is the Go
module; there is no nested project directory. The process serves
OpenAI-compatible `/v1/*` routes and native `/g0litellama/v1/*` control routes.

Model binaries are external artifacts. Keep them under `models/`; do not track
them in Git.

## Desktop UI Boundary

- Treat the Svelte UI as a desktop-only application hosted by the Wails v3 shell in `desktop/wails`.
- Design and verify landscape layouts only.
- Use an FHD-equivalent landscape laptop display as the minimum supported screen.
- The Retina MacBook at 1512x982 logical pixels and 2x scale qualifies.
- Use the native logical work area; do not require 1920x1080 logical content pixels.
- Allow OS chrome, the Dock, and the taskbar to reduce the usable content area.
- Record the logical display size, usable area, content viewport, and device scale during native verification.
- Do not design, implement, or test mobile, portrait, tablet, or narrower layouts.
- Live desktop verification runs the shell with `G0LITELLAMA_DESKTOP_DEV=1` against Vite on `http://127.0.0.1:5173`, with `VITE_G0LITELLAMA_ORIGIN` pointing at a fixed-port core, and inspects the platform webview inspector. Follow `docs/desktop-debugging.md`.
- The Tauri MCP bridge and its port `9223` driver were removed. Use Codex Computer Use for native Wails accessibility inspection and inline window captures. Follow `docs/desktop-debugging.md` for the platform inspector.
- Agents that change visible UI MUST verify the changed state in Wails dev mode and MUST NOT claim screenshot evidence that was not captured.
- Treat the images under `docs/screenshots/current/` as Tauri-era evidence. Describe them as historical until they are re-captured through a current path.
- Agents MUST maintain reproducible native capture steps for each new page or significant component state. Distinguish inline captures from exported PNG artifacts.
- Playwright and component tests do not replace live shell inspection.
- After any Web UI change, update `g0litellama_ui_analysis_report.md` and the relevant UI docs where the description changed. Record actual capture provenance. Never label a browser screenshot as native Wails evidence.
- On bigger layout or page changes, add or remove documentation sections in `g0litellama_ui_analysis_report.md` and the relevant UI docs so they match the added, modified, or removed views and widgets.



## Source Of Truth

- `README.md` - setup, structure, model policy, and verification commands.
- `API.md` - canonical HTTP, WebSocket, action bus, and proxy API surface.
- `go.mod` - Go module definition.
- `docs/loop-factory.md` - spec queue operation and Loop Factory commands.
- `docs/roadmap.md` - approved work order, current status, and deferred decisions.

API changes MUST update `API.md` in the same change. This includes HTTP routes,
WebSocket messages, action types, proxy routing, request/response schemas, and
API error behavior. API surface changes MUST also update
`docs/openapi/g0litellama.openapi.json` and run
`python3 scripts/check-openapi.py`; OpenAPI generation is not fully automatic.

## Project Map

- `bin/loop-factory` - repo-local spec queue CLI.
- `factory/specs/` - Loop Factory inbox, active, and archive specs.
- `cmd/` - Go entry points.
- `desktop/wails/` - Wails v3 desktop shell: window, tray, in-process core, and native commands. Separate Go module.
- `internal/` - runtime, proxy, server, supervisor, TUI, and store code.
- `pkg/desktopboot/` - public boot facade the shell module imports.
- `e2e/` - TUI and runtime/backend E2E tests.
- `scripts/` - release and real-runtime smoke helpers.
- `dist/` - ignored release artifacts; keep only `README.md`.
- `runtime-config/` - ignored backend probe results.
- `litert-runtimes/` - ignored local LiteRT-LM installs.
- `llama-runtimes/` - ignored local llama.cpp installs.
- `models/` - ignored local model directory; keep only `README.md`.
- `skills/` - repo-local agent skills.

## Verification Commands

Run from the repository root unless noted.

```bash
# Repo guardrail validation
scripts/validate.sh

# Script syntax checks
bash -n configure.sh install.sh launch-g0litellama.sh clean.sh

# Go tests
go test ./...

# Runtime/backend E2E; real runtime combos skip unless configured
scripts/runtime-backend-e2e.sh

# Rendered TUI E2E
bun run e2e:tui

# Desktop shell; the shell is its own module, so go test ./... skips it
(cd desktop/wails && GOWORK=off go vet ./...)
(cd desktop/wails && GOWORK=off go build -tags webassets -o /tmp/g0litellama-desktop .)
scripts/desktop-lifecycle-e2e.sh

# Release artifacts
scripts/build-release.sh dist

# Loop Factory CLI
python3 -m unittest tests.test_loop_factory
```

For docs-only changes, at minimum run `git diff --check`.

Real backend checks read `runtime-config/backends.json` or
`RUNTIME_BACKEND_CONFIG` and skip missing models/runtimes with clear reasons
unless `G0LITELLAMA_E2E_REAL=1` is set. Real LiteRT smoke requires
`LITERT_LM_BIN=/path/to/litert-lm`.

## Rendered TUI E2E

Rendered terminal E2E uses Bun plus `@microsoft/tui-test` on macOS/Linux.

For any change affecting Bubble Tea `Update` or `View`, TUI layout, tab
navigation, Launch Wizard behavior, option modals, keyboard/mouse handling,
bottom action bar, or runner tab rendering, run:

```bash
go test ./...
bun run e2e:tui
```

For any visible TUI edit, capture and show a fresh screenshot of the rendered
terminal before finishing. Use `skills/tui-model-screenshot/SKILL.md` when a
deterministic screenshot from `Model.View().Content` is useful. Screenshot
evidence does not replace rendered `@microsoft/tui-test` verification.

Direct `Model.Update` tests are necessary but not sufficient for visible TUI
behavior. Every visible TUI action added or changed must be mouse-compatible as
well as keyboard-accessible.

## Required First Steps

1. Confirm repository state with `git rev-parse --is-inside-work-tree`, then
   inspect `git status --short`.
2. Read `README.md` before edits.
   Read `docs/roadmap.md` before choosing implementation work.
3. Preserve user changes. Do not reset, clean, stash, or discard work unless
   the user explicitly asks.
4. Keep model files, generated release binaries, dependency folders, build
   outputs, caches, and local logs out of Git.

## Model And Artifact Rules

- Never add Git LFS to this repository.
- Never commit `.litertlm` files, `.litertlm.parts/`, partial downloads, GGUF
  model files, or model caches.
- Keep Hugging Face auth env-only (`HF_TOKEN` or `HUGGING_FACE_HUB_TOKEN`).
- Keep model catalog and installer selector aligned. The default installer
  model selection is `gemma4-litert`, `qwen3-embedding-iq4-mungert`, and
  `qwen3-reranker-q4km`.
- Never commit generated files under `dist/` except `dist/README.md`.
- Never commit downloaded runtimes under `litert-runtimes/` or
  `llama-runtimes/`.
- Never commit generated `runtime-config/backends.json`.

## Workflow Rules

- Prefer existing project patterns over new abstractions.
- Keep changes scoped to the user request.
- For Loop Factory work, inspect queue state with `python3 bin/loop-factory scan`.
- Implement only active spec acceptance criteria and leave active specs in
  `factory/specs/active/` for review unless the user asks to archive.
- Do not create worktrees unless the user explicitly asks.
- Use Bun for the JS/TUI harness; do not switch package managers unless asked.
- Treat renames and path moves as whole-repo migrations: update docs, scripts,
  tests, ignore rules, and run a repo-wide stale path sweep.
- Keep Charm TUI imports on v2:
  `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, and
  `charm.land/lipgloss/v2`.
- Use exact commands for verification evidence.
- Clean temporary debug artifacts, screenshots, logs, traces, and scratch files
  before committing unless they are deliberate deliverables or test fixtures.

## Git Rules

- Commit only intentional source/doc changes.
- Do not stage or commit unrelated user changes.
- Do not commit local models or generated artifacts.
- Use `clean.sh` or `clean.ps1` for generated-file cleanup; they preserve
  `models/`.
- Do not force-push, rewrite history, run `git clean`, or delete untracked user
  files unless the user explicitly asks.

## Pending Plans

- Follow `docs/roadmap.md` and the active Loop Factory spec.
- Resume the sole active spec before selecting an inbox spec.
- Require accepted predecessors before activating dependent work.
- Keep specs with `dispatch: blocked` inactive until their recorded prerequisites are verified.
- Do not mark a spec accepted from implementation, directory placement, or skipped checks alone.
- Update the roadmap and spec together after independent review and required verification.
- The September 6 request authorizes the planning commit and push, not implementation of the queued product changes.
- When later work is explicitly authorized, reuse that scope; ask only for missing authority.
