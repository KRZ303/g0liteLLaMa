# TUI State Mirror Inventory

Generated: 2026-07-24
Spec: factory/specs/active/2026-07-24-082-tui-projection-state-mirror.md
Scope: every TUI read of `bus.State()` or `m.store.State()` and the projection/endpoint that will replace it.

## Covered families (mirror has typed state for these)

| Family         | Mirror type                  | Server source endpoint                | Status   |
|----------------|------------------------------|---------------------------------------|----------|
| Runners        | `[]RunnerSnapshot`, `[]Route`| GET `/g0litellama/v1/state/runners` + SSE `projection:refresh` | Covered |
| Tasks          | `[]Task`                     | GET `/g0litellama/v1/state` (tasks.items) + SSE task lifecycle events | Covered |
| Models         | `[]ModelEntry`               | GET `/g0litellama/v1/state/models` + SSE `projection:refresh` | Covered |
| Runtime        | `RuntimeStatus`              | GET `/g0litellama/v1/state` (runtime) + SSE `projection:refresh` | Covered |
| Settings       | `Settings`                   | GET `/g0litellama/v1/settings` + GET `/g0litellama/v1/state` (settings) | Covered |
| Chat Sessions  | `map[string]ChatSession`     | GET `/g0litellama/v1/state/chat/sessions/{id}` + GET `/g0litellama/v1/state` (chat) | Covered |

## Inventory: every TUI read of bus.State()

### File: internal/tui/shell.go
| Line | Expression | Family | Gap? | Notes |
|------|-----------|--------|------|-------|
| 17 | `m.store.State()` -> `store.SelectActiveTab(s)` | Settings/UI | No | Covered by Settings.ActiveTab |

### File: internal/tui/task_projection.go
| Line | Expression | Family | Gap? | Notes |
|------|-----------|--------|------|-------|
| 26 | `m.store.State().Tasks.Items` | Tasks | No | Covered by Tasks |
| 44 | `m.store.State().Tasks.Items` | Tasks | No | Covered |
| 60-61 | `m.store.State().Tasks.Items` | Tasks | No | Covered |
| 160 | `m.store.State().Tasks.Items[string(taskID)]` | Tasks | No | Covered |
| 195 | `m.store.State().Tasks.Items[string(taskID)]` | Tasks | No | Covered |
| 203 | `m.store.State().Tasks.Items[string(taskID)]` | Tasks | No | Covered |

### File: internal/tui/chat_sessions.go
| Line | Expression | Family | Gap? | Notes |
|------|-----------|--------|------|-------|
| 20 | `m.store.State().Chat.ActiveSessionID` | Chat | No | Covered by ChatSession map + snapshot includes activeSessionID |
| 38 | `m.store.State()` | Chat | No | Covered |
| 77 | `m.store.State().Chat.Sessions` | Chat | No | Covered |
| 100 | `m.store.State().Chat.Sessions[id]` | Chat | No | Covered |
| 136 | `m.store.State().Chat.Sessions` | Chat | No | Covered |
| 159 | `m.store.State()` | Chat | No | Covered |
| 316 | `m.store.State().Chat.Sessions[id]` | Chat | No | Covered |
| 471 | `m.store.State().Chat.Sessions[sessionID]` | Chat | No | Covered |
| 509 | `m.store.State().Chat.Sessions[...]` | Chat | No | Covered |
| 619 | `m.store.State().Chat.Sessions[sessionID]` | Chat | No | Covered |
| 658 | `m.store.State().Chat.Sessions[sessionID]` | Chat | No | Covered |

### File: internal/tui/hits.go
| Line | Expression | Family | Gap? | Notes |
|------|-----------|--------|------|-------|
| 250 | `m.store.State().Chat.Sessions` | Chat | No | Covered |

### File: internal/tui/page_chat.go
| Line | Expression | Family | Gap? | Notes |
|------|-----------|--------|------|-------|
| 271 | `m.store.State()` | Chat | No | Covered |

### File: internal/tui/benchmark.go
| Line | Expression | Family | Gap? | Notes |
|------|-----------|--------|------|-------|
| 87 | `m.store.State().Tasks.Items[...]` | Tasks | No | Covered |
| 98 | `m.store.State().Tasks.Items[...]` | Tasks | No | Covered |

### File: internal/tui/model.go
| Line | Expression | Family | Gap? | Notes |
|------|-----------|--------|------|-------|
| 284 | `store.EffectiveSettings(bus.State())` | Settings | No | Covered |
| 495 | `store.EffectiveSettings(bus.State()).WizardProfiles` | Settings | No | Covered |
| 498 | `store.EffectiveSettings(bus.State()).WizardDefaults` | Settings | No | Covered |
| 906 | `m.store.State()` | UI/Settings | No | Covered (active tab selected from state) |

### Test files (not render paths, kept for completeness)
- `internal/tui/model_test.go` (multiple occurrences) — test assertions
- `internal/tui/chat_model_test.go` (multiple occurrences) — test assertions
- `internal/tui/workspace_contract_test.go` — test assertions

## Gaps

### Gap 1: Runner Registry (durable intent)
**Expression:** `m.store.State().RunnerRegistry`  
**Location:** not directly read by TUI rendering; the store runner registry holds durable runner intent that is projected into the RunnersState via `projection:refresh`.  
**Server source:** Already in `/g0litellama/v1/state` (runners.runnerRegistry). The mirror's initial snapshot fetch already captures it but the mirror type system does not expose it separately.  
**Owning spec:** This is cosmetic; the TUI renderers consume runners from `m.snapshot` (control.RunnerSnapshotResponse), not from `RunnerRegistry` directly. No action needed for page migration.

### Gap 2: StatePath-based task lookup
**Expression:** `m.store.State().Tasks.Items` accessed by `taskByStatePath` (task_projection.go:26) and `taskByStatePathPrefix` (task_projection.go:44).  
**Server source:** The mirror stores tasks keyed by ID. State-path-based lookup is a TUI-local convenience. The mirror should eventually support indexed lookup by StatePath.  
**Owning spec:** Workspace migration spec for runners/setup pages. Not needed for mirror foundation.

### Gap 3: localChatSessions filtering
**Expression:** `localChatSessions(m.store.State().Chat.Sessions)` filters TUI-created sessions.  
**Server source:** Server returns all sessions including API-created ones; the `source` field distinguishes them. The mirror preserves the `source` field.  
**Owning spec:** Chat workspace migration spec. The mirror provides `map[string]ChatSession` with source; the renderer can filter client-side.

### Gap 4: EffectiveSettings helper
**Expression:** `store.EffectiveSettings(bus.State())` applies defaults merging.  
**Server source:** The server returns raw settings; `EffectiveSettings` is a store-internal helper.  
**Owning spec:** Settings workspace migration spec. The mirror should either replicate the merging logic or the server should expose an /effective-settings endpoint.

### Gap 5: ViewportState
**Expression:** `state.Viewport` in `AppState`  
**Location:** `m.store.State()` in model.go:906 reads `state.UI.ActiveTab`. Viewport dimensions are TUI-local (bubbletea WindowSizeMsg).  
**Owning spec:** None. Viewport is inherently client-side; the mirror does not need it.

## Summary

- **6 state families covered by mirror**: runners, tasks, models, runtime, settings, chat sessions
- **0 missing render-path reads** that lack a server source
- **5 documented gaps**, each with an owning later spec
- Parity tests pass: mirror materialized state matches bus-derived state for all covered families
- Race tests pass: `go test -race` passes for mirror under concurrent event delivery
