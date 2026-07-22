---
id: setup-hardware-runtime-recommendations
title: Setup page hardware inventory and runtime recommendations
status: archived
agent: codex
verification:
  - go test ./internal/hardware ./internal/backendreadiness ./internal/tui -count=1
  - go test ./...
  - bun run e2e:tui
  - test ! -e internal/tui/zz_screenshot_test.go
  - git diff --check
---

# Setup Page Hardware Inventory And Runtime Recommendations

## Goal

Make the Setup page the first place a user can see what this machine is, which
accelerators are detected, which local runtimes exist, and which runtime/backend
choices are worth trying.

## Grill Gate

- Decision: reuse the existing hardware inventory and backend readiness code.
- Decision: this slice is read-only UI and recommendation logic; installs are a
  later slice.
- Decision: recommendations must be deterministic, not benchmark-based.
- Decision: avoid running expensive hardware discovery every TUI tick.

## Scope

Relevant files:

- `internal/hardware/`
- `internal/backendreadiness/`
- `internal/tui/page_setup.go`
- `internal/tui/runtime_discovery.go`
- `internal/tui/model.go`
- `tests/tui/g0litellama.tui.spec.ts`
- `API.md`

## Requirements

- WHEN the TUI opens the Setup page, THE SYSTEM SHALL show OS, architecture,
  CPU model/core count when known, detected GPUs, and detected accelerator
  signals.
- WHEN backend readiness has records, THE SYSTEM SHALL show the readiness
  state and reason beside the related runtime/backend choice.
- WHEN the host is macOS and Metal is available or likely, THE SYSTEM SHALL
  recommend llama.cpp Metal as a good first backend.
- WHEN the host is Windows and NVIDIA CUDA is detected, THE SYSTEM SHALL
  recommend CUDA, preserving CUDA 12 vs CUDA 13 detail when known.
- WHEN the host is Windows and Intel hardware or OpenVINO readiness is detected,
  THE SYSTEM SHALL recommend OpenVINO as a candidate.
- WHEN no accelerator is detected, THE SYSTEM SHALL still show CPU fallback as
  available.
- WHEN local runtime folders or selected runtime markers exist, THE SYSTEM SHALL
  show installed/selected status on the same Setup page.

## Acceptance Criteria

- Setup page renders a "Hardware" section using current inventory fields rather
  than hand-parsed strings.
- Setup page renders a "Recommended runtimes" section with at least:
  - macOS Metal,
  - Windows CUDA 12/13,
  - Windows OpenVINO,
  - CPU fallback.
- Existing backend enabled/disabled toggles remain available and still persist
  through `runtime-config/backends.json`.
- Runtime folder discovery distinguishes installed local runtimes from merely
  recommended candidates.
- Hardware/readiness collection is cached or refreshed deliberately; it must not
  rerun expensive platform commands every one-second refresh tick.
- Go tests cover macOS Metal, Windows CUDA, Windows OpenVINO, and CPU-only
  recommendation cases with fixture inventory.
- Rendered TUI E2E covers the Setup page hardware/recommendation sections.
- A fresh Setup screenshot is captured in the implementation response and is
  not committed.

## Out Of Scope

- Downloading or installing runtimes.
- Downloading models.
- Running backend probe commands.
- Changing hardware API schemas unless tests prove the existing shape is
  insufficient.
