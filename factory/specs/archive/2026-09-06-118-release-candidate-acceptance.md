---
id: release-candidate-acceptance
title: Accept one declared release candidate with current evidence
status: accepted
agent: codex
work-unit: WU-16
depends-on:
  - desktop-contract-alignment
verification:
  - scripts/validate.sh
  - bun run e2e:tui
  - bun run web:check
  - bun run web:test
  - bun run web:build
  - bun run web:e2e
  - bun run desktop:check
  - cargo test --manifest-path desktop/src-tauri/Cargo.toml
  - scripts/desktop-lifecycle-e2e.sh
  - G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
  - scripts/build-release.sh dist
  - python3 -m unittest tests.test_loop_factory
  - git diff --check
---
# Release Candidate Acceptance

## Goal And Dependencies

Accept one settled source candidate after WU-15 is accepted and archived.
Use the existing verification tools; do not create another acceptance framework.
The initial candidate covers the native macOS host and its configured supported runtimes.
Cross-built targets receive build evidence only; WU-17 owns additional native first-run acceptance.
Confirm host, runtime, model, and operation authority before starting physical checks.

## Requirements

- WHEN verification starts, THE SYSTEM SHALL record one clean candidate SHA and its declared target/capability scope.
- WHEN builds and checks run, THE SYSTEM SHALL bind results to that candidate and immutable runtime/model identities.
- WHEN source changes during acceptance, THE SYSTEM SHALL identify the new candidate and invalidate affected results.
- THE SYSTEM SHALL distinguish native execution, fixture checks, cross-compilation, and unsupported capability boundaries.
- WHEN a required physical combination skips or falls back, THE SYSTEM SHALL leave that capability unaccepted.
- THE SYSTEM SHALL record fresh UI, packaged lifecycle, startup, memory, and bundle-size evidence.
- THE SYSTEM SHALL preserve historical LiteRT receipts without rerunning WU-12 solely because old text says pending.
- THE SYSTEM SHALL NOT require WU-13 capabilities for the declared supported candidate.

## Native And Measurement Checks

Build the native macOS bundle with `scripts/build-desktop.sh dist` and the resolved native Rust target as its second argument.
Run `scripts/desktop-packaged-smoke.sh` with that target and the exact staged `.app` path.
Inspect native tray/window behavior, OS warnings, and VoiceOver order through the supported desktop verification flow.
Record pending manual observations as incomplete acceptance, never assumed passes.
Inspect the finished UI through live Tauri MCP and refresh affected screenshots if a repair changed visible behavior.

Remeasure JS/CSS bytes and three native process starts using the existing desktop acceptance methodology.
Report measurements and existing soft targets without inventing retrospective pass thresholds.
Use isolated synthetic storage to measure action/event growth, append cost, and replay at increasing history sizes.
Record workload sizes, timings, and whether snapshot pruning leaves actions/events retained.
Do not prune production history or optimize collision queries during this measurement step.
Record a follow-up decision if measured capacity costs justify retention or query changes.

## Acceptance Criteria

- Every required command and native observation has a result tied to the declared candidate.
- Physical checks refresh application-managed probe evidence as needed before freezing their inputs.
- No stale probe, selected-runtime mismatch, or typed-unavailable result substitutes for supported inference.
- The receipt distinguishes the tested source SHA from any later evidence-only commit.
- `docs/desktop-acceptance.md`, README measurements, and the roadmap reflect fresh evidence and explicit limitations.
- Required failures receive focused repair and independent recheck before acceptance.
- No task-created process, listener, or temporary artifact remains.
- Independent review accepts the declared candidate scope; additional platforms remain unclaimed.

## Out Of Scope

Release upload, signing, updater work, VM provisioning, runtime upgrades, WU-13, and retention implementation.

# Grill Gate

The approved roadmap requires one candidate with honest scope, not every hypothetical backend or platform.
Use existing gates and measurements. Obtain new authority only for operations outside the authorized execution scope.
Archive only after required evidence passes. Commit receipts separately if they follow the tested source commit.
When later execution is explicitly authorized, reuse that scope; ask only for missing authority.

## September 26 Candidate Declaration

The clean candidate is `a1be33b069d09a48b20290b9145bb370472b898e` on `main`.
WU-15 was accepted and archived before this unit activated.
The initial scope covers native macOS 26.6.2 arm64 on the Apple M2 Pro and its configured supported runtimes.
The candidate excludes WU-13 capabilities and native Windows/Linux acceptance.
Later changes in this unit are evidence and queue records unless a repair requires a replacement source candidate.
No push or publication is authorized.

## September 26 Verification Receipt — Accepted

