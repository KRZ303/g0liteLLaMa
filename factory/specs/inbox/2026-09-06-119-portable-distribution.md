---
id: portable-distribution
title: Prepare portable archives and verify native first-run distribution
status: inbox
dispatch: blocked
agent: codex
work-unit: WU-17
depends-on:
  - release-candidate-acceptance
verification:
  - go test ./scripts -count=1
  - scripts/build-release.sh dist
  - git diff --check
---
# Portable Distribution

## Goal And Activation Dependencies

Make the accepted WU-16 candidate usable on another machine.
Keep dispatch blocked until the candidate is accepted and target access is explicitly authorized.
Record the intended version, target architectures, private transfer or release destination, and upload authority before removing the block.
Source commit/push authority alone does not authorize release publication.

## Scope

Versioned core archives and SHA-256 manifests, using existing build scripts and native archive tools.
Native first-run checks with the Wails app on Windows and the headless core and browser on Linux.
Desktop packages on macOS and Windows where native acceptance completes.
README setup directions, artifact inventory, and concise distribution receipts.

## Requirements

- WHEN an archive is prepared, THE SYSTEM SHALL bind its version and SHA-256 to the accepted source candidate.
- THE SYSTEM SHALL package the declared binaries and instructions without models, runtimes, caches, credentials, or application data.
- WHEN archives are validated, THE SYSTEM SHALL verify their contents, extraction, checksums, and binary versions.
- WHEN a target is claimed as usable, THE SYSTEM SHALL verify native first-run behavior on that target.
- THE SYSTEM SHALL distinguish Windows x64 emulation from native architecture execution.
- WHEN a Linux target is claimed as usable, THE SYSTEM SHALL verify the embedded web UI against the headless core on that Linux target.
- WHEN source setup is documented, THE SYSTEM SHALL preserve architecture, glibc/musl, runtime, model, and `uv` prerequisites.
- WHEN installation or uninstall runs, THE SYSTEM SHALL preserve external application data and model files.
- WHEN upload is authorized, THE SYSTEM SHALL verify remote artifact hashes and links after publication.

## Acceptance Criteria

- Core archives and a SHA-256 manifest exist for the declared distribution targets.
- Archive names, binary versions, source revision, and checksums agree.
- Fresh Windows app and Linux browser runs prove launch, setup, one supported inference path, and clean shutdown on the declared architectures.
- Claimed desktop targets pass native build/package, installed lifecycle, and user-data preservation checks.
- Unaccepted architectures, unsupported runtime combinations, and unavailable desktop packages are explicitly excluded.
- The receipt records each target environment and every native command/result.
- The README offers a tested first-run path without implying runtimes or models are bundled.
- Authorized private transfer or publication is verified; unauthorized upload is not performed or claimed complete.
- Independent review accepts the artifact and evidence inventory, with cleanup complete.

## Out Of Scope

Signing/notarization, automatic updates, store submission, new runtime support, WU-13, and hosting automation.
Add those only under a separate product request.
Do not start VMs, install tools, accept model terms, or use credentials without applicable authority.

# Grill Gate

The roadmap prioritizes trusted private distribution over a new release platform.
Use native archive tools and existing builders before adding dependencies.
Keep generated artifacts outside Git and commit only source/docs and concise receipts.
Activation requires accepted WU-16, declared targets, target-operation authority, and a chosen distribution method.
When later execution is explicitly authorized, reuse that scope; ask only for missing authority.
Upload still requires the explicit authority specified in this unit's activation dependencies.
