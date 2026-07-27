---
id: tui-launch-api-migration
title: TUI-lift phase 5 - Launch workspace over the API
status: archived
agent: codex
verification:
  - go test ./internal/tui/... ./internal/launch/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# TUI-Lift Phase 5 - Launch Workspace Over The API

## Review Source

Desktop phase 6 (`desktop-launch-runner-parity`, archived) already moved
discovery, planning, argv, profiles, and restricted port recovery into shared
Go services with HTTP routes (`/g0litellama/v1/launch/discovery`, `plans`,
`profiles`, `recovery`, `launches`). The TUI wizard
(`internal/tui/page_wizard.go`, `wizard_*.go`) still consumes the launch
service and profile store in-process and reads discovery paths from the local
filesystem (`WithRuntimeDiscoveryPaths`).

## Grill Gate

- Decision: the TUI wizard consumes the same launch HTTP contract the web
  Launch feature uses; the previewed-argv-equals-executed-argv guarantee stays
  server-owned.
- Decision: local filesystem discovery paths are removed from TUI wiring;
  discovery evidence comes only from the discovery route.
- Decision: wizard profiles persist through the profile routes; no TUI-side
  profile files.

## Goal

The Launch workspace performs discovery, planning, profile management,
recovery confirmation, and launch exclusively through `pkg/apiclient`,
with wizard behavior unchanged.

## Dependencies

- `tui-runners-dashboard-api-migration`

## Scope

Relevant files:

- `internal/tui/page_wizard.go`, `wizard_spec.go`, `wizard_profiles.go`,
  `launch_preview.go`, `runtime_discovery.go`, `ports.go` (TUI-side remnants)
- `tui.Run` options `WithLaunchService`, `WithLaunchRecovery`,
  `WithRuntimeDiscoveryPaths` become unused by these pages
- `API.md` + OpenAPI only if a contract gap surfaces
- rendered TUI E2E wizard coverage

## Requirements

- WHEN the wizard opens, THE SYSTEM SHALL populate runtimes, backends,
  devices, models, and readiness from the discovery route.
- WHEN options change, THE SYSTEM SHALL request a plan and render the
  server-provided argv preview, warnings, and blockers verbatim.
- WHEN launch is confirmed, THE SYSTEM SHALL submit the current plan identity
  and track progress via task projections; stale plans surface the server's
  replan error.
- WHEN a port conflict requires cleanup, THE SYSTEM SHALL drive the restricted
  recovery confirmation flow over HTTP only.
- Profile save/reset SHALL round-trip through the profile routes and render
  from the mirror.

## Acceptance Criteria

- No in-process launch service, recovery, or profile calls remain in wizard
  files; discovery filesystem paths are no longer read by the TUI.
- A contract test proves the TUI-submitted launch and the equivalent web/HTTP
  launch produce identical runner specs.
- Rendered TUI wizard E2E stays green; fresh Launch workspace screenshot
  captured (not committed).
- Any contract gaps fixed server-side with `API.md`/OpenAPI updated.

## Out Of Scope

- Chat, Setup, Benchmark pages.
- Changing launch planning semantics or the wizard's visual flow.
