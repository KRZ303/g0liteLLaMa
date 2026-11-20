---
id: react-ui-tools
title: Build Tools with Embeddings, Rerank, and Benchmark
status: accepted
agent: codex
work-unit: WU-29
depends-on:
  - react-ui-runners
  - react-ui-styling
verification:
  - scripts/validate.sh
  - go test ./...
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - bun run ui:test
  - bun run ui:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - git diff --check
---
# React UI tools

## Goal

Embeddings, Rerank, and Benchmark are three tabs that I can find and link to.
Each one uses the same runner picker, and none loses my input when I look elsewhere.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): the decisions, the query keys, and the rules for every unit.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the screen Tools (`T-*`).
- [docs/ui/current-ui.md](../../../docs/ui/current-ui.md): the views `benchmarks`, `benchmarks-retrieval`, and `embeddings`.

## Requirements

- **R1.** WHEN I open a tool address, THE SYSTEM SHALL show that tool.
- **R2.** WHEN no usable runner exists for a tool, THE SYSTEM SHALL offer Launch one with the role set.
- **R3.** WHEN I leave a tool and return, THE SYSTEM SHALL show my input and my last result.
- **R4.** WHEN I press Rerank, THE SYSTEM SHALL show the documents in rank order with their scores.

## Design

### Routes that this unit uses

All routes exist. `…` stands for `/g0litellama/v1`.

| Purpose | Route |
| --- | --- |
| Runners | `GET …/state/runners` |
| Embedding | `POST …/runners/{id}/embeddings` |
| Rerank | `POST …/runners/{id}/rerank` with `model`, `query`, `documents`, `top_n` |
| Benchmark | `POST …/benchmarks` with `runnerId` and `role`, `GET …/benchmarks`, `GET …/benchmarks/{id}` |
| Cancel a task | `POST …/tasks/{id}/cancel` |

The rerank response has `results`. Each result has `index` and `relevance_score`.
No UI calls the rerank route today.

### Frame of the page

- Three tabs: Embeddings, Rerank, Benchmark (`T-1`).
- Addresses: `/tools/embeddings`, `/tools/rerank`, `/tools/benchmark`. `/tools` opens Embeddings.
- The palette entries for the three addresses exist since WU-25.

### Runner picker

Build one picker component and use it in all three tabs (`T-2`, `ST-4`).

- List the runners from the shared function for usable runners. A usable runner is running, and healthy or degraded.
- Embeddings lists runners of the role Embedding.
- Rerank lists runners of the roles Reranking and Main. A Main runner uses the chat rerank adapter of the core.
- Benchmark lists the runners that match its Role select, as today.
- With no usable runner, show one sentence and Launch one. It opens the New runner panel with the role set.

### State of each tool

Keep the input and the last result of each tool in a zustand store (`T-3`, `ST-2`).
The store lasts while the app is open. Do not write it to browser storage.

### Embeddings

Reuse `embeddings.ts`. Carry over the controls of `embeddings`.

- Text, Add files, the file list with Remove, Create embedding, Cancel, Clear files.
- The result shows the dimensions, a preview of the vector, and Copy JSON.
- Check the selected files again when I change the runner. Show the problem at once.
- Disable Create embedding while the input is empty.
- Carry over the limits and the support notes.

### Rerank

- Query: one text field.
- Documents: a list of text fields with Add document and Remove. Start with two.
- Top N: an optional number.
- Rerank sends the request. Send the model identifier of the runner as `model`.
- Disable Rerank while the query is empty or fewer than two documents have text.
- The result lists the documents in the order of `relevance_score`, with the score and the original position.
- Show a failure beside the button (`FB-3`).

### Benchmark

Reuse `benchmarks.ts`. Carry over the controls of `benchmarks-retrieval`.

- Role, Runner, Run benchmark, Cancel, the task state, the metrics, the per-query ranks with filter and sort, and the guide.
- Show every case that the result contains.
- Show the error of a failed run as the server reports it. Do not add a fixed sentence to every error.
- Keep the result on screen when its runner is no longer usable. State that the runner is not running.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run.

