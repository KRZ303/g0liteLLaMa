---
id: linux-release-target
title: Build a Linux release artifact or make install.sh say it cannot
status: archived
agent: claude
verification:
  - scripts/build-release.sh dist
  - go test ./scripts/... -count=1
  - bash -n configure.sh install.sh launch-g0litellama.sh clean.sh
  - go test ./...
  - scripts/validate.sh
---

# Linux Release Target

## Review Source

`opusreview.md` P2-10.

## Goal

A Linux user running `install.sh` either gets a binary or gets told clearly
that they will not.

## Dependencies

- None.

## Scope

- `scripts/build-release.sh`
- `scripts/release_artifacts_test.go`
- `install.sh`
- `README.md` platform support section

## Requirements

- WHEN the release script builds artifacts, THE SYSTEM SHALL either include
  `linux/amd64` and `linux/arm64` or SHALL document the omission. Today it
  builds darwin and windows only, and `release_artifacts_test.go` ratifies that
  list — while `install.sh` has apt, dnf, and pacman branches and ends by
  calling the release script, so a Linux user gets a successful run and no
  binary.
- WHEN Linux targets are added, THE SYSTEM SHALL keep the artifact naming
  scheme consistent with the existing targets.
- WHEN a platform is unsupported, `install.sh` SHALL fail loudly at the top
  rather than succeeding with no output artifact.
- WHEN release binaries are built, THE SYSTEM SHALL stamp a version via
  `-ldflags -X`. There is no version stamping today, so a shipped binary cannot
  report what it is.

## Acceptance Criteria

- Decide and state which way this goes: add Linux, or remove the Linux install
  branches. Adding is preferred — the code is portable Go and the supervisor
  already has a `_unix` path.
- `scripts/build-release.sh dist` produces the agreed target set;
  `release_artifacts_test.go` asserts exactly that set.
- A test asserts `install.sh` exits non-zero on a platform with no artifact.
- A built binary reports its version.
- Nothing under `dist/` is committed except `dist/README.md`.

## Out Of Scope

- Packaging (deb, rpm, AUR).
- CI configuration; the repo has none today.
