---
id: settings-backend-validation-cuda-variants
title: Settings backend validation accepts supported CUDA variants
status: archived
agent: codex
verification:
  - go test ./internal/server -run 'Test.*Settings.*Backend|Test.*Settings' -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Settings Backend Validation Accepts Supported CUDA Variants

## Review Gate

- Decision: treat this as `P2-1` from the deep code and architecture review.
- Decision: align settings validation with the backends already documented in
  `API.md` and exposed by the Launch Wizard.
- Assumption: rejecting `cuda12` and `cuda13` through settings is accidental
  drift, not a deliberate server-side restriction.

## Goal

Allow supported CUDA backend variants to be saved through the settings API.

## Scope

This slice owns settings backend allowlist validation and related contract tests.

Relevant files:

- `internal/server/actions.go`
- `internal/server/actions_test.go`
- `internal/supervisor/supervisor.go`
- `internal/tui/runtime_discovery.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Acceptance Criteria

- Settings updates accept `cuda12` and `cuda13` wherever the project already
  treats them as supported runner backends.
- Unknown backend names remain rejected with deterministic errors.
- Tests cover accepted CUDA variants and at least one rejected backend value.
- The settings validation source is either shared with the runner backend list
  or protected by tests that prevent future allowlist drift.
- Current API/OpenAPI contracts already list `cuda12` and `cuda13`; only update
  those files if the implementation changes the documented enum or error shape.
- If the API/OpenAPI backend enum changes, update `API.md`,
  `docs/openapi/g0litellama.openapi.json`, and run
  `python3 scripts/check-openapi.py`.

## Out Of Scope

- Adding a new backend.
- Installing CUDA runtimes.
- Changing Launch Wizard layout or model selection.
