---
id: desktop-command-center-runners
title: Desktop phase 4 - Command Center and Runners workspaces
status: archived
agent: codex
verification:
  - bun install --frozen-lockfile
  - bun run web:check
  - bun run web:test
  - bun run web:e2e
  - go test ./internal/control ./internal/server ./internal/store/... -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 4 - Command Center And Runners Workspaces

## Review Source

The accepted mockups establish a command-center shell with independent Main,
Embedding, and Reranking routes, a contextual inspector, and global activity
drawer. The current Dashboard and Runners TUI behavior must be preserved, but
the terminal panel layout and dynamic runner-tab history are not GUI
requirements.

## Grill Gate

- Decision: phases 1-3 must be accepted first.
- Decision: `Command Center` replaces the Dashboard label and `Runners` remains
  one stable master-detail workspace.
- Decision: Main, Embedding, and Reranking are independent role routes. Never
  draw sequential arrows that imply one role feeds another.
- Decision: show only measured backend data. Do not invent throughput, memory,
  latency, health, or task values to match a mockup.
- Decision: hardware inventory is not live utilization telemetry. CPU/RAM/GPU
  percentages, temperature, tokens/second, uptime, and sparklines stay absent
  unless an existing or independently justified measured projection supplies
  them.
- Decision: reuse existing REST, SSE, task, action, and WebSocket contracts;
  add only a narrowly verified missing read field.
- Decision: lifecycle and route mutations use the existing application
  operations/task path, never direct supervisor or Tauri IPC.
- Decision: logs remain bounded and selectable; no terminal-emulator dependency.

## Goal

Deliver the daily operational overview and runner fleet management experience
using the shared shell, live event model, and existing Go ownership boundaries.

## Dependencies

- `tauri-desktop-shell-lifecycle`

## Scope

Relevant files:

- `web/src/features/command-center/`
- `web/src/features/runners/`
- shared shell inspector, activity/log drawer, command palette, API cache/state
- browser fixtures, tests, and screenshots
- `internal/control/` and `internal/server/` only for proven missing projections
- `API.md` and OpenAPI only if a public field/route changes

## Requirements

### Command Center

- WHEN the workspace loads, THE UI SHALL show service/persistence health,
  independent Main/Embedding/Reranking route slots, runtime/backend readiness,
  hardware summary, required model readiness, active tasks, and recent events.
- WHEN a role is routed, THE UI SHALL show runner ID, runtime, model, state, and
  endpoint evidence available from the API. Unrouted/unready states include a
  direct recovery action to Launch, Runners, Resources, or System.
- WHEN an overall health statement is shown, THE UI SHALL derive it from the
  displayed service, persistence, configured route, model, backend, and task
  states using documented precedence and list contributing degraded/failed
  checks. It SHALL never show a green operational claim beside a known required
  failure or unknown.
- WHEN recovery or maintenance is useful, THE UI MAY show at most three
  deterministic `Next actions` derived from already-displayed route,
  readiness, resource, and task state. Each action SHALL explain `Why?`, deep
  link to its canonical workspace/context, and reuse the same authorized
  command; no recommender service, scoring model, or persisted suggestion state
  is added.
- WHEN SSE delivers or replays a revision, THE UI SHALL invalidate only
  affected resources and converge after reconnect without duplicate activity.
- WHEN a task is active, THE global drawer SHALL expose progress, cancellation
  where allowed, terminal state, and an accessible status announcement.
- The drawer SHALL distinguish replayable durable `Activity` events from
  volatile bounded raw `Logs`; it SHALL not merge their ordering or imply raw
  logs are persisted. Event selection SHALL expose structured details and MAY
  scope the adjacent log view to the same source.
- WHEN logs stream, THE drawer SHALL support source/level/text filtering,
  pause/follow, clear-view, selected runner scope, reconnect status, and a
  bounded in-memory buffer.

### Runners

- THE workspace SHALL provide a sortable/filterable list with available
  `State`, `Role`, `Runner ID`, `Model`, `Runtime`, `Backend`, `Route`, `Port`,
  managed/external ownership, health, and active task evidence.
- WHEN a row is selected, THE inspector SHALL group real data under available
  `Overview`, `Configuration`, `Capabilities`, and `Logs` tabs without empty
  placeholder tabs. It SHALL expose configuration, signals, command preview,
  scoped logs, and available Start, Stop, Restart, Route, Edit, and Close
  controls without navigating to a top-level runner tab.
- WHEN the selected runner owns or is affected by an active task, THE inspector
  SHALL show its real progress, elapsed/terminal state where available, and the
  existing cancellation control when cancellation is allowed.
- WHEN an operation begins, THE initiating control SHALL disable duplicate
  submission, show task/progress/cancel state, and reconcile from SSE/REST
  after success, failure, cancellation, reconnect, or stale selection.
- WHEN editable fields are saved, THE UI SHALL validate inline, preserve
  unknown server fields, distinguish managed/external restrictions, and show
  server recovery guidance near the field/action.
- WHEN Close or another destructive action is requested, THE UI SHALL require
  an explicit confirmation naming the runner and explain route/process effects.
- Command-palette entity search SHALL use already-loaded runner, model, and task
  identifiers/labels. Selecting a result SHALL open the canonical workspace and
  context; runner actions SHALL select the same runner and invoke the same
  frontend command/application endpoint as visible controls.

## Acceptance Criteria

- Command Center uses independent role lanes/hub topology with no misleading
  Main-to-Embedding-to-Reranking arrows and no fabricated metrics.
- Role cards, topology, filters, and inspector use the shared semantic role
  accents plus text/icon labels; health and task state use separate semantic
  state tokens.
- Empty, starting, ready, degraded, failed, unauthorized, disconnected, and
  stale-event states have deterministic fixtures and recovery actions.
- Runners list/filter/sort/selection is keyboard and pointer operable; inspector
  focus and scroll state survive selection and narrow-layout drawer changes.
- Browser E2E covers start, stop, restart, route, edit, close confirmation,
  cancellation, external runner restrictions, runner disappearance, log
  reconnect, and SSE replay without duplicated rows/events.
- Long-log testing proves bounded memory and smooth scrolling; add lightweight
  list virtualization only when the measured fixture needs it.
- Global `Cmd/Ctrl+K` covers workspace navigation, loaded entity lookup, Launch,
  selected-runner actions, required-model download, backend probes, and new
  chat only where the corresponding operation is currently available.
- No runner/domain mutation uses Tauri IPC, a raw WebSocket command, or a
  duplicated frontend state machine.
- Fresh wide/narrow screenshots of Command Center and Runners, including the
  inspector and expanded log drawer, are captured for review and not committed.

## Out Of Scope

- Chat, Launch, Benchmark, Resources, and System parity.
- New telemetry collection solely to fill the visual design.
- Historical analytics, alert rules, or remote fleet management.
- Restoring dynamic top-level runner tabs.
