# October 26 dependency upgrade

The second batch follows the unpatched LiteRT-LM integration in commit `4e5c35b`.
It preserves the existing application APIs and model identities.

## Selected versions

- llama.cpp: b11393 to b11669, the build referenced by stable release v0.7.0.
- Go module and workspace directives: 1.27.1 to 1.27.3.
- SQLite: 1.60.1 to 1.61.0, with its required libc 1.79.0.
- Bubble Tea: 2.0.10 to 2.1.0; ANSI: 0.11.8 to 0.11.9.
- Go x/sys: 0.48.0 to 0.49.0; x/sync: 0.23.0 to 0.24.0; runewidth: 0.0.30 to 0.0.31.
- Bun: 1.4.2 to 1.4.4.
- Svelte: 5.57.1 to 5.57.3; Vite: 8.3.2 to 8.3.5; svelte-check: 4.7.6 to 4.7.7.
- Bits UI: 2.19.5 to 2.20.2; Lucide Svelte: 1.52.0 to 1.61.0.
- Playwright: 1.63.0 to 1.64.1; tui-test: 0.1.0 to 0.1.1.
- Tauri API and CLI: 2.12.1 to 2.12.4; Rust Tauri: 2.12.1 to 2.12.5.
- Tauri build: 2.7.1 to 2.7.4; dialog: 2.8.1 to 2.8.3; shell: 2.4.0 to 2.5.0.
- Single-instance: 2.5.2 to 2.5.4; MCP bridge: 0.13.0 to 0.13.2.
- serde_json: 1.0.151 to 1.0.154; Tokio: 1.53.2 to 1.54.1.

The Bun and Cargo lockfiles resolve compatible transitive updates.
Bubble Tea selects its required ultraviolet revision; the upgrade does not force an unrelated development revision.
The Cargo resolver preserves the declared Rust 1.95 minimum.
The host already has Rust 1.99.1 and uv 0.13.5.
The setup instructions now match the Go, Bun, and Rust requirements.

## Compatibility holds

TypeScript remains 6.0.3 because svelte-check 4.7.7 declares TypeScript 5 or 6 compatibility.
The existing native compiler alias remains 7.0.2.
Core LiteRT remains 2.2.0 for the legacy embedding server.
Version 2.3.0 is available, but exact legacy model validation could not run.
The seq512 model and tokenizer were absent locally and both anonymous downloads returned HTTP 401, `GatedRepo`.
No Hugging Face token was available through the supported environment variables.
The seq2048 model was not substituted for that acceptance check.
Native EmbeddingGemma 2 continues using validated LiteRT-LM 0.18.1.
Other direct dependencies were already current at the registry check.

## Runtime evidence

All 30 llama.cpp artifact URLs and hashes match the official b11669 release metadata.
The real installation action completed in an isolated application home on macOS arm64.
Application launch plans selected Metal and passed assigned ports explicitly for each tested role.
Qwen3.5 0.8B returned `42` through the targeted chat route.
Qwen3 Embedding IQ4 returned two finite nonzero vectors through the targeted embedding route.
Qwen3 Reranker ranked the relevant document first, scoring 0.999308 against 0.000104 for the distractor.
Each runner closed after its request.
These checks establish local macOS behavior, not Linux, Windows, or distribution acceptance.

Ignored receipts are under `runtime-config/experiments/litert-0181-unpatched-20261026/`.
They include `llama-install-result.json`, `llama-integration-result.json`, and `legacy-core23-gap.json`.
Official artifact metadata is under `runtime-config/experiments/dependency-upgrade-20261026/llama-b11669-release.json`.

## Sources

The official [stable llama.cpp release](https://github.com/ggml-org/llama.cpp/releases/tag/v0.7.0) references b11669 in its `nightly-tag.txt` asset.
The [b11669 build](https://github.com/ggml-org/llama.cpp/releases/tag/b11669) supplies the installer assets and hashes.
GitHub labels that build a prerelease; stable v0.7.0 explicitly points to it.
The [Bun 1.4.4 notes](https://bun.com/blog/release-notes/bun-v1.4.4) describe the selected Bun update.
The npm registry, crates.io, Go module registry, and PyPI supplied the remaining version and compatibility checks.

## Verification and remaining limits

The complete repository validator passed, including Go tests, race checks, architecture checks, and OpenAPI checks.
The web unit suite passed 64 tests; browser E2E passed 59 tests; rendered TUI E2E passed 47 tests.
Desktop configuration checks, the production web build, and all 20 Rust tests passed.
The upgraded native Tauri application connected successfully and produced fresh Resources screenshots.

Concurrent startup checks initially exceeded the existing 15-second TUI and 20-second desktop readiness deadlines.
A native process sample traced the delay to SHA-256 verification of configured model files before readiness.
The sample did not show SQLite or the updated UI libraries on that startup path.
The same desktop application connected on retry after concurrent work ended.
The complete validator also passed without changing readiness deadlines or bypassing model integrity checks.
The final serial TUI suite passed with libc 1.79.0; its sidecar package completed in 26.110 seconds.
Focused store tests passed again with the final libc pin.
Startup remains sensitive to synchronous verification of large model collections under load.

The source review corrected the libc pin to SQLite's required 1.79.0.
The TypeScript and legacy core LiteRT holds above remain deliberate exclusions.
Linux, Windows, NPU, and distribution acceptance were not run.
