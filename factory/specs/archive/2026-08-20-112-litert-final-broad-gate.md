---
id: litert-final-broad-gate
title: Run the final LiteRT repository and physical-runtime gate
status: accepted
agent: codex
work-unit: WU-10
verification:
  - scripts/validate.sh
  - bash -n configure.sh install.sh launch-g0litellama.sh clean.sh
  - go test ./...
  - G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
  - bun run e2e:tui
  - scripts/build-release.sh dist
  - python3 -m unittest tests.test_loop_factory
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Run The Final LiteRT Repository And Physical-Runtime Gate

## Goal

Run one complete acceptance gate after WU-03 through WU-09 are review-ready.

## Dependencies

- WU-03 through WU-09 must have terminal review dispositions.
- The worktree must contain only the intended LiteRT change set.

## Scope

- Repository guardrails
- Go tests
- Physical runtime and backend E2E
- Rendered TUI E2E
- Release artifact build
- Loop Factory tests
- OpenAPI validation
- Whitespace and diff validation

## Requirements

- WHEN the gate starts, THE SYSTEM SHALL record the exact Git revision and worktree state.
- WHEN real-runtime E2E runs, THE SYSTEM SHALL require configured physical combinations.
- WHEN a real-runtime combination skips, THE SYSTEM SHALL NOT count it as acceptance.
- WHEN any gate fails, THE SYSTEM SHALL preserve the first decisive failure and stop final acceptance.
- WHEN generated artifacts are created, THE SYSTEM SHALL keep them outside Git.
- THE SYSTEM SHALL run each listed verification command against the same candidate revision.

## Acceptance Criteria

- Every frontmatter verification command exits zero.
- Real LiteRT combinations run physically and do not skip.
- The final report records command, duration, exit status, and decisive result.
- The repository contains no generated runtime, model, cache, binary, log, or trace.
- A failed gate returns the affected work unit for repair instead of weakening acceptance.

## Out Of Scope

- New implementation work.
- Changing requirements during the gate.
- Publication or deployment.

# Grill Gate

- This is the single final broad gate.
- Earlier focused evidence may be reused only when the candidate revision preserves its covered files.
- No commit or push is authorized.

# Gate Evidence

## Candidate

- Candidate HEAD: `8e36da9a4ecf01f5cc99997d07dbb7fd5da3ae7d`.
- Implementation diff fingerprint command: `/usr/bin/git diff --binary HEAD -- internal/appboot/appboot.go internal/appboot/appboot_test.go | /usr/bin/shasum -a 256`; output: `0bfad58182ebfdd3a8a07c29f355ef7a6b882c91c749dab97c7bd1fcc6d94b23`.
- The prior hash was a transformed RTK-output transcription. No product file or gate candidate changed.
- Modified paths: `internal/appboot/appboot.go` and `internal/appboot/appboot_test.go`.
- Untracked paths: `factory/specs/active/2026-08-20-112-litert-final-broad-gate.md` and `factory/specs/inbox/2026-08-20-113-litert-final-requirement-audit.md`.

## Verification

- `scripts/validate.sh` took 112.785s and exited 0. All validation passed.
- `bash -n configure.sh install.sh launch-g0litellama.sh clean.sh` took 0.000002875s and exited 0. All scripts passed syntax validation.
- `go test ./...` took 0.88s and exited 0. All Go packages passed.
- `G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh` attempt 1 took 1.018s and exited 1. The decisive result was `backend config has no working:true combos`.
- Attempt 1 ran zero combinations because the signed backend evidence had expired.
- `G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh` attempt 2 took 130.57s and exited 0. No combination skipped.
- Attempt 2 produced GPU `G0LITELLAMA_PROBE_OK` evidence.
- Attempt 2 kept the CPU at six threads before and after restart.
- Attempt 2 produced the expected Darwin unsupported error for the NPU combination.
- `bun run e2e:tui` took 42.36s and exited 0. All 46 tests passed, with zero skipped.
- `scripts/build-release.sh dist` took 10.33s and exited 0. All six release targets built.
- `python3 -m unittest tests.test_loop_factory` took 0.160502209s and exited 0. All four tests passed.
- `python3 scripts/check-openapi.py` took 0.00000625s and exited 0. OpenAPI validation passed.
- `git diff --check` took 0.035195s and exited 0. No whitespace errors were found.

## Physical Evidence Fingerprints

- Refreshed backend configuration SHA-256: `fc5aeb98fe5d579fe73e180947c54c7987dfa5b838e4307550c17c1e469dd214`.
- Model SHA-256: `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c`.
- Runtime SHA-256: `a40839699750db1ef16f58c3eb034f2a21f682b152b20099c08981b6419f005b`.

## Evidence And Cleanup

- Evidence remains outside the repository at `$HOME/Library/Caches/g0litellama-wu10/expired-backends-before-refresh-c647240e.json`.
- Evidence remains outside the repository at `$HOME/Library/Caches/g0litellama-wu10/gate-01-retry.log`.
- Evidence remains outside the repository at `$HOME/Library/Caches/g0litellama-wu10/sidecar-diagnostic.log`.
- Generated TUI evidence remains outside the repository at `$HOME/Library/Caches/g0litellama-wu10/generated-tui-gate-05`.
- Generated release evidence remains outside the repository at `$HOME/Library/Caches/g0litellama-wu10/generated-dist-gate-06`.
- The failed forced-real attempt remains preserved before the successful retry.
- No generated runtime, model, cache, binary, log, or trace remains in the repository.
- No gate-created process survives cleanup.
