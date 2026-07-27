---
id: svelte-desktop-ui-foundation
title: Desktop phase 2 - Svelte application foundation and command shell
status: archived
agent: codex
verification:
  - bun install --frozen-lockfile
  - bun run web:check
  - bun run web:test
  - bun run web:build
  - bun run web:e2e
  - go test ./cmd/g0litellama ./internal/server -count=1
  - go test ./...
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 2 - Svelte Application Foundation And Command Shell

## Review Source

There is no existing browser UI. The accepted greenfield stack is Svelte 5,
TypeScript, plain Vite, Tailwind, selected Bits UI/shadcn-svelte primitives,
and Lucide, hosted by Go and wrapped later by Tauri. The accepted visual
direction is the dark graphite Command Center mockup, not the TUI's Win98
presentation and not the stale React paragraph in `noTui.md`.

## Grill Gate

- Decision: phase 1 must be accepted first.
- Decision: Svelte 5 + TypeScript + Vite + Tailwind is final; no React, Vue,
  Solid, Qwik, SvelteKit, framework bake-off, or parallel prototype.
- Decision: use Bits UI, selected shadcn-svelte components, and Lucide only
  where actually needed. Do not import an entire component catalog.
- Decision: add no Redux-style store, query framework, chart library, terminal
  renderer, editor framework, GSAP, or animation dependency before measured
  need.
- Decision: REST owns reads/mutations, replayable SSE owns revision-based
  invalidation/reconnect, streaming fetch owns chat tokens, and WebSocket is
  limited to existing logs/status value.
- Decision: browser development and Tauri use one frontend. Production assets
  are embedded/served by Go same-origin.
- Decision: native OS window decorations remain; do not recreate window
  controls in HTML.

## Goal

Establish one lean, accessible, browser-capable application shell and transport
layer on which every parity workspace can be implemented independently.

## Dependencies

- `desktop-service-security-static-host`

## Scope

Relevant files:

- root `package.json` and one Bun lockfile
- new `web/` Svelte application
- deterministic Go embed/build handoff for `web/dist`
- minimum server composition changes needed to register real assets
- browser E2E fixtures/harness
- `README.md`, `noTui.md`, and focused architecture docs

## Requirements

### Toolchain And Boundaries

- WHEN dependencies install, THE SYSTEM SHALL use Bun and one repository
  lockfile. `node_modules`, `web/dist`, caches, traces, and screenshots remain
  untracked.
- WHEN production builds, THE SYSTEM SHALL compile a static SPA and embed it in
  the Go sidecar through a deterministic build step; source-checkout Go tests
  remain runnable without stale generated assets.
- WHEN development runs, THE SYSTEM SHALL support Vite against an explicitly
  configured desktop-service origin without weakening production origin rules.
- WHEN API schemas are represented in TypeScript, THE SYSTEM SHALL keep one
  small typed client boundary derived from/documented against OpenAPI; no
  repository/service abstraction per endpoint is added.

### Application Shell

- THE UI SHALL expose these stable destinations: `Command Center`, `Chat`,
  `Runners`, `Benchmarks`, `Launch Runner`, `Resources`, and `System`.
- THE left rail SHALL group `Command Center`, `Chat`, `Runners`, and
  `Benchmarks` under `Operate`, `Launch Runner` under `Launch`, and `Resources`
  and `System` under `Manage`; it SHALL not add a duplicate `Settings`
  destination.
- THE shell SHALL provide a labeled left rail, top command/search control,
  primary canvas, collapsible contextual inspector, and bounded global
  `Activity & Logs` drawer.
- THE inspector and `Activity & Logs` drawer SHALL be collapsible and resizable
  within readable minimums. Their open state and dimensions MAY persist as
  frontend-local preferences and SHALL reset safely when the viewport, zoom,
  or DPI makes a saved layout invalid.
- `Cmd/Ctrl+K` SHALL open an accessible command palette for navigation and only
  already-authorized application actions; it never becomes a raw command
  runner.
- The command palette SHALL support grouped navigation, command, and
  already-loaded entity results supplied by implemented workspaces. Selecting
  an entity SHALL open its canonical workspace/context without adding a second
  backend search endpoint.
