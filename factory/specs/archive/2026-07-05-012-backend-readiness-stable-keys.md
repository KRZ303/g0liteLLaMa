---
id: backend-readiness-stable-keys
title: Backend readiness keeps stable capability keys
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Backend Readiness Keeps Stable Capability Keys

## Grill Gate

- Decision: treat this as `P2-5` from the verified supervisor/runtime review.
- Decision: keep capability keys stable and put detected CUDA versions in
  metadata.
- Assumption: callers should not have to know whether the probe renamed `cuda`
  to `cuda12` or `cuda13`.

## Goal

Stop backend readiness probes from mutating capability keys in a way that makes
later exact-match selection fail.

## Scope

This slice owns backend readiness probe result naming and selection in
`internal/backendreadiness`.

## Acceptance Criteria

- GPU/CUDA capability entries use stable keys across probe and selection code.
- CUDA or accelerator version details are stored as metadata, not as a
  replacement for the generic capability key.
- Existing exact-match selection tests are updated or expanded to cover CUDA
  version metadata.
- Backward compatibility is handled for existing `runtime-config/backends.json`
  files with versioned CUDA keys.
- Add a regression test where a CUDA probe result remains selectable by the
  expected generic backend key.

## Out Of Scope

- New hardware probes.
- Runtime installation.
- Performance benchmarking.
