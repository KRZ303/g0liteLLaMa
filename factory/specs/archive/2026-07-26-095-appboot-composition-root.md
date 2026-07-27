---
id: appboot-composition-root
title: Collapse the two composition roots into internal/appboot
status: archived
agent: claude
verification:
  - go build ./... && (cd tui && go build ./...)
  - go test ./... -count=1
  - go test -race ./...
  - scripts/runtime-backend-e2e.sh
  - scripts/build-release.sh dist
  - python3 scripts/check-architecture.py
  - scripts/validate.sh
---

# Collapse The Two Composition Roots Into internal/appboot

## Review Source

`fixes.md` appendix A1, promoted by `opusreview.md`. The promotion is not
theoretical: F1 was applied to `pkg/coreboot` and to the ordering in
`cmd/g0litellama/main.go`, but the stdout-tee half never landed in the second
root. The gap survived the implementing subagent, the main-thread diff review,
and every gate; it took a separate area review to find, and was fixed in
`d12c343`. The `// keep in sync with pkg/coreboot` markers are load-bearing in
two places today.

## Goal

One boot sequence, one place to change it.

## Dependencies

- None. Do this before `boot-package-test-depth` so the tests are written once.

## Scope

- new `internal/appboot`
- `pkg/coreboot/coreboot.go` (675 lines) reduced to a thin public facade
- `cmd/g0litellama/main.go` (802 lines) reduced to flag parsing plus a call
- the 15 same-named helper functions duplicated across the two files
- `scripts/check-architecture.py` if a new boundary rule is warranted

## Requirements

- WHEN either entry point boots the core, THE SYSTEM SHALL execute a single
  shared sequence in `internal/appboot`, parameterized by the differences that
  are genuinely mode-specific.
- WHEN the boot emits a readiness record, THE SYSTEM SHALL reserve stdout for
  the readiness protocol and tee runtime output to stderr, and SHALL start the
  default runner after readiness is written. This behaviour is the F1 fix and
  must survive the move unchanged, expressed once.
- WHEN the boot does not emit a readiness record, THE SYSTEM SHALL keep the
  current foreground behaviour: runtime output on stdout, synchronous runner
  start before serving. Three real-runtime smoke tests depend on this; see the
  F1 note in `opusreview.md`.
- WHEN the refactor is complete, THE SYSTEM SHALL contain no
  `keep in sync with pkg/coreboot` markers.
- `pkg/coreboot` remains the public package; its exported surface SHALL NOT
  change.

## Acceptance Criteria

- No behavioural diff: the full existing test suite passes unchanged, including
  `scripts/runtime-backend-e2e.sh` and the sidecar lifecycle tests.
- A test asserts the readiness-emitting path writes only the readiness record to
  stdout, and a test asserts the foreground path still tees runtime output to
  stdout. Both must exercise the shared code, not two copies.
- `grep -rn "keep in sync" cmd/ pkg/ internal/` returns nothing.
- Line count of `cmd/g0litellama/main.go` and `pkg/coreboot/coreboot.go`
  materially reduced; report before and after.
- `bun run e2e:tui` stays green — the TUI spawns one of these roots.

## Out Of Scope

- Changing the flag surface or any CLI behaviour.
- Adding boot-package test depth beyond what proves the move is behaviour
  preserving — that is the next spec.
