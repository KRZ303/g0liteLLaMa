---
id: tui-setup-api-migration
title: TUI-lift phase 6 - Setup and Install workspaces over the API
status: archived
agent: codex
verification:
  - go test ./internal/tui/... ./internal/runtimeinstaller/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 6 - Setup And Install Workspaces Over The API

## Review Source

Setup/Install pages (`internal/tui/page_setup.go`, `page_install.go`,
`setup_edit.go`) call the runtime installer, model catalog, maintenance,
backend override, and probe services in-process, and `page_install.go` reads
the filesystem directly (8 direct os/filepath call sites - the largest direct
fs consumer in the TUI). HTTP routes already exist for runtime-installs,
models download/delete, maintenance reset, backend-overrides, backend-probes,
backend-readiness, hardware, and host-configuration.

## Grill Gate

- Decision: all Setup/Install actions go through the existing HTTP routes;
  install/download progress renders from task projections in the mirror.
- Decision: direct filesystem reads in these pages are replaced by server
  evidence (models list, install state, readiness); if a rendered fact has no
  API source, the endpoint is added in this spec with `API.md`/OpenAPI
  updated in the same change.
- Decision: destructive confirmations (`RESET APP STATE`, `DELETE MODELS`,
  `DELETE RUNTIME`) keep their exact confirmation-string contracts, now
  enforced by the server via the maintenance/delete routes.

## Goal

Setup and Install workspaces are pure API consumers: no in-process installer,
catalog, maintenance, probe, or override calls, and no direct filesystem
access remain.

## Dependencies

- `tui-runners-dashboard-api-migration`

## Scope

Relevant files:

- `internal/tui/page_setup.go`, `page_install.go`, `setup_edit.go`,
  `model_catalog.go`, related task/status helpers
- `tui.Run` options `WithRuntimeInstaller`, `WithMaintenanceService`,
  `WithBackendOverrides`, `WithOperations` become unused by these pages
- `internal/server/` + `API.md` + OpenAPI for gap-filling
- rendered TUI E2E setup coverage

## Requirements

- WHEN a runtime install/select or model download/delete is triggered, THE
  SYSTEM SHALL issue the HTTP route and render progress, cancel, and failure
  from task projections.
- WHEN readiness/hardware/probe evidence is shown, THE SYSTEM SHALL render
  server responses only.
- WHEN a destructive action is confirmed, THE SYSTEM SHALL send the exact
  confirmation string to the corresponding route and render the outcome from
  the mirror.
- All current Setup keyboard/mouse interactions SHALL keep working.

## Acceptance Criteria

- Zero direct `os.ReadFile`/`os.WriteFile`/`filepath` model- or
  runtime-inspection calls remain in Setup/Install page production code.
- No in-process installer/catalog/maintenance/probe/override calls remain in
  these pages.
- Gap endpoints (if any) documented in `API.md`, present in OpenAPI, covered
  by server tests.
- Rendered TUI Setup E2E stays green; fresh Setup workspace screenshot
  captured (not committed).

## Out Of Scope

- Benchmark page.
- Changing install sources, model catalog contents, or confirmation strings.
- Removing `tui.Run` option plumbing itself (next spec).
