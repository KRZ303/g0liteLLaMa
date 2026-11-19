# Installed desktop runtime and dependency upgrade

Date: November 7, 2026, Europe/Warsaw.
Status: the upgraded runtime, installed committed build, and unlocked native inspector checks passed the recorded checks.
Base source: `84a1317bc217aa39f8e870f9f96230f7baec08ce` on `main`.

## Decisions

- U01: Upgrade the live LiteRT-LM CLI, API, and builder together from 0.18.1 to 0.19.1.
- U02: Back up the application, database, configuration, runtime trees, and WebKit preferences before installation.
- U03: Preserve existing models, saved settings, chats, profiles, runner definitions, and durable route choices.
- U04: Use the existing managed installer and its validation for the new LiteRT-LM generation.
- U05: Retain the original runtime tree in the private rollback backup when the installer removes obsolete generations.
- U06: Keep llama.cpp stable v0.9.0, build b12110; the newer b12187 build is a prerelease.
- U07: Activate b12110 through the canonical candidate's supported `bin` layout.
- U08: Preserve the old b10590 executable path used by an existing frozen runner command.
- U09: Preserve the separate b12110 variant and the existing `LM-E-1` runner.
- U10: Retain Core LiteRT 2.2.0 and SentencePiece 0.2.2 until the exact legacy model and tokenizer pass verification.
- U11: Upgrade newer compatible stable dependencies after checking their official registries and connected tests.
- U12: Keep unrelated system packages outside this project upgrade.
- U13: Include the prior runtime inventory compatibility repair, its regression, and API documentation in this delivery.
- U14: Make the app-scoped Homebrew PATH reproducible in the macOS bundle builder.
- U15: Verify native desktop inference after a normal macOS application launch.
- U16: Keep WU-13 and WU-17 blocked; this local installation does not accept their prerequisites.
- U17: Commit and push only intentional source, dependency, and documentation changes.
- U18: Keep generated bundles, models, runtime files, logs, and private backups outside Git.
- U19: Correct the probe documentation to describe the configured registry ID and exact-file verification.
- U20: Assert that the existing Gemma registry link resolves to the canonical model before running managed probes.

## Preservation evidence

The private evidence directory is `dist/runtime-desktop-upgrade-20261107/`.
Its permissions are 0700.
`preservation-before.json` records the baseline configuration, runtime selectors, and model metadata.
The database backup contains snapshot revision 482 with no event tail after graceful desktop shutdown.
The baseline includes the previously prepared `LM-E-1` runner and both GGUF media model files.

## Release decisions