| Case | Required observation |
| --- | --- |
| Addresses | Each of the three addresses opens its tab after a reload. `/tools` opens Embeddings (`T-1`). |
| Palette | Embeddings, Rerank, and Benchmark each have a palette entry that opens the tab. |
| One rule | A degraded runner is listed in all three tabs (`T-2`, `ST-4`). |
| No runner | Each tab without a usable runner shows Launch one. The panel opens with the role set and the address stays. |
| Input is kept | I enter text in Embeddings, open Chat, and return. The text and the last result are there (`T-3`). |
| Embedding | A text and an image give a result with dimensions. Copy JSON shows a toast. |
| File check | Changing to a text-only runner with a file selected shows the problem at once. |
| Rerank | A query and three documents give three rows in score order (`R4`). |
| Rerank with a Main runner | The Rerank picker lists a Main runner. A request to it returns a ranking. |
| Benchmark | A run shows progress and Cancel, then the metrics and the ranks. |
| Benchmark error | A failed run shows the server reason only. |
| Embedding flow | `FL-06` works as written. |

## Implementation tasks

- [x] Add the shared runner picker.
- [x] Add the tool store.
- [x] Build Embeddings, Rerank, and Benchmark.
- [x] Add unit tests for the rerank request and the result order.
- [x] Add the Playwright cases for the React UI.
- [x] Update `g0litellama_ui_analysis_report.md` and `docs/desktop-debugging.md`.
- [x] Verify the changed screens in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec.

## Out of scope

- A history, an export, or a delete of benchmark results.
- A rule for file types that does not depend on the model name.
- A change to the Go server, an API route, or `API.md`.
- A change to the Svelte UI, except the move of logic into a plain module.

## Commit and push authority

I authorized this on November 19:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I accepted the target layout and the React rebuild on November 19.
Claude owns the UI plan and wrote this spec from the accepted layout.
The Rerank form is new. Claude designed its fields from the existing route, as the owner of the plan. Treat them as decided.

## Tools evidence

Playwright used Chromium at 1920×1080 and 1× scale with the embedded macOS arm64
release core and disposable account. Runner and inference responses were
fixtures. The Benchmark browser case used the core's task events and Cancel
route with a disposable task record and a 13-case fixture report.