All required automated commands passed on the declared candidate code.
The first run included only task-owned queue and roadmap metadata changes.
Those records were preserved outside the checkout before native builds and physical checks, then restored afterward.
No product source file changed during acceptance.
The rebuilt release binary and packaged sidecar both report the exact candidate and `vcs.modified=false`.
Both physical runtime receipts record the full clean source SHA without a dirty suffix.

### Completed Evidence

- Validator passed, including Go/race, OpenAPI, architecture, and 20 Python tests.
- Rendered TUI: 47/47; web unit tests: 65/65; browser E2E: 60/60.
- Svelte, web build, desktop configuration, TypeScript, and six bridge tests passed.
- Rust: 20/20; standalone Loop Factory: 18/18; whitespace check passed.
- The six CLI/TUI target pairs built with the candidate SHA as their version.
- Native macOS `.app` and `.dmg` builds passed on the clean candidate.
- Packaged app/CLI launch, single instance, and shell-crash cleanup passed.
- Automated lifecycle checks passed and explicitly reported `UI_REQUIRED` afterward.
- Fresh Tauri inspection found all five workspaces connected without document overflow at 1440x917 logical pixels and 2x scale.
- Expired probe records were replaced only in an isolated configuration using the existing installed LiteRT generation and canonical model.
- Forced real-runtime E2E: 66 passes, zero failures, zero skips.
- GPU main and CPU six-thread checks served requests before and after restart; private-cache checks and cleanup passed.
- NPU remained typed-unavailable on macOS; audio refusals do not establish audio comprehension.

The [desktop receipt](../../../docs/desktop-acceptance.md) records exact commands, runtime/model hashes, artifacts, timestamps, measurements, and exclusions.
Generated artifacts and deliberate raw evidence remain under ignored `dist/` paths.
No generated artifact or private signing key is staged for Git.

### Measurements And Decisions

Three native process starts measured 5,652.99, 5,162.54, and 5,153.49 milliseconds to the owned Go listener.
Median combined RSS was 114.2 MiB five seconds after the listener observation.
The startup median exceeds the existing 300–650 ms soft target; the receipt does not label that result passing.
The unlocked follow-up measured a 5,910.25 ms median with the same staged binaries and methodology.
Phase samples locate most of the delay after sidecar creation and before listener bind.
Source inspection found synchronous model checksums in catalog creation before listener bind.
An unchanged sidecar sample confirmed model reads and SHA-256 work before the listener existed.
Retain the candidate with this soft-target miss; defer startup optimization while preserving checksum verification before model use.
JS/CSS measured 454,984 raw bytes and 114,028 gzip-9 bytes; fonts were excluded.

The isolated storage workload covered 1,000, 5,000, and 10,000 fixed-size actions and events.
At 10,000, default-cadence dispatch median/p95 were 20/21 microseconds and full-tail replay took 11 milliseconds.
A separate forced-flush control pruned snapshots to revisions 7,000–10,000 while retaining every action and event.
The results do not justify rewriting collision queries.
Retention needs a defined old-revision replay policy before production history can be removed.
No production history was pruned.

### Review And Stop Boundary

The user unlocked the Mac for native verification.
Native staged-release resizing, minimum bounds, and Close-to-hide behavior passed; no OS launch warning appeared for this local build.
VoiceOver was enabled and keyboard focus order was observed.
Native automation cannot expose the tray menu or VoiceOver captions through its available app controls.
The user received the tray Show/Hide/Show, spoken Dashboard/Chat/Benchmarks/Resources/System order, and tray Quit checklist.
The user replied `accepted`; these are user-observed results.
Independent process checks confirmed controller and sidecar exit, listener removal, and VoiceOver restoration to its original off state.
Independent review accepted the declared macOS arm64 candidate scope on September 26.
Accepted inference covers configured LiteRT CPU/GPU text generation and the main-model rerank adapter.
Audio comprehension, NPU, dedicated LiteRT reranking, native Windows/Linux, and downloaded Gatekeeper behavior remain unaccepted.
The required default lifecycle gate passed; its optional interactive `--ui` flow remains uncompleted.
A temporary bundle adaptation failed before fixture readiness and establishes no acceptance.
Direct staged-release observations can satisfy the native criteria alongside the default lifecycle gate.

WU-16 is accepted and archived.
Its evidence-only acceptance commit follows tested source `a1be33b069d09a48b20290b9145bb370472b898e`.
WU-17 remains inactive until WU-16 passes and its target-operation and distribution prerequisites are recorded.
WU-13 retains its external block.
No push or publication occurred.

Earlier task applications, sidecars, probe processes, inference runners, test helpers, and listeners were stopped.
The release session and task settings windows exited after the user observations.
Task registries, databases, private keys, runner configuration, and model-adjacent cache roots were removed.
The receipt keeps deliberately retained build and verification artifacts separate from temporary process state.
