---
id: account-and-api-key
title: Protect the core with one account and a separate API key
status: accepted
agent: codex
work-unit: WU-21
depends-on:
  - single-web-ui
verification:
  - scripts/validate.sh
  - go test ./...
  - bun run typecheck
  - bun run web:test
  - bun run web:e2e
  - scripts/desktop-lifecycle-e2e.sh
  - scripts/runtime-backend-e2e.sh
  - python3 scripts/check-openapi.py
  - git diff --check
---
# Account and API key

## Goal

I protect the core with one account: a username and a password.
The desktop app asks me to create the account on its first start.
A headless core refuses to start until I create the account in a terminal.
Other tools use the OpenAI-compatible routes with a separate API key.
I can see my username, change my password, and see or replace the API key in the UI and the terminal.
Two cores can no longer open the same database.

With the account in place, I can run the headless core as a Linux service behind my own proxy.

## Requirements

- **R1.** WHEN the desktop app starts and no account exists, THE SYSTEM SHALL show the create-account form before any other page.
- **R2.** WHEN a headless core starts and no account exists, THE SYSTEM SHALL exit with an error that names `g0litellama set-password`.
- **R3.** WHEN a browser without a valid session loads the web UI, THE SYSTEM SHALL show the login form and no application data.
- **R4.** WHEN a request without a valid session reaches a control route, THE SYSTEM SHALL reject it before any handler runs.
- **R5.** WHEN a request reaches `/v1` without a valid API key or session, THE SYSTEM SHALL reject it before forwarding.
- **R6.** WHEN a request presents the API key on a control route, THE SYSTEM SHALL reject it.
- **R7.** WHEN the password changes, THE SYSTEM SHALL end every session that a login created.
- **R8.** WHEN the API key is replaced, THE SYSTEM SHALL reject the old key at once.
- **R9.** WHEN a core starts while another process holds the database lock, THE SYSTEM SHALL exit before it opens the database.
- **R10.** WHEN a core cannot open its database, THE SYSTEM SHALL exit with an error.

## Design

### Account storage

Keep one account. Do not add roles or a second user.
Store the account in one owner-only file in the application home. Do not store it in the database.
Factory Reset must keep that file.
Hash the password with the standard library `crypto/pbkdf2` and a random salt. Store the iteration count with the hash.
Compare hashes in constant time. Add no dependency for hashing.
Generate the API key from 32 random bytes when the account is created.
Store the API key readable in the same file, so the UI and the terminal can show it.
Never write the password, its hash, or the API key to a log.
Deleting the account file resets the account. Document that as the recovery path.

### Sessions and routes

A login exchanges the username and password for the existing HttpOnly, SameSite=Strict session cookie.
Allow more than one open session. Keep sessions in memory. A restart ends them.
Sign out ends the current session.
The desktop app keeps its token handoff. Its window never shows the login form.

| Route group | Accepted credential |
| --- | --- |
| Static web UI files, login route, health route | None |
| Control routes under `/g0litellama/v1/` | Session |
| OpenAI-compatible routes under `/v1/` | API key as a bearer token, or session |

Accept account creation only from the desktop session, and only when no account exists.
Remove the bearer header before a request is forwarded to a runner.

### Origin and bind address

Treat a browser request as same-origin when its Origin host equals the request Host.
Keep rejecting every other origin. This rule lets a proxy that preserves Host serve the web UI.
Keep loopback as the default bind address. Keep `-allow-unsafe-bind` as the opt-in for other addresses.
Reword that flag's help text: traffic is unencrypted without a TLS proxy or a tunnel.
The desktop app must listen on the default port in production, so the API address is stable.

### Commands

The commands run on macOS and Linux. They need no running core.
A running core must apply their changes without a restart.

| Command | Result |
| --- | --- |
| `g0litellama account` | Prints the username. |
| `g0litellama set-password` | Sets or changes the username and password. Creates the API key if none exists. |
| `g0litellama api-key` | Prints the API key. |
| `g0litellama api-key --new` | Replaces the API key and prints the new one. |

Read the password from the terminal without echo. Read it from standard input when input is not a terminal.

### UI

- The create-account form appears in the desktop app when no account exists.
- The login form appears in a browser without a session.
- The System page gains one Account section.

The Account section shows the username and the API address.
It changes the password after it asks for the current one.
It shows, copies, and replaces the API key.
It offers Sign out in a browser only.

### Database lock

Take an exclusive OS lock on a lock file beside the resolved database path.
Resolve symbolic links before choosing that path.
Take the lock in every mode before SQLite opens. Hold it until the process exits.
Use `golang.org/x/sys`, which the module already requires.
Remove the in-memory fallback from the headless boot path.

