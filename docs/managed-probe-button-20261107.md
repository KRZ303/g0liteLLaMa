# Managed LiteRT probe button repair

Date: November 7, 2026, Europe/Warsaw.
Base source: `640a5ea16d24eba868b0886cd1f0089ac6c031d7` on `main`.
Status: source repair, native verification, clean-source installation, and preservation checks complete.

## Root cause and behavior

Both System probe buttons sent only `markFailed`.
The server therefore selected the implicit probe path, which rejects selected runtimes without an explicit model-bearing request.
The shared frontend helper now requests managed LiteRT CPU and GPU checks explicitly.
The server still selects the runtime generation, configured main model, and model ID.

## Decisions

- P01: Repair the existing request builder; preserve the endpoint, shared task, cancellation, and `markFailed` behavior.
- P02: Request both CPU and GPU regardless of current readiness, so missing or stale evidence can recover.
- P03: Preserve strict runtime, model, registry, and authoritative evidence validation.
- P04: Do not request NPU checks, install runtimes, download models, or change operator overrides.
- P05: Keep both button labels and add a short description of their managed checks.
- P06: Verify both request forms in unit tests, rendered browser tests, and native Wails operation.
- P07: Preserve the live models and settings; verify the existing Gemma registry link before running real probes.
- P08: Use disposable database and backend evidence paths during development inspection against the actual selected runtime and canonical model.
- P09: Keep WU-13 and WU-17 blocked.
- P10: Commit and push the reviewed repair; exclude private backups and generated artifacts.
- P11: Leave the inherited stale terminal progress detail outside this request; terminal status and retry controls remain correct.
- P12: Replace the stopped installed bundle through a verified sibling staging directory; retain the previous app for rollback.

## Verification

The new request regression failed for both `markFailed` values before the repair.
It passed after the shared helper included the explicit managed CPU/GPU selectors.
The following checks passed:

- `scripts/validate.sh`, including root/TUI Go tests, race checks, desktop checks, OpenAPI, architecture guards, and 25 Python tests.
- `bun run typecheck`: zero errors and warnings.
- `bun run web:build`: successful production build and session-boundary guard.
- `bun run web:test`: 88 tests passed.
- `bun run web:e2e`: 65 tests passed.
- The System lifecycle browser regression verifies both exact payloads, cancellation, failure visibility, and reusable controls.
- `scripts/build-desktop.sh dist/managed-probe-button-20261107 aarch64-apple-darwin`: successful candidate bundle.
- `python3 scripts/check-openapi.py` and `git diff --check` passed.

## Native development evidence

The native shell used `G0LITELLAMA_DESKTOP_DEV=1`, Vite on port 5173, and the fixed core on port 9379.
A private inspector build used the actual application home, selected runtimes, canonical model, and existing LiteRT registry.
Supported environment overrides redirected the database and backend evidence to private disposable files.
The baseline database remained at revision 831 with no event tail during development verification.
Settings, chats, wizard state, and runner definitions matched the pre-task baseline.
The registry model link resolved to the canonical Gemma file before inference.

Both native action modes completed actual CPU and GPU inference through the selected LiteRT-LM 0.19.1 generation.
Each backend returned exactly `G0LITELLAMA_PROBE_OK` and wrote fresh sealed evidence.
The first action recovered missing readiness; the second action refreshed both successful records.
Neither action changed operator overrides or installed resources.
The task IDs were `cc6ad959274ba6a795fba49e05026d38` and `37baa35b2b6ddab234c27b41136a5e91`.
The task changed from running to completed, and both buttons became available again.
The native inspector console showed no application errors.
Reload reconnected the authenticated service and retained completed tasks and available backends.

Computer Use captured the controls, running task, cancellation control, completion, and CPU/GPU readiness inline.
No exported PNG artifact is claimed.
The display measured 2560×1440 logical pixels and 5120×2880 physical pixels at 2× scale.
WebKit reported usable bounds `(81,30,2479,1410)` and a 1279×820 viewport without horizontal overflow.
The native log reported a 1279×851 window, 1279×819 content bounds, and rounded 1280×820 webview bounds.
The [debugging guide](desktop-debugging.md#reproduce-managed-probe-captures) provides reproducible capture steps.
The development shell exited through native Quit; its listener and task-owned Vite server stopped.

## Preservation and review

Private backups preserve the previous app, database, application configuration, registry, and browser storage.
Baseline inventories record model metadata and runtime selector hashes.
The installed bundle was built from clean functional commit `411049c88bb5cc05f1eddef4585087c3ffa9d57f`.
Both executable build records contain that revision and `vcs.modified=false`.
All four installed bundle files match the completed build by SHA-256.
The prior installed bundle remains available in the private preservation directory.
The candidate packaged smoke verified launch, single-instance behavior, the in-process core, and clean SIGTERM cleanup.

The installed app launched through macOS LaunchServices without environment overrides.
Both native actions completed real CPU and GPU inference and refreshed the live sealed evidence.
The installed task IDs were `72dc7bb9b853396ca7da6b9e8324b549` and `791b5ab64585989d21dff83ea1d9dd86`.
Both CPU/GPU records contain LiteRT-LM 0.19.1 identity and the exact success sentinel.
The actual System controls and completed task were captured inline through Computer Use.
Native Quit stopped the shell before the database comparison.

The post-Quit snapshot reached revision 842 with no unapplied event tail; SQLite integrity passed.
Settings, chats, wizard state, and every runner definition match the pre-task semantic baseline.
All 27 baseline files or links beneath the model root retain their metadata, including generated caches and directory metadata files.
All 19 baseline registry files or links retain their metadata; these include model links and generated caches.
No entries were added or removed from either inventory.
Bootstrap configuration and both runtime selector hashes remain unchanged.
The Gemma registry link still resolves to the canonical model.
The live backend evidence changed only through the requested successful managed checks.

The app was relaunched normally after comparison.
Native Dashboard controls restarted the preserved `LM-E-1` and `LR-E-1` embedding runners.
Both runners became healthy, and the app remains open on Dashboard.
The preserved external `main-litert` definition remains unavailable while its external service is absent.
Independent non-mutating review accepted the request fix and the actual development CPU/GPU evidence.
Independent final review accepted delivery after verifying the installed hashes, inference records, preservation receipts, and documentation.
WU-13 and WU-17 remain blocked and unchanged.

## Limits

This change does not add NPU probes or accept Windows/Linux physical runtime behavior.
Cancellation and failure recovery have browser regression coverage; native checks used successful inference without damaging resources.
The inherited completed card can retain its previous “backend probe running” detail at 100%.
The completed status, readiness evidence, and retry controls remain correct.
Browser-local appearance preferences can reset across ephemeral origins; the core preservation check does not claim preference migration.

Private evidence is retained under `dist/managed-probe-button-20261107/` with directory permissions 0700.
Receipts include `native-dev-verification.json`, both development action records, `installed-final.json`, both installed action records, and `preservation-after.json`.
A later documentation-only commit records this final evidence without changing the installed functional source.
