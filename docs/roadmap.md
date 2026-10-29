# Project Roadmap

## Authority And Baseline

The user approved this path on September 6, 2026, after the monthly project review.
This file defines the work order. Each named spec defines its acceptance criteria.
Queue directories define lifecycle state; `status: accepted` in the archive establishes a completed dependency.
Update this file and the relevant spec together after review, verification, and lifecycle changes.

The review covered August 6 through September 6: 14 prior project tasks and 31 commits.
The source baseline was clean `main` at `757df3309e7f1555a0ec6548dac6c343431ea23d`, matching the live remote.
GitHub had zero releases, tags, and Actions workflows on September 6.
These are dated observations, not assertions about every later checkout.

## Completed Work

- WU-14 is accepted and archived after its September 26 checks and independent review.
- WU-14 freezes proxy targets, releases cancelled HTTP waits, and shares ranking token decoding.
- WU-15 is accepted and archived after its September 26 live Tauri verification and independent review.
- WU-15 aligns Chat targets, legacy recovery, native window bounds, and current UI evidence.
- WU-16 is accepted and archived after source-bound checks, native observations, and independent review.
- WU-16 accepts source `a1be33b` for its declared macOS arm64 and LiteRT CPU/GPU scope.

- LiteRT-LM 0.15 installation, launch controls, and managed runtime generations are implemented.
- On October 4 the managed runtime moved to LiteRT-LM 0.17.1; see the October 4 dependency upgrade below.
- WU-03 through WU-11 are archived with their recorded supported and unsupported capability boundaries.
- WU-12 is accepted by the [August 27 physical cache receipt](litert-015-decision-log.md#2026-08-27-physical-default-cache-acceptance).
- That receipt binds candidate `1492083`; commit `fff899b` records it and repairs operation registration release ordering.
- Commit `1492083` aligned the canonical `gemma4-litert` identity.
- August desktop work added compact workspaces, top Chat tabs, thinking rows, and live Tauri screenshot coverage.
- Commit `757df33` corrected fresh-checkout launchers and documented Windows/Linux setup.

The product still supports the TUI and the desktop companion.
Production embedding and reranking defaults remain on llama.cpp.
Historical fixture or cross-compile success does not establish production inference or native target acceptance.

## Ordered Work

| Order | Work unit / spec ID | Current queue | Completion condition |
| --- | --- | --- | --- |
| 1 | WU-14 / `request-correctness` | archived; accepted September 26 | Consistent proxy targets, cancellable HTTP waits, compatible ranking decoding |
| 2 | WU-15 / `desktop-contract-alignment` | archived; accepted September 26 | Supported Chat choices, Full-HD window policy, matching docs and live screenshots |
| 3 | WU-16 / `release-candidate-acceptance` | archived; accepted September 26 | One candidate with complete evidence for its declared platform and capability scope |
| 4 | WU-17 / `portable-distribution` | inbox; depends on WU-16; dispatch blocked | Versioned archives/checksums and native first-run evidence for claimed targets |
| 5 | WU-18 / `review-remediation` | active; direct request October 28 | High/medium review findings fixed with package tests and contract updates |
| external | WU-13 / `litert-external-capability-acceptance` | inbox; dispatch blocked | Every recorded hardware and upstream prerequisite, then physical capability proof |

Find a spec by its stable ID across `factory/specs/active`, `inbox`, and `archive`.
Filenames 116 through 119 identify WU-14 through WU-17.
Filename 120 identifies WU-18.
Do not bypass WU-14 through WU-16 because WU-13 has an older filename.
WU-13 is not a prerequisite for releasing the currently supported capabilities.

## Execution Contract

1. Inspect Git state and read this roadmap before choosing work.
2. Run `PYTHONDONTWRITEBYTECODE=1 python3 bin/loop-factory scan`.
3. Render `python3 bin/loop-factory dispatch --agent codex --limit 1`.
4. Resume the sole active spec when one exists.
5. Otherwise, verify prerequisites and stage one eligible inbox spec with `--stage`.
6. Implement only the selected spec after execution is authorized.
7. Run its verification commands and required physical checks.
8. Obtain independent review and repair findings through the same reviewer.
9. Archive only after acceptance and archive authority are established.
10. Set archived frontmatter to `status: accepted` and update this roadmap.
11. Make one cohesive commit per accepted work unit when commits are authorized.
12. Push only within the user's explicit push scope.

The September 6 request authorized the planning change, its review, commit, and push.
The September 26 request authorizes WU-14 through WU-17 in order, with checks, independent review, archival, and one commit per accepted unit.
The September 26 request does not authorize pushing or bypassing target-access prerequisites.
When later execution is explicitly authorized, reuse that scope.
Ask only for missing implementation, archive, commit, push, or target-operation authority.
Do not add approval gates inside stages already covered by a later explicit request.

The dispatcher resumes active work, skips explicit blocks, and requires accepted dependencies.
It cannot verify physical prerequisites, infer permission, or prevent direct manual file edits.
Remove `dispatch: blocked` only after recording prerequisite evidence and explicit activation authority.
Do not add a scheduler, agent framework, or alternative plan directory.

## Decisions To Preserve

- Share ranking token decoding while preserving each caller's completion policy.
- The API appends omitted indexes; benchmarks require complete rankings.
- Keep Chat generation main-only; preserve legacy sessions without silent reassignment or lost history.
- Full HD means an FHD-equivalent landscape display, as corrected by the user on September 26.
- The current Retina MacBook qualifies at 1512x982 logical pixels, 3024x1964 physical pixels, and 2x scale.
- Allow native chrome and OS-reserved areas to reduce the content viewport; verify those dimensions explicitly in WU-15.
- Preserve external models, application data, caches, credentials, and historical receipts.
- Keep unavailable LiteRT capabilities explicitly unsupported until physical acceptance exists.
- A trusted private package does not require signing, notarization, an updater, or store publication.
- Publication, VM control, installations, license acceptance, and credential use need their own applicable authority.
- Source commit/push authority does not authorize uploading release artifacts.

## Tracked Follow-Ups

| Item | Owner / trigger | Required decision |
| --- | --- | --- |
| Unbounded durable actions/events and full-tail replay | WU-16 records capacity measurements; follow-up only if justified | Define retention and old-revision replay behavior before deleting history |
| One collision query per persisted event | WU-16 measures append/replay cost | Optimize only if measured cost is material; preserve synchronous collision rejection |
| Model checksums delay native startup | WU-16 measured and sampled the candidate path | Optimize startup in a focused follow-up; preserve checksum verification before model use |
| Historical archive metadata inconsistencies | Deferred maintenance | Normalize only when explicitly requested; do not rewrite old receipts in this program |
| Linux native desktop acceptance | WU-17 after target access | Claim only targets with native package and first-run evidence |
| Re-accept the release candidate after the October 4 upgrade | Before WU-17 activation | Accept one new candidate with WU-16-equivalent evidence; `a1be33b` no longer matches the source |
| Pinned llama.cpp targets without native runs | WU-17 or a later target pass | Claim Windows and Linux llama.cpp backends only after native inference on that target |
| Native tray and screen-reader checks | WU-16 declared desktop candidate; WU-17 additional targets | Record actual manual results or leave the target unaccepted |
| WU-13 external availability | User supplies verified prerequisites | No polling, speculative adapters, or fixture substitution |

Capacity measurements do not authorize a retention migration or set a release failure threshold retrospectively.
Record any measured concern and its product decision before expanding scope.

## Evidence And Handoff

September 6 checks passed: OpenAPI, architecture boundaries, queue scan, and whitespace validation.
The review statically confirmed the WU-14 paths and WU-15 mismatches; it did not reproduce runtime failures.
The prior task recorded `scripts/validate.sh` and focused launcher checks for the latest source change.
No consolidated acceptance exists for every surface and native target at the reviewed baseline.

For each work unit, retain the source revision, commands, results, review disposition, exclusions, and cleanup status.
Record raw generated evidence outside Git; commit concise durable receipts and canonical screenshots where required.
Use `docs/desktop-acceptance.md` for fresh desktop receipts and this file for current roadmap status.
Preserve the dated LiteRT decision log instead of relabeling historical evidence.

### September 26 WU-14 Acceptance

Baseline `2122db5` was clean on `main`; WU-14 was the sole active spec.
The final WU-14 diff passed its focused tests, targeted race checks, full validator, OpenAPI check, and whitespace check.
Independent review accepted the diff without blocking findings.
The archived `request-correctness` spec contains the command receipt and cleanup record.
WU-15 is next; WU-13 and WU-17 retain their explicit blocks.

### September 26 WU-15 Acceptance

WU-15 is accepted and archived.
Chat source changes passed the required automated checks and independent source recheck.
The user confirmed that the current Retina MacBook qualifies as an FHD-equivalent display.
Live Tauri startup and resizing fit its native work area; all 18 canonical desktop screenshots were refreshed.
The final automated checks passed, including 47 rendered TUI tests and 60 browser tests.
Independent review accepted the final source and evidence without blocking findings.
The task-created application, sidecar, fixture, MCP session, and orphan test helpers were stopped.
The archived spec records completed checks, native observations, and explicit evidence limits.
WU-16 follows; WU-13 and WU-17 retain their blocks.

### September 26 WU-16 Acceptance

WU-16 is accepted and archived; no spec is active.
Its clean source candidate is `a1be33b069d09a48b20290b9145bb370472b898e`.
The declared target is native macOS arm64 with configured supported runtimes.
Automated checks, native builds, packaged smoke, fresh Tauri inspection, and forced physical inference passed.
The physical receipts bind the exact clean source and unchanged runtime/model hashes.
Fresh startup, RSS, JS/CSS, and isolated storage measurements are recorded in `docs/desktop-acceptance.md`.
Median listener startup was 5,162.54 ms while locked and 5,910.25 ms while unlocked, above the 300–650 ms soft target.
Native release resize and window-close observations passed after the user unlocked the Mac.
The user accepted the requested tray controls and VoiceOver speech-order checklist.
Independent checks confirmed app and sidecar exit, listener removal, and VoiceOver restoration.
Phase timing and a native sidecar sample confirmed synchronous model hashing before listener bind.
Retain the measured soft-target miss and defer optimization while preserving checksum verification before model use.
Final independent review accepted the declared candidate scope.
An evidence-only acceptance commit follows the tested source revision.
WU-17 requires target access, intended version, declared architectures, and distribution authority before activation.
WU-13 and WU-17 remain blocked.

### October 4 Dependency Upgrade

The user requested a full dependency upgrade before WU-17.
This change has no Loop Factory spec and is not an accepted work unit.

- The managed runtime moved from LiteRT-LM 0.15.0 to 0.17.1, upstream commit `5e58e9a`.
- The four-file compatibility patch remains; it is rebased onto the 0.17.1 wheels.
- Neither 0.17.1 nor upstream `main` forwards GPU decode steps-per-sync or reads an explicit disk `cache_dir`.
- The patch now also applies `cache_dir` to the upstream embedding engine.
- The native LiteRT embedding bridge is removed.
- 0.17.1 still requires `TF_LITE_EMBEDDER` and `TF_LITE_TEXT_ENCODER` graphs.
- `litert-community/embeddinggemma-300m` ships single-graph files; a local 0.17.1 load test rejected them.
- LiteRT embedding now runs EmbeddingGemma seq512 on core LiteRT (`ai-edge-litert` 2.2.0) through a project-owned server script.
- The user chose seq512 over seq2048 after local latency measurements; inputs truncate at 512 tokens.
- llama.cpp no longer resolves the latest release; every target pins `b11393` with asset digests.
- Linux gained managed llama.cpp targets from the official Ubuntu builds.
- Go, Bun, and Rust dependencies moved to their latest releases; `typescript` stays 6.0.3 for svelte-check.

Local macOS arm64 evidence: a real managed install of both runtimes, LiteRT CPU and GPU chat, the explicit cache directory, and llama.cpp embeddings.
Windows, Linux, and the upgraded desktop screenshots have no native evidence yet.
WU-16 accepted `a1be33b`; the upgraded source needs a new candidate acceptance before WU-17 can package it.
WU-17 and WU-13 keep their dispatch blocks.

### October 26 Unpatched Runtime Experiment

The user authorized an isolated experiment before selecting the upgrade implementation.
Unmodified LiteRT-LM 0.18.1 passed GPU chat and native EmbeddingGemma 2 text embeddings on the M2 Pro.
Default disk caches worked across an embedding-server restart.
Prefer unmodified upstream packages; a custom cache directory alone does not justify retaining patches.
The [experiment receipt](litert-0181-unpatched-experiment.md) records models, package integrity, timings, GPU evidence, and limits.
This is direct-runtime evidence, not application integration or release acceptance.
The initial experiment changed neither installed runtime selection nor application source.
WU-13 and WU-17 remain blocked.

### October 26 Runtime Integration

The user authorized implementation and two ordered commit/push batches.
Batch one integrates unmodified LiteRT-LM 0.18.1 and optional native EmbeddingGemma 2.
It removes upstream patches and the unsupported GPU decode control.
Stored runners and profiles migrate obsolete settings without replacing model identities.
Managed installation, GPU chat, CPU/GPU embeddings, restart, and cleanup passed on the M2 Pro.
The experiment receipt now includes application integration evidence.
Batch two upgrades the remaining compatible dependencies separately; see the [dependency receipt](dependency-upgrade-20261026.md).
WU-13 and WU-17 remain blocked; this work does not activate queued product changes.

### October 26 Dependency Integration

The second batch pins llama.cpp b11669, as referenced by stable v0.7.0.
It updates Go, SQLite, Bubble Tea, Bun, Svelte, Vite, Tauri, and compatible dependency locks.
Local Metal chat, embedding, and reranking checks passed through application launch plans and HTTP routes.
Core LiteRT 2.3.0 remains deferred until the exact gated legacy embedding artifacts can be validated.
TypeScript 7 remains deferred until the Svelte checker declares compatibility.
Synchronous model verification can exceed readiness deadlines under concurrent load; the dependency receipt records the observed limitation.
WU-13 and WU-17 retain their existing blocks.

### October 28 Wails Desktop Shell Port

The desktop shell moved from Tauri 2 to a Go shell on Wails v3, on branch `wails_to_go`.
This change has no Loop Factory spec and is not an accepted work unit.

- The shell moved to `desktop/wails`, a separate Go module that links Wails and cgo platform libraries; `go test ./...` does not compile it and `GOWORK=off` builds it.
- The shell boots the core in-process through `g0liteLLaMa/pkg/desktopboot`; the sidecar, readiness record, stdin shutdown, capability exchange, and HttpOnly session cookie are gone.
- The core mints one session token and hands it to the page as `#g0token=<token>`; HTTP uses `Authorization: Bearer <token>` and WebSocket uses the `g0session.<token>` subprotocol.
- Native commands are authenticated core routes: `POST /g0litellama/v1/desktop/native/select-directory` and `POST /g0litellama/v1/desktop/native/quit`.
- `retry_desktop_service` and the bootstrap splash were removed; the window opens only when the core is already listening.
- macOS Cmd+Q cancels the core, waits at most twenty seconds, and quits; the close button hides the window.
- The desktop builders and install wrappers were rewritten for the single process and now stage an unsigned app bundle instead of Tauri installers.

Verified in this change on macOS arm64: the shell builds with `-tags webassets`, `GOWORK=off go vet ./...` passes, `scripts/desktop-lifecycle-e2e.sh` passes, `scripts/build-desktop.sh` produces the app bundle, the bundled shell serves `/` with `200` and rejects an unauthenticated API request with `401`, and `python3 scripts/check-openapi.py` passes.
Not established: any window, tray, dialog, Cmd+Q, or second-instance observation; any screenshot; any installer run; and any Windows or Linux build.
WU-13 and WU-17 remain blocked.

### October 29 Wails Migration Completion

The user authorized a checkpoint commit, migration fixes, verification, and further commits on `wails_to_go`.
The checkpoint is `4e2f305`; implementation candidate `ff45819` includes reload-safe sessions, responsive startup, close-to-hide, and corrected release builders.
The shell no longer contains first-party Rust or Tauri dependencies.
The validator now compiles and tests the separate shell module and guards against migration regressions.
Independent source review found no remaining blocking findings.

Native macOS development and clean-candidate packaged checks passed.
The current Wails screenshot and exact limits are recorded in `docs/desktop-acceptance.md`.
Windows cross-compilation passed for both architectures; native Windows/Linux acceptance remains separate.
This migration does not accept WU-18, unblock WU-17, or authorize publication.
The branch remains unpushed.
