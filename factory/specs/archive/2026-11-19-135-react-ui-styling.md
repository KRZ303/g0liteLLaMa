---
id: react-ui-styling
title: Style the React UI with shadcn primitives and Tailwind utilities
status: accepted
agent: codex
work-unit: WU-33
depends-on:
  - react-ui-corrections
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
# React UI styling

## Goal

The React UI gets its controls from shadcn/ui and its layout from Tailwind utilities.
The screens look as they look now.

I chose React with shadcn/ui and Tailwind because the Svelte UI used two of its 114 primitives and 4,142 lines of hand-written CSS.
The first four React units repeat that pattern. At commit `a71d0bf`:

| File | Lines |
| --- | --- |
| `ui/src/theme.css` | 475 |
| `ui/src/frame.css` | 249 |
| `ui/src/chat.css` | 219 |
| `ui/src/activity.css` | 201 |
| `ui/src/runners.css` | 168 |
| `ui/src/gates.css` | 158 |
| `ui/src/feedback.css` | 21 |

The five feature files hold 1,016 lines. Most rules set `display`, `grid`, `gap`, or `padding` on a class such as `.runner-route`.
The pages use raw `input`, `textarea`, and `table` elements, and a dialog that CSS turns into a side panel.
Four more units would add the same again. This unit sets the pattern before they start.

Read these documents before you start:

- [docs/ui/rebuild-plan.md](../../../docs/ui/rebuild-plan.md): "Rules For Every Unit" has the styling rules since this spec.
- [docs/ui/target-layout.md](../../../docs/ui/target-layout.md): the structure of each screen. This unit changes none of it.
- The archived WU-24 spec: the theme tokens and the primitive base.

## Requirements

- **R1.** WHERE shadcn/ui provides a control, THE React UI SHALL use that primitive.
- **R2.** WHERE a Tailwind utility expresses a style, THE React UI SHALL use the utility.
- **R3.** WHEN this unit is complete, THE React UI SHALL hold its remaining CSS in `ui/src/theme.css`.
- **R4.** WHEN I compare a screen before and after this unit, THE SYSTEM SHALL show the same structure, words, and look.

## Design

This unit changes no behaviour, no word, and no address.

### Primitives

Add each primitive with the `shadcn` command and the base that WU-24 recorded. Do not write one by hand.

| Control today | Primitive |
| --- | --- |
| The New runner panel, a `DialogContent` with overrides | Sheet |
| `textarea` in `Chat.tsx:246`, `ChatGeneration.tsx:56`, `RunnerDetail.tsx:117` | Textarea |
| `input type="checkbox"` in `ChatGeneration.tsx` and `NewRunner.tsx` | Checkbox |
| `input type="radio"` for the model list in `NewRunner.tsx:365` | Radio Group |
| `table` in `Runners.tsx:97` | Table |
| `.runner-badge` and the state marks | Badge |
| `details` for Advanced options | Collapsible |
| The pickers that send a request on `change` | Select |

- Keep `native-select` for a select inside a form that I submit.
- Theme each primitive through the tokens of `theme.css`. Add no colour, font, or radius.
- Keep every accessible name and role that the Playwright cases use.

### CSS

- Replace each rule that a utility expresses with utilities on the element.
- Delete `frame.css`, `gates.css`, `activity.css`, `runners.css`, `chat.css`, and `feedback.css`.
- Move a rule that no utility expresses into `theme.css`. State the reason in a comment above the rule.
- Delete the unused `.btn-primary`, `.btn-secondary`, and `.btn-destructive` rules (`theme.css:326-358`).
- Keep in `theme.css`: the tokens, the `@theme` block, the glass surface recipes, the aurora background, the focus rules, and the fonts.
- A repeated group of utilities becomes a component, not a class.

### Structure

- Do not change the DOM order or the headings of a screen.
- A wrapper element can go when a utility on its parent replaces it.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.
State each platform that you did not run. Record one observation for each row.

