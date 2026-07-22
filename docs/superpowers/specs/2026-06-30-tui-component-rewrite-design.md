# TUI Component Rewrite Design

## Goal

Rewrite the TUI around real reusable components so every visible control owns
its layout, rendering, update handling, and mouse hit targets. The rewrite must
remove the current pattern where controls render as strings and clicks are
recovered later by searching rendered text.

The result should keep Bubble Tea, Lip Gloss, the current store/command bus,
and the current user workflows. This is a component rewrite, not a new TUI
runtime.

## Current Problems

- `internal/tui/model.go` owns shell state, page state, overlays, rendering,
  hit testing, command dispatch, and chat streaming in one large model.
- Buttons are rendered by helpers, but most mouse behavior still depends on
  `buttonHitRegistry()` scanning `Model.View().Content`.
- Popovers, dropdowns, modals, chat controls, wizard selectors, runner tabs,
  and footer actions each use different implicit hitbox rules.
- Chat layout can regress because transcript height is computed after several
  independently rendered string sections, then clipped by the shell.
- Existing primitives exist but are not the governing model:
  `Component`, `HitRegistry`, `Popover`, `ScrollBox`, and `TextAreaField`.

## Component Contract

Use one small contract for pages and reusable controls:

```go
type Component interface {
    Layout(shapes.Rect)
    View() string
    Update(tea.Msg) (UIAction, tea.Cmd)
    Hits() []HitTarget
}

type HitTarget struct {
    Rect    shapes.Rect
    Action  string
    Payload string
}

type UIAction struct {
    Type    string
    Payload string
}
```

`Layout` computes rectangles before rendering. `View` renders only from the
latest layout and component state. `Hits` returns explicit rectangles. No new
component may locate clicks by searching rendered text.

Durable state remains in the existing store and root `Model` until a later
state-store slice moves it. Components may keep display-local state such as
focus, pressed button, cached bounds, scroll offsets already local to the page,
and transient popover geometry.

## Reusable Components

- `Button`: shared visual and hitbox model for enabled, disabled, selected,
  pressed, and focused states.
- `ButtonGroup`: horizontal, wrapped, segmented, and footer button rows.
- `Panel`: titled bounded box with clipped or wrapped content.
- `Tabs`: shell apps, runner tabs, and chat session tabs.
- `SelectList`: setup backend rows, wizard model choices, route runner choices.
- `ScrollBox`: transcript, thinking stream, and runner logs.
- `TextInput` / `TextAreaField`: chat composer, system prompt, wizard command
  editor, option value editor.
- `Popover`: dropdowns, context menus, and modal overlays with close and outside
  click behavior.

## Page Model

Root `Model` becomes the shell orchestrator:

```text
Model
  Shell
    Header
    Active Page
    Overlay Stack
    Bottom Action Bar
  Controllers and store
```

Pages become parent models:

- `DashboardPage`: status panel and route selector popover.
- `SetupPage`: backend select list and toggle behavior.
- `RunnersPage`: role defaults, runner tab buttons, selected runner log box.
- `RunnerPage`: runner summary, control buttons, settings editor, terminal log.
- `WizardPage`: selectors, backend buttons, model list, CLI option table,
  command preview, option modal, command editor, context menu.
- `ChatPage`: session tabs, status row, settings toolbar, transcript scrollbox,
  thinking scrollbox, composer, chat popovers.
- `ZombiePromptOverlay`: cleanup confirmation overlay.

The root model may still dispatch commands to existing controller methods. The
page component returns actions like `chat-send`, `wizard-start`, or
`runner-restart`; the root maps them to existing methods during migration.

## Touch Point Map

| Current surface | Current render/input | Target owner |
| --- | --- | --- |
| Root view and shell | `View`, `viewContent`, `managedScreenView`, `footerView` | `Shell` |
| Bottom actions | `bottomActionBarView`, `bottomActionSegments` | `ButtonGroup` in `Shell` |
| Global menu and palette | `globalMenuView`, `handleGlobalMenuClick` | `Popover` + `ButtonGroup` |
| Dashboard | `dashboardView`, route dropdown helpers | `DashboardPage` |
| Setup | `setupView`, `setupBackendLines` | `SetupPage` + `SelectList` |
| Runners overview | `runnersOverviewView`, `runnerOverviewTabsView`, `runnerLogBoxView` | `RunnersPage` |
| Dynamic runner tab | `runnerView`, `runnerRouteControlLines`, `runnerEditorSpec` | `RunnerPage` |
| Launch Wizard | `wizardView`, `wizardSelectorLines`, `wizardCLIOptionLines` | `WizardPage` |
| Wizard dropdowns | `wizardDropdownPopover`, `wizardDropdownOptions` | `Popover` owned by `WizardPage` |
| Wizard option modal | `optionModal`, `buildOptionModalBody` | `Popover` + `TextAreaField` |
| Wizard command editor | `wizardCommandEditSpec` | `Popover` or bounded editor panel |
| Chat | `chatComponentLayout`, `chatSettingsLines`, `chatInputBoxView` | `ChatPage` |
| Chat transcript | `chatMessagesBoxView`, `chatScrollBox` | `ScrollBox` inside `ChatPage` |
| Chat thinking | `chatThinkingBoxView` | `ScrollBox` inside `ChatPage` |
| Chat popups | `chatPopupView`, `chatPopupLines` | `Popover` owned by `ChatPage` |
| Zombie prompt | `zombiePromptView` | `ZombiePromptOverlay` |
| Orphan models/logs/settings | `modelsView`, `logsView`, `settingsView` not routed by tabs | delete unless explicitly restored |

## Migration Plan

1. Build component primitives and shell registry without changing workflows.
2. Migrate shell buttons, bottom action bar, global menu, and overlay stack.
3. Migrate Chat into `ChatPage`; reserve composer first, transcript second.
4. Migrate Wizard into `WizardPage`; replace selector and option hitboxes.
5. Migrate Dashboard, Setup, Runners, and Runner pages.
6. Delete stale renderers and ban text-search hitboxes in production controls.

Each slice must keep the TUI runnable and verified before the next slice starts.

## Grill Gates

- If Models, Logs, or Settings should return as routed pages, say so before the
  cleanup slice. Default: delete unreachable renderers after tests prove they
  are not routed.
- If components should own durable state immediately, say so before
  implementation. Default: components own layout/focus/transient UI state only;
  store remains durable source.
- If the old footer action labels are sacred, say so before shell migration.
  Default: preserve actions, allow labels to shorten when width is tight.

## Verification

Every visible migration slice must run:

```bash
go test ./...
bun run e2e:tui
test ! -e internal/tui/zz_screenshot_test.go
git diff --check
```

Every visible migration slice must also capture and show fresh rendered terminal
screenshots using `skills/tui-model-screenshot/SKILL.md` or equivalent runtime
evidence.
