---
id: runner-targeted-chat-parity
title: Desktop phase 5 - Concrete runner inference and Chat parity
status: archived
agent: codex
verification:
  - go test ./internal/control ./internal/proxy ./internal/server ./internal/store/... ./internal/tui/... -count=1
  - go test -race ./internal/control ./internal/proxy ./internal/server ./internal/store/...
  - go test ./...
  - python3 scripts/check-openapi.py
  - python3 scripts/check-architecture.py
  - bun run web:check
  - bun run web:test
  - bun run web:e2e
  - bun run e2e:tui
  - scripts/validate.sh
  - git diff --check
---

# Desktop Phase 5 - Concrete Runner Inference And Chat Parity

## Review Source

The public `/v1/*` proxy routes by global role, while TUI Chat can address a
selected runner directly. A browser must not receive arbitrary upstream URLs,
must not change global routing to select a conversation target, and must share
persisted history with the retained TUI rather than creating a second chat
universe.

## Grill Gate

- Decision: phase 4 must be accepted first.
- Decision: Go exposes typed concrete-runner chat, embeddings, and rerank
  operations; there is no generic runner URL/path tunnel.
- Decision: a session's selected runner does not mutate the global role route.
- Decision: existing TUI and API histories converge into one canonical
  persisted chat session model with idempotent migration and no data loss.
- Decision: streaming generation remains renderer-owned because the phase 3
  hidden-window lifecycle test proves it survives hide/show. Add no durable
  server generation task without contrary evidence.
- Decision: REST/actions persist sessions/settings/messages, streaming fetch
  carries tokens, SSE invalidates session projections, and AbortController
  cancels the active request.
- Decision: preserve thinking controls and current llama.cpp template behavior.

## Goal

Deliver complete multi-session Chat parity with safe selected-runner inference,
streaming, cancellation, shared history, and recovery across browser, Tauri,
and the existing TUI.

## Dependencies

- `desktop-command-center-runners`

## Scope

Relevant files:

- a narrow concrete-runner inference boundary in `internal/control`/proxy code
- `internal/server/` typed runner-targeted routes
- canonical chat state/actions/migration under `internal/store/`
- existing TUI chat adapters/tests
- `web/src/features/chat/`
- shared streaming/error/reconnect utilities
- `API.md`, OpenAPI, README migration notes

## Requirements

### Concrete Runner Inference

- WHEN a request names a runner ID, THE SYSTEM SHALL resolve it from the
  registry and reject missing, stopped, incompatible, or unready runners before
  dialing upstream.
- WHEN chat streams, THE SYSTEM SHALL preserve OpenAI-compatible chunk shape,
  backpressure, timeout/body limits, observation redaction, and cancellation.
- WHEN embeddings/rerank are requested, THE SYSTEM SHALL validate role and
  preserve existing retrieval prefixes/main-model rerank adapter behavior.
- Renderer input SHALL NOT override executable, upstream URL, host, port, or
  arbitrary request path; global role routes remain unchanged.

### Canonical Chat State

- WHEN legacy local/API chat state is found, THE SYSTEM SHALL migrate it
  idempotently into one versioned session schema without deleting source data
  until the new transaction commits.
- A session SHALL persist ID, label, ordered messages, system prompt,
  generation settings, target role, selected runner ID where valid, and a
  revision suitable for stale-write detection.
- Concurrent/stale edits SHALL fail or merge by explicit field semantics; a
  whole-session last-write MUST NOT silently erase newer messages.
- Finalized user/assistant/error state SHALL persist through existing actions.
  Interrupted partial assistant output is retained or discarded by one
  documented, tested rule and never masquerades as a complete answer.

### Chat Workspace

- THE UI SHALL cover session create/select/rename/close, transcript scroll,
  sticky multiline composer, send/abort, system prompt, target role/runner,
  temperature, top-p, max tokens, stream, thinking enable, and reasoning pane.
- WHEN the chosen runner is missing/stopped/incompatible, THE UI SHALL preserve
  the draft/history and offer direct recovery without silently switching
  runners or global routes.
- WHEN streaming, THE UI SHALL throttle paint/persistence work, keep input and
  navigation responsive, expose Abort, and save one canonical final state.
- WHEN session events replay after reconnect or another client edits history,
  THE UI SHALL converge without duplicate messages or losing the local draft.

## Acceptance Criteria

- Typed runner-targeted chat/embeddings/rerank contracts exist; tests cover
  every compatible role, mismatch, missing/stopped/external runner, redirect,
  timeout, oversized/malformed response, disconnect, and stream cancellation.
- No catch-all runner proxy exists, no upstream endpoint reaches the renderer,
  and selected-runner calls leave all global routes unchanged.
- Migration fixtures cover TUI-only, API-only, overlapping, empty, corrupt,
  interrupted, and already-migrated state with no lost session/message.
- TUI and desktop/API operations read/write the same canonical projection and
  remain functional when used alternately.
- Browser E2E covers all settings, keyboard/pointer operation, multiline paste,
  session rename/close confirmation, thinking display, abort, runner failure,
  reconnect, stale update, and a stream continuing through Tauri hide/show.
- Streaming performance tests bound render/persist frequency and transcript
  memory without adding a terminal/editor framework.
- API/OpenAPI and README document runner targeting, session revision/conflict,
  migration, partial-message, stream, and error semantics.
- Fresh wide/narrow Chat screenshots show session navigation, transcript,
  composer, settings inspector, and reasoning pane; they are not committed.

## Out Of Scope

- Cloud synchronization, accounts, shared/multi-user chats, branching threads,
  prompt libraries, RAG orchestration, or durable generation after app exit.
- Arbitrary runner proxy paths or browser-to-runner direct requests.
- Replacing the OpenAI-compatible global proxy.
