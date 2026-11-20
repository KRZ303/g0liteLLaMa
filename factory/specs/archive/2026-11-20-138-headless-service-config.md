---
id: headless-service-config
title: Configure runners, startup, routing, and trusted LAN access from one file
status: archived
dispatch: ready
agent: codex
work-unit: WU-36
verification:
  - go test ./...
  - go vet ./...
  - python3 scripts/check-openapi.py
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - scripts/validate.sh
  - git diff --check
---
# Headless service configuration

## Outcome

Start a working embeddings endpoint with one systemd command:

```ini
ExecStart=/usr/local/bin/g0litellama -config /etc/g0litellama/config.json
```

An operator can reproduce the service from its configuration, credentials, and installed artifacts with a fresh application database.
Serve the web UI and inference API directly on the configured LAN listener.
Use Ubuntu 26.04 LTS amd64 as the target for the homelab example.

## Configuration contract

- Specify the listener address and port, allowed clients, and clients eligible for passwordless operator access.
- Identify each runner by a stable ID. Set its role, model, runtime, backend, device, launch parameters, and child environment together.
- Support catalog artifacts and exact local model and executable paths. Preserve argument boundaries and values through launch and restart.
- Support the existing managed LiteRT settings. Allow a pinned llama.cpp build with parameters outside the launch wizard's option catalog.
- Set autostart and restart policy independently for every runner. Preserve definitions for stopped runners.
- Select each role route by runner ID. Starting another embedding runner for a test must preserve the selected endpoint.
- Document how to supply credentials through the existing headless account tooling. Keep credentials out of sample files, process arguments, and logs.
- Preserve the existing startup behavior when the operator omits `-config`.
- On a fresh database, start only declared autostart runners. Suppress the implicit compatibility runner when no main runner is declared.
- Validate duplicate IDs, unknown roles, nonexistent route targets, conflicting fixed ports, and malformed access rules before opening the listener.
- Require an explicit LAN access policy for passwordless operation. A trusted operator address must also be an allowed client.
- Return an actionable diagnostic for each invalid field without disclosing credentials.

### Ownership and editing

| State | Source and persistence |
|---|---|
| File-sourced runner | Read its definition from the file at startup. Mark it **File-sourced** in the UI, including when stopped or unavailable. |
| Ordinary runner | Keep its existing persistence and editing behavior. File mode also supports runners created later through the UI or API. |
| Other settings | Seed from the file when initializing a setting. Preserve existing values, explicit empty lists, and subsequent saved changes across restarts. |
| Role selection | Seed the initial selection. An explicit later route change follows ordinary persistence. Starting a test runner alone cannot change a pinned route. |

Reconcile runners by stable ID before starting any runner.
If a declaration matches an ordinary runner, adopt that entry and use the complete file definition, including autostart and restart policy.
Keep one runner for that ID and expose its new source in the UI. Repeated boots must give the same result.
If a previously file-sourced ID disappears from the file, remove its runner entry on the next startup.
Clear any route selection pointing to the removed entry. Preserve its model, projector, and runtime files, including artifacts shared with other runners.
Preserve ordinary runners whose IDs do not appear in the file.

Display a file-sourced runner's settings while locked. Allow ordinary start, stop, and inference operations without unlocking its definition.
Before unlocking edits, show the runner ID, the source path, and a warning that Save changes the service file.
After an explicit unlock, save the edit to that runner's entry in the actual source file.
Enforce the same protection on control operations that change its definition. Return to the locked state after Save or Cancel.
Cancel leaves both the file and the definition intact. A successful save survives a restart with an empty database.
Preserve unrelated entries, seed values, and file permissions when saving. Write the replacement atomically.
Reject a stale save if an external editor changed the file since opening the edit. Show the conflict and allow a fresh read.
On a read-only file or failed write, retain the previous saved definition. Explain the failure in the UI.
Document how to grant the service identity write access for operators who want UI editing.

### Startup failures

Use installed artifacts. A missing executable, model, or required projector leaves the affected runner visible as unavailable, with a diagnostic identifying the missing artifact.
Continue serving the UI and starting independent healthy runners. Leave the failed runner's explicitly selected route unavailable until that runner is ready.
If a persisted route selects a stopped runner, retain the selection. A route selection alone does not trigger autostart.
Validate the configuration structure and effective access policy before opening the listener. Reject malformed policy without falling back to broader access.

## Direct LAN access

The sample admits three clients: the kAI container, the operator's Mac, and the Fedora VM.
Only the two operator addresses qualify for passwordless UI access. kAI uses an inference key.
Use documentation addresses in the published example.

Apply admission to the entire listener, including static assets, health, HTTP APIs, event streams, and WebSocket upgrades.
Use the direct network peer for address decisions. Ignore forwarded client-address headers.
Retain the existing browser origin checks and inference-key restriction on control operations.
Test that a passwordless session copied to a different client cannot confer trusted operator privileges there.
Document that clients sharing a NAT address share an IP identity and that direct HTTP carries credentials in cleartext.

## Representative runners

| Runner | Evidence the configuration must preserve |
|---|---|
| Qwen Vulkan | Official Q8 GGUF and exact executable. Last-token pooling, one slot, three threads, full GPU offload, `-c 8448 -b 512 -ub 512`. |
| Gemma Vulkan | Mean pooling. Permit a BF16 projector or text-only `--no-mmproj`. Permit `-c 8192 -b 8192 -ub 8192 --flash-attn off`. |
| llama.cpp OpenVINO | Explicit GPU target and per-runner `GGML_OPENVINO_DISABLE_CACHE`. |
| llama.cpp SYCL | Explicit installed variant, precision, and device selection. |
| LiteRT-LM | A local embedding model and the supported CPU or GPU backend with its model settings. |