| Case | Required observation |
| --- | --- |
| Primitives | Each row of the Primitives table uses its primitive. A search of `ui/src` finds no raw `textarea`, `table`, checkbox, or radio outside `components/ui`. |
| CSS files | `ui/src` holds one CSS file, `theme.css`. Record its line count. |
| Kept rules | Each rule in `theme.css` outside the token and recipe blocks has a comment with its reason. |
| Look | For sign-in, Runners with the detail, the New runner panel, Chat, the Activity panel, and the palette: one capture before and one after, in dark and in light, at the same viewport. State each visible difference. |
| Native look | The same screens in Wails development mode on macOS show no layout break. |
| Behaviour | `bun run ui:e2e` passes. A changed selector follows a role or a label, not a class. |
| Keyboard | Tab, arrow keys, Enter, and Escape work in the Sheet, the Radio Group, the Select, and the Collapsible. |
| Bundle | Record the size of the JavaScript and CSS bundles before and after. |

## Implementation tasks

- [x] Capture the screens before the change.
- [x] Add the primitives and replace the raw controls.
- [x] Replace the feature CSS with utilities and delete the six files.
- [x] Clean `theme.css`.
- [x] Capture the screens after the change and compare.
- [x] Update `g0litellama_ui_analysis_report.md` and `docs/desktop-debugging.md`.
- [x] Verify the changed screens in Wails development mode on macOS.
- [x] Run the verification commands above.
- [x] Record the evidence for each acceptance case in this spec, one row for each case.
- [x] Push, then start the acceptance thread. Follow "Execution Loop" in the plan.

## Out of scope

- A change of the look, a word, or the structure of a screen.
- A change of behaviour. WU-32 owns the corrections.
- A change to the Go server, an API route, or `API.md`.
- A change to the Svelte UI.

## Implementation evidence

The browser comparison used Chromium 159.0.8154.6 on macOS arm64.
The baseline is accepted WU-32 commit `c8a4607`. Both builds use embedded assets.
All 12 pairs use a 1920×1080 viewport and device scale 1.
The scratch directory is `/tmp/g0litellama-wu33-visual.cwYOUN`.
It holds `before-round3`, `after-candidate`, `pairs-candidate`, and `comparison-candidate.jsonl`.
Run `capture.sh <release-dir> <output-dir>` there to repeat the browser captures.

| Case | Observation |
| --- | --- |
| Primitives | The pinned shadcn 4.23.0 CLI added all eight Base Nova primitives. The registry items use the existing `cn` helper and Button. The migration uses no new dependency. The raw control scan found no textarea, table, checkbox, or radio outside `components/ui`. |
| CSS files | `theme.css` is the only CSS file in `ui/src`. It has 446 lines. |
| Kept rules | Comments explain the shared focus, hidden, aurora, body, and display scale rules. The token, font, and glass blocks remain. |
| Look | Sign in matched pixel for pixel. Runners and Overview matched. The loopback port and a few dark shell edge pixels differed. The New runner layout matched. Close, chevron, disclosure, and selection glyphs differ slightly. Checked controls use a brighter blue in dark Chromium. Chat's selected fixture label makes the picker about 19 px narrower. Its chevron and checkboxes use the new glyphs. Activity and palette retain their foreground layout. Both show the Chat control differences behind them. The fixture supplies the event time and loopback port. |
| Native look | Computer Use captured Sign in, Runners with Overview, New runner, Chat, Activity, and the palette inline. All six fit in Wails development mode. The Wails window showed a live llama.cpp b12359 Metal reply with an existing Qwen3.5 0.8B GGUF. The WebKit viewport was 1279×820 at 2× scale on a 2560×1440 logical display. The work area measured 2479×1410. |
| Behaviour | Changed tests address controls by role or label. The rejected combined Chat settings PATCH retains its Thinking error. Two Chromium checks confirmed that a 255-character option wraps inside its popup in both themes. |
| Keyboard | Browser cases exercised Tab and Escape in the Sheet, arrow keys in Radio Group, arrows, Enter, and Escape in Select, and Enter and Tab in the Collapsible. For Main route, arrows and Escape sent zero POSTs. Enter sent one POST for its option. Native WebKit closed the Role list before closing the Sheet. Escape returned focus to the native Main route trigger. |
| Bundle | Uncompressed JavaScript grew from 775,460 to 846,293 bytes. CSS grew from 103,044 to 119,958 bytes. |

