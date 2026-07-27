---
id: boot-package-test-depth
title: Test depth for the shared boot package
status: archived
agent: claude
verification:
  - go test ./internal/appboot/... ./pkg/coreboot/... ./cmd/... -count=1
  - go test -race -count=2 ./internal/appboot/...
  - go test ./...
  - scripts/validate.sh
---

# Boot Package Test Depth

## Review Source

`fixes.md` appendix A3.

## Goal

The boot sequence — the single riskiest untested area in the repo before F1 —
has coverage proportional to its blast radius.

## Dependencies

- `appboot-composition-root` — mandatory. Writing these tests first means
  writing them twice.

## Scope

- `internal/appboot` tests
- `pkg/coreboot` facade tests
- `cmd/g0litellama` tests

## Requirements

- WHEN a boot step fails, THE SYSTEM SHALL be covered by a test asserting the
  documented outcome: fatal, or logged and continued. Runtime start failure in
  particular is non-fatal by design and that must be pinned.
- WHEN the listener cannot bind, THE SYSTEM SHALL fail with a clear message
  before any readiness record is written.
- WHEN boot is cancelled partway, THE SYSTEM SHALL release everything it
  acquired — no leaked listeners, goroutines, or child processes.
- WHEN `lifecycle.Close` runs, THE SYSTEM SHALL join the deferred runner start
  within its bound and SHALL close managed runners.
- Coverage of `internal/appboot` SHALL be reported before and after.

## Acceptance Criteria

- A test per boot step failure mode.
- A goroutine-leak assertion around a cancelled boot.
- A test proving `Close` joins the deferred runner-start goroutine rather than
  racing it — the bounded join added in F1.
- `go test -race -count=2 ./internal/appboot/...` clean.
- Report the coverage delta.

## Out Of Scope

- Behaviour changes. If a test reveals a real bug, report it and file it; fix
  it only if it is a one-line correction to behaviour the spec above already
  requires.