- Loading, empty, degraded, offline/reconnecting, unauthorized, and fatal
  service states SHALL have clear recovery actions and no blank screens.
- Route/view state SHALL remain frontend-local unless product state already has
  an application setting/action. API data remains server-authoritative.

### Visual And Interaction System

- Dark tokens: canvas `#070A12`, primary surface `#101827`, raised surface
  `#162033`, primary text `#F4F7FB`, secondary `#B3BED0`, muted `#8390A6`,
  cyan `#22D3EE`, identity gradient `#0E7490` to `#4F46E5`, success `#34D399`,
  warning `#FBBF24`, and danger `#FB7185`.
- Semantic role accents SHALL be stable across cards, topology, filters, and
  inspectors: Main `#2DD4BF`, Embedding `#38BDF8`, and Reranking `#A78BFA`.
  Role color is identification only and never replaces the role label/icon or
  success/warning/danger state.
- THE UI SHALL be dark-first with `System`, `Dark`, and `Light` theme choices,
  defaulting to `System`, and a complete light theme. The choice is a
  frontend-local preference.
- THE UI SHALL use Inter for UI text, JetBrains Mono only for
  commands/paths/ports/metrics, tabular figures, an 8px spacing rhythm, 10px
  controls, and 14px major surfaces. A tokenized `12/14/16/20/28px` type scale
  SHALL keep body/control text at least 14px; 12px is reserved for auxiliary
  labels and dense log metadata and remains zoomable.
- Glass/transparency SHALL be limited to shell chrome, inspector, and overlays;
  operational content uses readable mostly opaque surfaces.
- Motion SHALL communicate state: 120-240ms transform/opacity transitions,
  task-only pulses/progress, interruptible interactions, and a complete
  `prefers-reduced-motion` path. No decorative infinite animation.
- All controls SHALL be keyboard reachable, visibly focused, semantically
  labeled, non-color-only, and at least 44px in interactive hit area where
  practical. Text/control contrast meets WCAG 2.2 AA.
- At wide desktop size the inspector may remain docked. At narrow desktop size
  the rail compacts, inspector becomes a drawer, and logs collapse without
  hiding functionality or requiring page-wide horizontal scroll.

## Acceptance Criteria

- `web/` uses Svelte 5, TypeScript strict mode, Vite, Tailwind, and only the
  approved minimal UI/icon dependencies; dependency review finds no forbidden
  framework or redundant state/animation/chart package.
- Root scripts provide stable `web:check`, `web:test`, `web:build`, and
  `web:e2e` commands used by all later specs.
- A typed fetch client handles structured errors, cancellation, credentials,
  and bounded JSON; SSE reconnects from the last committed revision and
  invalidates targeted reads; WebSocket logs/status reconnect with backoff;
  streaming fetch supports incremental chunks and abort.
- Production Go builds serve the real hashed SPA assets same-origin and browser
  history fallback without committing `web/dist`.
- All seven destinations, grouped rail, inspector, resizable log drawer,
  three-way theme choice, reconnect state, and grouped command palette are
  navigable shell behavior; unfinished workspaces clearly say unavailable and
  do not claim parity.
- Browser E2E covers keyboard-only navigation, palette open/search/escape,
  entity selection, focus restoration, saved-panel invalidation, wide/narrow
  shell adaptation, theme contrast, reduced motion, service
  disconnect/reconnect, and session expiry recovery.
- The initial compressed JS+CSS size is measured and recorded; exceeding the
  180-300KB soft target is investigated rather than hidden.
- `noTui.md` and README identify Svelte/Tauri as the accepted direction and
  remove the stale React recommendation without claiming unfinished UI parity.
- Fresh wide and narrow shell screenshots are captured for review and not
  committed unless explicitly adopted as documentation assets.

## Out Of Scope

- Implementing workspace parity beyond the shared shell.
- Tauri window/tray/sidecar code.
- SSR, SEO, service workers, PWA installation, offline mutation queues, or a
  public hosted service.
- Custom window controls, animated background particles, cyberpunk/terminal
  styling, or generic card grids.