### Scripts and documents

Update each script that starts a headless core. It must create an account in its disposable home and sign in.
Add an example systemd unit to the documents. Show how the service user runs `set-password`.
Update `API.md` and `docs/openapi/g0litellama.openapi.json` for the new routes and status codes.
Update `g0litellama_ui_analysis_report.md` for the new forms and the Account section. Record actual capture provenance.

## Acceptance criteria

Use disposable application data. Keep browser evidence distinct from native Wails evidence.

| Case | Required observation |
| --- | --- |
| Desktop first start | With no account, the app shows only the create-account form. After creation it shows the workspace. |
| Desktop later start | With an account, the app opens the workspace without a login form. |
| Headless without account | The core exits non-zero. The error names `g0litellama set-password`. |
| Terminal setup | `set-password` creates the account. The headless core then starts. `account` prints the username. |
| Browser login | The page shows the login form. A wrong password is rejected. A correct login shows the workspace. |
| Control routes | A request without a session receives status 401 on HTTP, the event stream, and the WebSocket. |
| OpenAI routes | A chat request succeeds with the API key and with a session. It receives status 401 without either. |
| Key separation | A control request that carries only the API key receives status 401. |
| Password change | Change the password in the UI, then in the terminal. Each change ends open login sessions. |
| Key replacement | Replace the key in the UI, then in the terminal. The old key receives status 401 at once. |
| File protection | The account file is owner-only. Factory Reset keeps it. No log line contains a secret. |
| Database lock | Start a second core on the same database through a symbolic link. It exits and names the lock file. |
| Crash recovery | Kill the lock holder. The next start succeeds and replays the saved state. |
| Unreadable database | A core with an unreadable database exits with an error. It serves nothing. |
| Proxied origin | A write whose Origin host equals its Host header succeeds. A foreign Origin receives status 403. |

## Implementation tasks

- [x] Add the account file, the password hash, and the API key.
- [x] Add the four commands.
- [x] Add login, sign out, and multiple sessions. Apply the route table.
- [x] Add the create-account form, the login form, and the Account section.
- [x] Bind the desktop app to the default port in production.
- [x] Add the database lock and remove the in-memory fallback.
- [x] Apply the origin rule and reword the bind flag help.
- [x] Update the scripts, the example service unit, `API.md`, the OpenAPI file, and the UI documents.
- [x] Run the verification commands above. Record native observations per `docs/desktop-debugging.md`.
- [x] Obtain an independent security review of the authentication change before acceptance.

## November 18 verification

