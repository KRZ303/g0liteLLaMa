---
id: litert-native-artifact-provenance-platforms
title: Repair LiteRT artifact provenance and validate platform builds
status: accepted
agent: codex
work-unit: WU-09
verification:
  - go test ./scripts -count=1
  - python3 scripts/check-litert-v015-source-contract.py "$LITERT_LM_V015_SOURCE"
  - git diff --check
---
# Repair LiteRT Artifact Provenance And Validate Platform Builds

## Goal

Produce publication-ready native embedding artifacts with correct provenance, licenses, hashes, and platform evidence.

## Dependencies

- WU-03 must select the production embedding route.
- WU-04 through WU-08 must finish their applicable runtime acceptance.

## Scope

- Bazel version provenance capture
- macOS native embedding artifact
- Accelerator-library packaging or discovery contract
- Linux native artifact
- Windows native artifact
- Artifact manifests, licenses, notices, URLs, and SHA-256 values
- Native artifact documentation

## Requirements

- WHEN provenance is captured, THE SYSTEM SHALL record the Bazel version used inside the pinned LiteRT-LM checkout.
- WHEN the macOS artifact is rebuilt, THE SYSTEM SHALL bind every source, overlay, tool, dependency, and output hash.
- WHEN GPU support is advertised, THE SYSTEM SHALL package accelerator libraries or document a verified discovery contract.
- WHEN Linux or Windows artifacts are built, THE SYSTEM SHALL validate them on their native platforms.
- WHEN an artifact is packaged, THE SYSTEM SHALL include required licenses and complete third-party notices.
- WHEN publication is authorized, THE SYSTEM SHALL publish immutable URLs and SHA-256 values.
- IF publication is not authorized, WHEN artifacts are ready, THE SYSTEM SHALL stop before upload and report the exact publication handoff.
- THE SYSTEM SHALL NOT publish the retained fixture artifact with incorrect Bazel provenance.

## Acceptance Criteria

- Bazel provenance records the actual pinned build version.
- macOS, Linux, and Windows artifacts each have native validation evidence.
- GPU loader behavior is self-contained or documented and verified.
- Every artifact has a manifest, license set, notices, size, and SHA-256 value.
- Published URLs exist only after explicit publication authority.
- Generated artifacts remain outside Git.

## Out Of Scope

- Desktop signing, notarization, updater, or store publication.
- Changing the selected production embedding architecture.
- The final repository gate.

# Grill Gate

- Correct provenance is mandatory before publication.
- Platform-native validation cannot be replaced by cross-compilation.
- The publication destination and publication authority remain open.
- No commit, push, upload, or release publication is authorized.
