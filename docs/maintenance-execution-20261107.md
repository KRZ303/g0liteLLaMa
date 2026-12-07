# November 7 Maintenance Execution

Date: November 7, 2026, Europe/Warsaw.
Status: actionable maintenance completed; independent review accepted the declared scope.
Source baseline: `af3c83e` on clean `main`.
Scope: every actionable task in [the maintenance plan](maintenance-plan-20261106.md).

## Decision Log

- D01: Keep the checked-out `main` branch and use no worktrees.
- D02: Keep WU-18 as the sole active unit; preserve WU-13 and WU-17 dispatch blocks.
- D03: Remove empty dependency metadata instead of expanding the queue parser.
- D04: Preserve historical runtime, Tauri, and model provenance receipts.
- D05: Perform managed runtime acceptance in disposable homes and isolated registries.
- D06: Preserve live selections, models, indexes, caches, credentials, and application data.
- D07: Keep TypeScript 6 for Svelte compiler APIs and the native TypeScript 7 alias for diagnostics.
- D08: Keep publication, distribution, VM operation, commits, and pushes outside this execution.
- D09: Reconcile WU-13 with native embedding contracts without accepting the blocked capability bundle.

## Execution Evidence

Repository inspection confirmed clean `main` at `af3c83e`.
Host tools: Go 1.27.3, Bun 1.4.4, and uv 0.13.7 on macOS arm64.
The baseline contains the October 29 Wails migration, originally merged as `b81f985`.
See the [public Wails milestone](https://github.com/KRZ303/g0liteLLaMa/commit/e82515fe2abf0906260f9c15c69baaf1d4fc7888).

The sections below record commands, results, finding dispositions, native captures, and independent acceptance.

## Selected Dependencies And Holds

- D10: Select SQLite 1.61.1, Bubble Tea 2.1.1, and Wails 3.1.0 after official Go proxy checks.
- D11: Preserve libc 1.79.0, the selected ultraviolet revision, and Wails task 3.40.1-patched3.
- D12: Upgrade the compatible frontend packages to the plan's verified targets.
- D13: Regenerate the Bun lockfile through Bun to repair its stale root name.
- D14: Migrate all 31 imported icon names to `@lucide/svelte` and remove `lucide-svelte`.
- D15: Retain Tailwind Variants 3.3.1 after assessing version 4.0.1 against actual component recipes.
- D16: Retain `tailwind-merge`; its shared `cn` callers require a separate merge-engine migration decision.
- D17: Select LiteRT-LM CLI, API, and builder 0.19.1 together, without upstream patches.
- D18: Select llama.cpp b12110 because stable v0.9.0 references that build.
- D19: Pin Python 3.14.10 after a fresh default uv installation selected incompatible Python 3.15.2.
- D20: Hold Core LiteRT 2.2.0 and SentencePiece 0.2.2 until exact seq512/tokenizer validation becomes possible.
- D21: Keep Windows/Linux physical inference, WU-13 capabilities, and distribution outside the declared macOS acceptance scope.
- D22: Check JavaScript test semantics while permitting implicit types and nulls in existing partial test doubles.
- D23: Keep application and TypeScript tooling checks strict; retire the unused desktop subset configuration.
- D24: Recover malformed SSE streams from the authenticated authoritative state revision, without inventing cursor values.
- D25: Distinguish parser-limit errors from network errors so interrupted valid streams retain replay behavior.
- D26: Cancel replaced health monitors under the supervisor lock before exposing the replacement snapshot.
- D27: Strip outbound WebSocket-tunnel credentials at its direct transport boundary while preserving local authentication.
- D28: Label WU-18 dispositions reconstructed; preserve the missing October 28 inventory as a provenance gap.
- D29: Keep the spec active until explicit archival authority applies; do not stage a successor.

The resulting external Go graphs contain 25 root paths, 50 TUI paths, and 158 Wails paths.
Their union contains 170 distinct paths.
Workspace synchronization changed neither workspace file.
The macOS Wails build still selects cgo; the new Purego transitive does not change that backend.

Frontend targets: Lucide 1.69.0, Playwright 1.65.0, Tailwind/plugin 4.3.4, Bits UI 2.20.6, svelte-check 4.7.8, Vite 8.3.6.
Compatible transitives include Rolldown 1.2.16, runed 0.35.1, svelte-toolbelt 0.10.7, Chokidar 4.0.3, and Koffi 3.3.7.
Bun's frozen installation passed with the corrected `g0litellama` root and lockfile version 2.
No dependency overrides were added.

Variants 4 preserved tested classes and variant types, including rejected unknown variants.
Its empty return changes from `undefined` to `""`; custom merge configuration requires the `/config` entry.
The isolated minified recipe bundle increased from 45,745 to 54,658 bytes.
The explicit hold avoids a separate merge-engine migration during maintenance.

The [runtime receipt](runtime-upgrade-20261107.md) records all 30 archive digests, six module hashes, wheel hashes, and resolved Python packages.
Exact legacy model requests returned HTTP 401 `GatedRepo`, and neither required artifact exists locally.
No credentials or model-term acceptance were used to bypass that hold.

## Type-Check Coverage

`bun run typecheck` combines the Svelte application checker with `bun run tooling:check`.
The tooling command invokes the native compiler through its verified package path at version 7.0.2.
It checks Vite/Playwright configurations, browser E2E, maintenance TypeScript, all three TUI files, and TypeScript unit tests.
The separate test configuration explicitly checks all ten JavaScript test files.
Those JavaScript fixtures permit implicit types and nulls; this is semantic coverage, not strict JavaScript acceptance.
The application preserves browser types, strict checking, and `$lib` aliases.
Runtime execution remains separately tested.
The harness now honors its existing caller-supplied reconnect timeout.

## Reconstructed WU-18 Dispositions

Reachable history contains July 19 `fable-review.md` and July 26 `opusreview.md`.
The WU-18 spec first appears in checkpoint `4e2f305` on October 29.
The October 28 original finding inventory is absent from reachable history.
A scoped search of active/archived Codex history and the Wails migration chat also did not recover it.
The following dispositions reconstruct `d5154ba..4e2f305` and map every current active requirement.
They do not establish recovery of every original finding.

| Requirement or boundary | Source and regression evidence | Disposition |
| --- | --- | --- |
| Cleanup error preserves cancellation, publication, and monitoring | `supervisor.go`; `TestUpdateRunnerCleanupFailureReplacesHealthMonitorAndPublishes` | Full failure branch covered with disposable filesystem data |
| Stop during restart backoff prevents revival | `supervisor.go`; `TestSupervisorStopDuringRestartBackoffDoesNotReviveRunner` | Channel-controlled stop/release; no child or monitor revival |
| Old health result cannot degrade a replacement | `health.go`, `supervisor.go`; `TestUpdateRunnerDiscardsCancelledHealthMonitorResult` | Reproduced cancellation error and ordering window; both repaired |
| Active monitor timeout remains meaningful | `TestHealthProbeTimeoutStillCountsWithActiveMonitor` | Timeout still counts with an active parent monitor |
| Replay failure never attaches durable storage to a revision-zero fallback | `sqlite/command_bus.go`; `TestNewCommandBusReplayFailureUsesUnattachedMemoryAndPreservesEvents` | Usable memory dispatch; unchanged durable actions/events; no fallback snapshots |
| Persistence, replay, optimistic concurrency, cancellation, and flush recovery | `store_test.go`, SQLite `store_test.go`/`hardening_test.go`, `task_test.go`; Chat CAS tests | Existing substantive regressions retained and run |
| HTTP operation panics return sanitized structured errors | `server.go`; `TestRunnerHTTPMethodsReturnStructuredOperationPanic`; existing WebSocket/task panic tests | Actual HTTP create/update/route/start/stop/restart/close return JSON 500 and remain usable |
| Global proxy strips credentials | `TestProxyStripsClientCredentials`, `TestProxyStripsAbsoluteFormURLCredentials` | All three credentials and URL userinfo covered |
| Concrete runner strips credentials | `TestRunnerTargetedInferenceUsesExactRunnerWithoutRouteMutation` | All three credentials covered |
| Main-model rerank strips credentials | `TestTargetedMainRerankStripsRendererCredentials` | All three credentials covered |
| WebSocket tunnel strips credentials | `websocket_api.go`; `TestWebSocketAPIRequestDropsSpoofedForwardingHeaders` | Reproduced bearer leakage; removed credentials and URL userinfo before transport |
| Rerank bounds, deadlines, media types, and method ordering | Existing server rerank/inference boundary tests | Existing limits retained; API/OpenAPI checks remain required |
| Malformed SSE cannot replay forever | `sse.ts`, `stream.ts`, `sse-recovery.test.ts` | Malformed JSON/action/gap and oversized line/event recover from authoritative state |
| Callback errors do not replay valid events | Existing transport tests and new recovery tests | Callback isolation preserved; network errors retain replay |
| TUI session Update performs no network I/O | `TestChatSessionUpdatePerformsNoIO`, `TestUserActionsPerformNoBlockingIO` | Existing command-based handling and direct no-I/O assertions retained |
| Modals own mouse targets | `TestModalOwnsMouseHitRegistry`; new screenshot fixture assertion | Background footer clicks cannot escape the modal |
| Palette follows live dependencies | `App.svelte`; `palette-freshness.spec.ts` | Open palette updates after service availability; theme actions work by mouse and keyboard |
| Chat drafts, stale writes, hidden generation, task reload | Existing Chat/connection tests and browser E2E | Serialization, CAS, pending drafts, hidden Chat, exact task runner, and backend refresh retained |
| Current UI evidence | Native Wails Chat/palette PNGs and inline dialog captures; TUI model PNGs | Current capture provenance recorded separately from historical Tauri/browser fixtures |

The supervisor and SQLite regressions passed 20 race-enabled repetitions.
The cleanup-error test uses a Unix symlink loop and explicitly skips Windows.
Other new backend regressions use platform-neutral disposable state.

## Independent Review And Repairs

An independent non-mutating reviewer checked connected source, tests, contracts, and official runtime provenance.
The reviewer found two P2 defects in the first candidate.
Both were repaired by their original writer and rechecked by the same reviewer.

- Parser byte limits bypassed authoritative SSE recovery and replayed the same cursor.
- Monitor cancellation followed cleanup, allowing an old health result to update the replacement record.

The recheck found no additional substantive source findings.
The reviewer separately verified all 30 llama digests and all six LiteRT source hashes against official metadata.
A later native package check found an inherited active-stream shutdown defect.
The HTTP server lacked the core lifetime context; an open SSE request delayed graceful shutdown until its five-second deadline.
The shared `BaseContext` repair cancels all active HTTP requests when the core stops.
A real authenticated embedded-stream regression failed before the repair and passed ten race-enabled repetitions afterward.
The final independent recheck accepted the repaired source and completed command/native evidence below.

## Native And Packaged Evidence

Native Wails 3.1.0 development verification used a disposable home, Vite port 5173, and fixed core port 9379.
Computer Use verified Chat creation, rename, draft retention, authenticated reload, palette actions, and scoped icons.
The inspector recorded a 2560×1440 display, usable area (81,30,2479,1410), 1280×820 viewport, and 2× scale.
Document overflow was false on both axes.
The native rename dialog was captured inline.
The inspector exported the Chat and palette PNGs; their bounds differ from the viewport.
The palette body export includes the skip link and lacks the compositor's backdrop blur.
The inline window capture records the actual composited palette state.
The screenshot manifest records exact capture steps and dimensions.
The UI report now describes the current states.

Native close-to-hide retained the listener at PID 14462.
A second launch exited and restored the same window.
Cmd+Q stopped the application and removed its listener.
The development shell binary predates the final nonvisual server/supervisor repairs.
Its frontend sources include the final icon and SSE changes after reload.
The packaged candidate below was rebuilt from the integrated production source.

The existing builder produced the macOS arm64 bundle with `production,webassets`.
The packaged smoke passed launch, authentication rejection, single-instance behavior, in-process core, and shutdown cleanup.
The separate lifecycle suite passed one process, one loopback listener, no child core, and no residue.
The compiler emitted macOS deployment-target warnings; native builds and tests passed on macOS 27.2.
Those warnings do not establish compatibility with macOS 11.

Final packaged core SHA-256: `67ed3b98e22bb29a9ade37b14a6ff90cecc94581a58bd4b70c178013d0268338`.
Final packaged shell SHA-256: `b065c89f117bc0fdfade1e2ac1dee107a9b6b37d56b45fca2039ea78bf2e6c6d`.

## Verification Results

The final source passed `PYTHONDONTWRITEBYTECODE=1 scripts/validate.sh` after the shared HTTP lifetime repair.
The validator ran root/TUI tests, targeted race checks, native Wails vet/race/build, OpenAPI, architecture, migration guards, and 25 Python tests.
The first broad validator stopped at `TestRealRuntimeSmokeCleansUpAfterInterrupt` because a port-rebind assertion failed.
Fifteen focused repetitions passed afterward; no surviving task listener or process was found.
The cause remains unproven; no cleanup assertion was weakened.

## Physical Runtime Acceptance

The [physical receipt](runtime-physical-20261107.md) records exact commands, runtime/model hashes, responses, preservation, and exclusions.
Five forced combinations passed without skips: LiteRT CPU/GPU main and llama Metal main/embedding/reranking.
Native EmbeddingGemma 2 CPU/GPU passed global/concrete batch routes, restart stability, and cache retention.
Supplemental checks passed single-input embeddings, global/concrete chat, stream cancellation, followups, and all llama concrete routes.
Actual runtime logs prove Metal execution for all three llama roles.
A fault-injected installation rejected altered source and preserved the prior selected generation byte-for-byte.

Optional Qwen 3.5 0.8B failed the main-model rerank JSON contract.
The final matrix used canonical Gemma 4 GGUF; its assertions remained unchanged.
The rejected optional-model combination remains outside acceptance.
Synthetic silent audio proves execution only; WU-13 semantic audio remains unaccepted.
Complete live-home/cache byte snapshots were not captured.
Path isolation and original-model metadata/hash comparisons support preservation without inventing a complete before/after digest.

Raw runtime evidence resides under ignored `dist/maintenance-evidence-20261107/runtime/` with its SHA-256 manifest.
The runtime receipt distinguishes earlier tested binaries from the final candidate recheck.

## WU-18 Acceptance Criteria Matrix

The criterion order matches the active spec.
The separate dependency/runtime maintenance remains outside WU-18 product scope.

| Criterion | Evidence and disposition |
| --- | --- |
| 1. Package tests and changed concurrency race checks | Root/TUI/Wails checks plus final appboot/server/coreboot, supervisor/store, proxy/catalog/runtimeinstaller race suites |
| 2. Usable unattached fallback after replay failure | Constructor regression proves memory revisions 1/2, no durable backend, and unchanged durable actions/events |
| 3. Consistent credentials across four paths | Global, concrete, rerank, and WebSocket boundary regressions cover Authorization, Proxy-Authorization, and Cookie |
| 4. API/OpenAPI status, limits, and credentials | API/OpenAPI synchronized; checker passes; SSE client recovery and current runtime contracts documented |
| 5. TUI tests, rendered E2E, and no-I/O Update | TUI module tests and 47 rendered tests pass; three named no-I/O/modal regressions retained |
| 6. Web diagnostics, tests, palette, callback isolation | Svelte zero errors/warnings; 78 unit tests; 61 browser tests; fresh palette and bounded SSE regressions |
| 7. Shell implementation excluded from WU-18 | WU-18 makes no Wails source edit; the separate maintenance upgrade selects Wails 3.1.0 |
| 8. Current native web-state verification | Wails development Chat/palette/dialog/reload inspection and exported PNGs; final packaged Chat/palette recheck |
| 9. Scope and whitespace | Clean initial main; intentional source/docs/evidence changes only; no staging, commits, or pushes; diff check passes |

The original October 28 inventory remains unavailable.
Independent review can accept the recorded criteria and reconstructed dispositions only.
It cannot attest to unseen original findings.
This provenance gap remains explicit and does not activate any blocked unit.


Final additional commands passed:

- `go test -race ./internal/proxy/... ./internal/catalog/... ./internal/runtimeinstaller/...`.
- `go test -race ./internal/appboot ./internal/server ./pkg/coreboot ./pkg/desktopboot -count=1`.
- `bun run typecheck`: Svelte zero errors/warnings and both native TS7 projects pass.
- `bun run web:test`: 78 tests and 294 assertions pass.
- `bun run web:e2e`: 61 browser tests pass on the final SSE implementation.
- `bun run e2e:tui`: 47 rendered tests pass.
- `bun run desktop:check`.
- `scripts/build-desktop.sh /tmp/g0-maintenance-package-20261107`.
- `scripts/desktop-packaged-smoke.sh aarch64-apple-darwin /tmp/g0-maintenance-package-20261107/desktop-aarch64-apple-darwin/g0liteLLaMa.app`.
- `scripts/desktop-lifecycle-e2e.sh`: native checks executed without prerequisite skips.
- `PYTHONDONTWRITEBYTECODE=1 python3 -m unittest tests.test_loop_factory`: 18 tests pass.
- `PYTHONDONTWRITEBYTECODE=1 python3 bin/loop-factory scan`: one active unit; both inbox units blocked.
- `PYTHONDONTWRITEBYTECODE=1 python3 bin/loop-factory dispatch --agent codex --limit 1`: resumes WU-18 without staging.
- `python3 scripts/check-openapi.py` and six OpenAPI contract tests.
- `bash -n configure.sh install.sh launch-g0litellama.sh clean.sh`.
- `git diff --check`.

Final packaged native verification rendered connected Chat with the preserved disposable draft.
The palette remained usable in the production package.
After the HTTP lifetime repair, fresh native Cmd+Q exited without a shutdown deadline error.
The process exited zero and removed port 61394.
The platform inspector remains excluded from the production build.
The build metadata confirms Wails 3.1.0, cgo, `production,webassets`, baseline HEAD, and `vcs.modified=true`.
The source is a reviewed working-tree candidate, not a committed or published release.

A client that leaves a large SSE replay unread can still reach the existing five-second forced HTTP close.
The stress check recorded a truncated stream and nonzero core exit after that bounded fallback.
Independent review identified ordinary socket backpressure and retained the existing fallback contract.
Do not treat this stalled-reader result as clean shutdown or as the native EventSource scenario.
No speculative timeout feature or weakened cleanup assertion was added.

The root `go mod verify` check passed.
An optional Wails-module verification reported `g0litellama v0.0.0: missing ziphash` for its local replacement.
Required Wails vet, race tests, and builds passed; no workaround changed the local replacement.
The dependency scope retained the plan's verified direct targets rather than chasing releases appearing during execution.


## Final Candidate Identity

- D30: Bind the uncommitted candidate through a complete source manifest and exact package hashes.
- D31: Retain the existing five-second forced-close fallback for a deliberately stalled replay reader.
- D32: Use canonical Gemma 4 for accepted main-model reranking; retain the optional Qwen failure as excluded evidence.

The source manifest covers 506 source, test, configuration, dependency, and script files.
Its SHA-256 is `16e4daa60538f959c00d1f337406ba0a6528d8b944b94f1d8b2690094e3ee45e`.
The manifest resides under ignored `dist/maintenance-evidence-20261107/checks/source-manifest.sha256`.
It excludes Markdown and images, whose later receipt edits do not change the tested application source.

Reproduce the manifest from sorted, unique `git ls-files --cached --others --exclude-standard -z` entries.
Hash existing files with extensions `.go`, `.mod`, `.sum`, `.work`, `.json`, `.ts`, `.js`, `.svelte`, `.css`, `.html`, `.lock`, `.sh`, `.ps1`, or `.py`.
Also include `bin/loop-factory`.
Write each line as `<SHA-256>  <relative path>`, with a trailing newline.
Hash the resulting UTF-8 manifest.

The final source passed the validator in `checks/validate-accepted.log`.
The local package remains under ignored `dist/maintenance-evidence-20261107/desktop-aarch64-apple-darwin/g0liteLLaMa.app`.
The package was moved after verification; its recorded binary hashes remain unchanged.
This local artifact is a reviewable deliverable, without installation or publication.


## Final Acceptance And Queue Disposition

Independent non-mutating review accepted all nine recorded WU-18 criteria and the declared macOS arm64 maintenance candidate.
The same reviewer rechecked each repair and the final source, package hashes, runtime evidence, and contracts.
No blocking source finding remains within that scope.
The original inventory gap remains an explicit provenance limit, not an attestation to unseen findings.

The initial maintenance execution left WU-18 active pending archival authority.
The explicit follow-up request authorized closure; WU-18 is accepted and archived.
The roadmap and archived spec record that disposition together.
WU-13 and WU-17 retain their dispatch blocks.
A committed release candidate requires its own re-acceptance before WU-17 activation.
The September WU-16 receipt remains historical.
No worktree, staging, commit, push, installed-application replacement, VM operation, or publication occurred.

## Cleanup

The task-created Vite listener on port 5173 was stopped after confirming its executable and working directory.
Both development and production native shells exited; their core listeners disappeared.
Task-created native homes, development binaries, temporary package directories, and gate scratch were removed.
The verified final package and command/source manifests remain under ignored `dist/maintenance-evidence-20261107/`.
Runtime scratch cleanup and its final preservation receipt are recorded in the physical receipt.
Reusable dependency/build caches and every pre-existing ignored or untracked path were preserved.


Runtime cleanup removed only `/tmp/g0-maintenance-runtime-20261107` after checking for process references.
It removed 4,001 files, 492 directories, and 32 symlinks: 17,943,809,506 logical bytes, approximately 16.71 GiB.
Exact physical reclaim was not measured because shared hardlinks and concurrent activity prevent a reliable claim.
The five original model hashes, sizes, and modification timestamps were reverified unchanged before cleanup.
The durable runtime directory retains 37 evidence files plus its manifest, totaling 5,941,092 bytes before the manifest.
All 37 file hashes passed verification after cleanup.
The final source manifest also remained byte-identical after receipt and queue documentation updates.

The final rebuilt core passed all seven supplemental inference/cancellation checks.
A populated, draining SSE consumer exited cleanly in 81.05 milliseconds.
The corresponding SSE-plus-WebSocket consumer exited cleanly in 81.60 milliseconds.
Both received 842,789 bytes to clean EOF without client cancellation.
The unread-replay stress result remains the separate five-second forced-close case described above.


The final non-mutating audit rechecked cleanup, package hashes, and all 37 retained runtime files.
It found no material completion gap.
The changed-path inventory is retained at `dist/maintenance-evidence-20261107/checks/changed-paths.txt`.
The retained acceptance summary records the unchanged branch/HEAD and absence of staging, commits, or pushes.


## Authorized Archival And Delivery

- D33: Archive accepted WU-18 after the explicit follow-up request and preserve its evidence and provenance limits.
- D34: Commit and push the complete reviewed maintenance change before beginning the separately requested embedding work.

The spec moved from `factory/specs/active/` to `factory/specs/archive/` with `status: accepted`.
Current documentation now describes its closed lifecycle state.
The source manifest and package hashes remain the original acceptance identities.
The earlier no-commit/no-push statements describe the initial maintenance verification, before this follow-up authorization.
WU-13 and WU-17 remain blocked.
