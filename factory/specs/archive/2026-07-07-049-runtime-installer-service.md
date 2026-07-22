---
id: runtime-installer-service
title: Runtime installer service and native API
status: archived
agent: codex
verification:
  - go test ./internal/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - scripts/build-release.sh dist
  - git diff --check
---

# Runtime Installer Service And Native API

## Goal

Move release-user runtime download/install functionality into Go so the single
release executable can list, install, select, and delete local LiteRT-LM and
llama.cpp runtimes from the TUI Setup page.

## Grill Gate

- Decision: create one small Go-owned installer source of truth for release
  builds; shell and PowerShell scripts remain dev-environment helpers.
- Decision: do not add a package dependency for downloads or archive extraction
  unless stdlib cannot cover the current asset type.
- Decision: runtime install is explicitly user-triggered, never automatic on
  launch.
- Decision: only manage repo-local runtime folders, not globally installed
  binaries on PATH.
- Decision: release runtime install must not invoke `install.sh` or
  `install.ps1`.

## Scope

Relevant files:

- `launch-g0litellama.sh`
- `launch-g0litellama.ps1`
- `internal/tui/runtime_discovery.go`
- `internal/server/`
- `internal/store/task.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN the release app needs runtime candidates, THE SYSTEM SHALL expose
  platform-aware LiteRT-LM and llama.cpp install definitions from Go code,
  equivalent to the user-facing runtime choices currently present in the setup
  scripts.
- WHEN implementation chooses or updates runtime package versions, THE SYSTEM
  SHALL verify current available versions from PyPI or the llama.cpp release
  source before changing the manifest.
- WHEN installing LiteRT-LM, THE SYSTEM SHALL use the existing uv tool layout
  under `litert-runtimes/<name>/tool` and `litert-runtimes/<name>/bin`.
- WHEN installing llama.cpp, THE SYSTEM SHALL download the selected release
  asset, verify SHA256, extract into a temporary directory, then atomically move
  it under `llama-runtimes/<name>`.
- WHEN a runtime install succeeds, THE SYSTEM SHALL update the matching
  `.selected` marker in the runtime root.
- WHEN a repo-local runtime is deleted, THE SYSTEM SHALL remove only that local
  runtime folder and clear `.selected` if it pointed at the deleted folder.
- WHEN uv, network, archive extraction, or checksum verification fails, THE
  SYSTEM SHALL surface a clear structured error and leave no half-installed
  selected runtime.
- WHEN running from a release build, THE SYSTEM SHALL not require the repository
  shell or PowerShell setup scripts to exist.

## Acceptance Criteria

- Add a small runtime installer package or service with list, install, select,
  and delete operations for LiteRT-LM and llama.cpp.
- The service reports candidate key, runtime kind, backend, label, target
  folder, source URL/package, installed state, selected state, and missing
  prerequisite details.
- llama.cpp install writes through a temp directory and verifies checksums before
  replacing the final folder.
- LiteRT-LM install does not silently fall back to a global uv tool directory.
- Native API endpoints expose runtime candidate listing and user-triggered
  install/select/delete operations.
- Native API and TUI runtime install paths do not shell out to `install.sh`,
  `install.ps1`, `configure.sh`, or `configure.ps1`.
- Long-running install/delete operations are represented as cancellable tasks or
  equivalent progress records in the existing task/state model.
- `API.md` and OpenAPI document the new native routes, request shapes, response
  shapes, task behavior, and destructive delete behavior.
- Tests cover platform candidate filtering, selected marker behavior,
  successful install with local test servers/files, checksum mismatch cleanup,
  missing uv handling, and local-only delete boundaries.
- Release build verification proves the runtime installer code is compiled into
  the single `g0litellama` executable.

## Out Of Scope

- Installing OS packages, GPU drivers, CUDA, OpenVINO, Vulkan, or ROCm.
- Deleting or modifying globally installed `litert-lm` or `llama-server`.
- Benchmarking installed runtimes.
- Replacing dev-environment setup scripts.
