---
id: parser-fuzz-harness
title: Add fuzz harnesses for hand-rolled command and WebSocket parsers
status: archived
agent: codex
verification:
  - go test ./internal/supervisor -run TestSplitCommandLine -count=1
  - go test ./internal/server -run 'TestWebSocket|Test.*Frame' -count=1
  - go test ./internal/supervisor -run=^$ -fuzz=FuzzSplitCommandLine -fuzztime=10s
  - go test ./internal/server -run=^$ -fuzz=FuzzReadClientTextFrame -fuzztime=10s
  - git diff --check
---

# Add Fuzz Harnesses For Hand-Rolled Command And WebSocket Parsers

## Review Source

`fable-last-words.md` recommends fuzz coverage for `splitCommandLine` and
`readClientTextFrame`.

## Grill Gate

- Decision: add small Go fuzz tests using the standard toolchain.
- Decision: seed the fuzzers with existing table-test cases and malformed edge
  cases; do not add third-party generators.
- Decision: keep fuzzing out of normal quick validation except for a short smoke
  command.

## Goal

Catch quote/escape and WebSocket frame parser edge cases in the two hand-rolled
parser paths.

## Scope

Relevant files:

- `internal/supervisor/command.go`
- `internal/supervisor/*_test.go`
- `internal/server/websocket_frame.go`
- `internal/server/*websocket*_test.go`

## Requirements

- WHEN fuzzing command lines, THE SYSTEM SHALL never panic and SHALL either
  return a parsed argv or a clear parse error.
- WHEN fuzzing WebSocket frames, THE SYSTEM SHALL never panic and SHALL reject
  unmasked, oversized, fragmented, unsupported, and malformed frames cleanly.
- WHEN seed corpora are added, THE SYSTEM SHALL keep them small and source-like,
  not generated bulk artifacts.

## Acceptance Criteria

- `FuzzSplitCommandLine` exists with seeds for Windows paths, quotes, escapes,
  whitespace, and unterminated quotes.
- `FuzzReadClientTextFrame` exists with seeds for valid masked text, close
  frame, unsupported opcode, unmasked frame, extended length, and truncated
  payload.
- Fuzz targets assert invariants and avoid brittle exact output checks for
  random input.
- Short `-fuzztime=10s` smoke commands pass.
- No large generated corpus is committed.

## Out Of Scope

- Running fuzzers in every normal local validation command.
- Replacing the parsers.
- Supporting unsupported WebSocket extensions.
