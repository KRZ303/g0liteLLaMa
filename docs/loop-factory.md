# Loop Factory

Loop Factory is the repo-local queue for spec-driven agent work.

## Queues

- `factory/specs/inbox/` - planned specs, including explicitly blocked work.
- `factory/specs/active/` - specs currently being implemented or reviewed.
- `factory/specs/archive/` - completed specs after review/archive.

Each spec is a Markdown file with frontmatter. Keep the acceptance criteria
small enough that one agent can implement and verify them without product
guesswork.

Read [roadmap.md](roadmap.md) before choosing work. It defines the approved order.
WU-14, WU-15, and WU-16 were accepted and archived on September 26.
WU-18 is accepted and archived after its November 7 verification and explicit archival request.
WU-19 multimodal embeddings is accepted and archived after independent review and the explicit November 7 archival request.
No unit remains active after that closure.
WU-17 requires recorded target access and distribution authority before activation. WU-13 and WU-17 remain explicitly blocked.

## Dispatch Guards

The dispatcher resumes a sole eligible active spec before considering inbox files.
It rejects multiple active specs and staging requests with `--limit` above one.
It never stages another inbox spec while active work exists.

Optional frontmatter controls inbox eligibility:

```yaml
dispatch: blocked
depends-on:
  - predecessor-spec-id
```

`dispatch` accepts `ready` or `blocked`. Omission preserves ordinary eligibility.
Omit `depends-on` when a spec has no dependencies.
Use the indented block list above for nonempty dependencies.
Inline `[]` is unsupported and fails validation.
Each `depends-on` ID requires exactly one archived spec with `status: accepted`.
Missing, ambiguous, or unaccepted dependencies prevent dispatch.
Malformed metadata fails closed. Lexical filename order applies only among eligible specs.
A dry-run batch cannot satisfy a dependency by including its predecessor in that batch.

Scan shows why active or inbox work is ineligible.
Remove an explicit block only after recording prerequisite evidence and activation authority.
The dispatcher does not inspect hardware, grant permissions, launch agents, or schedule work.
Manual queue edits still require the roadmap's review and acceptance rules.

## Normal Operation

Inspect queue state:

```bash
python3 bin/loop-factory scan
```

Render the active or next eligible Codex prompt without moving files:

```bash
python3 bin/loop-factory dispatch --agent codex --limit 1
```

When implementation is authorized and no active spec exists, stage one eligible inbox spec:

```bash
python3 bin/loop-factory dispatch --agent codex --limit 1 --stage
```

Implement only the active spec acceptance criteria. Run the verification
commands listed in the active spec frontmatter. Leave the spec in
`factory/specs/active/` for review unless the user explicitly asks to archive.
After independent acceptance and authorized archival, set `status: accepted`.
Update the roadmap in the same change. Directory placement alone does not satisfy dependencies.

## Built-In Loops

List loops:

```bash
python3 bin/loop-factory loops list
```

Inspect one loop:

```bash
python3 bin/loop-factory loops show independent-review-gate
```

Render a loop prompt:

```bash
python3 bin/loop-factory loops prompt independent-review-gate --agent codex
```

Use these IDs for normal spec flow:

- `spec-grill-gate`
- `active-spec-verify`
- `independent-review-gate`
- `backprop-spec-sync`

## Web UI Changes

Use Playwright against the headless core for the Linux browser target. Inspect
the native Wails window for desktop app behavior on macOS and Windows. Follow
[Desktop debugging](desktop-debugging.md) for capture and evidence requirements.

## Maintenance

Before archiving an implemented spec, run the spec's verification list. For
shared server, supervisor, store, web UI, API, or architecture changes, prefer the
repo-wide guardrail command:

```bash
scripts/validate.sh
```

Verify the CLI with:

```bash
python3 -m unittest tests.test_loop_factory
```