Computer Use captured six Tools states inline in macOS arm64 Wails development
mode. React ran on Vite port 5173 and the real core listened on port 9379.
The detached WebKit inspector measured a 1279×820 content viewport at 2× scale
with no horizontal document overflow. The 2560×1440 logical display had usable
bounds (81, 30, 2479, 1410). The console showed no application errors before or
after reload. The native runner, inference, and report responses came from a
disposable webview fixture. The New runner sheet and authenticated reload used
the live core. [Native reproduction](../../../docs/desktop-debugging.md#verify-react-tools)

Linux and Windows runtime verification were outside this run. All rendered
inference responses came from fixtures. No model or runtime was downloaded.

| Case | Observation |
| --- | --- |
| Addresses | Chromium resolved `/tools` to Embeddings and reloaded all three tab addresses. Native Wails reloaded Benchmark and reconnected. |
| Palette | Chromium opened Embeddings, Rerank, and Benchmark from their palette entries. |
| One rule | Chromium selected a degraded Embedding runner in Embeddings, a degraded Reranking runner in Rerank, and a degraded Main runner in Benchmark. |
| No runner | Chromium opened New runner from each tab without changing its address. The roles were Embedding, Reranking, and Main. Wails captured the Embedding preset. |
| Input is kept | Chromium and Wails preserved the embedding text, PNG, and vector after a trip to Chat. Chromium also preserved Rerank documents and Benchmark filter across tabs. |
| Embedding | Chromium sent ordered text and PNG parts in one request and displayed three dimensions. Copy JSON produced a toast and the Clipboard API returned the vector. Wails captured the dimensions and vector with a disposable PNG. |
| File check | Chromium and Wails rejected the already selected PNG immediately after switching to the text-only runner. Create embedding was disabled and the last vector remained. |
| Rerank | Chromium and Wails displayed three rows with scores `0.9`, `0.5`, and `0.2` and original positions `3`, `1`, and `2`. |
| Rerank with a Main runner | Chromium sent the Main model identifier to the selected Main runner's rerank route and displayed the fixture ranking. Wails captured the Main runner result. The Go targeted adapter tests used a fixture upstream. |
| Benchmark | Chromium showed 42% and Cancel, displayed all 13 cases, filtered and sorted them, and kept the last report when the runner stopped. A later run cancelled through the core. Wails showed fixture metrics and ranks. |
| Benchmark error | Chromium displayed `Fixture could not compare document six.` as the complete inline error and kept the prior report. |
| Embedding flow | Chromium opened Tools, selected the runner, entered text, added the PNG, created the vector, and copied JSON at `/tools/embeddings`. The missing-runner branch opened the Embedding preset at the same address. |

### Verification commands

| Command | Result |
| --- | --- |
| `scripts/validate.sh` | Passed on macOS arm64. |
| `go test ./...` | Passed on macOS arm64. |
| `bun run typecheck` | Passed with zero Svelte errors or warnings. |
| `bun run web:test` | 122 passed. |
| `bun run web:e2e` | 76 passed. Four used the embedded Svelte release. |
| `bun run ui:test` | 120 passed. |
| `bun run ui:e2e` | 72 passed against the embedded React release, including the four Tools cases. |
| `scripts/desktop-lifecycle-e2e.sh` | Passed. The Wails process held one listener and released it on exit. |
| `git diff --check` | Passed. |

The release builds used `G0LITELLAMA_UI=next bash scripts/build-release.sh` for
React and `bash scripts/build-release.sh` for Svelte. Both used disposable
output directories. Playwright reused them through `G0LITELLAMA_E2E_RELEASE_DIR`
and `G0LITELLAMA_E2E_SVELTE_RELEASE_DIR` where applicable.

The focused Go tests covered multimodal request normalization, targeted rerank,
and benchmark task lifecycle. They used fixture upstreams. Chromium compared
the Svelte Embeddings and Benchmark result captures with the corresponding
embedded React screens. No physical inference runtime ran.

### Review repair verification

The new embedded browser case reproduced the runner switch on the original
build. Changing Role from Main to Reranking replaced `fixture-main-second`
with `fixture-main`. The repaired build retains the second runner after an
explicit choice or when the last report selected it. Switching to Embedding
selects the available embedding runner.

Computer Use captured the retained Main runner after selecting Reranking in
the native macOS arm64 Wails development shell. Selecting Embedding then showed
the compatible fixture runner. The capture is inline and uses the same
disposable fixture method as the original run.
[Native states](../../../docs/screenshots/current/README.md#november-20-react-tools)

The repair passed `bun run typecheck`, `bun run ui:test` (120 tests),
`bun run ui:e2e tools.spec.ts` (five cases against the rebuilt React release),
and `git diff --check`.

## Independent acceptance

The first review reproduced a runner switch when the selected Main runner remained eligible for Reranking.
The same reviewer accepted the repair on November 20.

- The independent review passed all nine prescribed checks. Both embedded releases built.
- The reviewer passed 122 Svelte and 120 React unit tests, plus 76 Svelte and 72 React Chromium cases.
- `scripts/validate.sh` passed on retry after concurrent Go tests collided on fixture port 9497.
- After the repair, the reviewer rebuilt React and passed all five Tools Chromium cases, typecheck, 120 React unit tests, and `git diff --check`.

The reviewer captured six Tools states in macOS arm64 Wails development mode.
After the repair, Wails retained the second Main runner for Reranking and selected the eligible Embedding runner for Embedding.
The WebKit viewport measured 1279×820 at 2× scale. The logical display measured 2560×1440, with a 2479×1410 work area.
The fixture covered inference results. Linux and Windows did not run.
The reviewer removed the disposable release, app homes, and WebKit data. Ports 5173 and 9379 were free.
