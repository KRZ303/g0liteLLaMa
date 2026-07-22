---
id: openapi-action-payload-discriminator
title: OpenAPI action payload discriminator clarity
status: archived
agent: codex
verification:
  - python3 scripts/check-openapi.py
  - git diff --check
---

# OpenAPI Action Payload Discriminator Clarity

## Grill Gate

- Decision: generated clients must not infer a reliable action payload type
  from the current ambiguous `oneOf` alone.
- Recommended default: document the discriminator as the parent action
  envelope `type` field unless OpenAPI tooling in this repo supports a cleaner
  explicit discriminator.
- Assumption: no runtime action JSON shape should change in this slice.

## Goal

Make the OpenAPI description of `ActionEnvelope.payload` clear enough that
client authors understand payload shape is selected by `ActionEnvelope.type`.

## Scope

This slice owns API documentation and OpenAPI schema clarity for action
payloads only.

## Acceptance Criteria

- `docs/openapi/g0litellama.openapi.json` makes the action payload selection
  rule explicit.
- `API.md` documents that `ActionEnvelope.type` is the discriminator for
  payload shape.
- If using a formal OpenAPI discriminator is not valid because the discriminator
  field lives on the parent envelope, document that limitation instead of
  forcing an invalid schema.
- `scripts/check-openapi.py` passes.
- No server, store, or client runtime behavior changes.

## Out Of Scope

- Changing action payload JSON fields.
- Generating OpenAPI from code.
- Replacing the action bus transport.
