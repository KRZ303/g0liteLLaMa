---
id: desktop-system-parity
title: Desktop phase 9 - Readiness, backend controls, and System parity
status: archived
agent: codex
verification:
  - go test ./internal/runtimeconfig ./internal/backendprobe ./internal/control ./internal/server ./internal/store/... ./internal/tui/... -count=1
  - go test -race ./internal/runtimeconfig ./internal/control ./internal/server ./internal/store/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - python3 scripts/check-architecture.py
  - bun run web:check
  - bun run web:test
  - bun run web:e2e
  - bun run e2e:tui
  - scripts/runtime-backend-e2e.sh
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 9 - Readiness, Backend Controls, And System Parity

## Review Source

The TUI Setup workspace exposes hardware inventory, device/backend readiness,
backend probes, recommendations, maintenance, and known stale-runner cleanup.
The accepted GUI groups these under `System`. Readiness/probe APIs largely
exist, but manual backend control and browser-safe maintenance presentation need
completion.

## Grill Gate

- Decision: phase 8 must be accepted first.
- Decision: detected hardware, probe evidence, and operator override remain
  distinct; the UI shows all three rather than overwriting truth.
- Decision: backend enable/disable is a narrow validated override for known
  runtime/backend keys, not raw runtime-config JSON editing.
- Decision: probes, reset, delete, task cancellation, and stale-runner recovery
  reuse existing/shared Go operations. Tauri IPC owns none of them.
- Decision: dangerous actions are separated, precisely named, confirmed, and
  impossible to trigger through color/icon alone.
- Decision: Linux support is secondary, but missing platform evidence must be
  reported rather than silently displayed as ready.

## Goal

Deliver complete System parity with trustworthy readiness, actionable probes
and recommendations, controlled backend overrides, and safe maintenance.

## Dependencies

- `desktop-resources-parity`

## Scope

Relevant files:

- `internal/runtimeconfig/`, hardware/backend readiness and probe services
- `internal/control/`, `internal/server/`, tasks/store projections
- shared restricted process-recovery service from phase 6
- small TUI Setup adapter changes where operations move
- `web/src/features/system/`
- `README.md`, `API.md`, and OpenAPI

## Requirements

### Backend State And Probes

- WHEN backend state is read, THE SYSTEM SHALL expose stable runtime/backend
  key, detected hardware support, probe state/detail/metadata, operator
  override, effective state, devices, and last evidence time where available.
- WHEN an operator disables, enables, or clears an override, THE SYSTEM SHALL
  validate a known pair, atomically update only that override, preserve probe
  evidence/metadata, dispatch observable state, and reject stale/concurrent
  writes cleanly.
- WHEN probes run, THE SYSTEM SHALL use the existing cancellable task path,
  expose progress/results, support current mark-failed behavior, update Launch
  choices immediately, and avoid duplicate concurrent probes.
- WHEN hardware/probe evidence is missing or contradicted, THE SYSTEM SHALL
  show unknown/likely/degraded/blocked truth and recovery, never a fabricated
  green state.

### System Workspace

- THE UI SHALL cover readiness checklist, CPU/GPU/accelerator inventory,
  backend/device matrix, recommended runtime paths, persistence health, active
  overrides, probe controls/results, and maintenance.
- Backend status SHALL use icon/text plus color. Detailed evidence is keyboard
  reachable and does not rely on hover.
- Known stale runner candidates from phase 6 SHALL be inspectable only when
  relevant, with exact confirmation and non-killable/skip recovery.
- Factory Reset SHALL explain exactly that database state and backend probe
  config are cleared, require deliberate confirmation, block duplicate clicks,
  and show terminal task/error state.
- Model/runtime delete actions remain in Resources; System may link there but
  SHALL not duplicate their mutation implementations.

## Acceptance Criteria

- One shared backend-override operation serves HTTP and TUI; no raw config-file
  endpoint, generic action payload, or renderer filesystem access exists.
- Tests cover enable/disable/clear, unknown/stale keys, preserved probe
  evidence, concurrent/atomic-write failure, task/revision projection, and
  readiness recomputation for each supported runtime/backend family.
- Browser E2E covers missing evidence, probe run/cancel/fail/mark-failed/success,
  override warning/clear, device/recommendation details, persistence degraded,
  stale-runner confirm/skip/non-killable, reset confirmation/success/failure,
  reconnect, and keyboard-only operation.
- Real runtime/backend E2E remains skip-safe when fixtures are absent and proves
  actual configured combinations when present.
- API/OpenAPI document manual override and effective-state schemas plus any
  maintenance corrections. Architecture checks prevent direct TUI/server
  mutation around shared operations.
- Existing Setup rendered TUI E2E stays green. Fresh wide/narrow System
  screenshots include readiness matrix, probe task, override warning, and
  destructive confirmation; they are not committed.

## Out Of Scope

- Driver/OS package installation, automatic BIOS/system changes, administrator
  elevation, arbitrary process killing, remote host management, or alerting.
- Duplicating model/runtime management from Resources.
- Treating manual enable as proof a backend actually works.
