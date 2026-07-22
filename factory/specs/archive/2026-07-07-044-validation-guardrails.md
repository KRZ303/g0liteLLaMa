---
id: validation-guardrails
title: Add repo validation guardrails for race API and architecture drift
status: archived
agent: codex
verification:
  - go test ./...
  - go test -race ./internal/server ./internal/supervisor ./internal/store/... ./internal/tui/...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Add Repo Validation Guardrails For Race API And Architecture Drift

## Review Source

`fable-last-words.md` recommends guardrails for race tests, OpenAPI drift,
architecture imports, and basic Go hygiene.

## Grill Gate

- Decision: add repo-local validation first; add CI only if the repository
  already has or accepts a CI location.
- Decision: avoid new tools when standard Go commands and small shell/Python
  checks cover the risk.
- Decision: if an external linter or action is introduced, verify the current
  maintained version at implementation time.

## Goal

Make the review's recurring regression risks easy to run and hard to miss.

## Scope

Relevant files:

- `scripts/**`
- `.github/**` if a CI workflow is added
- `README.md`
- `docs/loop-factory.md`
- `AGENTS.md` if verification guidance changes
- repo tests for architecture guard scripts

## Requirements

- WHEN validation runs, THE SYSTEM SHALL include `go test ./...`,
  targeted race tests for lock-heavy packages, `python3 scripts/check-openapi.py`,
  and `git diff --check`.
- WHEN server architecture is checked, THE SYSTEM SHALL fail if
  `internal/server` imports `internal/tui/`.
- WHEN Go formatting or vet checks are cheap and available, THE SYSTEM SHALL
  include them in the repo validation surface.
- WHEN CI is added, THE SYSTEM SHALL use current maintained action/tool versions
  verified during implementation.

## Acceptance Criteria

- A documented repo-local validation command or script exists for the core
  guardrails.
- The command includes the OpenAPI check and whitespace diff check.
- The command includes race coverage for the concurrency-heavy packages without
  making normal local validation unusably slow.
- An architecture check prevents `internal/server` from importing TUI packages.
- README or Loop Factory docs name when to run the new validation command.
- No generated artifacts or dependency caches are committed.

## Out Of Scope

- Adding a full metrics/tracing stack.
- Requiring every fuzz target on every normal CI run.
- Adding a heavy lint dependency unless stdlib/native checks are insufficient.