[LiteRT-LM 0.19.1](https://github.com/google-ai-edge/LiteRT-LM/releases/tag/v0.19.1) is the latest published stable LiteRT-LM release.
[llama.cpp v0.9.0](https://github.com/ggml-org/llama.cpp/releases/tag/v0.9.0) still references build b12110.
The newer prerelease also changes eight asset names used by the cross-platform installer.
This upgrade retains the stable runtime rather than expanding the installer migration.

Core LiteRT and SentencePiece still lack the exact legacy model acceptance evidence recorded in `runtime-upgrade-20261107.md`.
Native EmbeddingGemma 2 evidence does not substitute for that single-graph model and tokenizer.

## Dependency changes

| Dependency | Previous | Selected |
| --- | --- | --- |
| LiteRT-LM CLI, API, and builder, live installation | 0.18.1 | 0.19.1 |
| Canonical llama.cpp payload for new launches | b10590 | b12110 |
| SQLite, across root, TUI, and Wails modules | 1.61.1 | 1.62.0 |
| SQLite libc dependency | 1.79.0 | 1.80.1 |
| coder/websocket, Wails declaration | 1.8.14 | 1.8.15 |
| purego, Wails declaration | 0.11.1 | 0.11.3 |
| godbus/dbus/v5, Wails declaration | 5.2.2 | 5.2.4 |
| x/term, Wails declaration | 0.46.0 | 0.47.0 |
| TUI terminfo | 1.2.0 | 1.3.1 |
| Lucide Svelte | 1.69.0 | 1.70.0 |
| Tailwind CSS and Vite integration | 4.3.4 | 4.3.5 |

The audit checked all 20 direct JavaScript dependencies and 170 external Go module paths.
SQLite 1.62.0 requires libc 1.80.1; both fit the existing Go toolchain.
Terminfo 1.3.1 fixes two decoder crashes and bounds formatted output.
Parent-managed tooling and deliberate development revisions retain their existing dependency constraints.

Go 1.27.3, Bun 1.4.4, uv 0.13.7, Wails 3.1.0, and FFmpeg 9.0.2 already match their applicable stable releases.
The managed runtime retains Python 3.14.10 because Core LiteRT has no Python 3.15 wheel.
The host Python remains 3.15.2.
TypeScript 6.0.3 retains the Svelte checker peer contract; the native compiler alias remains 7.0.2.
Tailwind Variants 3.3.1 retains its separate major-version migration hold.

The private `frontend-audit.json` and `go-audit.md` retain exact registry responses, graph changes, sources, and checks.
Official sources include [SQLite](https://pkg.go.dev/modernc.org/sqlite@v1.62.0),
[terminfo](https://pkg.go.dev/github.com/xo/terminfo@v1.3.1),
[Lucide](https://registry.npmjs.org/%40lucide%2Fsvelte/1.70.0), and
[Tailwind](https://registry.npmjs.org/tailwindcss/4.3.5).

## Installation

The managed installer selected `.generations/litert-macos-arm64/generation-3022687477`.
Its executable reports `litert-lm, version 0.19.1`.
Installed metadata confirms CLI, API, and builder 0.19.1, Core LiteRT 2.2.0, and SentencePiece 0.2.2.
The original generation remains in the private runtime backup.
No durable baseline field references its removed live generation path.

The canonical llama candidate now resolves `llama-macos-arm64/bin/llama-server` from the verified b12110 payload.
The old `llama-b10590` directory retains all 61 original file and symlink identities.
The separate b12110 variant and `LM-E-1` definition remain unchanged.
The logical llama selector retains its original value.

The optional native EmbeddingGemma 2 model was added beside existing models.
Its SHA-256 is `e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c`.
The artifact contains 484,622,336 bytes.
The official CLI imported it under the new `embeddinggemma2-litert` ID.
After digest verification, only that new registry copy became a symlink to the canonical model.
No existing registry entry was replaced.

The new `LR-E-1` runner uses the selected LiteRT generation, the native embedding model, and the CPU backend.
It is the sole new durable runner.
Existing runner definitions and durable route choices remain unchanged.

## Verification

- The native desktop builder passed for macOS arm64.
- `scripts/validate.sh` passed after the final module updates.
- The validator covered Go tests, race checks, desktop checks, OpenAPI, architecture, and queue contracts.
- Store and SQLite race tests passed with the new dependency graph.
- Wails vet, race tests, and production compilation passed.
- Strict frontend type checking reported zero errors and warnings.
- All 86 web unit tests passed.
- All 65 browser tests passed.
- All 47 rendered TUI tests passed against the final terminfo pin.
- The initial TUI run passed 46 tests and timed out during one fixture launch completion.
- The trace shows launch processing began, but it does not identify the stalled completion or prove a cause.
- The final rendered rerun passed without TUI source or test changes.
- Installed executable metadata confirms SQLite 1.62.0 and libc 1.80.1.

Real managed CPU and GPU probes used the existing canonical Gemma model and selected LiteRT-LM 0.19.1.
The helper asserted that the existing registry link resolved to that exact model before probing.
Both probes returned the required success sentinel and wrote sealed evidence.
The desktop then reported both LiteRT backends available.
At upgrade verification, the generic desktop probe action omitted the required explicit managed request.
The [later button repair](managed-probe-button-20261107.md) resolves that limitation and verifies both native actions.
The upgrade verification used the existing `backendprobe.Prober` API without overrides or fabricated evidence.

The installed application launched through macOS Launch Services without environment overrides.
Native Wails controls launched `LR-E-1` and produced 768 finite values from separate PNG and WAV submissions.
The preserved `LM-E-1` runner produced 768 finite values from the MP4 fixture using Metal.
That request also verified FFmpeg discovery through the generated app-scoped PATH.
The native window captures are inline Computer Use evidence; no PNG export is claimed.
Test files were cleared before graceful Quit.

The isolated Wails development shell used Vite on port 5173 and its fixed core on port 9379.
Its native log measured a 2560×1440 logical display at 2× scale.
The usable area was `(83,0,2477,1410)`; the native window was `(682,279,1279,851)`.
The native content measured 1279×819; the WebKit viewport measured 1280×820.
The unlocked follow-up completed the native inspector and console checks against committed source `83e61e3`.
The WebKit Console measured a 2560×1440 logical display, usable area `(81,30,2479,1410)`, and a 1279×820 viewport at 2× scale.
The DOM reported no horizontal overflow.
The console contained only Vite connection messages, with no application errors observed.
Reload reconnected the authenticated service.
The native folder chooser opened and cancelled without changing the isolated storage paths.
The Dashboard and Embeddings layout were captured inline through the native Wails shell.

The read-only comparison after Quit verified unchanged settings, chats, wizard state, profiles, and existing runner definitions.
All 26 existing model files or links retain their original inode, size, modification time, and link target.
Nine existing registry files or links retain their metadata.
They include two model entries, two metadata files, and five unchanged generated caches.
Four generated inference caches were refreshed by real CPU/GPU inference; their originals remain backed up.
Bootstrap configuration and durable routes match the baseline.
The LiteRT selector changed to the requested generation; the llama selector stayed unchanged.

The private receipts include `installed-candidate.json`, `installed-backend-probes.json`, `native-candidate-verification.json`, and `preservation-after.json`.
The installed application binds clean source commit `83e61e303a6d2d0621da8b75406032314f749fa3`.
`installed-final.json` records its bundle hashes, executable metadata, startup, and completed interactive verification.
The post-commit native repeat returned 768 finite values for separate LiteRT PNG/WAV and llama.cpp MP4 submissions.
`native-post-commit.json` and `native-dev-post-commit.json` record those observations and the native inspector checks.
A fresh online database backup passed replay and comparison after the unlocked verification.
All 26 existing model files or links and nine registry files or links still match their baseline metadata.
The installed app remains open on Embeddings with `LM-E-1` selected and both embedding runners healthy.
Test files are cleared, and the isolated development shell and Vite server are stopped.
Later documentation-only commits record these results without changing the installed functional source.

## Limits

The newer llama prerelease, legacy single-graph model, TS7-only migration, and Tailwind Variants major migration remain outside accepted scope.
The shell uses ephemeral HTTP origins, so browser-local appearance preferences can reset between launches.
WebKit storage is backed up; the core state comparison does not claim cross-origin preference migration.
MP4 embeddings represent sampled visual frames and exclude the soundtrack.
The native build emits existing minimum macOS version warnings; this host's runtime checks passed.
Windows and Linux native execution, signing, notarization, and distribution remain unaccepted.
WU-13 and WU-17 remain blocked.
