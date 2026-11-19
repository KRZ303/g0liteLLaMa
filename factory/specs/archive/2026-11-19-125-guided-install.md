---
id: guided-install
title: Install the recommended runtimes and models with one action
status: accepted
agent: codex
work-unit: WU-23
depends-on:
  - setup-flow
verification:
  - scripts/validate.sh
  - go test ./...
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Guided install

## Goal

On the Setup page, the app shows what fits my machine and installs it with one button.
I do not install `uv` myself.

Today I must install `uv` before a LiteRT-LM runtime installs.
The app lists every runtime candidate for my platform and does not say which one to take.
I start each runtime install and each model download by hand.

## Requirements

- **R1.** WHEN a LiteRT-LM runtime install starts and no `uv` is available, THE SYSTEM SHALL download the pinned `uv` release, verify its checksum, and use it.
- **R2.** WHEN the downloaded `uv` file fails its checksum, THE SYSTEM SHALL fail the install and keep no file.
- **R3.** WHERE `uv` is on the path, THE SYSTEM SHALL use that `uv` and download nothing.
- **R4.** THE SYSTEM SHALL mark at most one runtime candidate per runtime as recommended for this host.
- **R5.** WHEN I choose Install recommended, THE SYSTEM SHALL start every missing recommended runtime install and default model download.
- **R6.** WHEN one install or download fails, THE SYSTEM SHALL continue the others and show the failure.

## Design

### Managed uv

Find `uv` in this order:

1. `uv` on the path.
2. The managed copy at `<runtime folder>/uv/<version>/`.
3. A download of the pinned release into that folder.

Pin one `uv` version. Record one release asset and its SHA-256 for each platform that has a LiteRT-LM candidate.
Take the version, the asset names, and the checksums from the official `uv` release. Record the source in the receipt.
On Linux, select the asset that matches the host C library. Keep the existing LiteRT-LM libc limits.
Reuse the download and checksum code that installs llama.cpp runtimes. Add no second download path.
Download over HTTPS from the official release address only.
Use the managed copy only for app installs. Do not change the path and do not install a shell integration.
Do not update the managed copy by itself. A new pin installs beside the old version.

A LiteRT-LM candidate no longer lists `uv` as a missing prerequisite.
The `uv` check on the Setup page and in `g0litellama check` shows one of three states:
on the path, managed copy present, or downloaded on the first LiteRT-LM install.
When the download fails, fail the runtime install with a message that names the manual `uv` installation.

### Recommended runtime

Compute the recommendation in the core. Add `recommended` to each runtime candidate in the API.
Use the detected state from backend readiness. Do not use probe results or operator overrides.

- **LiteRT-LM:** recommend the candidate for the host platform.
- **llama.cpp:** among the host candidates without an unavailable reason, recommend the first backend in this order whose detected state is `available` or `likely`: `metal`, `cuda13`, `cuda12`, `gpu`, `vulkan`, `cpu`.
- Recommend `cuda13` only when the driver supports CUDA major version 13. Otherwise consider `cuda12`.
- Never recommend `sycl` or `openvino`. I can still install them by hand.
- When no backend qualifies, recommend `cpu`.

Keep the rule in one function with table-driven tests.

### Recommended set

The set contains the recommended LiteRT-LM runtime, the recommended llama.cpp runtime, and the default models.
Take the default models from `catalog.DefaultSetupModelIDs`. Do not add a second list.

Add one section to the Setup page above the steps.

- List each item with its label, its size when the catalog knows it, and its state: installed, missing, running, or failed.
- Offer one button, Install recommended. It starts each missing item with the existing install and download routes.
- Add no new route. Each item is its own task, so a reload does not stop it.
- Disable the button while an item is running. Hide it when every item is installed.
- Show the failure reason on a failed item. Let me start it again alone.
- A gated model fails with its existing message about the Hugging Face token.

Mark the recommended candidate in Resources as well.
The launch step stays manual.

### Commands

`g0litellama check` also prints the recommended set and the `uv` state.
Add no terminal command that installs runtimes or models.

### Documents

Update `README.md`, `API.md`, `docs/openapi/g0litellama.openapi.json`, and `g0litellama_ui_analysis_report.md`.
Remove the instruction to install `uv` first from `README.md`, `install.sh`, and `install.ps1`.
Keep one sentence that says an existing `uv` on the path is used.
Add the managed `uv` folder to the Storage table.
Record actual capture provenance in the UI report.

## Acceptance criteria

Use disposable application data and disposable folders. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run.

