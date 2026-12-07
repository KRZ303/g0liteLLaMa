# Desktop Acceptance Evidence

Evidence is revision-specific. The WU-16 section records the last accepted Tauri
candidate. Everything from that generation describes `desktop/src-tauri`; the
Rust shell has since been removed and replaced by the Wails v3 shell in
`desktop/wails`. The October 29 receipt below covers the Wails source.
No historical Tauri result carries forward as a current pass.

The later platform and performance sections preserve historical receipts.
WU-16 in [the roadmap](roadmap.md) records the September 26 candidate acceptance.
Generated bundles, traces, models, runtimes, and databases stay outside Git.
Canonical UI screenshots are deliberate tracked evidence under `docs/screenshots/current/`.
Unprefixed desktop files remain historical Tauri captures.
`wails-dashboard.png` is the October 29 native Wails capture described below.
Signing, notarization, updater, store, telemetry, and autostart claims are absent.

## November 19 Recommended setup

The macOS arm64 Wails app showed the first-install `uv` state, five missing items, and the enabled Install recommended button.
Resources marked both Apple Silicon candidates as recommended.
Separate Chromium fixtures exercised the batch and individual retry. [Guided setup capture provenance](https://github.com/KRZ303/g0liteLLaMa/blob/635283c39ce09329749d8cedcc9a4cb04eb5003b/g0litellama_ui_analysis_report.md#november-19-recommended-setup)

## November 19 Setup flow

On macOS arm64, the Wails development app opened Setup after account creation.
With a runtime present and no models or runners, only the runtime step was done.
After saving a model folder, the native restart control quit the shell. A restart applied the saved folder.
With an installed runtime, a catalog model, and a saved runner, Wails opened Dashboard. Setup showed all three steps done.
The UI report records the inline captures, display, viewport estimate, and separate Linux browser evidence. [Setup capture provenance](https://github.com/KRZ303/g0liteLLaMa/blob/635283c39ce09329749d8cedcc9a4cb04eb5003b/g0litellama_ui_analysis_report.md#november-19-setup-flow)

## November 19 password policy

The macOS arm64 Wails development app used Vite on port 5173 and a disposable core on port 9379.
Create account showed the eight-character requirement and kept the form open after a short submission.
Creating the disposable account with a valid password opened the connected Dashboard.
System showed the requirement beside New password. The Current password field had no minimum-length hint.

Computer Use captured both empty forms inline. The API key stayed hidden. No native PNGs were exported.
The detached WebKit inspector measured a 1279×820 CSS viewport on a 2560×1440 logical display at 2× scale.
The usable screen area measured 2479×1410 logical pixels. The native window measured 1279×851.

## November 18 account setup and restart

The macOS arm64 Wails development shell ran with `private_mac_apis`, Vite on port 5173, and the core on port 9379.
It used a disposable application home and database. The first window showed only Create account.
Submitting the form opened the connected Dashboard. The next launch opened the Dashboard directly.
System showed the username and OpenAI API address. It offered Change password and key controls with the key hidden.
Change password opened an empty form with two secure fields. The native Account section had no Sign out control.

Computer Use captured first launch, Account, and the empty password form inline. No native PNG was exported.
The display was 2560×1440 logical pixels at 2× scale. Native usable bounds were `(81,0,2479,1410)`.
The native window measured 1279×851. The detached WebKit inspector measured the content viewport at 1279×820 CSS pixels.
Both app runs exited through Cmd+Q. The account file had mode `0600`.

## November 18 single web UI

The macOS arm64 Wails development build used `private_mac_apis`, Vite at
`http://127.0.0.1:5173`, and the fixed loopback core on port 9379.
The session used a disposable application home and database.
The native inspector reported a 1279×820 CSS viewport at 2× with the
inspector detached. The logical display was 2560×1440 with usable bounds
`(81,0,2479,1410)`. The window measured 1279×851 including its title bar.
The console showed the Vite connection and viewport evaluation.

In Resources, Computer Use captured the native window inline with both Browse
buttons visible. Model folder Browse opened the native folder picker. Cancel
returned to Resources. View > Reload restored the connected UI and both
Browse buttons. The macOS application menu exposed Quit. Selecting Quit
closed the app and removed its core listener. These observations cover the
macOS application menu and webview. This run produced no native PNG export.

## November 18 LiteRT GPU embedding launch

The macOS arm64 Wails development shell used Vite on port 5173 and an isolated core on port 9379.
Computer Use captured the 740M GPU launch with both CPU checkboxes cleared.
It also captured the vision-only CPU override after Save profile confirmed the change.
The WebKit console showed Vite connection and hot reload messages.
The native log recorded a 2560×1440 logical display, usable bounds `(78,0,2482,1410)`, and 2× scale.
The window measured 1279×851, native content 1279×819, and webview bounds 1280×820.
The [screenshot manifest](screenshots/current/README.md#november-18-litert-gpu-embedding-launch) records the capture steps.

Separate managed API tests used LiteRT-LM 0.19.2 and the pinned 740M artifact on Apple M2 Pro.
The tests passed GPU defaults, each CPU override independently, both CPU overrides together, and an explicit CPU launch.
Each configuration accepted text, PNG, WAV, and a joint text, image, and audio request.
The 25 vectors contained 768 finite values and had unit norms.
The private runtime configurations matched the plans, and the saved profile survived a core restart.
The 440M GPU launch also returned text and PNG vectors and created a GPU vision cache.
The local managed verification receipts are under `dist/litert-media-launch-20261118/physical/`.
Windows and Linux GPU media inference remains unverified.

## November 18 EmbeddingGemma 2 variants

The macOS arm64 Wails development shell used Vite on port 5173 and the fixed core on port 9379.
The disposable home held LiteRT-LM 0.19.2 and both verified model files.
Resources listed both new models and the 740M catalog entry.
The launch form started both new runners on CPU.
The 270M runner disabled file selection and returned a text vector with 768 dimensions.
The 440M runner advertised PNG and JPEG and returned a vector with 768 dimensions for text and a PNG.
Computer Use captured both results inline.

The native log recorded a 2560×1440 logical display, usable bounds `(78,0,2482,1410)`, and 2× scale.
The window measured 1279×851, native content 1279×819, and webview bounds 1280×820.
The startup inspector showed Vite connection messages.
Explicit Quit closed the isolated shell and stopped both runners.

Separate managed API tests exercised both models on CPU and GPU.
They covered text batches, PNG, JPEG, mixed text and image, and unsupported inputs.
The local receipts are under `dist/embeddinggemma2-variants-20261118/`.
The [screenshot manifest](screenshots/current/README.md#november-18-embeddinggemma-2-variants) records the native capture steps.

## November 18 Dependency Upgrade

The development shell used Go 1.27.4 and Wails 3.1.0 on macOS arm64.
Vite 8.3.8 served port 5173. The shell used a disposable home and the fixed core port 9379.
The logical display measured 2560×1440 at 2× scale.
The native usable bounds were `(81,0,2479,1410)`.
The native window measured 1279×851 and its content measured 1279×819.
The detached WebKit inspector measured a 1279×820 viewport with no horizontal overflow.
The console showed Vite connection messages and no application errors.

Follow [the desktop debugging guide](desktop-debugging.md#inspect-the-native-shell).
Detach the inspector and reload the webview.
Check that Dashboard shows Service connected.
Capture Dashboard with Codex Computer Use.
Open Resources and confirm the 0.19.2 and b12359 candidates.
Open the model-folder dialog and cancel it.
Use explicit Quit and confirm the owned listener disappears.

The Dashboard capture is inline Computer Use evidence.
The existing tracked PNGs retain their original capture provenance.
The runtime verification used a separate home as recorded in [the runtime receipt](runtime-upgrade-20261118.md).

The validator, type checks, 88 web unit tests, and 65 Chromium tests passed.
The packaged smoke and native lifecycle scripts passed.
The first rendered TUI run timed out waiting for the maintenance reset dialog.
The unchanged candidate passed that test three times and passed all 47 tests on a full rerun.

## November 7 Managed Probe Repair

The [repair receipt](managed-probe-button-20261107.md) records the System button correction and decision audit.
The existing managed API performs CPU and GPU inference through the selected LiteRT generation and configured main model.
Native Wails development controls recovered missing CPU/GPU readiness using the actual LiteRT-LM 0.19.1 installation.
Both backends returned the required success sentinel and wrote sealed evidence.
The task changed from running to completed, and both action buttons became available again.
The native inspector measured a 2560×1440 display and usable bounds `(81,30,2479,1410)`.
The content viewport measured 1279×820 at 2× scale without horizontal overflow.
Inline captures establish native behavior; no new PNG export is claimed.
The installed repeat used clean source `411049c88bb5cc05f1eddef4585087c3ffa9d57f` through LaunchServices without environment overrides.
Both native actions refreshed real CPU/GPU evidence, and the post-Quit model, registry, and semantic state comparisons passed.
The final app remains open with both preserved embedding runners healthy.

## November 7 Maintenance Candidate

The [maintenance receipt](maintenance-execution-20261107.md) binds the reviewed working-tree source and exact package hashes.
The [runtime upgrade receipt](runtime-upgrade-20261107.md) records package provenance and the Python compatibility decision.
The [physical receipt](runtime-physical-20261107.md) records supported macOS inference combinations and preservation checks.
The September WU-16 and October Wails receipts remain historical.

The current shell selects Wails 3.1.0 and uses the existing cgo build path.
Native development inspection verified Chat, palette actions, dialogs, draft retention, authenticated reload, and scoped icons.
The logical display measured 2560×1440 pixels at 2× scale.
Its usable area measured (81,30,2479,1410), and its content viewport measured 1280×820 without document overflow.
The screenshot manifest records current native exports, inline captures, TUI renders, and reproduction steps.

The final package rendered connected Chat and the palette with the same disposable draft.
The builder used `production,webassets`; packaged smoke and native lifecycle checks passed without skips.
A native Quit exposed an inherited request-lifetime defect that delayed active SSE shutdown.
The shared HTTP `BaseContext` repair passed a real authenticated embedded-stream regression and race checks.
A rebuilt package then exited zero through native Cmd+Q without a shutdown deadline error or remaining listener.
A deliberately stalled replay reader retains the existing five-second forced-close fallback.
That stress result remains separate from clean native and draining-client shutdown.

Final source review and cleanup disposition are recorded in the maintenance receipt.
This receipt does not activate WU-17, publish artifacts, or claim Windows/Linux native acceptance.

## October 29 Wails Migration Verification

The source migration is committed on `wails_to_go`.
The implementation candidate is `ff458194b1b258d2449d5b60415a8b8cb0a00a22`.
`4e2f305` checkpoints the previous working tree, including separate WU-18 remediation.
`b1151b3` fixes reload-safe authentication; `ff45819` completes shell and build integration.
This receipt does not accept WU-18, reactivate WU-17, or publish a release.

The packaged macOS arm64 shell was built from clean candidate `ff45819`.
`go version -m` confirms `production,webassets`, that revision, and `vcs.modified=false`.
Its bundle includes the desktop executable, standalone CLI, icon, and `Info.plist`.
The standalone CLI is not a child service for the desktop shell.
The shell hosts the core in-process and exposes authenticated native commands.

### Automated verification

All commands below passed during migration completion:

- `PYTHONDONTWRITEBYTECODE=1 scripts/validate.sh`, including root/TUI Go tests, targeted race tests, separate shell checks, OpenAPI, architecture, migration guards, and 25 Python tests.
- `bun run web:check`: zero errors and warnings.
- `bun run web:test`: 71 tests passed.
- `bun run web:e2e --grep-invert 'Resources native picker|desktop session survives'`: 58 tests passed.
- `bun run web:e2e --grep 'Resources native picker|desktop session survives'`: two tests passed.
- `bun run e2e:tui`: all 47 rendered tests passed.
- `(cd desktop/wails && GOWORK=off go test -tags private_mac_apis ./...)`.
- `(cd desktop/wails && GOWORK=off go test -tags production,private_mac_apis ./...)`.
- `scripts/build-desktop.sh /tmp/g0litellama-wails-migration aarch64-apple-darwin`.
- `scripts/desktop-packaged-smoke.sh aarch64-apple-darwin /tmp/g0litellama-wails-migration/desktop-aarch64-apple-darwin/g0liteLLaMa.app`.
- `scripts/desktop-lifecycle-e2e.sh`: one process, one loopback listener, no child core, clean SIGTERM, and no residue.

A fresh development launch passed with `web/dist` temporarily absent.
`desktop.sh` built without generated UI assets, Vite returned `200`, and the unauthenticated core returned `401`.
The wrapper stopped its shell and Vite, then the test restored the original generated assets.

Windows amd64 and arm64 cross-compilation passed with `GOOS=windows`, `CGO_ENABLED=0`, and `production,webassets`.
An additional amd64 build with `-ldflags '-H windowsgui'` produced a PE GUI executable.
Cross-compilation does not establish native Windows behavior.

### Native macOS observations

The development shell used Vite on `127.0.0.1:5173` and a core on `127.0.0.1:9379`.
Computer Use operated the real Wails window on macOS 27.0.1 and Apple M2 Pro arm64.
The development observations used the source later committed as candidate `ff45819`.
The production observations used the clean candidate bundle directly.

Confirmed observations:

- Dashboard and Resources rendered with Service connected.
- The macOS directory dialog opened through Browse; cancellation preserved the displayed path.
- Reload kept authentication and native Browse controls in both development and production.
- A native inspector request without a bearer header returned health `200` through the HttpOnly cookie.
- The fragment was absent and `document.cookie` could not read the session secret.
- Cmd+W and the native close button hid the fixed window while the listener remained.
- A second launch restored the same window; the listener retained the same owning PID.
- Cmd+Q exited and removed the listener.
- An invalid disposable application home displayed the native startup-failure dialog. Its Quit button exited with status `1` and left no listener.
- The opt-in native WebKit inspector opened after navigation.
- The native inspector console confirmed Vite connected successfully.
- The production context menu offered Reload without Inspect Element, and production excluded the private helper.

The display measured 1512x982 logical pixels, with 3024x1964 physical pixels at 2x scale.
Its usable area measured 1454x949 logical pixels at Cocoa origin (58,0).
The observed window measured 1279x851 logical pixels at (145,49).
The settled webview viewport measured 1279x820; horizontal overflow was false.
These are observed native dimensions, not a 1920x1080 logical requirement.

`docs/screenshots/current/wails-dashboard.png` is a native WebKit app-surface capture.
Computer Use selected `.app-shell` and invoked Capture Screenshot in the native inspector.
The PNG measures 2560x1642 and excludes window chrome.
The image was inspected for clipped/transitional content and private data.
Historical unprefixed screenshots remain Tauri evidence.

### Production startup and memory

Three background starts used clean candidate `ff45819`, an application-home override, and the configured model catalog.
The timer stopped when the core logged its listening origin; it did not measure the first interactive paint.
RSS was sampled five seconds after readiness and covers only the shell/core process, excluding WebKit helpers.
No inference runner was launched.

- Run 1: listener 4949.74 ms; shell RSS 108,608 KiB.
- Run 2: listener 4881.94 ms; shell RSS 112,176 KiB.
- Run 3: listener 4877.09 ms; shell RSS 111,888 KiB.

Median listener startup was 4881.94 ms; median shell RSS was 111,888 KiB.
This exceeds the historical 300–650 ms soft startup target.
Model verification remains synchronous; the migration preserves checksum validation.
The RSS scope differs from the historical controller-plus-sidecar measurements, so no memory improvement is claimed.

### Scope and remaining platform evidence

Independent review accepted the authentication, lifecycle, inspector, packaging, and migration-guard source without blocking findings.
No first-party Rust/Cargo project or Tauri frontend dependency remains.
Rust-built frontend tools remain third-party build dependencies and require no local Rust compiler.

Native Windows/Linux builds and first-run UI checks remain unverified.
PowerShell execution was unavailable on this host.
Native status-menu Show/Hide/Quit actions were not exercised; the tool did not expose the macOS status item.
Close, restoration, and Cmd+Q were verified separately.
No fresh screen-reader or physical inference acceptance is claimed.
The build emits upstream macOS object/deployment-version warnings; older macOS compatibility is not established.
Signing, installers, updater, and publication remain outside this migration receipt.
WU-13, WU-17, and the existing WU-18 review boundary remain unchanged.

### WU-15 Native Contract Verification — 2026-09-26

This receipt describes the Tauri shell, which has since been removed. Keep it as
historical evidence only.
These observations used `c9202c5` with the WU-15 diff on macOS 26.6.2, Apple M2 Pro arm64.
They establish the UI contract; WU-16 must bind release acceptance to one committed source revision.
The live Tauri MCP connected to the debug application and its isolated Go service.
An empty application home exposed runtime resolution before the desktop no-autostart rule.
The repair applies that rule first; its regression and rebuilt native startup passed without an installed runtime.

The user confirmed that this Retina MacBook qualifies as an FHD-equivalent landscape display.
The panel measures 3024x1964 physical pixels and 1512x982 logical pixels at 2x scale.
`NSScreen.visibleFrame` measured 1440x949 logical pixels, accounting for the Dock and menu bar.
CoreGraphics measured the startup window at top-left (72,33), width 1440, height 949.
Tauri reported the corresponding physical bounds (144,66), width 2880, height 1898.
The content viewport measured 1440x917; native title chrome accounts for 32 logical pixels.
MCP resizing to 1280x800 produced a 1280x768 viewport, with the primary Chat controls inside the window.
The configured minimum uses those 1280x800 logical dimensions.
Direct MCP resizing can bypass native minimum constraints; no user-drag clamp result is claimed.

The native WebView exposed intrinsic number-input overflow in the paired Chat settings.
A shared grid fix now keeps Temperature, Top P, Top K, and Seed inside the settings panel.
At both measured sizes, the panel's client width and scroll width matched at 274 pixels.
Every numeric field ended before the panel edge; the document had no horizontal overflow.
A DPR-2 browser regression covers the same 1440x917 and 1280x768 content dimensions.

Live Tauri checks preserved the legacy session's two messages and draft before and after explicit main-runner selection.
The recovery button focused the native selector, which listed only the eligible main fixture.
MCP lacks native select keyboard defaults, so a focused value/change event exercised the Svelte selection handler.
An MCP Enter event sent the preserved draft and produced an assistant response through the real Go Chat transport.
A new session also completed a mouse-triggered Send, with two final messages and an empty draft.
Console inspection returned no errors or warnings during those checks.
The task used an isolated HTTP fixture; these results do not establish model inference readiness.

All 18 canonical desktop images were refreshed through live Tauri MCP.
The screenshot manifest records exact capture dimensions and fixture boundaries.
Temporary rendered-text redaction removed personal paths without changing persisted data.
Finite CSS animations were finished because the locked host suspended their progress.
Native OS window controls, animation timing, tray behavior, and VoiceOver remain outside this UI receipt.
The WU-16 receipt below records the later native acceptance checks.

The final automated checks passed: validator, 47 rendered TUI tests, 65 web tests, 60 browser tests, and 20 Rust tests.
Svelte, production build, desktop configuration, six bridge tests, TypeScript, and whitespace checks also passed.

## WU-16 Candidate Receipt — 2026-09-26 — Accepted (Tauri shell, historical)

Accepted for the removed Tauri shell only. The source revision, artifact hashes,
and runtime results below remain valid for that build; they describe neither the
current tree nor the Wails shell.

Tested source: `a1be33b069d09a48b20290b9145bb370472b898e` on `main`.
WU-15 was independently accepted and archived before this candidate was declared from a clean checkout.
The target is macOS 26.6.2 build 25G83, Apple M2 Pro arm64, with the configured LiteRT CPU/GPU paths.
Tool versions were Go 1.27.1, Bun 1.3.14, and Rust 1.98.1.
WU-13 capabilities and native execution of other architectures remain excluded.

The first automated run differed from the candidate only in WU-16 queue and roadmap records.
Those records were saved outside the checkout before native builds and physical tests, then restored afterward.
Native builds, physical receipts, fresh Tauri inspection, and startup measurements used the exact clean source.
The staged sidecar and rebuilt Go release binary report the candidate SHA and `vcs.modified=false`.
No product source repair or replacement candidate was needed.
This receipt is a later evidence-only change; it does not replace the tested source SHA.

### Completed Commands And Native Inspection

- `PYTHONDONTWRITEBYTECODE=1 scripts/validate.sh`: passed, including Go, race, OpenAPI, architecture, and 20 Python tests.
- `bun run e2e:tui`: 47/47 passed.
- `bun run web:check`: zero errors and warnings.
- `bun run web:test`: 65/65 passed.
- `bun run web:build`: passed.
- `bun run web:e2e`: 60/60 passed.
- `bun run desktop:check`: passed, including six bridge tests and TypeScript.
- `cargo test --manifest-path desktop/src-tauri/Cargo.toml`: 20/20 passed.
- `scripts/desktop-lifecycle-e2e.sh`: passed its automated process and WebView gate; it reported `UI_REQUIRED` afterward.
- `G0LITELLAMA_E2E_REAL=1 scripts/runtime-backend-e2e.sh`: 66 passed, zero failures, zero skips, using the isolated configuration described below.
- `G0LITELLAMA_VERSION=a1be33b069d09a48b20290b9145bb370472b898e scripts/build-release.sh dist`: passed for six Go target pairs.
- `PYTHONDONTWRITEBYTECODE=1 python3 -m unittest tests.test_loop_factory`: 18/18 passed.
- `scripts/build-desktop.sh dist aarch64-apple-darwin`: produced the native `.app` and development `.dmg`.
- `scripts/desktop-packaged-smoke.sh aarch64-apple-darwin dist/desktop-aarch64-apple-darwin/g0liteLLaMa.app`: passed.
- `git diff --check`: passed.

Packaged smoke verified app/CLI launch, one service, second-instance exit, and sidecar exit after controller crash.
The lifecycle fixture also covered bounded startup failures, port collision, long streaming, and Chat surviving native Hide/Show.
These automated fixture results do not replace native tray interactions or screen-reader observations.

Fresh live Tauri inspection covered Dashboard, Chat, Benchmarks, Resources, and System on the committed candidate.
All five pages showed a connected service without document overflow at 1440x917 logical pixels and 2x scale.
The outer window measured 2880x1898 physical pixels at (144,66), matching the WU-15 work-area measurement.
The isolated UI home intentionally had no installed runtime; physical inference used the separate installed generation below.
No visible source repair occurred, so the WU-15 canonical screenshots remain current.

### Physical Runtime Inputs And Results

The repository and application probe records had expired; the repository record also used the historical model alias.
Fresh managed CPU and GPU probes used the installed application generation, an isolated database, and an isolated LiteRT registry.
The probe process used `-app-root`, `-headless`, and `-launch-runtime=false`.
`G0LITELLAMA_DB_PATH`, `RUNTIME_BACKEND_CONFIG`, and `LITERT_LM_DIR` pointed to task-owned paths.
The request selected LiteRT CPU and GPU with `markFailed:false`.
Both records returned `working:true` and the exact `G0LITELLAMA_PROBE_OK` sentinel.
Their timestamps were 2026-09-26T18:01:06Z and 2026-09-26T18:01:15Z.

The forced gate set `RUNTIME_BACKEND_CONFIG` to that fresh sealed record.
It set `G0LITELLAMA_E2E_MODEL_ROOT` to the canonical model directory and `LITERT_RUNTIME_ROOT` to the existing managed runtime root.
Both physical receipts recorded the full clean candidate SHA without a dirty suffix.

| Input | Identity |
| --- | --- |
| Runtime | LiteRT-LM 0.15, `litert-macos-arm64`, generation `generation-3598837983` |
| Model | `gemma4-litert`, `gemma-4-E2B-it.litertlm`, 2,588,147,712 bytes |
| Selected marker SHA-256 | `69a8de466db807aedda9d0e3c193101cab69f15bec02c8e1508c2734d68f9c0d` |
| Generation receipt SHA-256 | `2f0e4a4125375d91a9bdd215610adb817424ba6903f0cba5ad888a45e54a6926` |
| Compatibility receipt SHA-256 | `214ed959e408173d99da320c2c87ac8a0c83e88074666b724ebd7338ca678f1f` |
| Executable SHA-256 | `0f0e4efd540f96ff99f8cc5c27dc942d073da96d1b3703d6175682341c561005` |
| Patched engine SHA-256 | `5aa7866ae22f0bec226a12ec3d64d7a58bfc2486a2120826f616b0c2014893dd` |
| Model SHA-256 | `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c` |

Input hashes were unchanged after execution.
GPU main and CPU six-thread requests returned HTTP 200 before and after a changed runner PID.
GPU health was healthy; CPU health was transiently degraded while both requests succeeded.
Chat, the main-model rerank adapter, private cache mode 0700, restart, retained cache files, and final cache removal passed.
The image responses described the white PNG.
Both audio responses declined audio processing; audio comprehension remains unaccepted.
The macOS NPU test confirmed the upstream Windows-only error; it did not establish NPU support.
No dedicated LiteRT reranker or WU-13 capability is accepted by these results.

### Current Measurements

Three fresh native processes used isolated homes and a warm filesystem cache while the Mac remained locked.
Timing ended when the owned Go sidecar exposed its loopback listener.
This is a listener proxy, not authenticated WebView interactive time.
RSS was sampled five seconds after that observation; no inference process was active during the samples.

| Sample | Listener latency | Controller RSS | Sidecar RSS | Combined RSS |
| --- | ---: | ---: | ---: | ---: |
| 1 | 5,652.99 ms | 92,400 KiB | 24,560 KiB | 116,960 KiB |
| 2 | 5,162.54 ms | 91,264 KiB | 24,912 KiB | 116,176 KiB |
| 3 | 5,153.49 ms | 93,008 KiB | 24,912 KiB | 117,920 KiB |

Median listener latency was 5,162.54 ms, above the existing 300–650 ms soft target.
Median combined RSS was 114.2 MiB, within the historical 85–155 MB soft range.
The unlocked follow-up used the same staged binaries and measurement script.
Its three listener measurements were 6,089.18, 5,910.25, and 5,626.74 ms; the median was 5,910.25 ms.
Combined RSS measured 112,896, 101,920, and 122,832 KiB; the median was 110.3 MiB.
The startup miss persists while unlocked; lock state alone does not explain it.
The listener timing includes repeated `pgrep` and `lsof` observations and excludes authenticated interactive readiness.
Three phase samples observed the sidecar after 324.10, 561.05, and 715.08 ms.
They observed its listener after 5,989.38, 5,829.44, and 6,258.99 ms.
The delay occurs mainly after sidecar creation and before listener bind.
Most process probes took about 20 ms; their observation cost does not explain the full delay.
Source inspection found synchronous model checksums during catalog creation before listener bind.
A saved model folder applies even when the application home is isolated.
An unchanged sidecar sample confirmed `Boot` → `newApplicationArtifacts` → `catalog.NewDefault` → `verifyExistingLocked` while no listener existed.
The sampled threads were reading model data and computing SHA-256.
The diagnostic used `/usr/bin/sample <sidecar-pid> 2 -file <receipt-path>` with an isolated application home and held control pipe.
The diagnostic suppressed readiness output, then reaped the sidecar and removed its temporary home.
Decision: retain this candidate with the measured soft-target miss; defer startup optimization to a focused follow-up.
That follow-up must preserve model checksum verification before model use and document any asynchronous catalog state.

| Asset | Raw bytes | Gzip-9 bytes |
| --- | ---: | ---: |
| Three JavaScript chunks | 265,720 | 80,990 |
| CSS | 189,264 | 33,038 |
| Total JS/CSS | 454,984 | 114,028 |

Compression used level 9 with no filename and a zero timestamp; font files were excluded.
The 111.4 KiB compressed total is below the historical 180–300 KB soft range.
The four `.app` files total 34,973,819 logical bytes; the DMG contains 15,964,067 bytes.
The controller has an ad hoc linker signature and no team identity or notarization claim.

| Artifact | SHA-256 |
| --- | --- |
| Native controller | `b7b9e60572bf2d989b62b652da1e6a32c780c4bcaaa82013bbd7736b14e89fdb` |
| Packaged Go sidecar | `55876835403907cb06598bf918d87b303f1abb5bc2aa8d39a7fdfd2e33278194` |
| Native DMG | `2d8069de3a25ad47ffbc02d5110a2e465e4eb60ebe9085c5211a6421ad751ee7` |

### Storage Capacity And Retention

The isolated probe used production `sqlite.NewCommandBus` with a fixed 22-byte `ui:select-tab` payload.
It kept the default snapshot interval of 50 and background flush interval of two seconds.
Each reported checkpoint forced a flush; dispatch latency covers the preceding 100 calls.

| Actions/events | Snapshots | DB + WAL + SHM bytes | Dispatch median/p95 | Checkpoint flush | Full-tail replay |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000 / 1,000 | 1 | 399,456 | 7 / 11 µs | 5 ms | 1 ms |
| 5,000 / 5,000 | 2 | 1,590,136 | 19 / 20 µs | 17 ms | 5 ms |
| 10,000 / 10,000 | 3 | 3,254,616 | 20 / 21 µs | 23 ms | 11 ms |

Latest-snapshot replay took under one millisecond at each checkpoint.
Queries from midpoint revisions returned all 500, 2,500, and 5,000 expected events.
The byte counts include live WAL/SHM allocation and are not stable compacted database sizes.
This single fixed-state workload does not represent large Chat payloads or sustained production load.

A separate control forced a flush every 1,000 actions to cross the four-snapshot limit.
At 10,000 actions, snapshots remained at revisions 7,000, 8,000, 9,000, and 10,000.
All 10,000 actions and events, including event revisions 1 through 10,000, remained retained.
Its timing is excluded from the default-cadence comparison.

Decision: keep the current indexed collision query; this workload does not justify a query rewrite.
Action/event history remains unbounded despite snapshot pruning.
A retention policy must define old-revision replay behavior before any production history is removed.
No production pruning or retention implementation occurred.

### Native Acceptance And Cleanup

Independent review accepted the declared macOS arm64 candidate scope on September 26.
The accepted inference scope covers configured LiteRT CPU/GPU text generation and the main-model rerank adapter.
Audio comprehension, NPU, dedicated LiteRT reranking, native Windows/Linux, downloaded Gatekeeper behavior, and WU-13 remain unaccepted.
The user unlocked the host for the September 26 follow-up.
The unchanged staged release opened through its native executable with an authenticated service and no visible OS launch warning.
The bundle had no `com.apple.quarantine` attribute; this observation does not establish first-download Gatekeeper behavior.
Controller PID 47492 owned sidecar PID 47520 and its listener at `127.0.0.1:49230`.
Native zoom changed the outer window from 1440x949 to 1280x820 logical pixels.
A native drag below the minimum stopped at 1280x800; the desktop scale remained 2x.
Closing the native window hid it while the controller, sidecar, and listener remained alive.
VoiceOver was enabled temporarily from its original off state.
Keyboard focus followed Skip to workspace, Dashboard, Chat, Benchmarks, Resources, System, Search, Accent, Theme, and Inspector.
This focus observation does not establish VoiceOver speech order.
Native automation cannot expose the global tray menu or VoiceOver captions through its available app controls.
The user received this checklist: tray Show/Hide/Show, spoken Dashboard/Chat/Benchmarks/Resources/System order, then tray Quit.
The user replied `accepted` to that checklist.
Tray behavior and spoken order are user-observed results, not automated observations.
Subsequent process checks found neither controller PID 47492 nor sidecar PID 47520.
The listener on port 49230 was absent, and the attached app session exited with code zero.
Native Settings showed VoiceOver off, matching its original state.

The original default lifecycle command passed; the optional interactive `--ui` flow remains uncompleted.
Native automation could not attach to its unbundled debug executable.
A temporary bundle adaptation failed before fixture readiness; its failure log and script diff remain in the raw receipt.
No adapted fixture pass is claimed, and no product source changed.
Direct observations on the staged release can satisfy the native criteria alongside the required default lifecycle gate.
WU-16 is accepted and archived; WU-17 stays inactive and WU-13 retains its external block.

The earlier application, sidecars, test helpers, probe process, inference runners, and task listeners were stopped.
The release session, diagnostic launches, and task settings windows exited after verification.
Copied registries, databases, runner configuration, model-adjacent cache roots, and the task signing key were removed.
Generated bundles and deliberate raw receipts remain under ignored `dist/` paths.
`dist/wu16-evidence/` contains the measurement source, JSON, logs, sealed probe record, hashes, and candidate screenshot.
No generated artifact or private key is staged for Git.

## Platform matrix (Tauri shell, historical)

Every row below describes the removed Tauri build. Re-derive each platform claim
against the Wails shell before using it as current evidence.

| Platform | Build | Native lifecycle and UI | Status |
| --- | --- | --- | --- |
| macOS 26.5.2, Apple M2 Pro arm64 | `scripts/build-desktop.sh /private/tmp/g0litellama-spec-080-dist aarch64-apple-darwin` produced `.app` and unsigned `.dmg` | packaged launch, one service, second instance, shell-crash cleanup passed; deterministic close/hide, tray, long stream/chat, collision, retry, Quit escalation, and residue gates pass through the lifecycle suite | automated priority path accepted; interactive tray screenshot unavailable while the host was locked |
| macOS amd64 path | `scripts/build-desktop.sh /private/tmp/g0litellama-spec-080-dist x86_64-apple-darwin` produced a target-native sidecar, `.app`, and unsigned x64 `.dmg` | bundle contents and sidecar identity passed; native execution is not claimed on arm64 hardware | complete build-path evidence |
| Windows 11 Pro build 26200 ARM64 VM, x64 application target | native PowerShell build produced x64 NSIS and MSI installers; NSIS silent install exposed the icon, desktop executable, and CLI | installed app/CLI launch, one service, second instance, shell-crash cleanup, launch recovery, full Go suite, and x64 Rust suite passed under Windows x64 emulation; uninstall removed program files and preserved external data | automated priority path accepted; interactive native tray screenshot unavailable while the Mac host was locked |
| Linux, Debian 13.6 arm64 VM | native Bash path supports `aarch64`/`x86_64` GNU targets when WebKitGTK/GTK/tray/package prerequisites exist | active Wayland session found, but Go, Rust, Bun, WebKitGTK, tray development packages, and passwordless sudo were unavailable; no bundle was attempted or claimed | secondary prerequisite boundary confirmed, not release-blocking |

The macOS arm64 bundle contains `g0litellama-desktop`, one `g0litellama`
sidecar, UI assets, and platform icons. It contains no model, downloaded
runtime, database, backend evidence, user setting, WebView framework, or thin
CLI release directory. `scripts/build-release.*` continue to produce Go-only
TUI/headless/API executables without the `webassets` build tag.

## Security review

The Wails shell keeps these properties:

- The session token is minted in-process and handed to the page only in the URL
  fragment. The frontend strips it from history before the first request and
  keeps it in memory for the document lifetime.
- The page exchanges its fragment token for an HttpOnly SameSite=Strict cookie.
  HTTP and WebSocket requests accept that cookie after reload. The initial
  document can also use the bearer header or `g0session.<token>` subprotocol.
- No token value is logged, persisted in application state, stored in browser
  storage, or placed in a query string. The cookie is HttpOnly and session-only.
- The shell exposes exactly two native commands, folder selection and quit, and
  both are authenticated core routes that exist only while a native host is
  registered.
- The core binds loopback only and rejects untrusted origins; the development
  origin must be one exact HTTP loopback origin whose host literal matches the
  core host.

The bullets below describe the removed Tauri shell. They are historical.

- CSP defaults to self, allows only exact loopback HTTP/WebSocket connection
  targets, and contains no remote HTTPS source or `unsafe-eval`.
- The main window has `core:default` and the application-owned `desktop-bridge`
  capability. The bridge permits directory selection, retry, and Quit only;
  bootstrap status remains an emitted event;
  no generic shell, filesystem, process, or HTTP command is available.
- Tauri launches only the target-named Go sidecar. The builder rejects an
  unsupported target or wrong executable format, so Cargo's test placeholder
  cannot pass a release build.
- Readiness accepts one bounded loopback URL and one-use capability. The secret
  is exchanged outside URLs/storage/logs for a host-only HttpOnly SameSite
  cookie. The Go service rejects untrusted origins and non-loopback desktop
  binds.
- Quit owns only its child process tree, uses graceful stdin first, then bounded
  escalation. Shell crash closes stdin; lifecycle tests require PID and listener
  residue to disappear.
- Windows installer uninstall removed the installed program files while a
  sentinel in the external application home survived. macOS bundle replacement
  has the same program/data separation; destructive data removal is never part
  of the installer path.
- Windows launch recovery identifies one unambiguous listener owner with native
  process APIs, keeps executable allowlisting fail-closed, and escalates only
  the documented `taskkill` force-required response. Its native process/listener
  test passed in the Windows VM.

No signing identities or update endpoints are configured. Artifact provenance
must therefore be established by the release operator's source revision and
hashes.

## WCAG 2.2 AA-oriented audit

| Area | Evidence/result |
| --- | --- |
| Keyboard and shortcuts | every workspace is keyboard reachable; command palette arrows/Enter/Escape work; focus returns to the trigger; no tested global shortcut conflict |
| Modal focus | command, recovery, reset, delete, runner-close, and chat rename/close dialogs use native modal focus containment and restore their trigger; destructive defaults focus the safe action |
| Names/order/live state | landmarks, workspace headings, controls, runner tables/tabs, progress, logs, service/task status, errors, and destructive confirmations have explicit names/roles/live regions |
| Contrast/non-color | light/dark primary text exceeds 4.5:1; all three accents (Bone, Iris, Peony) exceed 4.5:1 against the canvas in both themes; state labels pair words/icons with color; focus rings remain visible in both themes |
| Motion | `prefers-reduced-motion` collapses animation and transition duration without changing behavior |
| Reflow/text scaling | exact 1440x900 and 1280x800 viewports plus an effective 200% 640x400 CSS viewport keep page-wide overflow absent; Windows Chromium DPR 1.5 repeated the seven-workspace/reflow screenshot slice; rail compacts and inspector/logs become drawers before text shrinks |
| Targets | primary controls use 44 CSS-pixel targets; compact icon actions retain at least the WCAG 2.2 AA 24 CSS-pixel target or sufficient spacing; native title/tray controls retain platform sizing |

Automated browser and unit coverage found no critical keyboard, focus, label,
contrast, reduced-motion, destructive-confirmation, or reflow failure after the
runner/chat native-dialog correction. The Windows screenshot slice used a 1.5
device scale factor at 1280x800 CSS pixels; the VM's actual desktop was at 200%,
so this is browser-equivalent 150% evidence rather than a native WebView claim.
Platform screen-reader announcement order (VoiceOver and Narrator) and native
tray/window rendering remain manual release checks, not assumed passes.

## Performance

Measured 2026-07-23 on a MacBook Pro (Apple M2 Pro, 10 cores, 16 GB), macOS
26.5.2, native arm64 unsigned release bundle, warm filesystem cache. Three
process starts should be sampled for a formal release; the raw phase-10 sample
below is one fresh build/run and is not presented as a benchmark distribution.

| Measurement | Raw result | Soft target / interpretation |
| --- | ---: | --- |
| production JS+CSS | 365,256 B raw; 99,041 B gzip | below 180-300 KB compressed |
| JS | 260,738 B raw; 78,855 B gzip | measured from all emitted JS chunks |
| CSS | 104,518 B raw; 20,186 B gzip | measured from emitted CSS |
| frontend synchronous mount | 21.900 ms | better than the 25-60 ms soft range; Playwright/Chromium production code path |
| cold process start to Go loopback listener | 502 ms | inside 0.30-0.65 s proxy target; authenticated WebView interactive time was not separately observable by CLI and is not claimed |
| stabilized controller RSS | 93,536 KiB | release Tauri controller after five seconds |
| stabilized Go sidecar RSS | 23,328 KiB | release embedded service after five seconds |
| controller + sidecar RSS | 116,864 KiB (114.1 MiB) | inside 85-155 MB soft footprint |
| 5,000-log burst JS heap delta | 5,731,272 B (5.47 MiB) | browser sends 5,000 entries; UI remains bounded to the newest 500 |
| `.app` / `.dmg` | 38,428,672 B / 16,807,940 B | informational; no models/runtimes/user data |

Bundle bytes use `stat` plus `gzip -9` per emitted JS/CSS asset. RSS uses `ps`
after five seconds. Launch timing starts immediately before process creation and
ends when the owned Go sidecar has a loopback listener. Frontend and long-log
figures come from the browser performance gate; the heap check fails above a
32 MiB delta.

Windows 11 Pro build 26200 ran the x64 package under Windows-on-ARM emulation in
an 8 GB VM. Three installed process samples measured 1,441.0, 698.8, and 757.1
ms from launch to owned loopback listener (757.1 ms median), with combined
controller/sidecar footprints of 77,561,856, 77,070,336, and 77,508,608 bytes.
RAM stayed inside the soft range. The median launch exceeded 650 ms and browser
frontend initialization measured 224.2 ms, above 60 ms; both misses are reported
without relabelling them as passes because x64 emulation is a material factor.
The long-log browser delta was 1,935,760 bytes and remained well below the 32 MiB
guardrail.

## Release checklist

Follow the [October 29 Wails migration receipt](#october-29-wails-migration-verification) and WU-17 distribution in [the roadmap](roadmap.md).
Use the [November maintenance receipt](maintenance-execution-20261107.md) for the current candidate and remaining gates.
Record the exact candidate, artifact hashes, platform, commands, results, and exclusions.
Do not carry the historical platform results forward as a current pass.
Re-capture the UI evidence through a current shell path before claiming desktop screenshots.
Verify native tray/window behavior, OS warnings, and VoiceOver/Narrator order on claimed desktop platforms.
Use the supported landscape boundary and record logical dimensions and device scale.
Preserve deliberate receipts.
Remove only task-created temporary artifacts and processes after verification.

## November 7 WU-19 Native Observation

The new Embeddings tool passed live Wails development inspection on macOS arm64.
The shell used Vite on port 5173 and the fixed core on port 9379.
Its disposable home held the real managed LiteRT runtime and verified EmbeddingGemma 2 model.
Native controls launched a CPU embedding runner and selected real PNG and WAV fixtures.
Both returned one 768-dimensional vector.
Copy JSON, empty-input validation, authenticated reload, and Quit passed.
The platform console showed no errors after reload.

The display measured 2560×1440 logical pixels at 2× scale.
WebKit reported usable bounds (81,30,2479,1410) and a 1280×820 viewport without horizontal overflow.
The native window measured 1279×851 logical pixels, including chrome.
Computer Use captured significant states inline.
No new native PNG export succeeded during this run.
The screenshot manifest records reproducible steps and the separate TUI artifact.

The broader physical receipt proves both runtimes' media API paths separately from this native LiteRT observation.
It labels GPU text with CPU media encoders as hybrid.
The two-frame video fixture proves visual ingestion without temporal or soundtrack acceptance.

A post-Quit application inspection automatically relaunched the task bundle without its isolated environment.
The coordinator stopped that process after it opened the normal database.
A read-only audit found no November 7 durable actions or events.
The latest event, snapshot, and database modification time remain October 29.
The execution receipt records this incident and its metadata-only audit.

## November 7 installed runtime upgrade

The [installation receipt](desktop-runtime-upgrade-20261107.md) records a separate live macOS arm64 installation.
The installed application launched through macOS Launch Services without environment overrides.
Resources reported LiteRT-LM 0.19.1 and llama.cpp b12110 selected and current.
Real managed inference refreshed the LiteRT CPU/GPU evidence; both then appeared available in the native Dashboard.
Native Embeddings submissions returned 768 finite values for LiteRT PNG/WAV and llama.cpp MP4 input.
Computer Use captured the significant states inline; no new PNG export is claimed.
The data comparison after graceful Quit preserved existing models, settings, chats, profiles, and runner definitions.
Only generated inference caches changed; the receipt distinguishes them from model and settings files.

The separate isolated development shell used Vite on port 5173 and the fixed core on port 9379.
Its native log recorded a 2560×1440 logical display, usable area `(83,0,2477,1410)`, and 2× scale.
The window measured 1279×851, native content 1279×819, and WebKit viewport 1280×820.
After unlock, the committed `83e61e3` build passed the post-commit native PNG/WAV/MP4 repeat.
Each displayed vector contained 768 finite values.
The isolated Wails development shell also completed interactive inspector checks against that commit.
WebKit reported a 1279×820 viewport at 2× scale, usable area `(81,30,2479,1410)`, and no horizontal overflow.
The native console showed only Vite connection messages, with no application errors observed.
Reload reconnected the authenticated service, and the native folder chooser opened and cancelled successfully.
The installed app remains open with both embedding runners healthy and the test files cleared.
The isolated development resources are stopped.
The documentation follow-up preserves the installed executable's binding to `83e61e3`.

## November 19 WU-24 React foundation

On macOS arm64, Wails development mode opened the React UI with a disposable app
home. Vite used port 5173 and the core used port 9379. The WebKit inspector
confirmed the React marker and a 1279×820 viewport at 2× scale. The logical
display measured 2560×1440 with a 2477×1410 work area.

Computer Use captured the empty Create account form and the Setup frame inline.
Account creation opened Setup with three open steps. Check connection passed.
The account menu opened Appearance. Reload kept the address and the
authenticated session. Cmd+Q exited the shell and released the core listener.
Native verification covered macOS arm64. The Windows core targets were cross-built.

### WU-24 landing repair

On macOS arm64, Create account opened Setup with three open steps in a fresh
Wails home. Selecting Runners opened `/` and kept Setup in the rail. WebKit
Reload returned the same authenticated session to `/setup`. Check connection
returned to Service connected. Computer Use captured the gate and both frames
inline.

Vite served React on port 5173, and Wails hosted the core on port 9379. The
inspector startup recorded a 2560×1440 logical display and a 2479×1410 usable
area. The webview bounds were 1280×820 at 2× scale. Shutdown released port 9379.

### WU-24 reconnect repair

On macOS arm64, the repaired Wails development app opened Create account.
Account creation opened Setup. WebKit Reload preserved the session and the
rail again reported three open steps. Computer Use captured the reloaded
Setup frame inline.

The WebKit inspector opened after a separate launch with the same disposable
home. The native metrics reported a 2560×1440 logical display and a 2477×1410
work area. The webview bounds were 1280×820 at 2× scale.

### WU-24 post-state outage

Wails development mode on macOS arm64 used a disposable application home.
A temporary Vite HTML transform wrapped fetch for the loopback core.
It let the first successful state response through and rejected subsequent
core API requests for 8.5 seconds. WebKit Reload at Runners showed the
offline banner and Setup retry prompt. When the fault ended, the session
returned to Service connected and opened Setup with three steps. Computer
Use captured the recovered frame inline.

The inspector recorded a 2560×1440 logical display and a 2477×1410 work
area. The webview bounds were 1280×820 at 2× scale.

## November 19 WU-26 React Runners

The macOS arm64 Wails development shell used a disposable application home
and runtime directory. The model folder was read-only. The managed installer
verified and installed the pinned llama.cpp b12359 macOS arm64 candidate.

The New runner panel opened over Chat and preserved the chosen model after
Cancel. On Runners, it selected Metal and the available Apple GPU for the
Qwen3.5 0.8B GGUF model. Launch showed progress and Cancel. Completion made
the healthy runner the Main route and selected its detail. WebKit reload
preserved the runner and Logs tab. Stop asked for confirmation and named the
Main route.

An authenticated loopback HTTP request returned 200 from
`/v1/chat/completions` with nonempty response content. The same request from
the Vite origin hit WebKit's multiple-origin CORS error. The Wails launch and
the loopback inference are the observations for this unit.

The display measured 2560×1440 logical pixels at 2× scale. WebKit measured
a 2479×1410 work area and a 1279×820 viewport without horizontal workspace
overflow. Computer Use captured the empty page, launch panel, runner detail,
and Stop confirmation inline. The [capture steps](desktop-debugging.md#verify-react-runners-and-new-runner)
also apply to the Windows inspector. Native Windows and Linux were not run for this unit.

## November 19 WU-27 React Chat

The macOS arm64 Wails development shell used React Vite, a disposable app
home, and a disposable LiteRT-LM 0.19.2 install and model registry. The
registry imported the existing Gemma 4 model from the read-only model folder.
A separate loopback transport check returned one allowed origin, assistant
content, and `[DONE]` from the runner-specific streaming route.

In Wails, New chat selected the healthy Main runner. The first send exposed
the core's rejection of the renderer's local message ID field. The shared
PATCH serializer now sends only the API's message fields. The retried prompt
streamed `ready` from Gemma 4 on CPU. The final reply persisted across reload.
Cancel in Clear kept both messages. After Stop, Chat showed a recovery banner.
Launch another kept `/chat`. Start showed progress and restored the runner.

WebKit reported a 2560×1440 logical display, 2479×1410 work area, and 1279×820
viewport at 2× scale without horizontal workspace overflow. Computer Use
captured the recovered transcript, stopped-runner banner, and Clear dialog
inline. Cmd+Q stopped the core and managed runner. Vite was stopped separately.
Native Windows and Linux were not run for this unit.

After the concurrent update repairs, the native shell kept the saved reply.
Start restored the LiteRT runner again. A second real prompt added a final
`verified` reply to the now four-message transcript. Cmd+Q again released the
core and runner listeners.

## November 20 WU-30 React Settings and Setup

The real macOS arm64 run used Wails development mode at port 9379 and React Vite at port 5173.
WebKit reported a 1279×820 viewport at 2× scale. The display measured 2560×1440.
The usable area measured 2479×1410. The native window measured 1279×851 logical pixels.

A fresh app opened Setup after account creation with three checks open.
In independent review, Storage Choose selected a disposable model clone.
Save applied it at the next start. The Quit dialog received focus on Cancel.
Confirmed Quit stopped the shell. The restarted shell reported the clone as current.
A separate WebKit check counted zero storage PATCH requests from Choose and one from Save.
Reload kept the native connection and showed the saved restart notice.

Install recommended started both missing runtime tasks on Setup.
LiteRT-LM 0.19.2, llama.cpp b12359, and managed uv 0.13.9 installed in disposable storage.
The installed models required no download. Change opened New runner with the same choice and the automatic port option.

The initial launch produced a healthy process with an empty model list.
The Wails shell now enables the existing exact-path model import setting.
The fresh verification registry was empty before Launch.
Setup launched `gemma4-litert` on LiteRT-LM CPU and kept its address.
The core reported Main route `LR-M-1`, running and healthy.
All three visible steps showed Done, and the rail hid Setup.
Open Chat created Chat 1 and selected the Main route.
The final answer was `ready` after the prompt “Reply with exactly this word: ready”.

The first import verification exposed an upstream hard link on the shared filesystem.
The temporary link raised the source link count from one to two and updated its ctime.
The source bytes, size, and mtime matched. Removing the task-created link restored the link count to one.
The recorded ctime reflects the removal of the temporary link.
The final run used a disposable APFS image for the registry on a different device.
The resulting single-link copy matched the canonical file byte-for-byte.
The initial off-volume manifest compared regular files only.
An earlier Save used the canonical model directory and ran the core's write/remove probe.
That run did not measure the directory ctime. Use only disposable folders for Save tests.
The independent review compared 37 canonical entries, including the root and directories.
Paths, devices, inodes, link counts, mtimes, ctimes, and sizes matched through that review.

Inline native captures cover Setup, install progress, confirmations, Appearance, About, and the real first reply.
No PNG files were exported. WebKit reconnected after a reload on the storage address.
The final native run stopped the shell, Vite, and the runner.
Ports 5173, 9379, and 9482 had no listeners. The disposable image was detached.
The macOS Chromium suite supplied the unavailable candidate, task failure, and model download fixtures.
Windows and Linux were outside this execution scope.

### WU-30 repair recheck

The native repair used a fresh account, disposable runtimes, and an off-volume registry.
The isolated configuration named the canonical model path directly.
Install recommended installed both runtimes. Native Launch started Gemma 4 E2B on CPU.
While the task ran, the rail showed one open check and Setup displayed progress.
Launch and First message stayed Open. Open Chat stayed disabled.
After the Main runner became healthy, both steps showed Done and Setup left the rail.
Open Chat created the first conversation, and the real reply was `ready`.

The LiteRT-LM import produced a byte-identical copy on a different device.
Storage Choose and Save used a separate disposable folder.
That folder became current after confirmed Quit and restart.
The canonical manifest contained 37 entries, including the root and directories.
Paths, devices, inodes, link counts, mtimes, ctimes, and sizes matched after restart and cleanup.
Computer Use captured the in-flight Setup window inline on the same macOS display.
The shell, runner, Vite, and the disposable APFS image exited before cleanup.

The embedded release tests restored progress across reload and preserved a failed launch and its retry.
They also retained a newer Storage edit during a delayed refresh and displayed the alternate runtime's unavailable reason.

### WU-30 cold restart recheck

A fresh Wails home installed both runtimes. The LiteRT-LM CPU runner returned `ready` in Chat.
Cmd+Q stopped the core and runner. The next Wails process landed on Runners with `LR-M-1` created and health unknown.
Setup stayed off the rail. Maintenance opened Setup with Launch and Open Chat disabled.
Computer Use captured both states inline. Native Activity still showed completed task rows after restart.
The embedded Chromium test supplied an empty task projection for both created and stopped runners.
Both states kept the Runners landing. Setup kept Launch and Open Chat disabled.
After Quit, ports 5173, 9379, and 9482 had no listeners. The disposable registry image was detached.
The complete 37-entry canonical manifest matched after cleanup.

## November 20 WU-31 React cutover

The Wails run used development Vite on port 5173 and a disposable in-process
core on port 9379. The display measured 2560×1440 logical pixels with a
2479×1410 work area. The detached WebKit inspector reported a 1279×820 viewport
at 2×. The second run opened the inspector with no application error entries.

The real first-start run installed LiteRT-LM 0.19.2 and llama.cpp b12359,
launched Gemma 4 E2B on LiteRT-LM CPU, and returned a first reply. Wails also
probed the CPU backend, restarted a stopped Main runner from Chat, ran a
text-and-PNG embedding on llama.cpp Metal, filtered and paused runner logs,
and confirmed the cache folder change before restart. A separate home installed
llama.cpp inside New runner and launched a healthy Qwen 3.5 0.8B Metal runner.

The native account menu showed and copied the disposable key. An inline capture
records the immediate-revocation warning with the key hidden.
The operator confirmed Replace in an independent Wails run. The previous key
returned HTTP 401 after confirmation. The replacement returned HTTP 200 from
`GET /v1/models`. The reviewer hid the new key. The receipt retains status codes.

The imported Gemma file matched the read-only source on a separate APFS device.
The before and after manifests matched all 37 source entries, including
directories. Quit stopped both shells and their runners. Vite stopped and the
image detached. [Capture manifest](screenshots/current/README.md#november-20-react-cutover)

Chromium 157 on kAI ran five cases against the embedded Linux amd64 release.
The first reply and second launch used disposable fixtures. Both kAI services
stayed active. The Windows amd64 and arm64 core and Wails executables built.
Windows runtime and WebView2 inspection were unavailable.
