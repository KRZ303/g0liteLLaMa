---
id: runner-snapshot-type-boundary-review
title: Deferred runner snapshot type boundary review
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Deferred Runner Snapshot Type Boundary Review

## Grill Gate

- Decision: this deferred item should be evaluated before adding any shared
  `internal/types` package.
- Recommended default: keep package-local types unless a tiny shared type
  removes real duplication without weakening boundaries.
- Assumption: fixing mutable aliasing has higher priority than type dedupe and
  may already reduce the pain.

## Goal

Decide whether runner snapshot duplication should remain an intentional
boundary or become a shared type, then make the smallest code/doc change that
settles the finding.

## Scope

This slice owns the relationship among `supervisor.RunnerSnapshot`,
`server.RunnerSnapshot`, and `store.RunnerSnapshot`.

## Acceptance Criteria

- Inspect all runner snapshot definitions and conversions.
- If a shared type can remove duplication without import cycles, API churn, or
  weaker package ownership, introduce the smallest shared definition.
- If shared typing would make boundaries worse, keep separate types and add a
  short code comment near the conversion boundary explaining why.
- Preserve JSON output and public API behavior exactly.
- Add or update tests only where conversions changed.
- Do not combine this with snapshot alias isolation unless that spec is already
  active and explicitly owns the same code.

## Out Of Scope

- Broad `internal/types` package for unrelated concepts.
- Renaming public JSON fields.
- Store schema changes.
