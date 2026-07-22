---
id: litert-executable-path-resolution
title: LiteRT executable resolution avoids implicit CWD search
status: active
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# LiteRT Executable Resolution Avoids Implicit CWD Search

## Grill Gate

- Decision: treat this as `P2-7` from the verified supervisor/runtime review.
- Decision: keep explicit configured executable paths and trusted install
  search paths; avoid implicit current-directory execution.
- Assumption: resolving `litert-lm` from CWD is not needed for normal installs.

## Goal

Prevent accidental or malicious execution of a `litert-lm` binary from the
current working directory.

## Scope

This slice owns LiteRT executable discovery paths used by configuration,
supervisor launch, and multimodal code paths.

Relevant files:

- `internal/litert/litert.go`
- `cmd/g0litellama/main.go`
- `internal/litert/*_test.go`
- `cmd/g0litellama/*_test.go`

## Acceptance Criteria

- Executable resolution does not prepend or implicitly trust the current
  working directory.
- Explicit user-provided executable paths continue to work, including relative
  paths only when intentionally resolved by the caller and covered by tests.
- Trusted repo-local/runtime install directories still resolve as before.
- Add a regression test that places a fake executable in CWD and proves it is
  not selected implicitly.
- Error messages still tell the user how to configure a valid runtime binary.

## Out Of Scope

- Runtime download/install redesign.
- Code signing.
- Removing user-configured executable overrides.
