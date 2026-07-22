---
id: backend-readiness
title: Hardware-aware backend readiness and llama offload mode
status: accepted
agent: codex
verification:
  - go test ./...
  - bun run e2e:tui
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Hardware-Aware Backend Readiness And Llama Offload Mode

## Grill Gate

- Decision: use the existing hardware inventory from `GET /g0litellama/v1/hardware` as input; do not add a second hardware detector.
- Decision: this slice reports readiness and recommendations only; it must not auto-select, auto-start, install, download, or benchmark anything.
- Decision: cover the next four UX/API steps together: hardware doctor, backend recommendation API, TUI launch wizard integration, and a real-machine smoke script.
- Decision: llama.cpp offload mode is a user-facing toggle that maps onto existing llama.cpp `--fit` and `--gpu-layers` / `-ngl` options.
- Decision: the llama.cpp offload toggle has two modes:
  - `fit-to-memory`: use memory fitting and automatic GPU layer choice.
  - `offload-all`: disable memory fitting and request full GPU layer offload.

## Goal

Turn raw hardware inventory into actionable backend readiness so users can see
what local runtimes are likely usable before choosing a runner. Also add a
single llama.cpp launch wizard control for choosing between automatic memory
fit and force-full-offload behavior.

## Scope

This slice owns backend readiness projection, docs, TUI surfacing, a hardware
doctor/smoke command, and the llama.cpp offload mode control. Keep the first
implementation conservative: it should classify available, likely, missing, and
unsupported states from already-known hardware/runtime evidence. It should not
try to estimate exact VRAM fit or pick a default runner automatically.

## Requirements

- THE SYSTEM SHALL expose a structured backend readiness response, preferably
  `GET /g0litellama/v1/backend-readiness`.
- THE SYSTEM SHALL derive readiness from the existing hardware inventory and
  existing runtime/backend probe status where available.
- THE SYSTEM SHALL report readiness for at least:
  - `cpu`,
  - `metal`,
  - `cuda`,
  - `vulkan`,
  - `rocm`.
- THE SYSTEM SHALL map readiness to the repo's runtime/backend concepts:
  - `llamacpp` CPU and GPU backends, including Metal/CUDA/Vulkan/ROCm when
    detectable,
  - `litert` CPU/GPU/NPU style backends using existing probe evidence where
    available.
- THE SYSTEM SHALL make the answer useful when only partial hardware inventory
  is available.
- THE SYSTEM SHALL include a hardware doctor view or command that explains
  missing pieces such as absent CUDA driver, absent CUDA toolkit, absent
  `nvidia-smi`, absent Vulkan reporting, or absent ROCm/HIP tooling.
- THE SYSTEM SHALL surface readiness in the TUI dashboard/status area without a
  large redesign.
- THE SYSTEM SHALL integrate readiness into the Launch Wizard by showing compact
  badges or ordering hints for runtime/backend options.
- THE SYSTEM SHALL keep Launch Wizard choices user-driven; readiness may sort or
  badge options but must not silently change the chosen backend.
- THE SYSTEM SHALL add a real-machine smoke script that prints detected GPUs,
  CUDA driver/toolkit major versions, readiness, and doctor messages in a
  support-report-friendly text or JSON form.
- THE SYSTEM SHALL add a llama.cpp launch wizard toggle for offload behavior:
  - `fit-to-memory` means `--fit on` and `--gpu-layers auto`.
  - `offload-all` means `--fit off` and `--gpu-layers all`.
- THE SYSTEM SHALL keep the llama.cpp toggle available only for llama.cpp GPU
  backends where `gpu-layers` is applicable.
- THE SYSTEM SHALL make command preview and submitted runner command agree with
  the selected llama.cpp offload mode.
- THE SYSTEM SHALL preserve advanced option overrides: if a user manually edits
  `fit` or `gpu-layers`, the UI must either update the mode label or clearly
  show that custom overrides are active.

## Acceptance Criteria

- Add a small backend readiness package or module that accepts hardware
  inventory plus existing backend probe status and returns deterministic
  structured readiness.
- Readiness records include stable fields: `runtime`, `backend`, `state`,
  `reason`, `sources`, and optional `doctorMessages`.
- State vocabulary is stable and documented: `available`, `likely`, `missing`,
  `unsupported`, `unknown`.
- Add native API route `GET /g0litellama/v1/backend-readiness`.
- Update `API.md` and `docs/openapi/g0litellama.openapi.json` for any new route
  or schema, then run `python3 scripts/check-openapi.py`.
- Add fixture tests covering:
  - macOS Apple GPU produces Metal readiness for llama.cpp,
  - Linux NVIDIA with CUDA 12 driver and CUDA 13 toolkit reports CUDA readiness
    and explicit major-version details,
  - Windows Intel iGPU plus NVIDIA dGPU keeps CPU and NVIDIA CUDA readiness
    distinct,
  - missing hardware tools returns CPU available and other GPU backends unknown
    or missing with doctor messages,
  - existing runtime probe evidence can mark an otherwise likely backend as
    unavailable/missing.
- Add TUI tests or rendered assertions for the dashboard/status readiness
  summary and Launch Wizard backend badges.
- For visible TUI changes, run `go test ./...`, `bun run e2e:tui`, and capture a
  fresh rendered screenshot before final review.
- Add a smoke script under `scripts/` that can be run on a real machine without
  requiring model downloads or runner startup.
- Add tests for the smoke script where practical without requiring real GPU
  hardware.
- Add tests proving llama.cpp offload mode changes command arguments:
  - `fit-to-memory` emits `--fit on` and `--gpu-layers auto`,
  - `offload-all` emits `--fit off` and `--gpu-layers all`.
- Add tests proving manual `fit` or `gpu-layers` overrides do not get silently
  overwritten by the new mode control.

## Out Scope

- Exact VRAM fit calculation.
- Benchmarking hardware or models.
- Installing drivers, CUDA, Vulkan, ROCm, runtimes, or models.
- Automatically selecting or launching a backend.
- Replacing the existing low-level llama.cpp advanced options catalog.
- Persisting machine-specific hardware probe output into tracked files.
