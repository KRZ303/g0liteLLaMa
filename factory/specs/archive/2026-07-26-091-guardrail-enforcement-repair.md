---
id: guardrail-enforcement-repair
title: Repair the architecture and OpenAPI guardrails so they check what they claim
status: archived
agent: claude
verification:
  - python3 scripts/check-architecture.py
  - python3 scripts/check-openapi.py
  - scripts/validate.sh
  - go test ./...
  - python3 -m unittest tests.test_loop_factory
---

# Repair The Architecture And OpenAPI Guardrails

## Review Source

`opusreview.md` P1-1 and P1-2. Both were verified directly against the scripts
by the main thread, not inferred.

## Goal

The two scripts `AGENTS.md` designates as the enforcement mechanism for its
rules must actually fail when those rules are broken.

## Dependencies

- None. This is first in the recommended order because every other rule in
  `AGENTS.md` depends on these two gates being real.

## Scope

- `scripts/check-architecture.py`
- `scripts/check-openapi.py`
- `internal/server/routes.go` (read, or a small exported accessor / generator)
- `scripts/validate.sh`
- new tests for the scripts
- `AGENTS.md` only if the documented command set changes

## Requirements

- WHEN `check-architecture.py` scans a module, THE SYSTEM SHALL walk every
  `.go` file recursively, not only the top-level directory. Today
  `server_shared_contract_violations`, `operation_bypass_violations`, and
  `launch_ownership_violations` use non-recursive `glob("*.go")` at
  `scripts/check-architecture.py:164`, `:180`, and `:194`, so `tui/apidata`,
  `tui/clientstate`, `tui/shapes`, and `tui/cmd` are entirely unguarded.
- WHEN a directory must be excluded from a scan, THE SYSTEM SHALL exclude it by
  an explicit named list, not by relying on glob depth.
- WHEN `check-openapi.py` runs, THE SYSTEM SHALL derive the authoritative route
  set from Go source — `nativeRouteSpecs()` in `internal/server/routes.go` and
  the OpenAI-surface registrations — and diff both `API.md` and
  `docs/openapi/g0litellama.openapi.json` against it. Today the script reads no
  Go source at all and only compares the two documents to each other.
- WHEN a route exists in the OpenAPI document but not in Go, THE SYSTEM SHALL
  fail. The current comparison is one-directional, so stale paths accumulate
  silently.
- WHEN either script fails, THE SYSTEM SHALL name the offending file, symbol or
  route path in the failure message.

## Acceptance Criteria

- A test proves the recursive scan catches a violation planted in a
  subpackage (for example a `catalog.Download` call in `tui/clientstate/`) that
  the current script passes. Prove the pre-fix script reports `ok` on the same
  input.
- A test proves adding a route to `nativeRouteSpecs()` without touching
  `API.md` or the OpenAPI document fails `check-openapi.py`, and that the
  pre-fix script reports `ok`.
- A test proves removing a Go route while leaving it in the OpenAPI document
  fails.
- Both scripts pass against the tree as it stands — there are no live
  violations today, so a clean run is the expected result once the holes are
  closed. If the recursive scan does surface a real violation, fix the
  violation rather than widening the exclude list.
- Route extraction does not require building or running the server.

## Out Of Scope

- Generating the OpenAPI document from Go. Generation stays manual per
  `AGENTS.md`; this spec only makes the check authoritative.
- The three checks `scripts/validate.sh` omits relative to the `AGENTS.md`
  command list — tracked separately.
