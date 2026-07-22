---
id: supervisor-windows-commandline-escaping
title: Supervisor preserves Windows paths in command-line parsing
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Supervisor Preserves Windows Paths In Command-Line Parsing

## Grill Gate

- Decision: treat this as `P3-3` from the verified supervisor/runtime review.
- Decision: fix the parser narrowly; do not introduce a shell parser
  dependency.
- Assumption: Windows backslashes in executable and model paths must survive
  argument parsing unchanged.

## Goal

Prevent supervisor command-line parsing from corrupting Windows paths by
treating backslashes as generic escape characters.

## Scope

This slice owns the supervisor command-line argument parser and tests.

## Acceptance Criteria

- Windows-style paths such as `C:\models\file.litertlm` survive parsing with
  backslashes intact.
- Quoted arguments still support the minimal escaping already needed by current
  tests.
- Unix-style paths and existing CLI option parsing remain unchanged.
- Add table tests for Windows paths, quoted paths with spaces, and existing
  supported escape behavior.
- If parser behavior is documented in `API.md` or README examples, update the
  docs.

## Out Of Scope

- Full shell compatibility.
- PowerShell-specific parsing.
- Replacing all runner config with structured fields.
