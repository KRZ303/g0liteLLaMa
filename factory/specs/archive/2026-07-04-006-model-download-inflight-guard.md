---
id: model-download-inflight-guard
title: Model catalog duplicate download guard
status: archived
agent: codex
verification:
  - go test ./...
  - git diff --check
---

# Model Catalog Duplicate Download Guard

## Grill Gate

- Decision: concurrent downloads for the same catalog entry must not write the
  same `.part` path at the same time.
- Recommended default: add a per-entry in-flight guard or per-ID lock inside
  the catalog, not a global queue.
- Assumption: concurrent downloads for different model IDs should remain
  possible.

## Goal

Prevent duplicate same-ID model downloads from corrupting or racing over the
same partial file.

## Scope

This slice owns `internal/catalog` download concurrency for one process. It
does not need cross-process locking.

## Acceptance Criteria

- A second concurrent `Download(ctx, id)` for an already downloading ID must
  not truncate or write the same `.part` file concurrently.
- The second caller either waits for the first result or receives a clear
  already-downloading error; choose the smaller behavior and document it in the
  test.
- Downloads for different IDs are not serialized by a single global download
  lock unless a test or code comment justifies the tradeoff.
- Error paths leave catalog state accurate and do not leave stale in-flight
  markers that block retries.
- Add a concurrency test with a blocking HTTP test server that proves only one
  upstream request/file writer is active for the same ID.

## Out Of Scope

- Resume support for partial downloads.
- Cross-process file locking.
- Download progress streaming changes.