For the long Vulkan profiles, use `GGML_VK_SERIALIZE_SUBMISSIONS=1`.
Set `GGML_VK_MAX_NODES_PER_SUBMIT` to four for Qwen and one for text-only Gemma at 8,192 tokens.
Verify that one runner's environment cannot change a sibling runner's environment.

## Embedding benchmark

Offer plain text and retrieval formatting for the embedding benchmark. Record the model family and format in the results.
Use the same passages and questions in both modes. Plain mode sends the original strings.
For Qwen retrieval, send each document unchanged. Prefix each question with the following instruction and a literal newline:

```text
Instruct: Given a search query, retrieve relevant passages that answer the query
Query: {question}
```

For Gemma retrieval, send `title: {title} | text: {passage}` for documents and `task: search result | query: {question}` for searches.
Use an existing source title when supplied. Use the literal `none` when the passage has no title.
For a local model with an unknown family, allow plain mode or an explicit benchmark family selection. Never silently apply Gemma formatting.
Keep normal text inference transparent, including already-formatted input. Test the benchmark's outgoing strings independently from the public endpoint's passthrough.

## Acceptance

1. Provision the account with the existing terminal command under the service identity. Boot with a clean database and the documented sample.
2. Verify that only Qwen starts and serves the global embedding route. Verify that every other declared runner is available to start manually.
3. Authenticate from kAI with its inference key. Request an embedding and confirm that the key cannot access runner controls.
4. Open the UI from each trusted operator address. Exercise a control operation and a WebSocket connection without a password prompt.
5. Deny an unlisted peer across all transports. Test forwarded-address headers, foreign browser origins, and replay of a trusted session.
6. Start a second runner, exercise its targeted endpoint, and verify that global inference still reaches the selected Qwen runner.
7. Explicitly switch the role route, then restart twice. Verify the persisted selection, stable IDs, and one process per autostart runner.
8. Check the actual argument vector and environment at the child boundary. Distinguish fixture evidence from physical GPU inference.
9. Exercise existing desktop and headless behavior with no service file. Update CLI help, service documentation, and affected API contracts.
10. Run under systemd with the UI closed. Distinguish a listening core from a ready inference route in status and failure diagnostics.
11. Exercise the lock, warning, unlock, Cancel, Save, read-only file, and conflicting external edit in the UI.
12. Change one file-sourced runner and an ordinary setting. Verify the file diff, saved setting, and effective definition after restart.
13. Boot with a missing experimental model. Verify Qwen inference still works. Repeat with malformed access rules and verify the listener stays closed.
14. Capture outgoing document and query text for both families and both benchmark modes. Verify a normal API request gets no added prefix.
15. Declare an existing ordinary runner's ID with different parameters. Boot twice and verify one file-sourced entry using exactly the declared settings.
16. Remove that declaration and reboot. Verify removal of the entry and stale route, retention of its artifacts, and preservation of unrelated ordinary runners.

## Existing contracts

- [Runner definitions and role selections](../../../internal/supervisor/registry.go)
- [Headless flags](../../../cmd/g0litellama/main.go)
- [Authentication and sessions](../../../internal/server/authenticate.go)
- [Catalog launch options](../../../internal/launch/options.go)
- [Benchmark input formatting](../../../internal/benchmark/benchmark.go)
- [Domain vocabulary](../../../GLOSSARY.md)
- [Ownership of file-sourced runners](../../../docs/adr/0001-file-sourced-runners.md)

## Implementation evidence

The implementation and independent review used the working tree on `main`
above baseline `cea93b9`. The service guide links the sample JSON and systemd
unit. [Headless service configuration](../../../docs/headless-service.md)

- Real headless boot fixtures provisioned an isolated account and database.
  They verified autostart, exact child arguments and environment, and one
  process per started runner. They used synthetic embedding vectors.
- Integration tests verified pinned and targeted inference, missing model
  isolation, runner adoption and removal, rejected overlapping ports, and
  persisted role selection across two restarts.
- Loopback release tests exercised trusted browser sign-in and live WebSocket
  traffic. Peer fixtures covered denied addresses, forwarded headers, foreign
  origins, inference-key restrictions, and trusted-session replay.
- All 100 Playwright cases passed. Chromium saved a runner through the actual
  service file API and covered
  Cancel with a request fixture. Integration tests verified stale writes,
  effective write permissions, atomic replacement, and reuse of the updated
  file with an empty database.
- Hidden macOS arm64 Wails development exercised the benchmark through a
  managed fixture process. A request fixture supplied the native file editor
  states. [Capture provenance](../../../docs/screenshots/current/README.md#november-20-service-configuration-and-embedding-benchmark)
- Go tests, vet, race checks, TypeScript, 272 web unit tests, OpenAPI, and repository
  guardrails passed. The embedded Linux amd64 core cross-built successfully.
  Independent service and runtime reviews approved the repaired paths.

This archive records the implementation and its verified scope. Target
acceptance remains open for Ubuntu systemd, physical GPU inference,
multi-host LAN access, and native Windows.
