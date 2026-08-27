---
id: litert-project-controlled-gap-closure
title: Close project-controlled LiteRT gaps
status: accepted
agent: codex
work-unit: WU-12
verification:
  - go test ./internal/launch ./internal/supervisor ./internal/runtimeinstaller ./e2e -count=1
  - G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
  - GOOS=windows GOARCH=amd64 go test -c ./internal/launch -o /tmp/g0litellama-launch-windows-amd64.test.exe
  - GOOS=windows GOARCH=amd64 go test -c ./internal/supervisor -o /tmp/g0litellama-supervisor-windows-amd64.test.exe
  - go test ./scripts -count=1
  - python3 scripts/check-openapi.py
  - python3 -m unittest tests.test_loop_factory
  - git diff --check
---
# Close Project-Controlled LiteRT Gaps

## Goal

Close every LiteRT gap that the repository can resolve without unavailable upstream contracts or target NPU hardware.

## Dependencies

- WU-11 must remain accepted at commit `495d5b7fa96d128c3a9cd148a4b28c8c5d3ae427` or a traceable descendant.
- WU-13 owns physical Windows NPU acceptance and unavailable upstream capabilities.

## Scope

- Default managed LiteRT disk-cache physical evidence
- Windows x64 OpenVINO NPU planning, persistence, validation, diagnostics, and test harness
- Retained WU-02 fixture retirement
- `internal/launch`
- `internal/supervisor`
- `internal/runtimeinstaller`
- `e2e/`
- `scripts/`
- `docs/litert-015-decision-log.md`
- README, API, and OpenAPI only when behavior or support claims change

## Requirements

- WHEN managed disk cache omits `cachePath`, THE SYSTEM SHALL resolve `<model-directory>/.g0litellama-cache`.
- WHEN the default cache directory is created, THE SYSTEM SHALL apply mode `0700` and reject unsafe path components.
- WHEN physical inference uses the default cache, THE SYSTEM SHALL record the resolved path and non-empty cache contents.
- WHEN the runner restarts, THE SYSTEM SHALL reuse the default cache under a changed process ID.
- WHEN the runner closes, THE SYSTEM SHALL retain the default cache and remove only private runner configuration.
- WHEN default-cache physical verification runs, THE SYSTEM SHALL reject skipped combinations and silent fallback.
- WHEN Windows x64 OpenVINO NPU is selected, THE SYSTEM SHALL preserve `npu` through settings, planning, configuration, and launch.
- WHEN NPU is selected, THE SYSTEM SHALL NOT fall back to CPU or report success without an NPU sentinel.
- WHEN target NPU hardware is absent, THE SYSTEM SHALL return a typed unavailable result without inventing physical evidence.
- WHEN Windows NPU support is prepared, THE SYSTEM SHALL provide one deterministic application-level physical test path for WU-13.
- WHEN the NPU test path runs, THE SYSTEM SHALL record runtime, model, hardware, backend, command, PID, response, and cleanup evidence.
- WHEN Windows code paths are changed, THE SYSTEM SHALL cross-compile their focused tests for `windows/amd64`.
- WHEN this work unit is reviewed, THE SYSTEM SHALL distinguish implementation readiness from physical NPU acceptance.
- WHEN the stale WU-02 fixture is retired, THE SYSTEM SHALL identify its exact retained cache path before removal.
- WHEN the stale fixture is retired, THE SYSTEM SHALL preserve the historical audit record and corrected WU-09 replacement evidence.
- WHEN retirement completes, THE SYSTEM SHALL remove the stale fixture from every acceptance and publication input.
- THE SYSTEM SHALL NOT rebuild or publish the stale WU-02 fixture.

## Acceptance Criteria

- A real managed LiteRT runner proves the default disk-cache path without an explicit `cachePath`.
- The default cache is mode `0700`, non-empty, reused after a changed-PID restart, and retained after close.
- Default-cache evidence records the exact candidate revision and rejects every skip or fallback.
- Windows NPU settings reach one deterministic launch path without CPU fallback.
- Focused tests cover supported planning, typed unavailability, sentinel requirements, and cleanup.
- Windows x64 focused test binaries compile successfully.
- The NPU run procedure is complete enough for execution on target hardware without repository redesign.
- The work unit does not claim physical NPU acceptance.
- The stale WU-02 fixture is retired without altering historical receipts.
- The decision log records default-cache proof, NPU implementation readiness, pending target evidence, and fixture retirement.
- Existing CPU, GPU, cache, reranking, modality, and startup behavior remains unchanged unless explicitly required.

## Out Of Scope

- Physical Windows NPU execution
- Production LiteRT embedding acceptance
- Dedicated LiteRT reranking acceptance
- Valid LiteRT audio acceptance
- Hardware acquisition
- Release publication or artifact upload
- Credentials or model-term acceptance
- New backend abstractions without a demonstrated need

# Grill Gate

- This story bundles project-controlled gaps under one implementation and review lifecycle.
- Project-side NPU implementation can be accepted before target hardware exists.
- Acceptance must not relabel pending physical NPU evidence as Proven.
- WU-13 owns target NPU evidence and unavailable upstream capability acceptance.
- The stale WU-02 fixture is retired instead of rebuilt.
- One focused implementation commit is authorized after independent acceptance.
- Push requires then-current explicit authority.
