---
id: hardware-detection
title: Hardware detection and acceleration inventory
status: accepted
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Hardware Detection And Acceleration Inventory

## Grill Gate

- Decision: v1 is read-only detection and reporting, not automatic backend selection.
- Decision: report every GPU in the system, not only the preferred accelerator.
- Decision: common hybrid systems such as Intel iGPU plus NVIDIA dGPU must be represented clearly.
- Decision: CUDA reporting must distinguish driver-supported CUDA from installed CUDA toolkit.

## Goal

Detect host hardware and available local acceleration options so g0liteLLaMa can explain what this machine can run before users choose runtime/backend combinations.

## Scope

This slice owns hardware inventory collection and native API/state reporting. It should use stdlib and platform commands already present on a normal host. No new dependencies, no installers, and no automatic backend choice in this slice.

## Requirements

- THE SYSTEM SHALL report OS, OS version when cheaply available, architecture, CPU model, and CPU logical cores.
- THE SYSTEM SHALL enumerate all visible GPUs on macOS, Windows 11, and Linux.
- THE SYSTEM SHALL preserve multiple GPUs in output, including integrated plus discrete combinations such as Intel iGPU plus NVIDIA dGPU.
- THE SYSTEM SHALL report GPU vendor when detectable: NVIDIA, Intel, AMD, Apple, Qualcomm, Microsoft Basic/Software, or unknown.
- THE SYSTEM SHALL report GPU kind when detectable: integrated, discrete, virtual/software, or unknown.
- THE SYSTEM SHALL report system acceleration options available or likely available:
  - CPU fallback,
  - Metal on macOS when Apple GPU/Metal-capable device is present,
  - CUDA when NVIDIA driver/tooling is present,
  - Vulkan when a Vulkan runtime/tool can report devices,
  - ROCm/HIP when AMD ROCm/HIP tooling is present.
- THE SYSTEM SHALL report CUDA driver-supported version separately from installed toolkit version:
  - driver-supported CUDA from `nvidia-smi` `CUDA Version` when available,
  - toolkit CUDA from `nvcc --version`, `CUDA_PATH`, `CUDA_HOME`, or standard version files when available.
- THE SYSTEM SHALL expose CUDA major compatibility clearly enough to answer "CUDA 12 or CUDA 13?".
- THE SYSTEM SHALL return stable structured JSON through native API/state.
- THE SYSTEM SHALL tolerate missing platform tools by returning partial inventory with unavailable/unknown fields, not failing the whole request.

## Acceptance Criteria

- Add a hardware inventory package or module with platform-specific collectors kept behind narrow interfaces.
- macOS collector uses cheap local sources such as `runtime.GOOS`, `sysctl`, and `system_profiler SPDisplaysDataType` or equivalent to report CPU and GPU inventory.
- Windows collector uses cheap local sources such as `wmic`, PowerShell CIM, registry, or DirectX/Vulkan tool output where available.
- Linux collector uses cheap local sources such as `/proc/cpuinfo`, `lspci`, `nvidia-smi`, `vulkaninfo`, `rocminfo`, or `/sys` where available.
- CUDA detection reports:
  - `driverSupportedVersion`,
  - `toolkitVersion`,
  - `driverSupportedMajor`,
  - `toolkitMajor`,
  - source fields showing where each value came from.
- All GPU records include stable fields: `id`, `name`, `vendor`, `kind`, `accelerators`, and optional `cuda`.
- Expose hardware inventory through native API, preferably `GET /g0litellama/v1/hardware`, and include it in app state/projection only if that matches existing state patterns without large churn.
- Update `API.md` for the new route/schema. If OpenAPI is touched, update `docs/openapi/g0litellama.openapi.json` and run `python3 scripts/check-openapi.py`.
- Add tests with fixture command output for:
  - Windows Intel iGPU plus NVIDIA dGPU,
  - Linux NVIDIA with CUDA 12 driver and CUDA 13 toolkit,
  - macOS Apple GPU/Metal,
  - missing commands returning partial inventory.
- Do not require actual NVIDIA, Vulkan, ROCm, Windows, or macOS hardware in CI tests.

## Out Scope

- Automatically selecting runtime/backend defaults.
- Installing CUDA, Vulkan, ROCm, GPU drivers, or runtimes.
- Downloading model variants based on hardware.
- Benchmarking GPUs.
- TUI redesign for hardware recommendations.