| Case | Required observation |
| --- | --- |
| uv absent | With `uv` off the path, a LiteRT-LM runtime install downloads `uv` into the runtime folder and completes. |
| uv present | With `uv` on the path, the install downloads no `uv`. |
| Managed copy reused | A second install uses the managed copy and downloads nothing. |
| Checksum mismatch | A test asset with a wrong checksum fails the install. No `uv` file remains. |
| Download failure | Without network access to the release, the install fails and names the manual installation. |
| Recommendation on this Mac | The API marks `litert-macos-arm64` and the `metal` llama.cpp candidate as recommended. |
| Recommendation rule | Table tests cover CUDA 13, CUDA 12, a vendor GPU backend, Vulkan only, and no GPU. |
| Excluded backends | A host with only `sycl` or `openvino` detected gets `cpu` recommended. |
| Install recommended | On a fresh home, the button starts one task per missing item. The steps for runtime and model become done. |
| Partial failure | With one failing download, the other items complete. The failed item shows its reason and starts again alone. |
| All installed | With every item installed, the section shows no button. |
| Check command | `check` prints the `uv` state and the recommended set. |

Run one real install of `uv` and the LiteRT-LM runtime on macOS.
Use fixtures for the model downloads in automated tests.

## Implementation tasks

- [x] Pin the `uv` release and its checksums from the official source.
- [x] Add the `uv` lookup order and the managed download to the LiteRT-LM install.
- [x] Remove `uv` from the missing prerequisites and add the three-state check.
- [x] Add the recommendation rule, the `recommended` field, and the table tests.
- [x] Add the recommended set to the Setup page and mark the candidate in Resources.
- [x] Extend `g0litellama check`.
- [x] Update the documents and the installer text.
- [x] Update `API.md` and the OpenAPI file. Run `python3 scripts/check-openapi.py`.
- [x] Verify the changed UI in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Obtain an independent review of the download-and-run path before acceptance.

## Out of scope

- Installing GPU drivers, CUDA, Vulkan, or FFmpeg.
- Installing runtimes or models from the terminal.
- Launching a runner from the Setup page.
- Automatic updates of `uv`, runtimes, or models.
- A choice between several recommended sets.
- Bundling `uv`, runtimes, or models inside the binary.

## Commit and push authority

The user authorized commits and pushes as needed for this unit on November 19.
Leave this spec active for Claude's independent review.

## Grill Gate

I want the app to install `uv` itself and to suggest what fits my hardware.
I want one button that installs the suggested runtimes and the default models.
The user confirmed the lookup order for `uv`, backend order, excluded backends, and recommended set on November 19.

## Managed uv pin

