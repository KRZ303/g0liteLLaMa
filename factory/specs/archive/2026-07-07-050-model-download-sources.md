---
id: model-download-sources
title: Model downloads support Hugging Face and Nextcloud sources
status: archived
agent: codex
verification:
  - go test ./internal/catalog ./internal/server ./internal/tui -count=1
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# Model Downloads Support Hugging Face And Nextcloud Sources

## Goal

Give the Setup page first-class model download controls for the existing model
catalog, with Hugging Face as the default source and a provided Nextcloud public
share URL as an alternate source.

## Grill Gate

- Decision: keep the existing catalog entries and target paths.
- Decision: do not persist Hugging Face tokens or Nextcloud share tokens in the
  SQLite event log.
- Decision: keep partial-file behavior simple: one `.part` file, clean it on
  failure, no resume support.

## Scope

Relevant files:

- `internal/catalog/catalog.go`
- `internal/server/server.go`
- `internal/server/actions.go`
- `internal/tui/model_catalog.go`
- `internal/tui/page_setup.go`
- `API.md`
- `docs/openapi/g0litellama.openapi.json`

## Requirements

- WHEN no alternate source is provided, THE SYSTEM SHALL download catalog models
  from Hugging Face exactly as the current catalog does.
- WHEN a Nextcloud public share URL is provided, THE SYSTEM SHALL transform each
  model target path into the matching public WebDAV URL by stripping the leading
  `models/` path segment.
- WHEN using Nextcloud, THE SYSTEM SHALL use the public share token for Basic
  auth in memory only and redact it from logs, notices, task payloads, and
  persisted errors.
- WHEN using Hugging Face, THE SYSTEM SHALL continue to use `HF_TOKEN` or
  `HUGGING_FACE_HUB_TOKEN` from the environment without persisting token text.
- WHEN a user downloads one model, THE SYSTEM SHALL support source selection for
  that request.
- WHEN a user downloads the default setup model set, THE SYSTEM SHALL include
  `gemma4-litert`, `embeddinggemma-litert`, and `qwen3-reranker-q4km`.
- WHEN a download fails, THE SYSTEM SHALL leave the catalog entry retryable and
  keep the target path free of corrupt final files.
- WHEN running from a release build, THE SYSTEM SHALL download models through
  the single executable and not rely on `install.sh`, `install.ps1`, `curl`, or
  PowerShell scripts being present.

## Acceptance Criteria

- Model download request shape supports the default Hugging Face source and a
  Nextcloud public share source.
- Nextcloud URL parsing accepts URLs like
  `https://nextcloud.example/s/share-token` and rejects malformed values with a
  structured `bad_request` error.
- Source configuration is redacted anywhere it could reach logs, notices,
  persisted action payloads, task progress, or API errors.
- Existing same-ID in-flight guard still prevents duplicate writers for a model
  regardless of source.
- Setup code can request download of one model, selected models, all missing
  required models, and the default setup model set.
- Model downloads use Go HTTP/client code in the app process, not shell script
  wrappers.
- Tests cover Hugging Face URL construction, Nextcloud URL construction/auth,
  token redaction, malformed source errors, partial-file cleanup, and default
  selected model IDs.
- `API.md` and OpenAPI document the new download source fields.

## Out Of Scope

- Adding new model catalog entries.
- Cross-process download locking.
- Download resume support.
- Persisting private credentials.
