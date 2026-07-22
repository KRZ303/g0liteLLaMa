---
id: proxy-observation-truncate-sensitive-payloads
title: Proxy observation avoids storing full model payloads
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Proxy Observation Avoids Storing Full Model Payloads

## Grill Gate

- Decision: treat this as `P2-3` from the verified proxy/service review.
- Decision: keep observation useful, but store metadata and bounded samples
  instead of full prompt/completion chunks by default.
- Assumption: full model payload capture is sensitive and can bloat SQLite.

## Goal

Reduce privacy and storage risk from proxy observation events while preserving
enough metadata for debugging and TUI activity.

## Scope

This slice owns observed request/response payload shaping for proxy and
WebSocket proxy observation.

Relevant files:

- `internal/server/observe.go`
- `internal/server/websocket.go`
- `internal/tui/store/store.go`
- `internal/tui/store/sqlite/store.go`
- `API.md`

## Acceptance Criteria

- Observed proxy events do not persist full prompts, completions, streaming
  chunks, or model responses by default.
- Observation records include stable metadata such as route, model, status,
  duration, byte counts, and a bounded/truncated sample only if needed.
- Any debug-only full capture mode must be explicit and off by default.
- Add tests proving large prompts/stream chunks are truncated or omitted before
  persistence.
- Update `API.md` if observation payload fields change.

## Out Of Scope

- Removing proxy observation.
- Encrypting the SQLite store.
- External telemetry.