Use Astral's `uv` 0.13.9 stable release, published November 17, 2026.
The official release API supplies the SHA-256 digest of each supported asset.
Use GNU/Linux assets on supported glibc hosts. LiteRT-LM's existing glibc minimum and musl exclusion still apply.
[Astral release](https://github.com/astral-sh/uv/releases/tag/0.13.9) · [Official asset metadata](https://api.github.com/repos/astral-sh/uv/releases/tags/0.13.9)

| LiteRT-LM platform | Release asset | SHA-256 |
| --- | --- | --- |
| macOS arm64 | `uv-aarch64-apple-darwin.tar.gz` | `5aeca67f2283f75235de40d0bd9c0a5bbc5fce23b6d48b3bf9fa1b2db08382ca` |
| Linux arm64, glibc | `uv-aarch64-unknown-linux-gnu.tar.gz` | `0797542018e541a9288855df555c8077eed06f7a47d206362030480e8ecc9f3d` |
| Linux amd64, glibc | `uv-x86_64-unknown-linux-gnu.tar.gz` | `a7fbaff2b9a271d85c1bdb540941090fd1ce011797b4abeb48e4dcd39c2471d5` |
| Windows amd64 | `uv-x86_64-pc-windows-msvc.zip` | `edd61f7f5728a56cc62455386661860bdfc7bab65872f39b0c25bdcc1d8e1beb` |

## November 19 acceptance evidence

| Case | Observed result |
| --- | --- |
| uv absent | A disposable macOS arm64 core built with `go build -o "$scratch/g0litellama" ./cmd/g0litellama` ran with `PATH=/usr/bin:/bin:/usr/sbin:/sbin`. `POST /g0litellama/v1/runtime-installs/litert-macos-arm64/install` completed. The managed `uv --version` reported 0.13.9. The selected LiteRT-LM generation reported 0.19.2. `check` changed from first-install to managed-copy state. |
| uv present | A fresh disposable runtime folder used a PATH wrapper that called Homebrew `uv` 0.13.9. The same real install completed offline. The wrapper ran once, the deny proxy received zero requests, and no managed `uv` directory appeared. |
| Managed copy reused | With `UV_OFFLINE=true` and a deny proxy, a second install activated a new LiteRT-LM generation. It kept the existing `uv` inode, size, and modification time. The proxy received zero requests. |
| Checksum mismatch | `go test ./internal/runtimeinstaller -run TestManagedUVFailureLeavesNoFiles` served a test asset with the wrong checksum. The install failed and the disposable runtime folder contained no `uv` file. |
| Download failure | The macOS core used a disposable proxy that refused the official release connection. The runtime task failed, named Astral's manual `uv` installation, and left no `uv` file. The installer tests also cover network failure and a blocked redirect. |
| Recommendation on this Mac | Authenticated `GET /g0litellama/v1/runtime-installs` returned `litert-macos-arm64` and the `macos-arm64` Metal candidate as recommended. Native Wails displayed both markers in Resources. |
| Recommendation rule | `go test ./internal/runtimeinstaller -run TestRecommendCandidates` passed 11 cases. These include CUDA 13, CUDA 12, AMD GPU, Vulkan only, and no GPU. API tests confirmed that a failed probe and disabled operator override did not change detected Metal's recommendation. |
| Excluded backends | In `TestRecommendCandidates`, SYCL-only and OpenVINO-only fixtures each recommended CPU. |
| Install recommended | Chromium fixture `Install recommended starts independent tasks, reattaches after reload, and retries only the failed model` observed five requests and separate tasks. The button stayed disabled while tasks ran. A reload reattached, and the runtime and model steps became done. |
| Partial failure | The same fixture completed four tasks despite a gated model failure. The failed row showed the original Hugging Face token message. Its Retry issued only that model's download. |
| All installed | After the fixture retry completed, all five rows showed Installed and the bulk button disappeared. |
| Check command | macOS `check` printed first-install, managed-copy, and PATH states across the three real installs. It listed both recommended runtimes and the three catalog model IDs. Linux `check` separately reported its two recommended runtimes and the same catalog IDs. |

Native macOS Wails showed the five missing items, the first-install `uv` state, and both Resources recommendations.
The detached WebKit inspector measured 1279×820 CSS pixels at 2× scale.
On kAI, Chromium rendered the embedded Linux amd64 core and showed five missing items and both recommendations.
The Linux API recommended `litert-linux-x64` and `linux-cpu-x64`. A disposable operator override did not change the recommendation.
The batch, failure, and retry checks used model fixtures. No live Linux LiteRT-LM install ran for this unit.
Native Windows, Linux arm64, and macOS Intel were not run. The Windows amd64 installer code cross-built.
The official Windows ZIP matched its pinned digest and contained `uv.exe` at the archive root.
The final Linux release passed four embedded-core Chromium cases and the guided-install Vite fixture.
OpenClaw Gateway, kAI Embeddings, and kAI Codex stayed active. The checks removed both disposable kAI roots and their accounts.

## Verification commands

- `scripts/validate.sh`, `go test ./...`, `bun run typecheck`, and `bun run web:test` passed. The web unit suite ran 90 tests.
- `bun run web:e2e` passed 76 tests with a disposable output directory and tracing disabled.
- `scripts/desktop-lifecycle-e2e.sh` passed the one-process, one-listener, and clean shutdown checks.
- `scripts/runtime-backend-e2e.sh` passed its configured checks. The opt-in physical matrix skipped.
- `python3 scripts/check-openapi.py` and `git diff --check` passed.

## November 19 review result

Claude reviewed `426e920` on November 19 with a separate reviewer agent and accepted the unit.
The user asked for the review, the acceptance, the commit, and the push.

- The four pinned `uv` 0.13.9 digests match the checksum files of the official release.
- The download address is a constant HTTPS address. No environment variable or request input changes it.
- A redirect is followed only to `release-assets.githubusercontent.com` over HTTPS.
- The checksum is compared before extraction. Work happens in a stage folder that is removed on any error.
- Extraction reuses the hardened archive code of the llama.cpp install. Only the `uv` binary moves into the managed folder.
- The lookup order is the path, the managed copy, then the download. The path is not changed.
- The review reran `go build ./...`, `go vet ./...`, `go test ./...`, `bun run typecheck`, `bun run web:test`, `python3 scripts/check-openapi.py`, `scripts/validate.sh`, and `git diff --check`. All passed.
- The review did not rerun `bun run web:e2e`, `scripts/desktop-lifecycle-e2e.sh`, or `scripts/runtime-backend-e2e.sh`.
- The review did not download or run the `uv` binary and did not repeat the native observations.

Accepted residual risks and follow-ups:

- A LiteRT-LM candidate with an unavailable reason is still marked recommended. Install recommended then fails with that reason. Fix it in a later change.
- The managed `uv` copy is not checked again when it is reused. Write access to the runtime folder already allows replacing the runtimes.
- The file mode of the extracted binary comes from the archive header, limited to permission bits. The archive is pinned by checksum.
- A crash during the download can leave a `.uv-install-*` folder in the runtime folder. The lookup never reads it.
- A corrupt managed folder fails with the manual-installation message. Delete the folder to recover.
