# Queue, Dependency, And WU-18 Completion Plan

Date: November 6, 2026, Europe/Warsaw.
Last planning update: November 7, 2026, Europe/Warsaw.
Status: actionable maintenance completed on November 7; independent review accepted the declared scope.
Execution evidence and decisions: [November 7 receipt](maintenance-execution-20261107.md).
Source baseline: `b81f9855b43da7c2a63f4d1614ffcd86e2c90479` on `main`.
Reference-audit baseline: `648bba88c0a21f21c4eaab6fe809103f2568d48e`, which adds only this plan.

The original planning baseline below remains historical.
The November 7 execution updates source, dependencies, contracts, and evidence.
The receipt distinguishes completed work, explicit holds, and future activation gates.

## Scope And Execution Order

Follow the existing [roadmap](roadmap.md) and [accepted WU-18 spec](../factory/specs/archive/2026-10-28-120-review-remediation.md).
The maintenance execution kept WU-18 as the sole active unit.
The explicit follow-up request subsequently authorized its accepted archival.
Keep WU-13 and WU-17 blocked.
Treat dependency upgrades as separately reviewed maintenance before WU-18 completion.

| Stage | Planned work | Completion condition |
| --- | --- | --- |
| 1 | Repair queue metadata and stale current documentation | Queue tests pass; dispatch resumes WU-18; status descriptions match the source |
| 2 | Upgrade compatible Go and frontend dependencies | Focused checks pass; parent constraints remain satisfied |
| 3 | Upgrade the Wails module and assess separate frontend migrations | Native behavior and existing component contracts remain intact |
| 4 | Upgrade managed runtimes in isolated environments | Provenance, real inference, failure preservation, restart, and cleanup pass |
| 5 | Complete WU-18 repairs and missing coverage | Every criterion has source, test, contract, and evidence dispositions |
| 6 | Run the final gates and independent review | Exact source and declared scope have complete acceptance evidence |

Do not execute these stages until implementation is requested.
Do not create worktrees, commit, push, publish artifacts, or operate VMs through this planning change.
Retain separate target-access and distribution requirements from WU-17.

## Stage 1: Queue And Documentation Repairs

### Queue Defect

The active spec declares `depends-on: []`.
The custom parser in [bin/loop-factory](../bin/loop-factory) reads inline `[]` as a string.
Dispatch then fails with `depends-on must be a list`.
Omitting the field already supplies an empty dependency list.

- [x] Remove the empty `depends-on` field from the active WU-18 spec.
- [x] Document omission for specs without dependencies in [docs/loop-factory.md](loop-factory.md).
- [x] Document the supported indented block list for nonempty dependencies.
- [x] Preserve strict validation for malformed dependency metadata.
- [x] Run the queue tests, scan, non-staging dispatch, and whitespace check.

Do not expand the parser or add a YAML dependency for this metadata repair.
Do not stage another spec while WU-18 remains active.

### Stale Documentation