Windows Wails and Linux Chromium were outside this implementation run.
The native check used disposable macOS storage and the existing model directory read-only.
The shell, its core, Vite, and the runner exited after the check.
See the [native capture steps](../../../docs/desktop-debugging.md#verify-the-react-styling-migration).

### Verification commands

- `scripts/validate.sh` and `go test ./...` passed.
- `bun run typecheck` passed.
- `bun run web:test` passed 111 tests. `bun run web:e2e` passed 76 tests against the default release.
- `bun run ui:test` passed 105 tests. `bun run ui:e2e` passed 56 tests against the React release.
- `scripts/desktop-lifecycle-e2e.sh` passed. The shell used one process and one loopback listener and cleaned up on SIGTERM.
- `git diff --check` passed.

## Review round 1

**CHANGES_REQUESTED.** Reviewed pushed main commit `0ccd4a54cf3bb771a98d38aa05ad8f4fc0c8edbb`
against accepted WU-32 at `c8a46077b7438dab9eefb09689e71cd994c9260d`.
WU-33 remains active.

### Open findings

1. **P2, N-5 and N-6. Reselecting the current value discards draft settings.**
   See `ui/src/NewRunner.tsx:75`, `:391–395`, and `:435–442`.
   With a usable Main runner, check “Route Main to this runner” and select Main again.
   The checkbox clears. Set Offload all and enter a context length of 2048, then select the same CPU backend.
   Offload returns to Fit to memory and the context length clears.
   The shared picker forwards an unchanged value to handlers that reset dependent fields.
   Ignore unchanged values in that picker.
2. **P2, N-6. ArrowDown on Download selects another model.**
   See `ui/src/NewRunner.tsx:397–421`.
   Select model A. Focus Download on a missing model's row and press ArrowDown.
   Focus moves to model B, its radio becomes checked, and the next launch plan names model B.
   Keep the radio navigation from handling arrows on Download.
3. **P3, New runner. Advanced options stops responding during a profile save.**
   See `ui/src/NewRunner.tsx:98–102`, `:387`, and `:501`.
   With a backend selected, hold the Save as default request pending and activate Advanced options.
   The candidate disables the trigger. The WU-32 disclosure remains operable inside its disabled fieldset.
   Keep the disclosure operable while its configuration fields are disabled.
4. **P3, R1. Two controls still bypass available primitives.**
   See `ui/src/Chat.tsx:65–68` and `ui/src/Runners.tsx:126–130`.
   Use Collapsible for the transcript Thinking disclosure and Button for the runner sort controls.
   Preserve the visible text, the accessible names, and the current layout.
5. **P3, CSS design. The two Chat banners duplicate their styling.**
   See `ui/src/Chat.tsx:107` and `:285`.
   Share the utility group through a component. Preserve the section label and status or alert role.

The first three findings reproduced on the independently built embedded React release.
Baseline behavior for those findings was checked in source. The last two findings come from source review.

### Independent observations

| Case | Observation |
| --- | --- |
| Primitives | The eight listed migrations use their shadcn primitives. The raw textarea, table, checkbox, and radio scan found no matches outside `components/ui`. R1 still has the two controls in finding 4. |
| CSS files | `ui/src/theme.css` is the sole CSS file under `ui/src`. It has 446 lines. |
| Kept rules | Comments cover the theme selector, focus, hidden state, aurora, body scale, and landscape scale rules. Finding 5 covers the repeated utilities in Chat. |
| Look | Replayed all six screens in both themes on Chromium 159.0.8154.6 on macOS arm64 at 1920×1080 and 1× scale. Compared the 12 captures to `before-round3` and checked replay drift against `after-candidate`. See the screen observations below. |
| Native look | Captured all six screens inline in Wails development mode with the WebKit inspector detached. The dark theme fit at 1279×820 and 2× scale. The display was 2560×1440 and its usable area was 2479×1410. Chat received a final reply from the managed llama.cpp b12359 Metal runtime and the existing Qwen3.5 0.8B GGUF. |
| Behaviour | All 56 React Playwright cases passed. Changed control selectors follow roles, labels, or text scoped to those controls. The long-option replay passed in each theme. Findings 1–3 record separate behavior regressions. |
| Keyboard | The bundled cases exercised the Sheet, Radio Group, Select, and Collapsible with Tab, arrows, Enter, and Escape. For Main route, arrows and Escape sent zero route POSTs. Enter sent one POST and applied the highlighted runner. The 255-character option wrapped within the option and popup without horizontal scrolling. In native WebKit, an arrow selected the next model radio. Escape closed the Role popup before the Sheet. Escape in the Main route popup returned focus to its trigger. Finding 2 covers arrow handling from Download. |
| Bundle | Uncompressed JavaScript grew from 775,460 to 846,293 bytes. CSS grew from 103,044 to 119,958 bytes. Both review asset hashes match the supplied candidate manifests in each theme. |

Browser capture differences in dark and light:

- Sign in matched pixel for pixel.
- Runners and Overview matched outside the fixture loopback port.
- New runner preserved the panel layout. The close, picker, disclosure, and selection glyphs changed. The checked control is brighter in dark Chromium.
- Chat preserved the transcript, composer, and generation layout. Its runner trigger is slightly narrower. The chevron and checkbox glyphs changed.
- Activity preserved the foreground layout. The background has the Chat control differences. The fixture port and event time differ.
- The palette preserved its foreground layout. The blurred background has the Chat control differences and fixture port.

The browser replay and comparisons are in `/tmp/g0litellama-wu33-review.1tzbAV`.
The before captures and baseline bundle measurements came from the supplied WU-32 evidence.
The review rebuilt and tested both candidate releases from main.
The diff stays within React, its Playwright cases, and documentation.
The secret-pattern scan found no matches in the candidate diff, this receipt, or the retained command summaries.

The Wails run used a disposable app home, runtime folder, and caches.
It used the existing model folder read-only. The Wails shell, Vite, core listener, and runner exited.
Windows Wails and Linux Chromium were outside this review.

### Verification commands

- `scripts/validate.sh` passed, including the desktop module checks and OpenAPI validation.
- `go test ./...` passed.
- `bun run typecheck` passed.
- `bun run web:test` passed 111 tests.
- `bun run web:e2e` passed 76 tests with `G0LITELLAMA_E2E_RELEASE_DIR` set to the review Svelte release.
- `bun run ui:test` passed 105 tests.
- `bun run ui:e2e` passed 56 tests with `G0LITELLAMA_E2E_RELEASE_DIR` set to React and `G0LITELLAMA_E2E_SVELTE_RELEASE_DIR` set to Svelte.
- `scripts/desktop-lifecycle-e2e.sh` passed on macOS. One process owned one loopback listener and exited cleanly on SIGTERM.
- `git diff --check` and `git diff --check c8a4607 0ccd4a54` passed.

## Review round 1 repair

The New runner picker ignores the selected value when a user chooses it again.
The model group handles arrows only from its radio controls.
Advanced options stays operable during a profile save. Its fields stay disabled.
Chat uses Collapsible for Thinking and shares the banner styles through one component.
The runner sort controls use Button and retain their labels and sort state.

The new runner regression failed on `0ccd4a5` at the Main route checkbox reset.
It passed on the repair, covering reselecting Main and Backend, arrows on Download,
and opening Advanced options while the profile save is pending.
The Chat test verifies Tab, Enter and Space on the Thinking disclosure.
`bun run ui:e2e` passed all 57 tests. The 105 React unit tests and typecheck passed.
`scripts/validate.sh`, `go test ./...`, and `git diff --check` passed.

The repair replayed the same 12 browser captures in `after-round1-repair`.
See `pairs-round1-repair` and `comparison-round1-repair.jsonl` in the implementation scratch directory.
The closed Runners view and the sort header match WU-32 apart from the fixture port.
The other views retain the control differences recorded above.
The repaired bundles measure 847,031 bytes of JavaScript and 120,823 bytes of CSS.

Wails development mode captured the preserved Offload all and context value 2048.
The Name button took Tab focus and Enter switched its marker to descending.
The Thinking capture uses a disposable transcript fixture. Space closed the disclosure.
The WebKit viewport remained 1279×820 at 2× scale with the same display and work area.
The native shell, core, and Vite exited.

## Review round 2

**CHANGES_REQUESTED.** Reviewed pushed main commit `410b9a7303bb5009e858e56b0427972626ea29bc`
against WU-32 at `c8a46077b7438dab9eefb09689e71cd994c9260d`.
The five round 1 findings are closed. WU-33 remains active.

### Open finding

6. **P2, C-1 and C-4. Reselecting either current Chat setting writes to the session.**
   See `ui/src/Chat.tsx:279–284` and `ui/src/ChatGeneration.tsx:123–124` at the reviewed commit.
   In Chat, open Runner and choose the option that is already selected.
   In a LiteRT-LM session with Low selected, open Reasoning effort and select Low again.
   Each Chromium replay sent one session PATCH, received HTTP 200, and advanced the revision from 2 to 3.
   Both replays displayed “Chat settings saved” and retained the same selection.
   The WU-32 native selects emitted change events when the selected value changed.
   Compare the incoming value with the displayed value before queuing an edit.
   Test that each reselection sends zero PATCHes and leaves the session revision unchanged.

### Round 1 findings

1. The focused New runner regression failed on the original embedded `0ccd4a5` release.
   At `ui/e2e/runners.spec.ts:799`, Main reselection cleared the checked route box.
   The same case passed on `410b9a7`. Main preserved the checkbox, and CPU reselection preserved Offload all and context length 2048.
   Native WebKit also preserved both values when reselecting Metal.
2. ArrowDown on Download kept focus on Download and preserved the selected model and launch plan.
   Native WebKit still moved selection when the arrow started on a model radio.
3. Enter opened Advanced options with Save as default pending. The context field stayed disabled.
4. Thinking uses Collapsible, and the runner sort headers use Button.
   Playwright verified Tab, Enter, and Space on Thinking.
   Native WebKit focused Name with Option+Tab and Enter changed the marker to descending.
   The native fixture showed Thinking above the assistant message. Space closed it.
5. Both Chat banners use one styled component. Source review confirmed the section label and status or alert roles.

### Independent observations

| Case | Observation |
| --- | --- |
| Primitives | All eight listed migrations use shadcn primitives. Runner sort and the transcript disclosure also use them. The raw textarea, table, checkbox, and radio scan found no matches outside `components/ui`. |
| CSS files | `ui/src/theme.css` is the sole CSS file under `ui/src`. It has 446 lines. |
| Kept rules | The reason comments still cover the theme selector, focus, hidden state, aurora, body scale, and landscape scale rules. |
| Look | Replayed the six browser screens in dark and light on Chromium 159.0.8154.6 on macOS arm64 at 1920×1080 and 1×. Sign in matched WU-32 exactly. Runners and Overview differed only at the loopback port. New runner retained the close, picker, disclosure, and selection glyph differences. Chat retained the narrower picker and the new picker and checkbox glyphs. Activity and the palette retained their foreground layout and showed the Chat differences behind them. The fixture port and event time varied. The replay matched the supplied repair captures outside the dynamic port and time regions. |
| Native look | Captured all six screens inline in dark Wails development mode on macOS. WebKit measured 1279×820 at 2×, with a 2560×1440 display and 2479×1410 work area. A disposable managed llama.cpp b12359 Metal runner returned a final reply using the existing Qwen3.5 0.8B GGUF. The Thinking capture used a disposable transcript fixture. |
| Behaviour | Both embedded releases built. All 76 Svelte and 57 React Playwright cases passed. Changed tests use roles or labels. The two additional Chat reselection checks reproduced finding 6. |
| Keyboard | Tab, arrows, Enter, and Escape passed in the Sheet, Radio Group, Select, and Collapsible cases. The Main route picker sent zero route POSTs on arrows or Escape and one on Enter. The 255-character option wrapped inside the popup without horizontal scrolling in each theme. Native Escape closed Role before closing the Sheet. |
| Bundle | Uncompressed JavaScript grew from 775,460 to 847,031 bytes. CSS grew from 103,044 to 120,823 bytes. Both review asset hashes matched the supplied repair manifests. |

The browser comparisons and replay captures are in `/tmp/g0litellama-wu33-review2.OM3P5S`.
The baseline screenshots and bundle sizes came from the supplied WU-32 captures.
The implementation diff stays within React, its Playwright cases, and documentation.
The secret-pattern scan found no matches in the reviewed diff, receipt, or retained command summaries.
The review used the existing checkout. Concurrent Chat edits appeared during native verification.
The final Chat, Activity, and palette captures used the two committed module blobs through disposable Vite.
Their served source maps matched `410b9a7`. The native shell, both Vite processes, core listener, and runner exited.
Windows Wails and Linux Chromium were outside this review.

### Verification commands

- `scripts/validate.sh`, `go test ./...`, and `bun run typecheck` passed.
- `bun run web:test` passed 111 tests. `bun run web:e2e` passed 76 tests against the review Svelte release.
- `bun run ui:test` passed 105 tests. `bun run ui:e2e` passed 57 tests against the review React release.
- `scripts/desktop-lifecycle-e2e.sh` passed on macOS. One process owned one loopback listener and exited cleanly on SIGTERM.
- `git diff --check` and `git diff --check c8a4607 410b9a7` passed.

## Review round 2 repair

Chat Runner and Reasoning effort ignore a reselection of their displayed value.
The handlers preserve the current inline error and skip the session edit.
The new keyboard test failed on `410b9a7` when Runner advanced the revision from 2 to 3.
On the repair, both pickers sent zero PATCH requests and kept the stored revision.
A source check found no other Select handler that writes on reselection.

All 58 React Playwright cases and 105 React unit tests passed.
Typecheck, `scripts/validate.sh`, `go test ./...`, and `git diff --check` passed.
The two browser runs captured all six states in both themes at the same viewport.
See `after-round2-repair`, `pairs-round2-repair`, and `comparison-round2-repair.jsonl`.
The captures showed no new visible difference from the first repair.
The final bundles measure 847,065 bytes of JavaScript and 120,823 bytes of CSS.

## Review round 3

**ACCEPTED.** Reviewed pushed main commit `24d8fbcec3801529a0c20c53b543b213024421ee`
against WU-32 at `c8a46077b7438dab9eefb09689e71cd994c9260d`.
All six findings are closed.

The focused regression at `ui/e2e/chat.spec.ts:880` failed on the independently built `410b9a7` release.
Reselecting Runner advanced the revision from 2 to 3 at line 902.
The same test passed on the final release.

An independent Chromium replay exercised both Chat pickers by click and Enter.
On `410b9a7`, each reselection sent one PATCH and advanced the revision.
On `24d8fbc`, both reselection methods sent zero PATCHes, kept the revision at 2, and produced no save toast.
Changing Runner or changing Reasoning effort from Low to Medium sent one PATCH per change.
Both returned HTTP 200, persisted the new value, and advanced the revision from 2 to 3.
The handlers compare incoming values against their displayed values.
See `ui/src/Chat.tsx:280–285` and `ui/src/ChatGeneration.tsx:123–126`.
Native WebKit also kept the session revision at 5 after reselecting the live Runner.

The New runner regression still preserves Main routing, offload, and context overrides.
Arrows on Download preserve focus, the selected model, and the launch plan.
Advanced options opens while the pending profile save keeps its fields disabled.
The runner sort headers and transcript Thinking disclosure still use their primitives.
Both Chat banners share a component and preserve their roles.
The production changes since round 2 are the two Chat guards.

### Independent observations

| Case | Observation |
| --- | --- |
| Primitives | All eight listed migrations use shadcn primitives. The raw textarea, table, checkbox, and radio scan found no matches outside `components/ui`. |
| CSS files | `ui/src/theme.css` is the sole CSS file under `ui/src`. It has 446 lines. |
| Kept rules | Comments cover the theme selector, focus, hidden state, aurora, body scale, and landscape scale rules. |
| Look | Replayed all six screens on embedded Chromium 159.0.8154.6 on macOS arm64 in dark and light at 1920×1080 and 1× scale. Sign in matched WU-32 exactly. Runners and Overview differed at the fixture port. New runner retained the close, picker, disclosure, and selection glyph differences. Chat retained the narrower picker and updated picker and checkbox glyphs. Activity and palette retained their foreground layout and showed the Chat differences behind them. The fixture port and event time varied. The latest repair showed no new visible differences. |
| Native look | Captured all six screens inline in dark Wails development mode. WebKit measured 1279×820 at 2×, with a 2560×1440 display and a 2479×1410 work area. The live reply used the managed llama.cpp b12359 Metal runtime and the existing Qwen3.5 0.8B GGUF. The Thinking disclosure opened over a disposable fixture and closed with Space. |
| Behaviour | Both embedded releases built. The Svelte suite passed all 76 cases in the isolated rerun. React passed all 58 cases. Changed control selectors use roles or labels. The focused Chat replays verified reselection and changed-value saves. |
| Keyboard | Sheet, Radio Group, Select, and Collapsible cases passed. Main route arrows and Escape sent zero route POSTs. Enter applied the highlighted runner and sent one POST. The 255-character option wrapped inside the popup in both themes without horizontal scrolling. Native arrows moved the model selection, and Escape closed Role before the Sheet. |
| Bundle | Uncompressed JavaScript grew from 775,460 to 847,065 bytes. CSS grew from 103,044 to 120,823 bytes. Both final hashes matched the supplied repair manifests. |

The browser pairs, comparison reports, and focused replay summaries are in `/tmp/g0litellama-wu33-review3.OOo1z0`.
The comparison used the supplied WU-32 baseline and independently built final release.
The implementation diff stays within React, its Playwright cases, and documentation.
The retained diff and command summaries passed a secret-pattern scan.
The native run used a disposable application home and runtime, with read-only access to the existing model folder.
The shell, Vite, core listener, and runner exited. Windows Wails and Linux Chromium were outside this round.

### Verification commands

- `scripts/validate.sh`, `go test ./...`, and `bun run typecheck` passed.
- `bun run web:test` passed 111 tests. `bun run ui:test` passed 105 tests.
- `bun run web:e2e` passed all 76 tests in an isolated full rerun on the same Svelte build.
- `bun run ui:e2e` passed all 58 tests. The run used the independently built React and Svelte releases.
- `scripts/desktop-lifecycle-e2e.sh` passed on macOS with one process and one loopback listener. SIGTERM left neither running.
- `git diff --check` and `git diff --check c8a4607 24d8fbc` passed.

The initial Svelte run passed 75 of 76 tests.
`web/e2e/headless-core.spec.ts:75` timed out while the connected page was still checking setup.
The retained artifact identifies the failed assertion. It has no request timings.
The case passed three focused repeats and the full isolated rerun.
The Svelte UI, fixture, and core were identical to WU-32.

## Commit and push authority

I authorized this on November 19 for every unit of the rebuild plan:

- Commit whenever the unit needs it.
- Push when the unit is complete.

## Grill Gate

I chose shadcn/ui and Tailwind for the rebuild on November 19, because the Svelte UI used little of either.
Claude owns the UI plan and wrote this spec after the review of WU-24 to WU-27.
The list of primitives and the single CSS file are Claude's choices as the owner of the plan. Treat them as decided.
