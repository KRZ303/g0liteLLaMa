---
id: review-remediation
title: Remediate whole-project review findings
status: active
dispatch: ready
agent: opencode
work-unit: WU-18
depends-on: []
verification:
  - go test ./...
  - go test -race ./internal/supervisor/... ./internal/store/... ./internal/proxy/... ./internal/catalog/... ./internal/runtimeinstaller/...
  - bun run web:check
  - bun run web:test
  - bun run e2e:tui
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Review Remediation

## Goal

Fix the high and medium findings from the 2026-10-28 whole-project review without changing intended product behavior. Leave low-value cleanups until the listed acceptance criteria pass.

## Scope

- Supervisor lifecycle and restart correctness.
- Store replay, persistence, and optimistic concurrency.
- HTTP panic containment, rerank limits, credential stripping, media types, desktop session responses.
- Proxy and runtime hardening.
- TUI event-loop I/O and modal mouse routing.
- Web shell SSE resilience, palette freshness, chat persistence, task-triggered reloads.
- Contract docs, OpenAPI, scripts, and repository hygiene.

## Requirements

- WHEN a managed runner update fails filesystem cleanup, THE SYSTEM SHALL still stop the old health monitor and publish the new record.
- WHEN a user stops a runner during restart backoff, THE SYSTEM SHALL NOT restart it.
- WHEN store replay fails, THE SYSTEM SHALL NOT attach the event log to a fresh revision-0 bus.
- WHEN an operation handler panics, THE SYSTEM SHALL return a structured error to the client.
- WHEN a proxy request is forwarded, THE SYSTEM SHALL NOT forward client `Authorization`, `Proxy-Authorization`, or `Cookie`.
- WHEN a malformed event arrives on the SSE stream, THE SYSTEM SHALL NOT reconnect-replay it forever.
- WHEN a chat session operation runs in the TUI, THE SYSTEM SHALL NOT block the Bubble Tea event loop on network I/O.
- WHEN a visible TUI or web change lands, THE SYSTEM SHALL update the matching screenshot and UI report sections.

## Acceptance Criteria

- Supervisor, store, server, proxy, and runtime package tests pass, including race tests for the changed concurrency paths.
- Store replay failure leaves the process usable with either fail-closed startup or an in-memory bus with no attached backends.
- Credential stripping is consistent across global proxy, concrete runner, rerank, and WebSocket paths.
- OpenAPI and `API.md` describe the changed status codes, limits, and credential behavior; `scripts/check-openapi.py` passes.
- TUI tests and rendered E2E pass; the Update loop performs no network I/O for chat session paths.
- Web `svelte-check` and unit tests pass; palette dependencies and SSE callback isolation are covered.
- Desktop Tauri changes are excluded while the Wails migration is in progress.
- The diff contains no unrelated user changes and `git diff --check` passes.

## Out Of Scope

Desktop/Wails code, release publication, new runtime or model support, and low-priority refactors that do not change correctness or security.
