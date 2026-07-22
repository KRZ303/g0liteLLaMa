---
id: cors-delete-chat-session
title: CORS advertises DELETE chat session support
status: archived
agent: codex
verification:
  - go test ./...
  - python3 scripts/check-openapi.py
  - git diff --check
---

# CORS Advertises DELETE Chat Session Support

## Grill Gate

- Decision: implemented and documented RESTful `DELETE` routes must be usable
  from allowed browser origins.
- Recommended default: add only `DELETE` to the existing allow-methods list.
- Assumption: no broader CORS policy redesign is needed.

## Goal

Align CORS method advertising with the documented
`DELETE /g0litellama/v1/chat/sessions/{id}` route.

## Scope

This slice owns CORS headers, the matching API documentation, and focused
server tests for the preflight contract.

## Acceptance Criteria

- Allowed-origin preflight responses include `DELETE` in
  `Access-Control-Allow-Methods`.
- Existing `GET`, `POST`, `PATCH`, and `OPTIONS` CORS behavior remains
  unchanged.
- Add or update a test that would fail if `DELETE` is missing from the CORS
  allow-methods header.
- Update `API.md` and `docs/openapi/g0litellama.openapi.json` if they list the
  allow-methods header.

## Out Of Scope

- Adding new RESTful routes.
- Changing allowed origins.
- Migrating legacy text/plain errors.