| Case | Observation |
| --- | --- |
| Desktop first start | In Wails development mode, Create account was the only form. Submitting it opened the connected Dashboard. |
| Desktop later start | A full Wails relaunch with the same home opened the connected Dashboard. See the [native receipt](../../../docs/desktop-acceptance.md#november-18-account-setup-and-restart). |
| Headless without account | On kAI, the release core exited nonzero before listening and named `g0litellama set-password`. |
| Terminal setup | Piped `set-password` input created the account. `account` printed the username, and the release core started. A macOS terminal check confirmed no password echo. |
| Browser login | `bun run web:e2e --project=headless-core` checked the sign-in gate, a rejected password, and successful entry. It also checked browser sign-out. |
| Control routes | On kAI, unauthenticated status HTTP, SSE, and WebSocket requests each returned `401`. |
| OpenAI routes | The kAI chat fixture accepted a session or API key and returned `401` without either. The upstream received no credentials. |
| Key separation | On kAI, status with only the API key returned `401`. |
| Password change | Headless Playwright changed the password in System and then through `set-password`. Both changes ended two login sessions. |
| Key replacement | Headless Playwright rotated the key in System and with `api-key --new`. Each old key returned `401` immediately. |
| File protection | On kAI, `account.json` had mode `0600`. Factory Reset preserved its bytes. A scan of core logs and CLI stderr found no credentials or password hash. |
| Database lock | On kAI, a second core received a symlink to the DB and exited with the resolved `.lock` pathname before serving. |
| Crash recovery | On kAI, a read-only SQLite connection confirmed a saved chat event. After SIGKILL, a restart replayed that chat and rejected the old sessions. |
| Unreadable database | On kAI, the core ran as a non-root user with a mode-`000` DB. It exited before serving. |
| Proxied origin | On kAI, a write with matching public Host and Origin succeeded. A foreign Origin returned `403`. |

The Linux chat check used a local fixture runner. Physical inference cases remained gated by runtime configuration and opt-in settings.
`scripts/validate.sh`, `go test ./...`, `bun run typecheck`, `python3 scripts/check-openapi.py`, and `git diff --check` passed.
`bun run web:test` passed 89 tests. The plain `bun run web:e2e` passed all 71 tests.
`scripts/runtime-backend-e2e.sh` passed its configured fixture cases. `go test ./scripts -run '^TestRealRuntimeSmoke' -count=1` passed with a fake runtime.
The Linux release executable SHA-256 was `ba785b6b1c86822e52860b1b42b8d7771666b4f0e32db3b8dd84865353e86513`.
On kAI, Playwright ran `headless-core.spec.ts` with the installed Chromium and passed all three cases.
The console check excludes only the full Chromium build's implicit `/favicon.ico` 404. The app ships without that file.
OpenClaw and the embedding worker stayed active. The checks removed disposable data and used no VM.
`scripts/desktop-lifecycle-e2e.sh` verified one macOS process and one listener on port 9379, then clean SIGTERM shutdown.
`scripts/build-release.sh dist` built all six headless targets. Wails production cross-builds passed for Windows amd64 and arm64.
Native Windows account permissions and window behavior remain unverified.
WU-21 remained active pending Claude's independent security review.

## November 19 verification and review follow-up

Claude reviewed `4145ee1` and requested changes. Commit `fa5eff0` contains the follow-up.

- The default Vite origins apply only to headless cores without embedded assets or explicit origins.
  `TestEmbeddedUIRejectsDefaultViteSessionOrigins` verified `403` with an authenticated session and `200` for same-host or explicitly allowed origins.
- New passwords require eight Unicode code points. The CLI and both forms show the minimum.
  Store tests verified that an existing shorter password still authenticates and can be replaced.
  Release Playwright verified that rejecting a short change preserves the password and open sessions.
- HTTP and WebSocket proxy handlers reject cleaned, decoded paths outside `/v1` with `400`.
  `TestOpenAIProxyRejectsPathsOutsideNamespace` verified both reported paths and zero upstream requests.
- Native Wails development verified the two password hints. Account creation rejected a short password and accepted a valid password.
  [macOS capture receipt](../../../docs/desktop-acceptance.md#november-19-password-policy)
- All nine verification commands passed. `bun run web:test` passed 89 tests and `bun run web:e2e` passed 71 tests.
  The first `scripts/validate.sh` run hit a rerank test deadline. The test passed five focused runs and the full rerun.
  `scripts/runtime-backend-e2e.sh` passed its fixtures. Physical inference cases skipped under their existing gates.

## November 19 security review result

Claude re-reviewed `fa5eff0` on macOS arm64 and accepted WU-21. The review used disposable application data.

- All nine verification commands passed. `bun run web:test` passed 89 tests and `bun run web:e2e` passed 71 tests.
- Without a session, every control route, the event stream, and the WebSocket returned `401`. Eighteen path variants returned no data.
- The API key returned `401` on control routes, as a session cookie, on the WebSocket, and in a query string.
- Password and key changes from the terminal and the UI took effect on the next request.
- The core rejected every request while `account.json` had mode `0644`.
- No log contained a password, hash, salt, or key. The runner received no `Authorization` header and no cookie.
- A second core exited before it listened, including through a symbolic link. A killed core restarted and replayed its state.
- On the release core, both default Vite origins returned `403` with a valid session on HTTP, preflight, login, and WebSocket.
- The terminal command and the API rejected a seven-character password. The rejected change kept the session.
- The reported encoded paths returned `400` and did not reach the runner.

The review did not repeat the native Wails observations or the kAI Linux checks. Native Windows behavior remains unverified.

Accepted residual risks:

- A login session lasts until restart, sign-out, or a password change.
- A browser sends the session cookie to every port on the same host name.
- Login attempts are not rate limited.
- A backslash, a double-encoded slash, and `..;/` under `/v1` still reach the runner. Control routes stay unreachable.
- The event log flushes every two seconds. A forced kill loses writes from that window.

## Out of scope

- Built-in TLS.
- An address allowlist. It stays optional and can follow later.
- Login rate limiting.
- More than one account.
- A show-once API key.

## Commit and push authority

The user authorized commits and pushes as needed for this unit on November 18.

## Grill Gate

One account protects the web UI and the control routes. A separate readable API key protects `/v1`.
The desktop app asks for the account on first start. A headless core refuses to start without one.
The password is never shown. The username and the API key are shown in the UI and the terminal.
One lock per database admits one core.
