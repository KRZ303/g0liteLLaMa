---
id: supervisor-snapshot-alias-isolation
title: Supervisor runner snapshot alias isolation
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Supervisor Snapshot Alias Isolation

## Grill Gate

- Decision: snapshot callers must not be able to mutate supervisor-owned
  runner fields through slice or map aliases.
- Decision: preserve the existing `supervisor.RunnerSnapshot` and
  `server.RunnerSnapshot` type boundary in this slice.
- Assumption: cloning small command and capability collections is cheap enough.

## Goal

Make supervisor and server runner snapshots safe value snapshots by cloning all
mutable fields before returning them across package boundaries.

## Scope

This slice owns snapshot cloning in `internal/supervisor` and conversion into
`internal/server` response types from `cmd/g0litellama`.

## Acceptance Criteria

- `Supervisor.Runner` returns a snapshot whose `Command` and `Capabilities`
  can be mutated by the caller without affecting later supervisor snapshots.
- `Supervisor.Snapshot` returns runners with cloned mutable fields.
- The main server adapter clones mutable runner snapshot fields when converting
  supervisor snapshots to server snapshots.
- Existing route map cloning stays intact.
- Add tests proving caller mutation of returned snapshots does not affect
  subsequent `Runner`, `Snapshot`, or HTTP-visible runner snapshots.
- Do not introduce a shared types package in this slice.

## Out Of Scope

- Runner lifecycle behavior changes.
- Server/store type deduplication.
- Large supervisor file splitting.
