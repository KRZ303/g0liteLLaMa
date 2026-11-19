---
id: review-remediation
title: Remediate whole-project review findings
status: accepted
dispatch: ready
agent: opencode
work-unit: WU-18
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
- Desktop shell implementation remains outside WU-18; the Wails migration is complete.
- Verify changed web states through the current Wails development shell.
- The diff contains no unrelated user changes and `git diff --check` passes.

## Out Of Scope

Desktop/Wails code, release publication, new runtime or model support, and low-priority refactors that do not change correctness or security.


## November 7 Review Acceptance

Independent non-mutating review accepted all nine recorded criteria for the reviewed working-tree candidate.
The [maintenance receipt](../../../docs/maintenance-execution-20261107.md) maps each requirement and acceptance criterion to source, tests, contracts, and evidence.
Its source manifest covers 506 files and has SHA-256 `16e4daa60538f959c00d1f337406ba0a6528d8b944b94f1d8b2690094e3ee45e`.
The same reviewer rechecked malformed/oversized SSE recovery, replacement-monitor ordering, and shared HTTP shutdown cancellation.
Root/TUI/Wails checks, required races, 78 web unit tests, 61 browser tests, and 47 rendered TUI tests passed.
Current Wails development and final packaged inspection passed within the declared macOS arm64 scope.

The October 28 original inventory was not recovered from Git or scoped Codex history.
Dispositions are reconstructed; this acceptance does not attest to unseen original findings.
The follow-up request explicitly authorized archival after independent acceptance.
The spec is accepted and archived on November 7.
No successor was staged, and WU-13/WU-17 remain blocked.
Separate dependency/runtime maintenance does not expand this spec's product scope.


## Archival Receipt

The follow-up request authorized archival, the roadmap update, and committing and pushing all maintenance changes.
The accepted 506-file source manifest remained unchanged before archival.
Queue tests and whitespace checks passed after the lifecycle update.
WU-13 and WU-17 retain their explicit dispatch blocks.
The missing original inventory remains a recorded provenance limit.