- [x] Replace the current claim that no unit is active in `docs/loop-factory.md`.
- [x] Record WU-18's active, merged, unaccepted state in `README.md`.
- [x] Correct the unpushed-branch handoff in `docs/roadmap.md`.
- [x] Record the October 29 Wails migration, originally merged as `b81f985`.
  See the [public Wails milestone](https://github.com/KRZ303/g0liteLLaMa/commit/e82515fe2abf0906260f9c15c69baaf1d4fc7888).
- [x] Replace WU-18's wording that describes the Wails migration as ongoing.
- [x] Link the current Wails receipt from the desktop release checklist.
- [x] Expand the candidate re-acceptance follow-up to include runtime, dependency, and Wails changes.
- [x] Reconcile WU-13's old embedding graph-pair wording with the pinned runtime's native embedding contract.

Use the [October 26 integration receipt](litert-0181-unpatched-experiment.md#application-integration-after-the-experiment) for the existing native EmbeddingGemma 2 evidence.
Preserve exact model, tokenizer, license, hashes, single/batch requests, restart, and application-level evidence requirements.
Do not treat that partial capability evidence as WU-13 acceptance.
Preserve dated receipts and historical Tauri screenshots.
Do not relabel them as current Wails acceptance.

### November 7 Reference Audit

Distinguish inaccurate current instructions from deliberate pins, dated receipts, and rejection fixtures.
The following table preserves the original findings; the execution receipt records their completed dispositions.

| Reference | Audit finding | Planned treatment |
| --- | --- | --- |
| Root, TUI, and Wails `go.mod`; `go.work`; current setup docs | All declare Go 1.27.3 consistently | Keep; no stale active Go minimum was found |
| [models/README.md](../models/README.md) expected embedding path | Lists seq2048; the current catalog selects seq512 | Document the current filename and checksum |
| Model README tokenizer and native embedding entries | Omits the seq512 tokenizer and optional native EmbeddingGemma 2 | Add current entries from the catalog |
| Model README checksum provenance | Its dated July table records the previous embedding artifact | Preserve its historical identity and distinguish current catalog values |
| Model README browser-model example | No current catalog entry or other tracked use supports the listed browser filename | Remove it from current setup examples or label it historical |
| [Desktop prerequisites](desktop.md#prerequisites) | Says Bun 1.4 or newer; the manifest and README specify 1.4.4 | Align the recommended toolchain wording |
| [bun.lock](../bun.lock) root workspace name | Uses `g0litellama-tui-e2e`; the manifest uses `g0litellama` | Normalize during the already-planned Bun lock regeneration |
| Legacy `lucide-svelte` dependency and four imports | Deprecated package remains beside `@lucide/svelte` | Use the separately planned icon migration |
| TypeScript 6.0.3 | Supplies compiler APIs still required by Svelte tooling | Retain the dual TS6/TS7 setup described below |
| Older current runtime and library pins | Accurately describe source pending the proposed upgrades | Advance declarations, consumers, tests, and docs together during execution |

The current legacy embedding artifact is `embeddinggemma-300M_seq512_mixed-precision.tflite`.
Its catalog SHA-256 is `ad09e81557203cb0e177abf9bf8727dfe138a7d394aa0f70f0b2ed16432e121a`.
The tokenizer target is `embeddinggemma-300m-sentencepiece.model`.
Its SHA-256 is `d6daa52d93d7aad10e8388bd526c4e501d914b47177398d1d9621f1fe48438c7`.
The optional native artifact is `embeddinggemma-2-740m.litertlm`.
Its SHA-256 is `e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c`.
Use [the catalog](../internal/catalog/catalog.go) as the current artifact authority.
Do not invent an upstream revision for the seq512 provenance entry.

- [x] Reconcile current model setup instructions with these catalog entries.
- [x] Preserve the dated provenance table as historical evidence.
- [x] Align the desktop guide's Bun recommendation with the selected toolchain.
- [x] Keep the lockfile name and icon cleanup within their existing dependency tasks.
- [x] Preserve older Go and runtime versions in historical receipts and intentional rejection/migration fixtures.

The architecture test's `go 1.24` is a synthetic fixture rather than the project's minimum version.
Historical Go 1.27.1, LiteRT 0.15/0.17.1, and older llama.cpp receipts describe their dated candidates.
Do not replace these versions through a repository-wide text substitution.

## Dependency Availability Snapshot

The following versions were checked against official sources on November 6, 2026.
These were proposed targets; the execution receipts identify the accepted candidates and retained holds.
Recheck release metadata and compatibility before execution.
Use stable releases unless an existing project contract explicitly selects another artifact.

### Go Modules And Toolchains

| Dependency | Current | Observed release | Planned disposition |
| --- | --- | --- | --- |
| [Go](https://go.dev/dl/?mode=json) | 1.27.3 | 1.27.3 | Keep |
| [Bun](https://github.com/oven-sh/bun/releases/tag/bun-v1.4.4) | 1.4.4 | 1.4.4 | Keep |
| [golang.org/x/sys](https://proxy.golang.org/golang.org/x/sys/@latest) | v0.49.0 | v0.49.0 | Keep |
| [modernc.org/sqlite](https://proxy.golang.org/modernc.org/sqlite/@v/v1.61.1.mod) | v1.61.0 | v1.61.1 | Upgrade; retain required libc v1.79.0 |
| [charm.land/bubbles/v2](https://proxy.golang.org/charm.land/bubbles/v2/@latest) | v2.2.1 | v2.2.1 | Keep v2 |
| [charm.land/bubbletea/v2](https://github.com/charmbracelet/bubbletea/releases/tag/v2.1.1) | v2.1.0 | v2.1.1 | Prioritize the patch |
| [charm.land/lipgloss/v2](https://proxy.golang.org/charm.land/lipgloss/v2/@latest) | v2.0.6 | v2.0.6 | Keep v2 |
| [github.com/charmbracelet/x/ansi](https://proxy.golang.org/github.com/charmbracelet/x/ansi/@latest) | v0.11.9 | v0.11.9 | Keep |
| [github.com/wailsapp/wails/v3](https://github.com/wailsapp/wails/releases/tag/v3.1.0) | v3.0.0 | v3.1.0 | Upgrade the separate shell module |

Bubble Tea v2.1.1 addresses terminal-size resource exhaustion.
The [upstream advisory](https://github.com/charmbracelet/bubbletea/security/advisories/GHSA-qc58-pfg9-7pph) excludes ordinary local single-user TUIs from that exposure.

The Go graph audit covered 181 distinct external module paths across the root, TUI, and Wails modules.
Seventy-three paths had newer preferred versions.
Those counts include build dependencies and do not establish runtime reachability or vulnerability exposure.

### Frontend Dependencies

The manifest contains 20 direct entries; the table includes unchanged pins and intentional holds.

| Dependency | Current | Observed stable release | Planned disposition |
| --- | --- | --- | --- |
| [@fontsource-variable/bricolage-grotesque](https://registry.npmjs.org/@fontsource-variable%2Fbricolage-grotesque/5.3.0) | 5.3.0 | 5.3.0 | Keep |
| [@fontsource-variable/instrument-sans](https://registry.npmjs.org/@fontsource-variable%2Finstrument-sans/5.3.0) | 5.3.0 | 5.3.0 | Keep |
| [@fontsource-variable/jetbrains-mono](https://registry.npmjs.org/@fontsource-variable%2Fjetbrains-mono/5.3.0) | 5.3.0 | 5.3.0 | Keep |
| [@lucide/svelte](https://registry.npmjs.org/@lucide%2Fsvelte/1.69.0) | 1.61.0 | 1.69.0 | Upgrade |
| [@microsoft/tui-test](https://registry.npmjs.org/@microsoft%2Ftui-test/0.1.1) | 0.1.1 | 0.1.1 | Keep; refresh compatible transitives |
| [@playwright/test](https://github.com/microsoft/playwright/releases/tag/v1.65.0) | 1.64.1 | 1.65.0 | Upgrade with matching browsers |
| [@sveltejs/vite-plugin-svelte](https://registry.npmjs.org/@sveltejs%2Fvite-plugin-svelte/7.3.1) | 7.3.1 | 7.3.1 | Keep |
| [@tailwindcss/vite](https://registry.npmjs.org/@tailwindcss%2Fvite/4.3.4) | 4.3.3 | 4.3.4 | Upgrade with Tailwind |
| [@typescript/native alias](https://registry.npmjs.org/typescript/7.0.2) | npm:typescript@7.0.2 | 7.0.2 | Keep the alias |
| [bits-ui](https://registry.npmjs.org/bits-ui/2.20.6) | 2.20.2 | 2.20.6 | Upgrade |
| [clsx](https://registry.npmjs.org/clsx/2.1.1) | 2.1.1 | 2.1.1 | Keep |
| [lucide-svelte](https://registry.npmjs.org/lucide-svelte/1.0.1) | 1.0.1 | 1.0.1; deprecated | Migrate existing imports, then remove |
| [svelte](https://registry.npmjs.org/svelte/5.57.3) | 5.57.3 | 5.57.3 | Keep |
| [svelte-check](https://registry.npmjs.org/svelte-check/4.7.8) | 4.7.7 | 4.7.8 | Upgrade; retain the TypeScript 6 peer |
| [tailwind-merge](https://registry.npmjs.org/tailwind-merge/3.7.0) | 3.7.0 | 3.7.0 | Keep pending the Variants decision |
| [tailwind-variants](https://github.com/heroui-inc/tailwind-variants/blob/main/.docs/migrations/v3-to-v4.md) | 3.3.1 | 4.0.1 | Assess as a separate major migration |
| [tailwindcss](https://registry.npmjs.org/tailwindcss/4.3.4) | 4.3.3 | 4.3.4 | Upgrade with its Vite plugin |
| [tw-animate-css](https://registry.npmjs.org/tw-animate-css/1.4.0) | 1.4.0 | 1.4.0 | Keep |
| [typescript](https://registry.npmjs.org/typescript/7.0.2) | 6.0.3 | 7.0.2 | Retain 6.0.3 for the checker peer |
| [vite](https://registry.npmjs.org/vite/8.3.6) | 8.3.5 | 8.3.6 | Upgrade |

The npm audit queried 169 unique package names across 186 resolved name/version pairs and 191 lockfile keys.
All metadata queries succeeded.
One hundred three names had a locked version differing from the registry's latest tag.
This comparison does not identify 103 compatible upgrades.
There are no declared overrides or resolutions.

The shadcn-svelte registry supplies copied component source.
There is no installed shadcn package to upgrade.
Do not regenerate the component library during dependency maintenance.

### Managed Runtimes And External Tools

| Dependency | Current project state | Observed release | Planned disposition |
| --- | --- | --- | --- |
| [LiteRT-LM CLI, API, builder](https://pypi.org/project/litert-lm/0.19.1/) | All 0.18.1 | All 0.19.1 | Upgrade together after isolated acceptance |
| [Core LiteRT](https://pypi.org/project/ai-edge-litert/2.3.0/) | 2.2.0 | 2.3.0 | Retain the hold until exact legacy model validation passes |
| [SentencePiece](https://pypi.org/project/sentencepiece/0.2.3/) | 0.2.2 | 0.2.3 | Require legacy embedding validation |
| [llama.cpp](https://github.com/ggml-org/llama.cpp/releases/tag/v0.9.0) | b11669, from stable v0.7.0 | Stable v0.9.0 references b12110 | Select b12110 |
| [uv](https://github.com/astral-sh/uv/releases/tag/0.13.7) | External prerequisite; no repository pin | 0.13.7 | Record the acceptance environment; avoid a new management layer |
| [Python](https://www.python.org/downloads/) | No explicit installer interpreter pin | 3.15.2; supported 3.14 patch 3.14.10 | Use a wheel-compatible interpreter for isolated acceptance |
| [OpenVINO companion](https://pypi.org/project/openvino/2026.4.1/) | Selected archive requires 2026.4.1 | 2026.4.1 | Retain the selected asset's exact requirement |

Python transitives remain resolver-managed rather than project-owned pins.
Record the resolved candidate environment during isolated installation.
Do not add speculative pins for every transitive package.

## Stages 2 And 3: Application Dependency Work

### Go And Wails

- [x] Upgrade Bubble Tea and SQLite with focused TUI, persistence, cancellation, and replay checks.
- [x] Upgrade Wails in `desktop/wails`, using `GOWORK=off`.
- [x] Update the affected root, TUI, and shell `go.mod` and `go.sum` files together.
- [x] Synchronize the root/TUI workspace separately; `go.work` excludes the Wails module.
- [x] Recalculate the resulting module graph before considering additional indirect updates.
- [x] Verify native Wails development and packaged lifecycle behavior.

Preserve SQLite's [required libc version](https://pkg.go.dev/modernc.org/sqlite#hdr-Fragile_modernc_org_libc_dependency), v1.79.0 for SQLite v1.61.1.
Keep Bubble Tea's selected ultraviolet revision unless a demonstrated defect requires another version.
Retain Wails' patched `task/v3` dependency unless its upgraded graph changes it.
Keep the application's Charm imports on v2.
Do not rewrite Wails' separate internal tooling dependencies to those module paths.
Avoid `go get -u all`.
Keep the existing cgo backend and project builders.
Do not adopt Wails' experimental backends or new packaging features during this upgrade.

### Frontend

- [x] Apply the compatible frontend version changes from the snapshot.
- [x] Regenerate `bun.lock` through Bun.
- [x] Normalize its stale root workspace name through that regeneration.
- [x] Refresh compatible transitive versions within their parent ranges.
- [x] Refresh Playwright's matching browser binaries.
- [x] Preserve the existing Playwright runner and production session-boundary build check.
- [x] Verify session reload, hidden Chat, dialogs, keyboard actions, and mouse actions.

Keep TypeScript 6.0.3 and the existing native compiler alias at 7.0.2.
The proposed checker still requires a TypeScript 5 or 6 peer.

| Parent constraint | Planned treatment |
| --- | --- |
| Vite 8.3.6 uses Rolldown `~1.2.16` | Select 1.2.16 rather than the newer 1.3 line |
| Bits UI selects runed `^0.35.1` and svelte-toolbelt `^0.10.7` | Preserve those compatible lines |
| Svelte fixes aria-query 5.3.1 and constrains devalue/magic-string | Preserve its selected versions and ranges |
| svelte-check uses Chokidar 4 | Do not force Chokidar 6 |
| tui-test permits newer Koffi 3.3.x | Refresh within range and run rendered TUI E2E |
| Tailwind packages include native platform packages | Keep their versions aligned during lock regeneration |

Use the fixed-version npm metadata linked above to verify these parent constraints.
Review the [Playwright release notes](https://github.com/microsoft/playwright/releases/tag/v1.65.0) for cookie, inert-element, accessibility, and class-field changes.

### Retained TS6/TS7 Contract And Full-Migration Blockers

Keep the current dual installation during the planned maintenance:

```text
typescript: 6.0.3
@typescript/native: npm:typescript@7.0.2
web:check: svelte-check --tsconfig ./web/tsconfig.json --tsgo-experimental-api
```

The native diagnostic engine is already selected through the TS7 adapter.
The canonical TypeScript 6 package supplies legacy compiler APIs used by Svelte transformations.
This is a runtime dependency as well as a peer-version constraint.

The [official checker documentation](https://github.com/sveltejs/language-tools/blob/master/packages/svelte-check/README.md) explicitly requires both TypeScript 7 and TypeScript 6.
The inspected [svelte-check 4.7.8 artifact](https://registry.npmjs.org/svelte-check/-/svelte-check-4.7.8.tgz) imports `typescript` and calls legacy APIs including `createSourceFile`.
Its native adapter discovers `@typescript/native` separately.
[TypeScript 7.0.2](https://registry.npmjs.org/typescript/7.0.2) does not export those legacy functions from its package root.
Replacing canonical TypeScript 6 with TypeScript 7 would remove APIs the checker still requires.
Upgrading the checker to 4.7.8 does not remove this blocker.
See also [Microsoft's API transition explanation](https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/).

A tracked-source audit found no first-party compiler API imports, custom transformers, or compiler plugins requiring TS6 independently.
That is static evidence, not a successful compilation result.
The planning audit found no local `node_modules`, so it did not verify compiler execution.
The execution receipt records the subsequently installed and checked toolchain.

- [x] Retain the canonical TypeScript 6 package and TS7 alias during checker and frontend upgrades.
- [x] Preserve the explicit native checker flag.
- [x] Verify the selected native compiler's package path and version before adding tooling checks.
- [x] Avoid assuming that bare `tsc` selects TS7 or that a `tsgo` binary exists.
- [x] Keep a full TS7-only migration deferred until the official Svelte checker removes its legacy API dependency.
- [ ] Require a supported native-engine discovery path before removing the alias.
- [ ] Verify the resulting graph contains no TypeScript 6 before claiming a TS7-only toolchain.
- [ ] Run full Svelte diagnostics and all additional coverage below before accepting that future migration.

Do not override the checker peer constraint or replace its compiler API through a custom compatibility wrapper.
A future TypeScript release alone does not establish Svelte checker compatibility.

### Missing Type-Check Coverage

The current [web configuration](../web/tsconfig.json) includes `web/src` declarations, TypeScript files, and Svelte components.
The following table preserves the original coverage gaps.
The execution added explicit checks and records their JavaScript fixture limits.

| Files | Current execution path | Planned type-check coverage |
| --- | --- | --- |
| `web/vite.config.ts`, `web/playwright.config.ts` | Vite and Playwright load the configurations | Include both in explicit native TS7 checks |
| `web/e2e/shell.spec.ts` | Playwright transforms and executes the test | Include browser E2E types in explicit checks |
| `scripts/check-desktop-config.ts` | Bun executes structural assertions | Add semantic checking for the maintenance script |
| `tests/tui/*.ts` | Bun executes the tests and harness | Include all three files with the required Bun/Node declarations |
| `web/src/**/*.test.js` | Bun executes ten JavaScript test files | Explicitly include them in whole-repository checking |
| `desktop/tsconfig.json` (retired during execution) | No current package script invokes it | Decide whether to retire or integrate this redundant native-bridge subset |

`allowJs` and `checkJs` do not include unimported JavaScript tests outside the configured include patterns.
Vite, Playwright, and Bun execution do not establish semantic type-check coverage.
The broad repository validator currently does not run the frontend checker.

- [x] Add explicit native TS7 checks for the uncovered tooling, configurations, E2E, and TUI files.
- [x] Supply only the Bun/Node declarations required by those files.
- [x] Preserve browser types and the `$lib` alias for application checking.
- [x] Use a separate tooling configuration if its runtime globals require that separation.
- [x] Include the JavaScript tests explicitly when claiming whole-repository coverage.
- [x] Connect the added coverage to a documented verification command.
- [x] Record the covered file sets and require zero type errors.
- [x] Retain separate execution tests for runtime behavior.

Do not replace Svelte component checking with plain `tsc`.
Do not claim that a successful web check covers every TypeScript file in the repository.

### Separate Frontend Migrations

- [x] Check icon export parity before replacing the remaining `lucide-svelte` imports.
- [x] Migrate `App.svelte`, `Chat.svelte`, `Launch.svelte`, and `CommandCenter.svelte` to the scoped package.
- [x] Remove the deprecated package after checking the rendered icons.
- [x] Assess Tailwind Variants 4 against the badge, button, and tabs-list components.
- [x] Verify class merging, variant types, empty returns, custom configuration, and bundle output.
- [x] Retain 3.3.1 as an explicit hold if the major migration expands scope.

The [Variants migration guide](https://github.com/heroui-inc/tailwind-variants/blob/main/.docs/migrations/v3-to-v4.md) changes merge behavior and warns about duplicate merge engines.
The existing `web/src/lib/utils.ts` also uses `tailwind-merge`.
Do not remove that utility dependency without checking its callers.

## Stage 4: Managed Runtime Work

### LiteRT-LM

- [x] Recheck official CLI, API, and builder metadata for the proposed 0.19.1 release.
- [x] Verify its exact upstream revision and official wheel hashes.
- [x] Update installer versions, source URLs, component validation, and integrity metadata together.
- [x] Refresh the six upstream module hashes in `internal/runtimeinstaller/litert-integrity.json`.
- [x] Refresh official-source fixtures in `scripts/real_runtime_smoke_test.go`.
- [x] Update installer, probe, and version-specific E2E assertions together.
- [x] Advance `requiredLiteRTVersion` in `internal/runtimeconfig/config.go` with the candidate's validated runtime contract.
- [x] Reconcile exact-version acceptance checks in `e2e/suite.go`, `e2e/runtime_backend.go`, and `e2e/native_embedding_e2e_test.go`.
- [x] Preserve tests that intentionally reject older or incompatible components.
- [x] Test installation in a disposable application home and isolated runtime/model registries.
- [x] Verify CPU/GPU chat and native CPU/GPU embeddings through global and concrete routes.
- [x] Verify restart, cache retention, cancellation, generation selection, failure preservation, and cleanup.

The observed 0.19.1 tag resolves to `7a03724cece417f1724c923b3d527b4319730841`.
Retain unmodified upstream packages and strict path, version, ordering, and hash checks.
Adapt integrity validation only when verified upstream changes require it.

The [0.19.0 release](https://github.com/google-ai-edge/LiteRT-LM/releases/tag/v0.19.0) changes the C API.
This project uses CLI/HTTP boundaries; test them without introducing new bindings.
The [0.19.1 release](https://github.com/google-ai-edge/LiteRT-LM/releases/tag/v0.19.1) adds GPU multimodal support.
That availability does not establish semantic audio acceptance for WU-13.
Keep retired GPU decode controls and unsupported dedicated reranking boundaries unchanged.
Preserve existing speculative-decoding behavior unless a tested migration requires another representation.

### Python, Core LiteRT, And SentencePiece

The relevant Core LiteRT wheels support CPython through 3.14, not 3.15.
uv 0.13 changed its default stable interpreter to Python 3.15.
The current installer passes no explicit interpreter selection.

- [x] Exercise a fresh installation without relying on an existing compatible tool environment.
- [x] Use Python 3.14.10 as the supported interpreter candidate when explicit selection is necessary.
- [x] Add interpreter selection to the existing installer only if the fresh-install check demonstrates that requirement.
- [ ] Validate Core LiteRT and SentencePiece with the exact legacy seq512 model and tokenizer. Hold: artifacts are absent and gated.
- [x] Retain the current pins if those gated artifacts remain unavailable.
- [x] Record an explicit hold instead of substituting seq2048 or native EmbeddingGemma 2 evidence.

Do not change the host interpreter, obtain credentials, or accept model terms through this plan.
Preserve the legacy embedding path documented in [the October dependency receipt](dependency-upgrade-20261026.md#compatibility-holds).

### llama.cpp

- [x] Recheck stable v0.9.0 and its `nightly-tag.txt` reference to b12110.
- [x] Update every existing runtime and companion URL with the corresponding official digest.
- [x] Preserve the existing target inventory.
- [x] Verify application-managed installation, Metal chat, embeddings, reranking, and clean shutdown on macOS.
- [x] Preserve Windows/Linux native inference as separate uncompleted target gates.

All 30 existing asset names had [b12110 equivalents](https://github.com/ggml-org/llama.cpp/releases/tag/b12110) during the availability check.
Additional upstream assets do not justify new project targets.
Do not select the newer nightly merely because its build number is higher.

### Preservation And Receipts

- [x] Preserve installed selections, models, model IDs, indexes, caches, credentials, and application data.
- [x] Verify that failed validation retains the previous selected generation.
- [x] Append a dated receipt with exact source, runtime/model hashes, commands, results, and exclusions.
- [x] Update current support descriptions only after the relevant checks pass.
- [x] Preserve historical 0.18.1 and Tauri receipts.
- [x] Record the candidate graph and resolved Python environment.

## Stage 5: WU-18 Completion

### Finding Inventory And Evidence Limits

WU-18 already has substantial merged remediation, but no dedicated acceptance receipt.
The Wails migration receipt explicitly leaves WU-18 unaccepted.
The durable consolidated `opusreview.md` is dated July 26.
The October 28 finding inventory referenced by WU-18 was not found in the repository.

- [ ] Recover the original inventory if available. Unavailable: Git and scoped Codex history did not contain it.
- [x] Map every active requirement and acceptance criterion to source, tests, contracts, and evidence.
- [x] Reconstruct missing dispositions from the remediation diff when necessary.
- [x] Label reconstructed dispositions and record any unresolved provenance gap.
- [x] Keep unaccounted findings open for independent review.

### Required Repairs And Coverage

| Area | Current source or coverage | Planned completion |
| --- | --- | --- |
| Malformed SSE replay | `web/src/lib/api/sse.ts` refreshes state but retains the reconnect cursor after malformed data | Reproduce malformed-tail replay; implement authoritative recovery; preserve callback isolation |
| Runner update cleanup failure | `internal/supervisor/supervisor.go` cancels, publishes, and restarts monitoring after cleanup failure | Add a deterministic failure regression for the full branch |
| Stop during restart backoff | `TestSupervisorScheduledRestartRejectsStaleStopGeneration` checks the stale predicate | Add a channel-controlled wait/stop/release test proving no revival |
| SQLite replay failure | `internal/store/sqlite/command_bus.go` returns an unattached in-memory fallback | Add a constructor regression proving usability and preservation of durable data |
| Persistence and concurrency | Snapshot rollback and revision checks have existing coverage | Reconcile replay, optimistic concurrency, cancellation, reopen, and flush-failure behavior |
| HTTP and WebSocket errors | Operation panic containment and tunnel tests exist | Verify structured errors and every relevant handler boundary |
| Proxy credentials | Global, concrete runner, rerank, and WebSocket paths have stripping or allowlists | Map all four entry paths to boundary tests and documented behavior |
| Rerank and media types | Bounds, generation deadlines, JSON checks, and method ordering have tests | Recheck final behavior against API.md and OpenAPI |
| TUI actions and modals | Asynchronous action and modal-hit tests exist | Verify keyboard/mouse behavior and absence of network I/O in session Update paths |
| Web palette and chat | Reactive dependencies, callback isolation, serialized mutations, and reload coordination exist | Add palette freshness coverage; verify chat drafts, stale writes, and task-triggered reloads |
| UI evidence | Current Wails evidence covers Dashboard/Resources and shell lifecycle | Capture changed Chat, palette, and TUI states through current supported paths |

The malformed SSE tail is a source-grounded failure path, not a completed runtime reproduction.
The missing branch regressions are coverage gaps rather than proven production defects.

### Focused Task Sequence

- [x] Add a bounded malformed-tail/disconnect regression before repairing SSE recovery.
- [x] Cover malformed JSON, invalid actions with valid revisions, malformed gaps, callback failures, and a valid successor.
- [x] Recover from an authoritative server revision without inventing or blindly incrementing the cursor.
- [x] Define bounded retry behavior when authoritative state refresh fails.
- [x] Preserve valid-event callback-failure isolation.
- [x] Correct the stale callback-success comment in `sse.ts` after establishing the final cursor contract.
- [x] Add the cleanup-error regression with cancellation, publication, replacement monitoring, and returned-error assertions.
- [x] Add the replay-constructor regression using disposable data.
- [x] Assert an unattached backend, usable dispatch, and unchanged durable events after replay failure.
- [x] Add the controlled restart-backoff regression without arbitrary sleeps.
- [x] Add a rendered palette test with live service, runner, selection, or settings changes.
- [x] Reconcile the remaining matrix rows against the upgraded source.
- [x] Update API.md and OpenAPI where final API behavior requires changes.

Retain `TestChatSessionUpdatePerformsNoIO`, `TestUserActionsPerformNoBlockingIO`, and `TestModalOwnsMouseHitRegistry`.
Retain credential, rerank-limit, timeout, and media-type boundary tests.
Add focused tests only where an actual behavior or coverage gap requires them.

### Native And Rendered Evidence

- [x] Follow [docs/desktop-debugging.md](desktop-debugging.md) for Wails development verification.
- [x] Use Vite at `http://127.0.0.1:5173` and a fixed-port core through `VITE_G0LITELLAMA_ORIGIN`.
- [x] Launch the shell with `G0LITELLAMA_DESKTOP_DEV=1`.
- [x] Verify changed Chat and palette states in the native Wails webview.
- [x] Capture each changed significant state after it settles.
- [x] Verify changed TUI actions through rendered E2E and fresh screenshots.
- [x] Record logical display dimensions, usable area, content viewport, and device scale.
- [x] Use the supported landscape desktop boundary and disposable data.
- [x] Distinguish inline captures, exported PNG files, browser fixtures, and historical images.
- [x] Update `g0litellama_ui_analysis_report.md`, relevant UI documents, and screenshot provenance.

Browser fixtures and the existing Wails Dashboard image do not establish changed Chat or palette behavior.
Do not perform mobile, portrait, or narrower-layout work.

## Stage 6: Verification And Independent Acceptance

Run focused checks after each substantive dependency group or WU-18 repair.
Run the broad gate once the final candidate is ready.
Repeat affected checks only after changes, failures, or unresolved concerns justify them.

The following commands formed the execution gate.
The execution receipt records actual commands, results, and bounded exclusions.

```bash
PYTHONDONTWRITEBYTECODE=1 scripts/validate.sh
go test -race ./internal/proxy/... ./internal/catalog/... ./internal/runtimeinstaller/...
bun run web:check
bun run web:test
bun run web:build
bun run desktop:check
bun run web:e2e
bun run e2e:tui
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest tests.test_loop_factory
PYTHONDONTWRITEBYTECODE=1 python3 bin/loop-factory scan
PYTHONDONTWRITEBYTECODE=1 python3 bin/loop-factory dispatch --agent codex --limit 1
git diff --check
```

The validator covers root/TUI tests, targeted race checks, separate Wails checks, OpenAPI, architecture, and migration guards.
Root `go test ./...` alone excludes the separate TUI and Wails modules.
Require the Wails checks to run rather than accepting a prerequisite skip as native verification.
Run the additional native TS7 coverage command after its future implementation.
The execution receipt records the added native TS7 coverage and its explicit JavaScript fixture limits.

For the declared runtime and macOS scope, the execution ran these additional checks:

```bash
G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh
scripts/desktop-lifecycle-e2e.sh
```

Configure the real runtime suite against isolated candidate installations before running it.
Require every claimed physical combination to run without skips.
Use the existing desktop builders and packaged-smoke helper for a bundle from the exact candidate.
Verify production tags, embedded assets, artifact identity, lifecycle, listener removal, and cleanup.
Native screenshots and real inference remain additional evidence beyond automated fixture checks.

- [x] Obtain independent non-mutating review of source, connected paths, tests, contracts, and evidence.
- [x] Repair findings through the same writer.
- [x] Obtain the same reviewer's recheck.
- [x] Record exact source, commands, results, exclusions, review disposition, and cleanup.
- [x] Update the roadmap and spec together after WU-18 acceptance and applicable archival authority. Review accepted; the explicit follow-up authorized archival, which is complete.
- [x] Keep the September WU-16 receipt historical.
- [ ] Re-accept the resulting release candidate before WU-17 activation. Future gate: the reviewed maintenance candidate does not activate distribution.

Do not infer WU-18 acceptance from merged source, directory placement, or migration checks.
Do not infer Windows/Linux native acceptance from cross-compilation.
Do not infer WU-13 acceptance from new upstream features.
Do not start distribution or publication through this plan.

## Explicit Deferrals

Retain separate decisions for event retention, replay capacity, and collision-query optimization.
Retain synchronous checksum verification before model use.
Keep the recorded startup delay visible rather than redefining the soft target.
Defer signing, notarization, installers, updater, store publication, new targets, and speculative framework changes.
Clean only task-created temporary artifacts and processes after future verification.

## Execution Disposition

Completed boxes refer to the November 7 execution and its linked evidence.
The three unchecked TS7-only conditions govern a future migration, which remains explicitly deferred.
Exact legacy embedding validation remains held until its gated artifacts become available.
Original-inventory recovery remains unavailable; reconstructed criteria and the provenance gap receive independent review.
The roadmap and spec record final independent acceptance and the subsequent explicit archival request.
A committed release candidate still requires separate re-acceptance before WU-17 activation.
No inbox unit was activated.
