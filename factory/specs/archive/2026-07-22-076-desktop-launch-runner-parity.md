---
id: desktop-launch-runner-parity
title: Desktop phase 6 - Shared launch planning and Launch Runner parity
status: archived
agent: codex
verification:
  - go test ./internal/control ./internal/runtimeinstaller ./internal/runtimeconfig ./internal/server ./internal/tui/... -count=1
  - go test -race ./internal/control ./internal/server ./internal/tui/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - python3 scripts/check-architecture.py
  - bun run web:check
  - bun run web:test
  - bun run web:e2e
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 6 - Shared Launch Planning And Launch Runner Parity

## Review Source

Launch Wizard currently owns runtime variants, backend/model filtering, device
discovery, OpenVINO validation, port choice, profile persistence, argv
construction, advanced CLI metadata, and restricted stale-runner cleanup under
`internal/tui`. TypeScript must not reconstruct these safety-critical rules.

## Grill Gate

- Decision: phase 5 must be accepted first.
- Decision: Go is the sole owner of discovery, compatibility, port allocation,
  `RunnerSpec`, exact argv, display command, and stale-runner eligibility.
- Decision: TUI and desktop consume one application service; `internal/server`
  never imports TUI.
- Decision: the UI flow is `Role & model` -> `Runtime & device` -> `Review &
  launch`, with the common path visible and advanced options in the inspector.
- Decision: previewed argv must equal executed argv. The renderer cannot submit
  a different executable/command line after preview.
- Decision: profiles remain scoped per runtime/backend/device/role combination;
  Reset Profile affects only the selected combination.
- Decision: process inspection is limited to launch-relevant/default runner
  ports and cleanup requires explicit confirmation of a server-issued candidate.

## Goal

Promote Launch behavior into a reusable Go boundary and deliver the accepted
progressive Launch Runner UI without losing any current advanced capability.

## Dependencies

- `runner-targeted-chat-parity`

## Scope

Relevant files:

- extraction from `internal/tui/runtime_discovery.go`, `wizard_spec.go`,
  `wizard_options.go`, `wizard_profiles.go`, and `ports.go`
- a focused application/control launch-planning service
- runtime installer/config, catalog, supervisor reads, and existing runner
  create/start operations
- `internal/server/` typed discovery/plan/recovery routes
- TUI adapters/tests
- `web/src/features/launch/`
- `API.md` and OpenAPI

## Requirements

### Shared Discovery And Plan

- WHEN discovery runs, THE SYSTEM SHALL return installed variants/executable
  identity, supported roles/backends, compatible local models, verified
  devices, readiness, option metadata, defaults, and actionable errors.
- WHEN llama.cpp lists devices, THE SYSTEM SHALL preserve CUDA, SYCL, Vulkan,
  Metal, and OpenVINO identifiers and separately verify targets that can
  silently fall back.
- WHEN a plan is valid, THE SYSTEM SHALL return a signed/opaque plan identity,
  normalized runner spec, available port, upstream URL, exact argv, shell-safe
  display command, estimated values only when evidence exists, warnings, and
  blockers.
- WHEN advanced options are supplied, THE SYSTEM SHALL validate them against
  the runtime option catalog and prevent overriding fixed host, port, model,
  executable, or safety arguments through free text.
- WHEN launch is confirmed, THE SYSTEM SHALL consume the current plan identity
  and enter the existing task-backed create/start path; stale or altered plans
  are rejected and replanned.

### Restricted Port Recovery

- WHEN a relevant port is occupied, THE SYSTEM SHALL return bounded candidate
  evidence with port, observable PID/command, killable state/reason, and an
  expiring opaque confirmation identity.
- Only a recognized g0liteLLaMa LiteRT/llama runner may be killable. Before
  termination the system revalidates port owner, PID, command identity, and
  process group to reject PID reuse or unrelated work.
- Cleanup never accepts arbitrary renderer PID/port/command, never performs
  broad process enumeration, and never uses `pkill`/name sweeps.
- Skipped/non-killable/failed cleanup keeps the port busy so replanning chooses
  another port.

### Launch Workspace

- THE UI SHALL implement the three accepted stages with clear progress/back
  behavior, inline readiness/errors, preserved choices, and one dominant
  `Launch Runner` action.
- Role/model, runtime/backend/device, offload, port-auto, local model list,
  profile reset, command preview/copy, and advanced CLI options SHALL cover all
  current Wizard capability.
- Browser clients use validated text selections; Tauri may provide approved
  native directory selection only where a model/path choice already permits it.
- Successful launch SHALL select/open the new runner and expose task progress,
  cancel, failure recovery, and resulting role route without a duplicate
  frontend launch state machine.

## Acceptance Criteria

- Discovery, plan, argv, profile, and process-recovery production code no
  longer lives under `internal/tui`; TUI is an adapter over the shared service.
- Fixture tests cover LiteRT-LM and llama.cpp CPU/Metal/CUDA/Vulkan/SYCL,
  verified/unverified OpenVINO, malformed device output, missing/stale runtime,
  no model, incompatible role, busy ports, and invalid advanced overrides.
- The same selection through TUI and HTTP returns identical runner spec/argv,
  and an integration test proves executed argv equals the previewed plan.
- Recovery tests cover recognized runner, unrelated sentinel, missing PID, PID
  reuse, command change, expired/duplicate confirmation, permission failure,
  graceful exit, escalation, and zero process/listener residue on macOS and
  Windows strategies, with Linux secondary.
- Browser E2E covers all three stages, back/forward state, defaults, advanced
  inspector, profile save/reset, disabled incompatibilities, command copy,
  stale plan, cleanup confirm/skip, launch progress/cancel/success/failure.
- API/OpenAPI define typed discovery, option, profile, plan, launch, and
  restricted recovery contracts; architecture checks prevent TUI/server drift.
- Existing rendered TUI Launch E2E stays green. Fresh default, advanced, and
  recovery-confirm desktop screenshots are captured and not committed.

## Out Of Scope

- Arbitrary executable/command builders, general process manager, administrator
  elevation, or remote launches.
- Changing runtime CLI defaults without evidence from the installed runtime.
- User-authored model catalogs or downloading a model inside Launch.
