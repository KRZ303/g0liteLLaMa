# g0liteLLaMa API

This is the canonical API map for g0liteLLaMa. Update this file in the same
change whenever HTTP routes, WebSocket messages, action types, proxy routing,
request bodies, response bodies, or API error behavior changes.

Default headless and desktop base URL: `http://127.0.0.1:9379`.
The core binds to loopback by default. A reverse proxy must preserve the public Host header.

Native API prefix: `/g0litellama/v1`

OpenAI-compatible proxy prefix: `/v1`

Primary implementation files:

- `internal/server/server.go`
- `internal/server/actions.go`
- `internal/server/websocket.go`
- `internal/server/observe.go`
- `internal/store/`

## OpenAPI Source

Go route registration defines the executable route surface. This document
defines the human API contract. OpenAPI lives at
`docs/openapi/g0litellama.openapi.json` and is maintained by hand.
The checker compares both documents against registered routes.
When the API surface changes, update both documents and run:

```bash
python3 scripts/check-openapi.py
```

## Launch Modes And Authentication

The standalone `g0litellama` command starts the headless core and its default
runner. Pass `-launch-runtime=false` for a lazy start.
The launch scripts open the desktop app on macOS and Windows and start the
headless core on Linux. The shell launcher accepts `--headless` on macOS and
Linux. The headless core prints its web UI address when it starts serving.
`--desktop` on Linux reports the default browser address and exits with an error.
Before starting a headless core for the first time, run `g0litellama set-password`.

`g0litellama-desktop` is one process. It links Wails and boots this core
in-process through `pkg/desktopboot` on the default port `9379`. It starts
no child service, reads no readiness record, and stops the core by cancelling
the process context instead of writing to stdin.

The core mints one session token before it serves the first request. The shell
receives the loopback origin and the token in-process and loads
`<origin>/#g0token=<token>`. The page strips the fragment before its first request. It posts the bearer
token to `/g0litellama/v1/desktop/session` before starting API consumers.
The response sets a host-only HttpOnly `g0litellama_session` cookie with
`Path=/` and `SameSite=Strict`. The webview uses the core origin
in session storage to keep native controls visible on reload. Reloaded documents
authenticate HTTP, SSE, and WebSocket requests through the HttpOnly cookie.
The initial document can also use the bearer header.
Core shutdown cancels active HTTP request contexts before waiting for graceful server shutdown.

The desktop handoff uses this header:

```text
Authorization: Bearer <token>
```

Browsers cannot set headers on a WebSocket handshake, so the same token is
offered as the `g0session.<token>` subprotocol. The server echoes that
subprotocol on a successful upgrade and rejects an offered desktop subprotocol
whose token is not authorized.

### Session and API key

Static UI files, `GET /g0litellama/v1/health`, and the login endpoint are public.
Control routes require a session. OpenAI-compatible routes accept a session or `Authorization: Bearer <api-key>`.
The proxy removes authorization and session cookies before forwarding to a runner.
Missing, wrong, and stale credentials return `401`. The native error body is:

```json
{"error":"unauthorized","code":"unauthorized"}
```

A successful login issues the same host-only HttpOnly `SameSite=Strict` cookie.
Each login creates a separate in-memory session. Sign out ends the current login session.
Changing the password ends all login sessions. The desktop handoff session persists until core shutdown.
New requests check the saved account immediately. A one-second poll closes idle login streams after a terminal password change.
Restarting the core ends its sessions. API key replacement invalidates the previous key immediately.
Keep all credentials out of URLs, logs, crash reports, and JavaScript storage.
The login cookie uses `Secure` for TLS or an allowed HTTPS Origin that matches the request Host.

When the core starts with a [service file](docs/headless-service.md), it admits
the direct TCP peer before applying CORS or authentication. Unlisted peers
receive plain-text `403` on every path, including static assets, health, event
streams, and WebSocket upgrades. Forwarded client-address headers have no effect.
A service-file policy denies IPv6 link-local peers.
A passwordless session works only from its issuing peer IP.

`POST /g0litellama/v1/desktop/session` is registered in desktop mode.
The current shell requires `Authorization: Bearer <session token>` and returns
`204` with the session cookie and `Cache-Control: no-store`.
Missing, invalid, and closed tokens return `401` without cookies.
The legacy one-time capability exchange remains available only for sessions
created through the compatibility constructor. The current shell never creates
that capability. This route is unavailable through WebSocket `api.request`.

Every core takes an exclusive OS lock next to the resolved database before it opens SQLite.
A lock conflict, SQLite open failure, or replay error prevents the core from opening the workspace.
On the first desktop run, a workspace startup error leaves the account setup available for retry.

Development Vite access is enabled by `G0LITELLAMA_DESKTOP_DEV=1` on the shell.
That sets one exact HTTP loopback origin, `http://127.0.0.1:5173`, and boots the
core with that origin allowed. The origin must use the same host literal as the
core listener, and it must carry an explicit port. HTTPS, remote hosts, paths,
and wildcard origins are rejected.

Both modes serve the embedded web UI from the core's origin. `/assets/*`
receives one-year immutable caching, the entry uses
`no-cache`, conditional requests use ETags, precompressed Brotli/gzip variants
are negotiated, and the entry carries the documented restrictive CSP. Safe UI
`GET`/`HEAD` history routes fall back to `index.html`; missing assets, native
API/`/v1` paths, and non-GET routes never receive SPA HTML. A Go-only build
without compiled UI assets returns `503` on UI routes with
`web UI is not embedded; build with -tags webassets`. API routes remain
available. Release builds compile the web UI before building with `-tags webassets`.

### Account routes

Account responses use `Cache-Control: no-store`. Send credential bodies as JSON.
Requests with malformed or invalid input return `400`. Account JSON bodies over 64 KiB return `413`.
New passwords require at least eight Unicode code points. Existing shorter passwords still work for sign-in and as the current password.
Use HTTP for account operations. WebSocket `api.request` returns `501` for these routes.

- `GET /g0litellama/v1/account` returns `{"configured":true,"username":"operator"}` after authentication. Before account creation, the desktop session receives `{"configured":false}`.
- `POST /g0litellama/v1/account` takes `username` and `password`.
  First-run desktop setup accepts optional `storage` with the five path keys from `PATCH /g0litellama/v1/host-configuration`.
  Omit paths to use their existing selections or defaults.
  The core creates the account in the effective application home and applies the paths before returning `204`.
  The workspace opens on the same origin and desktop session.
  Invalid paths return `400 invalid_storage_path`.
  A login session receives `403`.
  The route returns `409` if an account already exists or storage setup is closed.
- `POST /g0litellama/v1/account/login` takes `username` and `password`. It returns `204` and the session cookie, or `401` for invalid credentials.
- For an eligible unauthenticated peer, `GET /g0litellama/v1/account` returns `401 trusted_login_required`.
- `POST /g0litellama/v1/account/trusted-login` takes no body. It returns `204` and a peer-bound session cookie for an exact trusted address. It returns `401` when trusted login is unavailable. Use the direct listener IP and port, or `localhost` on loopback.
- `POST /g0litellama/v1/account/logout` ends the current login session, clears its cookie, and returns `204`. A desktop session receives `403`.
- `PATCH /g0litellama/v1/account/password` takes `currentPassword` and `newPassword`. It returns `204` on success or `403` for an invalid current password.
- `GET /g0litellama/v1/account/api-key` reveals the current key as `{"apiKey":"<api-key>"}`. `POST` replaces it and returns the same JSON shape.

### Desktop native commands

These routes require a registered desktop native host and a desktop session.
The headless core returns `404` for both routes.
The desktop title bar sends window controls directly to the Wails shell.
During first-run setup, the listener serves the UI, health, and desktop session exchange.
The desktop session can read and create the account, read host paths, select a directory, or quit.
Workspace and proxy routes become available when account creation completes.

| Command | Route | Body |
| --- | --- | --- |
| Select one directory | `POST /g0litellama/v1/desktop/native/select-directory` | Empty. |
| Quit the application | `POST /g0litellama/v1/desktop/native/quit` | Empty. |

`select-directory` opens one native folder picker attached to the main window
and returns `200` with:

```json
{"path": "/absolute/path/to/folder"}
```

A cancelled picker is not an error; it returns `200` with `{"path": null}`. A
host failure returns `500` with `{"error":"select directory failed","code":"internal_error"}`.
The host error text is withheld because it can contain a filesystem path.

`quit` answers `202` with an empty body and then starts the shutdown path
asynchronously; the response is flushed before the process begins to stop.

Both routes reject every method except `POST` with `405` and
`{"error":"method not allowed","code":"unsupported"}`.

These two routes are absent from the checked Route Map table and from the
OpenAPI `paths` object. The OpenAPI checker derives the registered route set
from `internal/server/server.go`, and these routes are registered conditionally
in `internal/server/routes.go`, so listing them as ordinary paths would be
reported as drift. They are described here instead, and the OpenAPI document
carries them under the `x-g0litellama-desktop-native-routes` extension.

## OpenAI `/v1/*` Compatibility

`/v1/*` is an OpenAI-compatible proxy surface. g0liteLLaMa normally selects
the active runner by path, forwards the original request body upstream, and
returns the upstream status, headers, and body without rewriting them. The
main-model rerank adapter and canonical media embedding adapter described below rewrite requests.
System One requests use the dedicated decision handler described below.
Proxy observation records `proxy:*` actions only; it does not mutate traffic.
If a selected runner upstream includes a base path, proxied `/v1/*` paths are
appended under that base path without duplicate boundary slashes.
The proxy removes `Authorization`, `Proxy-Authorization`, and `Cookie` before
forwarding, so client credentials never reach a runner or external upstream.
A resolved target that is this server returns `508` instead of proxying.

| Path | Role route | Behavior |
| --- | --- | --- |
| `/v1/chat/completions` | `main` | Proxied to the active main runner; streaming and non-streaming responses pass through. |
| `/v1/completions` | `main` | Proxied to the active main runner. |
| `/v1/responses` | `main` | Proxied to the active main runner when the upstream supports it. |
| `/v1/embeddings` | `embedding` | Proxied to the active embedding runner; canonical media inputs use the adapter below. |
| `/v1/rerank` | `reranking` or selected `main` | Proxied to a dedicated reranking runner. If `model` names a main runner/model, or no reranking runner is routed, the main-model rerank adapter calls that runner's `/v1/chat/completions`. |
| `/v1/systemone` | `decision` | Run a System One request against the selected Decision slot or an eligible decision runner named by `model`. |
| `/v1/models` | `main` or local aggregation | With a runner controller, lists active main, embedding, and reranking models and individually callable decision models. Local aggregation errors use an OpenAI-compatible error envelope. Otherwise it proxies like any other `/v1/*` path. |
| Other `/v1/*` | `main` | Proxied to the active main runner; no native REST shim is added under `/v1/*`. |

Transparent proxy routes preserve upstream error status, headers, and body.
Connection failures, invalid selected runner targets, and missing proxy
configuration return `502`; paths without a routed runner return `501`.
A target that resolves back to this server returns `508`.
Each request resolves its runner once. A route change affects later requests,
not a request already being forwarded.

### System One decisions

Use `POST /v1/systemone` with an inference API key or an operator session.
Omit `model` to use the selected Decision slot. Supply an exact model ID to
target an eligible decision runner without changing the slot selection.
Use `GET /v1/models` to discover individually callable model IDs with
`architecture.output_modalities` containing `decisions`.
To migrate a previous System One setup, register its GGUF under the Decision role.
Select that runner in **API routes** to make it the default for requests without `model`.

Use `POST /g0litellama/v1/runners/{id}/systemone` with an operator session to
call one exact decision runner. If the body includes `model`, match its model ID.
Both routes also work through WebSocket `api.request` with an authenticated session.

Send one `application/json` object. Use `state` for text, structured JSON, or
media-capable message content. Use `questions` to map question IDs to typed questions.
`choice` uses an object of option names and optional descriptions as `criteria`.
`noul` is a yes/no question. `score` uses an ordered array of rubric levels as `criteria`.

```json
{
  "model": "julia-1-gguf",
  "state": "The customer reports a duplicate charge.",
  "questions": {
    "team": {
      "type": "choice",
      "instructions": "Which team should handle this?",
      "criteria": { "billing": "Payments and refunds", "technical": "Application issues" }
    },
    "refund": { "type": "noul", "instructions": "Did the customer ask for a refund?" },
    "urgency": {
      "type": "score",
      "instructions": "How urgent is this?",
      "criteria": ["Can wait", "Today", "Immediate"]
    }
  }
}
```

The response preserves llama.cpp's `model`, `answers`, and `usage`.
Each answer uses the submitted question ID. Choice returns the winning option
and its distribution. Yes/no returns the probability of yes as `noul`.
Score returns a probability-weighted rubric index, which can be fractional.
Choice and score answers can include `confidence`. A native decision returns zero output tokens.
[Pinned llama.cpp System One contract](https://github.com/ggml-org/llama.cpp/blob/b12774/tools/server/README.md#post-v1systemone-typesafe-compatible-system-one-api)

Use inline base64 PNG, JPEG, WAV, or MP4 for a runner that advertises the input modality.
Use data URLs for attachments that accept a URL.
Top-level `files` and `images` accept data URLs and contribute to the same eight-attachment limit.
For typed content, set `state` to a message array or an object with a `messages` array.
`image_url` and `video_url` accept a data URL string or an object with `url`.
`input_audio` accepts an object with base64 `data` or a data URL in `data` or `url`.
Compatible audio models also accept an `input_audio` part in question `instructions`.
Use `null` for `state` only with inline media on a compatible model.
Julia-1 accepts text and structured JSON.
For MP4, load a compatible projector and make FFmpeg and FFprobe available to the runner.
HTTP requests have a 32 MiB JSON limit and a 20 MiB decoded media limit.
The WebSocket frame limit is 16 MiB, including its envelope and base64 overhead.
Use direct HTTP when a request exceeds that frame limit.

| Condition | Status | Code |
| --- | --- | --- |
| Invalid request, streaming requested, invalid media, unsupported input modality, or runtime request rejection | `400` | `bad_request` |
| Missing or invalid credential | `401` | `unauthorized` |
| Public request names an unknown decision model | `404` | `model_not_found` |
| Method other than `POST` | `405` | `method_not_allowed` |
| Public model ID has multiple eligible runners | `409` | `model_ambiguous` |
| Concrete runner and request model IDs differ | `409` | `model_mismatch` |
| Decision target resolves to this core | `409` | `runner_self_route` |
| Request or media exceeds a limit | `413` | `request_too_large` |
| Content type differs from `application/json` | `415` | `unsupported_media_type` |
| Upstream decision request fails, redirects, or returns an invalid or oversized response | `502` | `runner_upstream_error` |
| Public decision target or its routing service is unavailable | `503` | `runner_unavailable` |

Public route errors use the OpenAI-shaped error envelope. The exact-runner
route also uses the resolution errors and response limits in [Concrete Runner Inference](#concrete-runner-inference).

### LiteRT embedding runner

The optional EmbeddingGemma 2 LiteRT catalog entries use native LiteRT-LM
0.20.0 serving on CPU or GPU. They use the managed CLI, supervisor-owned configuration, and ordinary model
import lifecycle. `/v1/embeddings` preserves upstream responses, including
`dimensions`, `encoding_format`, and upstream errors. Upstream currently
reports zero token usage; this represents unavailable accounting.
Canonical media inputs use the adapter below.
Changing models requires re-embedding any existing search index.

The legacy EmbeddingGemma 300M model is retired from the catalog.
Existing runners with a direct `.tflite` path continue to use the following custom-server contract.

The supervisor writes its embedded server script to the runner's private
runtime directory and runs it with the managed LiteRT-LM runtime's Python. The
managed install adds `ai-edge-litert==2.2.0` and `sentencepiece==0.2.2`. The
only accepted command is:

```text
<runtime python> <runtime dir>/<runner hash>/embedding_server.py
  --host 127.0.0.1 --port <port> --model <model.tflite>
  --tokenizer <sentencepiece.model> --model-id <id> --backend cpu|gpu
  [--threads <n>]
```

Runner creation rejects any other command with `400`. The backend is `cpu` or
`gpu`; `gpu` forces FP32, because FP16 GPU math returns zero vectors for this
model. The `cpu-thread-count` launch option maps to `--threads`.

`POST /v1/embeddings` accepts `input` as a string or a list of up to 256
non-empty strings, plus optional `dimensions` and `encoding_format`
(`float` or `base64`). Each input gets BOS and EOS tokens, is truncated to the
graph's 512-token length, and is padded with the pad token. Vectors are
L2-normalized and have 768 dimensions. A smaller `dimensions` value returns a
renormalized Matryoshka prefix. `usage.prompt_tokens` counts the tokens each
input used, including BOS and EOS. `GET /v1/models` lists the runner's model
ID. LiteRT has no `/v1/rerank` route; dedicated LiteRT reranking runners stay
rejected. The default embedding runner remains llama.cpp.

<a id="embeddinggemma-2-media-inputs"></a>

### Media embedding inputs

The optional `embeddinggemma2-gguf` model uses llama.cpp b12774 with its Q8 projector and mean pooling.
Catalog installation downloads and verifies both files.
The planner owns `--mmproj`, `--pooling mean`, and `--video-fps 1`.
An explicit CPU plan disables text and projector GPU offload.
Direct managed creation of a catalog GGUF with a required projector returns `400` without a launch command.
Use the catalog launch plan to obtain the required command.
Explicit manual commands remain the caller's responsibility.
LiteRT-LM GPU embedding plans also use GPU for each media encoder included in the model.
Set `optionOverrides` entries `vision-on-cpu` or `audio-on-cpu` to `"true"` to keep that encoder on CPU.
Omission or `"false"` leaves the GPU default in effect.
CPU embedding plans run the backbone and media encoders on CPU.
LiteRT-LM keeps the vision and audio adapters on CPU.

| Catalog ID | Text | PNG/JPEG | WAV | MP4 visual frames |
| --- | --- | --- | --- | --- |
| `embeddinggemma2-270m-litert` | Yes | — | — | — |
| `embeddinggemma2-440m-litert` | Yes | Yes | — | — |
| `embeddinggemma2-litert` (740M) | Yes | Yes | Yes | — |
| `embeddinggemma2-gguf` | Yes | Yes | Yes | Yes |
| `qwen3-vl-embedding-2b-gguf` | Yes | Yes | — | Yes |

Submit media to `POST /v1/embeddings` or a concrete runner's `embeddings` route.
The global route freezes the managed runner's target, runtime, and model identity together.
Canonical requests fill an omitted `model` from the selected runner.
A different canonical `model` returns `400`, including a LiteRT backend suffix.
The request's `model` field does not select a different runner.
Canonical media requires a managed embedding runner from this table.
The Qwen3-VL embedding model uses last-token pooling and its own F16 vision projector.
The core applies Qwen’s embedding template to strings and content wrappers. Token inputs keep their supplied formatting.

```json
{
  "model": "embeddinggemma2-gguf",
  "input": [
    {
      "content": [
        {"type": "text", "text": "Describe this scene."},
        {"type": "image_url", "image_url": {"url": "data:image/png;base64,..."}}
      ]
    },
    {
      "content": [
        {"type": "input_audio", "input_audio": {"data": "...", "format": "wav"}}
      ]
    },
    {
      "content": [
        {"type": "input_video", "input_video": {"url": "data:video/mp4;base64,..."}}
      ]
    }
  ]
}
```

Each `content` wrapper produces one joint embedding.
Parts retain their order, and wrappers retain their batch order.
The adapter preserves wrappers for llama.cpp and converts them into nested lists for LiteRT.
The adapter returns `400` when an input type is unavailable for the selected model.
llama.cpp also accepts MP4 video when FFmpeg and FFprobe are available on its executable search path.
Video uses sampled visual frames without automatically embedding its soundtrack.
Runtime context limits can reject valid files below the transport size limit.
The model card's theoretical duration limits do not establish this package's limits.

Canonical images accept PNG and JPEG.
Canonical media uses inline base64 data.
Remote URLs and filesystem URLs are rejected.
The adapter validates MIME types, base64, and format signatures before forwarding.
The runtime performs full media decoding.
Invalid envelopes, encodings, signatures, types, and incompatible model/runtime combinations return `400`.
Full decoding failures return the runtime's error through global routes or safe `502` errors through concrete routes.
Unsupported request media types return `415`.
Oversized inputs return `413`.

Direct embedding requests permit 32 MiB of JSON and 20 MiB of aggregate decoded input.
A canonical batch permits at most 16 wrappers and 16 parts per wrapper.
The existing 16 MiB WebSocket frame cap includes the tunnel envelope and its base64 overhead.
This frame cap can reject a request that fits direct HTTP.
Concrete responses remain capped at 1 MiB.
EmbeddingGemma 2 returns 768-dimensional vectors. The Qwen3-VL 2B model returns 2048-dimensional vectors.
Managed `embeddinggemma2-gguf` requests reject `dimensions` values other than 768 because the pinned upstream silently ignores that parameter.
Managed `qwen3-vl-embedding-2b-gguf` accepts only `2048` when `dimensions` is set.
LiteRT retains its upstream dimension behavior.
These limits do not create persistent indexing or media storage.

### Qwen3-VL reranking inputs

For public `/v1/rerank`, assign the Qwen3-VL runner to the Reranking route.
Use its concrete runner route to target it independently of that assignment.
Send a `query` and an array of `documents`. Each item accepts a string or an object containing `text`, `image`, or both.
Each object field accepts a string or a list of strings. For images, supply inline PNG or JPEG data URLs.
The managed runner accepts up to 1 MiB of JSON. Omit `top_n` or set it to zero to return all documents.
Each request permits 16 image evaluations. Each document counts its own images plus every image in the query.

```json
{
  "model": "qwen3-vl-reranker-2b-gguf",
  "query": "Find the red square.",
  "documents": [
    {"image": "data:image/png;base64,..."},
    {"text": "A blue square"}
  ],
  "top_n": 1
}
```

### Main-model rerank adapter

LiteRT-LM's OpenAI-compatible server exposes chat completions but no native
rerank route. `POST /v1/rerank` therefore supports a prompt-backed adapter for
main runners while preserving the dedicated reranker route:

- If `model` matches a main runner ID or model ID, that runner is used even if
  it is not the active main route.
- If `model` is omitted and a dedicated reranking route exists, the core sends the request to that runner.
- If `model` is omitted and no reranking route exists, the active main runner
  is used.
- Unknown models and non-POST requests retain normal proxy routing.

Every named registered runner passes through the targeted rerank resolver
before adapter selection. An exact runner ID takes precedence over a shared model ID.
If the active dedicated reranker has the requested model ID, the resolver selects it ahead of older runners with that model ID.
Non-running runners, and runners with
`unknown` or `failed` health, return `503`. External,
incompatible, or self-recursive runners return `409`. Missing active main
runners return `404`. These failures use OpenAI error envelopes and do not dial
an upstream. A running runner remains eligible during transient `degraded`
health until the supervisor's failure threshold makes it unavailable. An
eligible dedicated llama.cpp reranker keeps the normal proxy path.

The adapter buffers the request body in the process rather than streaming it,
so it is capped at 1 MiB like native control requests; an oversized body
returns an OpenAI-shaped `413` without buffering the request.
Other dedicated rerankers retain their proxy limits. The managed Qwen3-VL reranker enforces its 1 MiB request limit.
The upstream
chat completion uses the same bounded client as targeted runner rerank: a
two-minute response-header and whole-generation deadline, no redirect
following, and a 1 MiB response cap.
Timeouts, redirects, and oversized upstream responses return an OpenAI-shaped
`502`. Requests that fall through to the dedicated reranking runner keep normal
proxy transport.

For a LiteRT main runner, the adapter sends LiteRT-LM fields:
`reasoning_effort: "low"`, `max_completion_tokens`, and a strict JSON schema.
The schema bounds the index count and range. The adapter parser enforces
uniqueness. The adapter does not send the legacy `thinking`, `max_tokens`, or
`chat_template_kwargs` fields. The llama.cpp main-runner request shape remains
unchanged.

Request:

```json
{
  "model": "main-litert",
  "query": "What is a panda?",
  "documents": ["A fish.", "A bear native to China."],
  "top_n": 2
}
```

`query` and at least one string in `documents` are required. `top_n` is
optional; `0` or omission returns all documents, otherwise it must be between
`1` and the document count.

The adapter sends a non-streaming chat completion with temperature `0` and seed
`1` for deterministic ranking. The system prompt defines a retrieval-ranker
role. The user prompt JSON-encodes the
query and documents, marks document text as untrusted data, requests one JSON
array containing every zero-based document index in best-to-worst order, and
allows at least 16,384 output tokens. Markdown fences around an otherwise valid
array are accepted. Indexes may be JSON integers or digit-only decimal
strings, including mixed arrays. A non-empty partial ranking is completed by appending
omitted documents in input order. Empty, duplicate, out-of-range, or malformed
indexes return an OpenAI-shaped `502` error. `relevance_score` is a deterministic
positional score in `(0, 1]`, not a calibrated probability.

Response:

```json
{
  "model": "gemma4-litert",
  "results": [
    {"index": 1, "relevance_score": 1.0},
    {"index": 0, "relevance_score": 0.5}
  ],
  "usage": {"total_tokens": 42}
}
```

## Route Map

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/g0litellama/v1/desktop/session` | Exchange the desktop bearer token for an HttpOnly session cookie. Returns `204` or `401`. Desktop HTTP only. |
| `GET` | `/g0litellama/v1/account` | Read account status and username. Requires a session. |
| `POST` | `/g0litellama/v1/account` | Create the account and apply any first-run storage selections. Requires the desktop session. |
| `POST` | `/g0litellama/v1/account/login` | Sign in and create a session. Public. |
| `POST` | `/g0litellama/v1/account/trusted-login` | Create a peer-bound session for an admitted trusted operator. |
| `POST` | `/g0litellama/v1/account/logout` | End the current login session. |
| `PATCH` | `/g0litellama/v1/account/password` | Change the password and end all login sessions. |
| `GET` | `/g0litellama/v1/account/api-key` | Read the current API key. |
| `POST` | `/g0litellama/v1/account/api-key` | Replace the API key and return its new value. |
| `GET` | `/g0litellama/v1/health` | Public liveness check. It does not probe runners, hardware, files, or model catalogs. |
| `GET` | `/g0litellama/v1/host-configuration` | Read effective, saved next-start, override, derived-path, and restart evidence. |
| `PATCH` | `/g0litellama/v1/host-configuration` | Validate and save typed next-start application/model paths without moving data. |
| `GET` | `/g0litellama/v1/status` | Process, compatibility runtime, backend, and capability status. Prefer runner routes for runner lifecycle. |
| `GET` | `/g0litellama/v1/hardware` | Host CPU, GPU, and acceleration inventory. |
| `GET` | `/g0litellama/v1/backend-readiness` | Hardware and probe based runtime backend readiness. |
| `POST` | `/g0litellama/v1/backend-probes` | Start managed authoritative probes or custom diagnostic probes. |
| `PATCH` | `/g0litellama/v1/backend-overrides` | Revisioned enable, disable, or clear for one known backend override; probe evidence is preserved. |
| `GET` | `/g0litellama/v1/benchmarks` | Read the latest service-lifetime benchmark task/result, or an empty object. |
| `POST` | `/g0litellama/v1/benchmarks` | Start the built-in retrieval benchmark for one exact runner. |
| `GET` | `/g0litellama/v1/benchmarks/{id}` | Read one benchmark task and its service-lifetime result when complete. |
| `GET` | `/g0litellama/v1/launch/discovery` | Read shared runtime, model, device, option, default, and profile discovery. |
| `POST` | `/g0litellama/v1/launch/plans` | Validate a launch selection and create an opaque executable plan. |
| `POST` | `/g0litellama/v1/launches` | Consume one opaque plan and start its exact cached runner spec through a task. |
| `GET` | `/g0litellama/v1/launch/profiles` | List launch profiles. |
| `POST` | `/g0litellama/v1/launch/profiles` | Validate and save one launch profile. |
| `POST` | `/g0litellama/v1/launch/profiles/reset` | Reset one runtime/backend/device/role profile. |
| `GET` | `/g0litellama/v1/launch/recovery` | Inspect only configured/default runner ports for bounded recovery candidates. |
| `POST` | `/g0litellama/v1/launch/recovery/{confirmationId}` | Consume one opaque recovery confirmation; request body must be empty. |
| `GET` | `/g0litellama/v1/models` | List the effective model folder, its inventory, and built-in suggestions. |
| `POST` | `/g0litellama/v1/models/download` | Download one catalog model through a cancellable `modelDownload` task. |
| `POST` | `/g0litellama/v1/models/huggingface/resolve` | Resolve a Hugging Face model link to a revision and file list. |
| `POST` | `/g0litellama/v1/models/huggingface/download` | Download selected files from the resolved revision through a cancellable task. |
| `POST` | `/g0litellama/v1/models/delete` | Delete confirmed catalog model files under the model root. |
| `POST` | `/g0litellama/v1/models/dismiss` | Hide one built-in suggestion from Library and Setup. |
| `POST` | `/g0litellama/v1/maintenance/reset` | Confirmed factory reset for app state and backend probe config. |
| `GET` | `/g0litellama/v1/runtime-installs` | List platform runtime install candidates. |
| `POST` | `/g0litellama/v1/runtime-installs/{key}/install` | Install or update one managed runtime as a cancellable task. |
| `POST` | `/g0litellama/v1/runtime-installs/{key}/select` | Select one installed managed runtime. |
| `DELETE` | `/g0litellama/v1/runtime-installs/{key}` | Delete one confirmed managed runtime folder and clear its selection. |
| `GET` | `/g0litellama/v1/runners` | List runners and active role routes. |
| `POST` | `/g0litellama/v1/runners` | Create a runner. |
| `PATCH` | `/g0litellama/v1/runners/{id}` | Update a runner. |
| `GET` | `/g0litellama/v1/runners/{id}/file-definition` | Read the saved service file entry. |
| `POST` | `/g0litellama/v1/runners/{id}/file-definition` | Unlock a service file entry for editing. |
| `PUT` | `/g0litellama/v1/runners/{id}/file-definition` | Save an unlocked service file entry. |
| `DELETE` | `/g0litellama/v1/runners/{id}/file-definition` | Relock the entry for the current session. |
| `POST` | `/g0litellama/v1/runners/{id}/start` | Start a runner. |
| `POST` | `/g0litellama/v1/runners/{id}/restart` | Restart a runner. |
| `POST` | `/g0litellama/v1/runners/{id}/stop` | Stop a runner. |
| `POST` | `/g0litellama/v1/runners/{id}/close` | Stop and remove a runner. |
| `POST` | `/g0litellama/v1/runners/{id}/route` | Pin a runner to a role route. |
| `POST` | `/g0litellama/v1/runners/{id}/chat/completions` | Run chat against one exact managed runner without changing global routes. |
| `POST` | `/g0litellama/v1/runners/{id}/embeddings` | Run embeddings against one exact managed embedding runner. |
| `POST` | `/g0litellama/v1/runners/{id}/rerank` | Run rerank against one exact managed reranking or main runner. |
| `POST` | `/g0litellama/v1/runners/{id}/systemone` | Run System One decisions against one exact managed decision runner. |
| `POST` | `/g0litellama/v1/multimodal` | Run a native multimodal prompt. |
| `POST` | `/g0litellama/v1/actions` | Dispatch one action to the shared command bus. |
| `GET` | `/g0litellama/v1/events` | Read persisted bus events after a revision. |
| `GET` | `/g0litellama/v1/events/stream` | Stream committed bus actions as SSE. |
| `GET` | `/g0litellama/v1/state` | Read full app state projection. |
| `GET` | `/g0litellama/v1/state/runners` | Read runner state projection. |
| `GET` | `/g0litellama/v1/state/models` | Read model catalog state projection. |
| `GET` | `/g0litellama/v1/state/chat/sessions/{id}` | Read one chat session projection. |
| `GET` | `/g0litellama/v1/chat/sessions` | Read chat session projection. |
| `POST` | `/g0litellama/v1/chat/sessions` | Create a chat session through the action bus. |
| `GET` | `/g0litellama/v1/chat/sessions/{id}` | Read one chat session projection. |
| `POST` | `/g0litellama/v1/chat/sessions/{id}/select` | Select one canonical chat session. |
| `PATCH` | `/g0litellama/v1/chat/sessions/{id}` | Update canonical chat fields with revision compare-and-swap. |
| `DELETE` | `/g0litellama/v1/chat/sessions/{id}` | Close a chat session through the action bus. |
| `GET` | `/g0litellama/v1/tasks/{id}` | Read one task projection. |
| `POST` | `/g0litellama/v1/tasks/{id}/cancel` | Cancel a task through the action bus. |
| `GET` | `/g0litellama/v1/settings` | Read versioned persisted app settings. |
| `PATCH` | `/g0litellama/v1/settings` | Update persisted app settings through the action bus. |
| `GET` | `/g0litellama/v1/ws` | WebSocket control and API tunnel. |
| `ANY` | `/v1` | OpenAI-compatible proxy. |
| `GET` | `/v1/models` | List active model IDs and discover callable decision models. |
| `POST` | `/v1/systemone` | Run System One decisions against the default Decision slot or a named decision model. |
| `ANY` | `/v1/*` | OpenAI-compatible proxy. |

## Native HTTP API

Bounded native control/admin request bodies are capped at 1 MiB. Oversized
native control/admin requests return `413`. Runner collection and action routes
require `application/json` when a non-GET method is used; other media types
return `415`. This cap does not apply to `/v1/*`
proxy traffic, native multimodal requests, embedding and decision requests, SSE, raw WebSocket frames, or
streaming upstream responses. The in-process
main-model rerank adapter buffers its request body and uses the same
1 MiB cap. A rerank request larger than 1 MiB is proxied, not rejected, when a
dedicated reranking route is selected. Supported native routes tunneled through
WebSocket `api.request` use the same per-route body caps as direct native HTTP
requests.
Embedding and decision routes use the separate 32 MiB JSON cap described above.

### `GET /g0litellama/v1/health`

Cheap local liveness endpoint for launch checks and polling. It only reports
that the local process is serving requests; it does not run upstream runner
probes, hardware collection, filesystem scans, or model catalog reads.

Returns:

```json
{
  "ok": true
}
```

### Launch discovery, planning, profiles, and recovery

`GET /g0litellama/v1/launch/discovery` returns `{ "discovery": ... }` from the
shared Go launch service. `POST /g0litellama/v1/launch/plans` accepts one
`Selection` object directly:

```json
{
  "runtime": "llamacpp",
  "backend": "metal",
  "role": "main",
  "variant": "llama-macos-arm64",
  "modelId": "gemma4-gguf",
  "device": "MTL0",
  "offloadMode": "fit-to-memory",
  "optionOverrides": {},
  "customArgs": [],
  "removedDefaults": [],
  "portAuto": true,
  "port": 0
}
```

The response is `{ "plan": ... }`. Its `spec` is an explicit safe projection
containing only `id`, `role`, `runtime`, `backend`, `modelId`, `host`, `port`,
`device`, and effective `litert` settings when applicable. It never serializes
`control.RunnerSpec`, tokens, executable or
model paths inside `spec`, `commandLine`, arbitrary external upstreams, or a
process group. `argv` and `displayCommand` are the exact server-generated
preview; `upstream`, when present, is reconstructed only for the plan's
`127.0.0.1` listener.

```json
{
  "plan": {
    "id": "opaque-plan-id",
    "expiresAt": "2026-07-22T12:05:00Z",
    "spec": {
      "id": "LM-M-2",
      "role": "main",
      "runtime": "llamacpp",
      "backend": "metal",
      "modelId": "gemma4-gguf",
      "host": "127.0.0.1",
      "port": 9482,
      "device": "MTL0"
    },
    "argv": ["/safe/llama-server", "-m", "/safe/model.gguf", "--host", "127.0.0.1", "--port", "9482"],
    "displayCommand": "/safe/llama-server -m /safe/model.gguf --host 127.0.0.1 --port 9482",
    "upstream": "http://127.0.0.1:9482",
    "requestedPort": 9482,
    "warnings": [],
    "blockers": []
  }
}
```

`POST /g0litellama/v1/launches` accepts only `{ "planId": "..." }`. The plan
is single-use and revalidated before its exact cached `RunnerSpec` enters
`CreateAndStartRunner`. Accepted work returns `202`:

```json
{ "actionId": "action-id", "taskId": "task-id", "runnerId": "LM-M-2", "revision": 12 }
```

Unknown, expired, stale, changed, concurrently consumed, and already consumed
plan identities all return the same generic `409 launch_plan_stale` response so
capability existence is not disclosed.

LiteRT-LM plans for main and embedding runners freeze `backend`, `maxNumTokens`, `cache`, `cachePath`,
`cpuThreadCount`, `gpuDecodeStepsPerSync`, `speculativeDecoding`, `activationDataType`,
`visionBackend`, `audioBackend`, `thinking`, and `thinkingBudget`.
`upstreamDefaults` explicitly names settings left to LiteRT-LM.
`maxNumTokens` limits the context for main runners and the input length for native embedding runners.
GPU embedding plans accept the `vision-on-cpu` and `audio-on-cpu` profile options.
These options affect only the corresponding encoders present in the selected catalog model.
LiteRT-LM stores disk caches in its registry under the effective LiteRT-LM cache folder.
The deprecated `cachePath` field remains empty in current plans.
The deprecated `gpuDecodeStepsPerSync` field remains zero and uses the
upstream default. New explicit overrides of either control are rejected.
Restored legacy runner settings are normalized to these upstream defaults.
Existing model files and cache directories are preserved.
Explicit `cache=memory` requires the CPU backend. GPU and NPU plans must use
disk, no cache, or the upstream default.

Example managed GPU selection:

```json
{
  "runtime": "litert",
  "backend": "gpu",
  "role": "main",
  "modelId": "gemma4-litert",
  "offloadMode": "fit-to-memory",
  "optionOverrides": {"cache": "disk"},
  "customArgs": [],
  "removedDefaults": [],
  "portAuto": true,
  "port": 0
}
```

The private upstream model entry omits `gpu_decode_steps_per_sync` and `cache_dir`.

LiteRT boolean option overrides have three states. An absent override uses the
upstream default. `true` or `on` freezes true. `false` or `off` freezes false.
Profiles preserve explicit false values for thinking and speculative decoding.

`GET /g0litellama/v1/launch/profiles` returns `{ "profiles": [...] }`.
`POST /g0litellama/v1/launch/profiles` accepts one profile directly and returns
`{ "profile": ... }`; GPU profiles are returned and persisted with the
concrete verified device target rather than an empty runtime-default alias.
`POST /g0litellama/v1/launch/profiles/reset` accepts only `runtime`, `backend`,
`device`, and `role`, then returns `204`. `device` may be empty for CPU/LiteRT
profiles but is required for GPU profile keys.

`GET /g0litellama/v1/launch/recovery` inspects only the manager's fixed
configured/default ports. A plan response may additionally include one
`recovery` candidate for its server-validated `blockedPort`, including a manual
custom port; this performs one bounded inspection and does not add the port to
the fixed scan set. Candidates expose observable `port`, optional `pid`, full
`command`, `killable`/`reason`, and, only when killable, an opaque
`confirmationId` and `expiresAt`.

`POST /g0litellama/v1/launch/recovery/{confirmationId}` accepts no body and no
renderer-supplied port, PID, command, or process group. The identity is
single-use. The service revalidates the exact listener owner before graceful
termination, bounded escalation, and proof that both the original process and
listener are gone. Exact executable paths come only from installed/current
runners or a successfully consumed validated launch plan; an empty executable
allowlist fails closed.
Permission, stale confirmation, changed process, refusal, and residue failures
use structured errors without returning raw OS diagnostics.

### `GET /g0litellama/v1/status`

The top-level `runtime` object is compatibility status for the legacy default
LiteRT runtime. New clients should treat runner snapshots and role routes as
the primary lifecycle source of truth.

Returns:

```json
{
  "state": "available",
  "persistence": "sqlite",
  "backends": [
    { "backend": "cpu", "state": "available", "detail": "..." }
  ],
  "detail": "...",
  "runtime": {
    "state": "running",
    "executable": "/path/to/runtime",
    "version": "...",
    "modelId": "qwen35-08b-gguf",
    "modelFile": "models/...",
    "mode": "release",
    "logSequence": 42,
    "detail": "..."
  },
  "capabilities": {
    "multimodal": {
      "state": "available",
      "endpoint": "/g0litellama/v1/multimodal",
      "detail": "...",
      "imageBackends": ["cpu", "gpu"],
      "audioBackends": ["cpu", "gpu"]
    }
  }
}
```

The multimodal capability requires an eligible managed LiteRT main runner and
sealed application-managed evidence for its exact backend and model tuple.
Runner IDs have no special meaning. The runner must be running, launch-managed,
compatible, and either `healthy` or transiently `degraded`. Its target must
match its managed host and port.
The evidence must match the runner's model path, model ID, and executable.
The backend arrays contain only proven CPU, GPU, or NPU backends. A configured
legacy callback, diagnostic evidence, forged status, or mismatched evidence does
not advertise the capability.

The top-level `state` is derived from the reported runtime state with an
explicit ready allowlist:

| Runtime `state` | Top-level `state` |
| --- | --- |
| `running`, `external` | `available` |
| `starting` | `starting` |
| `created`, `stopped`, `exited`, `unavailable`, anything unrecognized | `unavailable` |

`starting` means the core is up but the runtime is not ready to serve
inference yet; clients should wait rather than treat it as ready or failed.
When no runtime status source is configured the top-level `state` stays
`available`. A backend is `available` only after a successful persisted live
model probe with a model and test time. Missing evidence is `unknown`.
Failed or incomplete evidence is `unavailable`. Runtime presence and
`/v1/models` aliases do not prove backend availability.

`runtime` is omitted when no runtime status source is configured.
`persistence` is `"sqlite"` when the shared command bus has a durable event
log and `"memory"` when startup fell back to in-memory state. The optional
`persistenceError` reports a sticky SQLite flush failure; while present, later
persistence operations fail.

### `GET /g0litellama/v1/hardware`

Returns a partial best-effort inventory. Missing or slow platform tools leave
unknown or empty fields instead of failing the whole request. Collection uses
the request deadline or a 15-second default deadline. The core reuses the
first completed scan until restart.

```json
{
  "os": "linux",
  "osVersion": "Ubuntu 24.04.2 LTS",
  "architecture": "amd64",
  "cpu": { "model": "AMD Ryzen 9", "logicalCores": 16 },
  "gpus": [
    {
      "id": "gpu-0",
      "name": "NVIDIA GeForce RTX 4060",
      "vendor": "NVIDIA",
      "kind": "discrete",
      "accelerators": ["cuda"],
      "cuda": {
        "driverSupportedVersion": "12.4",
        "driverSupportedMajor": 12,
        "driverSupportedSource": "nvidia-smi",
        "toolkitVersion": "13.0",
        "toolkitMajor": 13,
        "toolkitSource": "nvcc"
      }
    }
  ],
  "accelerators": [{ "id": "cpu", "state": "available", "source": "runtime" }]
}
```

### `GET /g0litellama/v1/backend-readiness`

Returns deterministic backend readiness records from current hardware inventory,
optional probe evidence, and separate operator overrides. Every record exposes
`detectedState`, `probeState`, `operatorOverride`, `effectiveState`, devices,
evidence metadata/time, and a stable `runtime/backend` key. State vocabulary is
`available`, `likely`, `missing`, `unsupported`, `unknown`, `degraded`, and
`blocked`. The report `revision` is the compare-and-swap token for overrides.
LiteRT CPU, GPU, and NPU remain `unknown` until a successful model-bearing live
inference probe exists. Hardware, runtime presence, aliases, and version output
do not prove LiteRT backend readiness.

```json
{
  "revision": 4,
  "backends": [{
    "key": "llamacpp/cuda",
    "runtime": "llamacpp",
    "backend": "cuda",
    "state": "degraded",
    "detectedState": "likely",
    "detectedDetail": "driver supports CUDA 12; toolkit CUDA 13.",
    "probeState": "missing",
    "probeDetail": "runtime probe failed",
    "probeMetadata": { "command": "llama-server --version" },
    "operatorOverride": "enabled",
    "effectiveState": "degraded",
    "devices": ["gpu-0 NVIDIA RTX"],
    "lastEvidenceAt": "2026-07-23T10:00:00Z",
    "reason": "Operator enabled this backend without working probe proof.",
    "sources": ["nvidia-smi:driver-cuda-12", "runtime-config:llamacpp/cuda13"]
  }],
  "doctorMessages": ["Rerun the CUDA probe after driver recovery."]
}
```

`doctorMessages` is omitted when empty. A configured failing runtime probe can
downgrade an otherwise likely backend to `missing`. CUDA readiness uses stable
backend key `cuda`; detected CUDA version details live in `metadata`.
Windows Intel or OpenVINO signals add an `llamacpp` / `openvino` candidate
record.

### `PATCH /g0litellama/v1/backend-overrides`

Accepts one known pair, `action` (`enable`, `disable`, or `clear`), and the
current readiness `revision`. The update atomically changes only the operator
override; stale revisions return `409`, unknown pairs/actions return `400`, and
probe command/output/model/time evidence is preserved. The shared operation
also attempts to commit a typed `backend:override` event. `stateRevision`
identifies that observable change when it succeeds and is omitted when the
config mutation committed but post-commit observation was unavailable. A
committed config mutation is never reported as failed. Manual enable affects
Launch visibility but never changes
failed/missing evidence into proven green.

```json
{ "runtime": "llamacpp", "backend": "cuda", "action": "disable", "revision": 4 }
```

```json
{ "runtime": "llamacpp", "backend": "cuda", "override": "disabled", "revision": 5, "stateRevision": 42 }
```

### `POST /g0litellama/v1/backend-probes`

Starts a cancellable `backendProbe` task from the release executable.
Use `managed` for authoritative LiteRT CPU, GPU, or NPU evidence. The application
selects the configured runtime executable, model file, and model ID. Callers
cannot supply a managed command or replace that tuple.

The desktop System buttons explicitly request LiteRT CPU and GPU checks, including when readiness is missing or stale.
`Run probes` sends `markFailed: false`; `Run and mark failed` sends `markFailed: true`.
Neither action requests NPU checks or supplies custom commands.
A missing selected runtime or configured main model fails the task.
These actions do not install runtimes, download models, or change operator overrides.

```json
{
  "managed": [{ "runtime": "litert", "backend": "gpu" }],
  "markFailed": true
}
```

Use `diagnostics` for arbitrary operator commands. The legacy `probes` field is
an alias for `diagnostics`. Diagnostic results remain in `runtimes`, but never
create backend readiness or capability evidence. The probe rejects
`build-all.sh`, `build-all.ps1`, `configure.sh`, and `configure.ps1` as commands.
The legacy build script names are also rejected.

```json
{
  "diagnostics": [{
    "runtime": "litert",
    "backend": "gpu",
    "command": ["/path/to/litert-lm", "--version"]
  }]
}
```

Managed results include the resolved executable and model paths, their SHA-256
digests, the model ID, the backend, and protocol `litert-run-v1`. The application
verifies the configured registry ID against the exact model file before inference.
If the registered model differs, the application deletes that registration and imports the requested file under the configured ID.
If the registration is absent, the application imports the requested file under that ID.
A successful probe retains the registration. Existing registry IDs never bypass exact-path verification.
The application seals the complete record
with a private HMAC key at `runtime-config/backends.json.evidence-key`.
Capability consumers reject unsealed, expired, changed, or mismatched evidence.
Evidence lasts 24 hours and rechecks both current file digests after restart.

```json
{
  "working": true,
  "command": "/path/to/litert-lm run gemma4-litert --backend=gpu --max-num-tokens=1024 --prompt=Reply with exactly G0LITELLAMA_PROBE_OK",
  "model": "/models/gemma-4-E2B-it.litertlm",
  "modelId": "gemma4-litert",
  "modelSha256": "<sha256>",
  "runtimeExecutable": "/path/to/litert-lm",
  "runtimeSha256": "<sha256>",
  "protocol": "litert-run-v1",
  "testedAt": "2026-08-08T10:00:00Z",
  "output": "G0LITELLAMA_PROBE_OK",
  "signature": "<hmac-sha256>"
}
```

Any failed authoritative probe clears earlier capability evidence. `markFailed`
also stores its failure as a diagnostic result. It stores failed diagnostic
output without making it authoritative.
Cancellation is task state only and does not mark a backend failed. Each command
has a two-minute default deadline.

Returns:

```json
{ "actionId": "action-id", "taskId": "task-id", "revision": 12 }
```

Cancel with `POST /g0litellama/v1/tasks/{id}/cancel`.

### Service listener and route readiness

In service file mode, `GET /g0litellama/v1/health` reports listener liveness.
`GET /g0litellama/v1/status` reports `available` when a role can serve inference.
Its `serviceRoutes` object maps each role to its `selected` and `active`
runner IDs when present. A listening core can have no active routes.
An explicit stopped reranking pin suppresses the automatic main-model
reranking fallback. Requests that identify a main model still target it.

### Benchmark lifecycle

`POST /g0litellama/v1/benchmarks` starts the complete built-in 24-document,
12-query synthetic retrieval dataset through one exact managed, running runner
whose health is `healthy` or transiently `degraded`:

```json
{ "runnerId": "rank-one", "role": "reranking" }
```

`role` is `main`, `embedding`, or `reranking`. Main and embedding require the
matching runner role. Reranking accepts either a dedicated reranking runner or
a main runner through the chat rerank adapter. For an embedding benchmark,
`format` accepts `plain` (the default) or `retrieval`. Optional `modelFamily`
accepts `qwen` or `gemma`. The core detects supported catalog model IDs when
this field is omitted. An unknown family permits plain text. Retrieval requires
a detected or explicit family. Invalid options return `400` before task creation.

Both formats use the same documents and questions. For the Qwen3 text embedding models, retrieval format prepends this instruction to each question.

```text
Instruct: Given a search query, retrieve relevant passages that answer the query
Query: {question}
```

For Qwen3-VL, both formats use the model's embedding template.
Retrieval places the task instruction in the query's system prompt. Documents use the model's default system prompt.
Gemma retrieval sends `title: {title} | text: {passage}` and
`task: search result | query: {question}`. A missing title uses `none`.
These formatting options apply to benchmark calls. A LiteRT main reranking benchmark uses `/v1/chat/completions` with
`reasoning_effort` and `max_completion_tokens`. A dedicated reranking
benchmark keeps the `/v1/rerank` path. Only one benchmark may run at a time.
A duplicate start returns `409 benchmark_active`. Accepted work returns `202`:

```json
{ "actionId": "action-id", "taskId": "task-id", "revision": 12 }
```

The task reports bounded progress with `completed`, `total`, `percent`, and a
short message. Main-model rankings accept JSON integers or digit-only decimal
strings, including mixed arrays. Rankings must contain every index once.
Partial rankings are never returned as final metrics. Cancel
through `POST /g0litellama/v1/tasks/{id}/cancel`. Stopping, restarting, or
closing the selected runner cancels its active benchmark. Upstream failures
produce one terminal failed task.

`GET /g0litellama/v1/benchmarks/{id}` returns the task and, only after a
successful completion, the typed result:

```json
{
  "task": { "id": "task-id", "kind": "benchmark", "status": "completed" },
  "result": {
    "taskId": "task-id",
    "report": {
      "runnerId": "rank-one",
      "role": "reranking",
      "durationMs": 1250,
      "throughput": 230.4,
      "throughputUnit": "docs/s",
      "p50Ms": 42,
      "p95Ms": 73,
      "hitAt1": 0.917,
      "recallAt3": 1,
      "mrr": 0.958,
      "ndcgAt10": 0.969,
      "cases": [{ "query": "What is the capital of France?", "relevantDocument": 0, "rank": 1 }]
    }
  }
}
```

Rerank throughput is documents per second; embedding throughput is texts per
second. Durations are milliseconds. The result contains exactly 12 case rows.
An embedding report includes `format` and `modelFamily`. The latter reports
`qwen`, `gemma`, or `unknown` for an unrecognized model in plain mode.
`GET /g0litellama/v1/benchmarks` returns the latest task/result for renderer
reload or reconnect. Completed results live only in memory for the life of the
Go service: a full service restart intentionally loses the result even if its
persisted terminal task remains.


### `GET/PATCH /g0litellama/v1/host-configuration`

`GET` returns effective process paths, saved next-start defaults, precedence,
active overrides, derived application paths, and restart evidence:

```json
{
  "applicationHome": {
    "current": "/Users/me/override-home",
    "savedNextStart": "/Users/me/.g0liteLLaMa",
    "source": "environment",
    "overrideActive": true,
    "restartRequired": true
  },
  "modelFolder": {
    "current": "/Volumes/current-models",
    "savedNextStart": "/Volumes/Model Store",
    "source": "config",
    "overrideActive": false,
    "restartRequired": true
  },
  "runtimeFolder": { "current": "/Volumes/Runtime Store", "savedNextStart": "/Volumes/Runtime Store", "source": "config", "overrideActive": false, "restartRequired": false },
  "liteRTCacheFolder": { "current": "/Users/me/.litert-lm", "savedNextStart": "/Users/me/.litert-lm", "source": "runtime default", "overrideActive": false, "restartRequired": false },
  "llamaCacheFolder": { "current": "/Users/me/.cache/huggingface/hub", "savedNextStart": "/Users/me/.cache/huggingface/hub", "source": "runtime default", "overrideActive": false, "restartRequired": false },
  "runtimeFolderFollowsApplicationHome": false,
  "database": { "path": "/Users/me/override-home/g0litellama.db", "source": "application home", "overrideActive": false },
  "liteRTRuntimes": { "path": "/Volumes/Runtime Store/litert-runtimes", "source": "runtime folder", "overrideActive": false },
  "llamaRuntimes": { "path": "/Volumes/runtimes", "source": "environment", "overrideActive": true },
  "backendConfig": { "path": "/Users/me/override-home/runtime-config/backends.json", "source": "application home", "overrideActive": false },
  "configPath": "/Users/me/.g0liteLLaMa/config.json"
}
```

During first-run desktop setup, the desktop session can use `GET` to read the initial paths.
Submit edits in the account request so the workspace starts with those paths.

`PATCH` accepts any combination of the five next-start path fields:

```json
{ "applicationHome": "/Users/me/New Home" }
```

```json
{ "modelFolder": "/Volumes/Model Store", "runtimeFolder": "/Volumes/Runtime Store" }
```

```json
{ "liteRTCacheFolder": "/Volumes/LiteRT Cache", "llamaCacheFolder": "/Volumes/llama.cpp Cache" }
```

The service saves the supplied fields in one atomic config replacement.
Use an absolute, dedicated, writable directory or a path with an existing writable parent.
The runtime folder must permit file execution.
Invalid paths return `400` with recovery guidance.
Saving leaves existing files in place and takes effect on the next start.
`LLAMA_RUNTIME_ROOT` overrides only `llamaRuntimes`.
`LITERT_LM_DIR` and `LLAMA_CACHE` override their respective cache folders.
Without a saved cache folder or an override, the app uses the runtime's own default.
`runtimeFolderFollowsApplicationHome` reports whether the next start derives the runtime folder from the application home.

### `GET /g0litellama/v1/models`

The core scans the effective model folder recursively. The response includes these fields.

- `modelFolder` gives the active directory on the core host.
- If the core cannot read the entire folder, `inventoryError` describes the scan failure.
- `inventory` lists files in that directory, including models without a compatible runtime.
- `suggestions` lists the built-in downloads the operator has kept and their installation states.
- `models` preserves the list for existing Setup and launch clients. It includes compatible local models.
- `defaultSetupModelIDs` identifies the first-run recommendations the operator has kept.

Every built-in entry reports `required: false`. Use `defaultSetupModelIDs` to identify the initial recommendations.
Inventory entries identify their location with `relativePath`.
Grouped entries list member paths and sizes in `files`.
An entry can report a `launchUnavailableReason` independently of its presence on disk.
The `managed` flag identifies entries eligible for the managed file actions.
An existing file without a matching download receipt remains available for discovery and launch.
The optional `julia-1-gguf` entry uses the `decision` role and the managed
llama.cpp runtime. It is available for individual download.

Returns:

```json
{
  "defaultSetupModelIDs": ["gemma4-litert", "qwen3-embedding-iq4-mungert", "qwen3-reranker-q4km"],
  "models": [
    {
      "id": "qwen35-08b-gguf",
      "repo": "unsloth/Qwen3.5-0.8B-GGUF",
      "filename": "Qwen3.5-0.8B-UD-Q8_K_XL.gguf",
      "targetPath": "models/llamacpp/main/Qwen3.5-0.8B-UD-Q8_K_XL.gguf",
      "runtime": "llamacpp",
      "role": "main",
      "variant": "UD-Q8_K_XL",
      "required": false,
      "source": "huggingface",
      "state": "missing",
      "sha256": "0123...",
      "bytesDownloaded": 0,
      "sizeBytes": 0,
      "lastError": "..."
    }
  ]
}
```

Known model states are `missing`, `present`, `downloading`, and `error`.
An entry with `companions`, such as a tokenizer or the EmbeddingGemma 2 projector,
downloads, checks, and deletes those files with the model. The entry is
`present` when the model and every companion are available and readable.
Optional `inputModalities` declares model/runtime inputs: `text`, `image`, `audio`, and `video`.
Omitted metadata implies no declared media capability.
This declaration does not prove hardware execution or a runtime's context capacity.
Optional `revision` pins the Hugging Face source revision used for model and companion downloads.
An omitted revision retains the existing `main` resolution behavior.
`source` reports the source used for the current attempt (`huggingface` or
`nextcloud`). `sha256` is the pinned expected digest. The downloader checks the file before publication.
An incomplete download fails. A conflicting existing file returns `409` during preflight.
The downloader reuses an existing file with the expected digest without taking ownership of it.
Present entries report `verification` as `verified` when every digest matches,
or `mismatch` when at least one differs. `actualSha256` appears only on a
mismatch and gives the first mismatching digest, in model then companion order.
A model with a mismatch stays usable. The app does not prove the origin of an
Unverified file.

### `POST /g0litellama/v1/models/download`

Request:

```json
{ "id": "qwen35-08b-gguf" }
```

Optional source selection:

```json
{
  "id": "qwen35-08b-gguf",
  "source": {
    "type": "nextcloud",
    "publicShareUrl": "https://nextcloud.example/s/share-token"
  }
}
```

`source.type` defaults to `huggingface`. Supported values are `huggingface` and
`nextcloud`. Nextcloud public share URLs must use `https` unless the host is
loopback, and must use the `/s/{share-token}` shape;
the share token is used only for in-memory Basic auth and is redacted from
errors and persisted model state. Download failures remove the `.part` file and
leave the catalog entry retryable. The `modelDownload` operation exposes
progress, cancellation, and the terminal task state.
Accepted HTTP work continues after renderer navigation, reload, or window hide;
full application Quit cancels it. A duplicate active download returns `409`.
Ordinary download failures remain `error` entries and can be retried.

Returns:

```json
{ "actionId": "action-id", "taskId": "task-id", "revision": 12 }
```

The route returns `202 Accepted`. Observe progress through
`GET /g0litellama/v1/tasks/{id}` and SSE; cancel through
`POST /g0litellama/v1/tasks/{id}/cancel`. Reload the catalog after terminal
state for final size, source, integrity, and error evidence.

### Hugging Face links

Both operations require an operator session.
Send a repository, tree, file, or download URL to `POST /g0litellama/v1/models/huggingface/resolve`.

```json
{"url":"https://huggingface.co/ggml-org/Julia-1-GGUF"}
```

The response contains the repository name, the resolved commit, and files with `path` and `sizeBytes`.
A file link also returns `selectedPath`. The core reads Hugging Face credentials from the environment.

Pass the returned commit and selected paths to `POST /g0litellama/v1/models/huggingface/download`.

```json
{"repo":"ggml-org/Julia-1-GGUF","revision":"28ada03933a77bd332c197dc86fc2cb24e43b8f9","paths":["Julia-1-Q8_0.gguf"],"role":"decision"}
```

The optional role defaults to `main`. The endpoint accepts files independently of runtime compatibility.
Files from different commits occupy separate directories. Partial selections from different revisions cannot combine into a model.
It returns `202` with the usual task receipt. Use the task ID to follow progress or cancel the transfer.
Existing destination files are preserved. Refresh the inventory to see completed files.

### `POST /g0litellama/v1/models/dismiss`

Send a built-in model ID to dismiss its suggestion for this application home.

```json
{ "id": "qwen3-vl-reranker-2b-gguf" }
```

Success returns `204` with an empty body, including when the operator already dismissed the suggestion.
Dismissal persists across restarts. It removes the suggestion from recommended downloads and preserves existing model files and runners.
The inventory continues to list files on disk. A direct download with the same catalog ID remains available.
An unknown catalog ID returns `404`. Catalog IDs are case-sensitive.
Observers receive a `models:dismiss-suggestion` action with the dismissed ID.

### `POST /g0litellama/v1/models/delete`

Request:

```json
{ "confirm": "DELETE MODELS", "ids": ["gemma4-litert"] }
```

Deletes unchanged files with application download receipts under the configured model root. It rejects
unknown IDs, paths outside the model root, directories, missing confirmation,
and active managed runners. Placeholder files such as `models/README.md` are
preserved. Deleted entries refresh to `state: "missing"`.

Returns:

```json
{ "models": [{ "id": "gemma4-litert", "state": "missing" }] }
```

### `POST /g0litellama/v1/maintenance/reset`

Request:

```json
{ "confirm": "RESET APP STATE" }
```

Factory reset clears the shared command-bus state, persisted actions/events,
snapshots, tasks, settings, the runner registry, and `runtime-config/backends.json`.
It removes registered runners from the live core and preserves a boot-configured
external upstream. Model files and runtime folders stay on disk. SQLite-backed
runs clear the open database through store APIs. The route rejects missing
confirmation and active managed runners.

Returns:

```json
{ "cleared": ["app state", "runtime-config/backends.json"] }
```

### Runtime Install Endpoints

The core installs, selects, and deletes managed runtimes under the configured runtime folder.
`LLAMA_RUNTIME_ROOT` overrides the folder that discovery and launch use for llama.cpp.

`GET /g0litellama/v1/runtime-installs` returns platform-aware LiteRT-LM and
llama.cpp candidates:

```json
{
  "uvState": "first-install",
  "candidates": [
    {
      "key": "macos-arm64",
      "kind": "llamacpp",
      "backend": "metal",
      "platform": "darwin/arm64",
      "version": "b12774",
      "releaseVersion": "v1.1.0",
      "updateState": "not-installed",
      "label": "llama.cpp macOS Apple Silicon",
      "targetFolder": "llama-runtimes/llama-macos-arm64",
      "sourceUrl": "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-macos-arm64.tar.gz",
      "sha256": "<pinned release asset digest>",
      "installed": false,
      "selected": false,
      "recommended": true,
      "missingPrerequisites": []
    }
  ]
}
```

LiteRT-LM candidates use `sourcePackage`, currently `litert-lm==0.20.0`.
Installation pins `litert-lm`, `litert-lm-api`, and `litert-lm-builder` to
`0.20.0`. The `uv` invocation selects Python `3.14.10` for compatible wheels.
Candidates exist only where the API wheel exists: macOS arm64,
Linux amd64/arm64, and Windows amd64. Each install creates one immutable
generation under `litert-runtimes/.generations/<candidate>/`. `uv` creates its
tool and launcher directly in that final generation. The installer validates
the CLI and all three component versions, then writes a completion receipt.
One atomic `.selected` replacement activates the generation. Failure or
pre-activation cancellation preserves the previous generation and selection.
Cancellation after activation returns success.

The install uses `uv` on `PATH`, then a managed copy under `<runtime folder>/uv/0.13.10`.
If neither exists, it verifies and extracts the pinned Astral release before running it.
The `uvState` values are `path`, `managed`, and `first-install`, in that lookup order.
`first-install` means the next LiteRT-LM install downloads `uv`.
The candidate does not list `uv` as a missing prerequisite.
A failed download fails the runtime task and names the manual `uv` installation option.

The list marks at most one candidate per runtime as `recommended`.
LiteRT-LM uses the host candidate. llama.cpp uses detected readiness in the order `metal`, `cuda13`, `cuda12`, `gpu`, `vulkan`, `cpu`.
CUDA 13 requires a driver that supports CUDA 13. Probe results and operator overrides do not determine the recommendation.
Listing and selection repeat the version validation. A stale runtime directory
reports `installed: false`, `selected: false`, `updateState: "update-needed"`,
and a `diagnostic`; it cannot become the managed default.
A malformed or version-incompatible completion receipt makes its selected LiteRT generation unavailable, with a diagnostic.
Its failure does not prevent listing unrelated runtime candidates or discovering llama.cpp launch choices.
Listing preserves the selection marker; selection and execution retain strict generation validation.
Filesystem errors, cancellation, and invalid selection markers still fail listing.

The managed 0.20.0 installer validates pinned official module hashes and
writes an integrity receipt for the unchanged files.
The receipt binds the normal engine, embedding engine, CLI configuration,
server lifecycle, and embedding handler to their verified upstream source revision.
The source revision applies only to the six checked Python files.
A source, version, or receipt mismatch blocks selection.
The legacy identity keys `patchedEngine` and `compatibilityReceipt` remain
for wire compatibility. They now identify the unchanged upstream engine and
its integrity receipt, respectively; they do not imply patch application.
This mechanism never changes caller-supplied executables or unrelated files.

`platform` is the filtered Go OS/architecture pair. `version` is the pinned
LiteRT-LM package version or the pinned llama.cpp build tag.
For llama.cpp, `releaseVersion` gives the stable version associated with the build tag.
`updateState` is `not-installed`, `update-needed`, or `current`. An installed
llama.cpp runtime without the current release marker reports `update-needed`
and stays usable until it is reinstalled.

Every llama.cpp candidate pins the same upstream build, currently `b12774`. Each
candidate records the exact asset URL and the GitHub SHA-256 asset digest.
Installs run no release lookup. They download the pinned archives, verify each
digest, extract through a temporary directory, write the
`.g0litellama-llama-release` marker, then move the tree under
`llama-runtimes/<folder>`. CUDA candidates also install the matching official
`cudart` archive. Linux `cudart` archives unpack into their own directory, so
the installer moves their libraries next to `llama-server`. Windows OpenVINO
installs also fetch the matching official OpenVINO wheel and copy only
`openvino/libs` beside `llama-server.exe`. Linux OpenVINO archives already
bundle the OpenVINO libraries.

Pinned llama.cpp targets:

| Host | Backends |
| --- | --- |
| macOS arm64, amd64 | Metal |
| Windows amd64 | CPU, CUDA 12.4, CUDA 13.5, Vulkan, OpenVINO, SYCL, ROCm 10.0 |
| Windows arm64 | CPU, CUDA 13.5, OpenCL Adreno |
| Linux amd64 | CPU, CUDA 12.8, CUDA 13.5, Vulkan, OpenVINO, SYCL FP16, SYCL FP32, ROCm 10.0 |
| Linux arm64 | CPU, CUDA 13.5, Vulkan, Snapdragon |

Linux archives are the official Ubuntu builds. They need a compatible glibc and
the GPU driver stack for the chosen backend.
CUDA 13.5 candidates use new folders. Existing CUDA 13.4 installations remain discoverable for launches.
A checksum, network, archive, or uv error does not update `.selected`.
After replacement commits, obsolete backup cleanup failure does not fail or
roll back the install. The returned and subsequently listed candidate exposes
the original cleanup warning in `diagnostic`. After restart, the remaining
backup directory provides a durable warning with its directory name. No
separate installer manifest or diagnostic store exists.

Install route:

```text
POST /g0litellama/v1/runtime-installs/{key}/install
```

Returns an action/task response. The task kind is `runtimeInstall`; cancel with
`POST /g0litellama/v1/tasks/{id}/cancel`. A second install or delete for the
same runtime state path returns `409` while the first operation is active.

For llama.cpp, progress identifies the current archive, transferred bytes, and installation phase.
When the transfer length is available, the task reports a percentage.
`progress.indeterminate` marks work with no measurable percentage, including extraction.
Terminal success marks the completed installation.

```json
{ "actionId": "action-id", "taskId": "task-id", "revision": 12 }
```

Select route:

```text
POST /g0litellama/v1/runtime-installs/{key}/select
```

Select writes the runtime root `.selected` marker for an installed candidate and returns:

```json
{ "candidate": { "key": "macos-arm64", "selected": true } }
```

Delete route:

```text
DELETE /g0litellama/v1/runtime-installs/{key}
```

Request body:

```json
{ "confirm": "DELETE RUNTIME" }
```

Delete requires the confirmation string, removes only the candidate target
folder under `litert-runtimes/` or `llama-runtimes/`, clears `.selected` only
when it points at that folder, and returns an action/task response. The task
kind is `runtimeDelete`. Active managed runners return `409 Conflict`; stop
them first.

### Runner Endpoints

Runner roles are `main`, `embedding`, `reranking`, and `decision`.
Decision runners require managed llama.cpp with a GGUF that reports `decisions`
under `architecture.output_modalities` for the configured model ID.

Runner runtimes currently used by the supervisor: `litert`, `llamacpp`.

Runner backends accepted by create and patch requests: `cpu`, `gpu`, `npu`,
`metal`, `vulkan`, `cuda`, `cuda12`, `cuda13`, `openvino`, `sycl`.

For managed llama.cpp runners, optional `device` records the exact runtime
device selected from that executable's `--list-devices` output. CUDA, SYCL,
Vulkan, and Metal values are passed to llama.cpp's `--device`. OpenVINO uses
`OPENVINO0` for llama.cpp's device and the stored target (`CPU`, `GPU`,
`GPU.<index>`, or `NPU`) as runner-local `GGML_OPENVINO_DEVICE`; unavailable
OpenVINO targets that silently fall back to CPU are omitted from verified launch choices.

Managed runner `port` and runtime control `runtimePort` values must be TCP
ports in the range `1..65535`. An external runner with an explicit `upstream`
may omit its metadata port.

`GET /g0litellama/v1/runners` returns:

```json
{
  "runners": [
    {
      "id": "LM-M-1",
      "runtime": "llamacpp",
      "role": "main",
      "backend": "metal",
      "device": "MTL0",
      "executable": "/path/to/llama-server",
      "version": "...",
      "modelPath": "models/...",
      "modelId": "qwen35-08b-gguf",
      "host": "127.0.0.1",
      "port": 9482,
      "launch": true,
      "verbose": false,
      "state": "running",
      "pid": 24037,
      "command": ["llama-server", "..."],
      "capabilities": { "chat": "true" },
      "lastError": "...",
      "logSequence": 42,
      "detail": "...",
      "health": "healthy",
      "lastHealthCheck": "2026-07-10T05:05:00Z",
      "healthFailures": 0,
      "restartPolicy": "never",
      "restartAttempts": 0
    }
  ],
  "routes": {
    "main": "LM-M-1",
    "embedding": "LM-E-1",
    "reranking": "LM-R-1",
    "decision": "LM-D-1"
  }
}
```

The response's `routes` object lists active inference targets. Its
`selectedRoutes` object lists explicit selections, including stopped or
unavailable runners. The projection reports `serviceMode: true` when a service
file is loaded. In that mode a selected runner keeps its
role pinned while stopped. A different runner can still serve its targeted
endpoint. A file-sourced runner includes `sourcePath` and reports `autostart`
when enabled. Its environment is private to the definition endpoint and
the child process.

A ready Decision runner reports `capabilities.decisions` as the string `"true"`.
The capability map uses `input:text`, `input:image`, `input:audio`, and `input:video`
for advertised inputs and `output:text` for an additional advertised text output.

Public runner snapshots omit the internal `upstream` URL. Their `command`
array is a diagnostic preview only: every HTTP(S) argument or flag value and
every secret flag or environment value is replaced with `[REDACTED]`. The
controller retains the original command server-side. Public status, runner,
state, and event diagnostics also replace `lastError` or `detail` values that
contain transport URLs or credentials with `[REDACTED]`; internal controller
state retains the original text.

`implicit: true` identifies the default headless compatibility runner when no external upstream was configured.
Setup counts this entry after its health check confirms an external runner.

`firstHealthyAt` records when a managed runner first passed a health check.
The registry retains the timestamp across core restarts. Removing the runner
or performing a factory reset clears it with the runner.

`POST /g0litellama/v1/runners` request:

```json
{
  "id": "LM-M-1",
  "runtime": "llamacpp",
  "role": "main",
  "backend": "metal",
  "device": "MTL0",
  "executable": "/path/to/llama-server",
  "modelPath": "models/llamacpp/main/model.gguf",
  "modelId": "qwen35-08b-gguf",
  "host": "127.0.0.1",
  "port": 9482,
  "launch": true,
  "upstream": "http://127.0.0.1:9482",
  "command": ["llama-server", "--model", "..."],
  "commandLine": "llama-server --model ...",
  "huggingfaceToken": "hf_...",
  "verbose": false,
  "restartPolicy": "on-failure"
}
```

Returns `201`:

```json
{ "runner": { "id": "LM-M-1", "state": "stopped" } }
```

The `runner` object uses the runner snapshot shape above.

For managed LiteRT runners (`"runtime": "litert"`, `"launch": true`), omitted
`executable` and `modelPath` values default to the selected LiteRT runtime and
default LiteRT model under the configured model folder. The same defaults
apply when `PATCH` changes an external LiteRT runner to `"launch": true`.
Explicit request values always win.

Managed LiteRT main runners expose the same effective `litert` object as a
launch plan. The supervisor writes its model config with mode `0600` in a
private per-runner runtime directory. It passes that directory through
the plan's exact `--config` argument. It reuses identical config bytes on
restart and removes the directory on runner close. A native `.litertlm` embedding runner uses the same configuration lifecycle.
A legacy `.tflite` embedding runner has no `litert` object.
The supervisor writes its legacy embedding server script into a private directory
and removes that directory on runner close; see LiteRT embedding runner. LiteRT-LM does not
serve native reranking. A dedicated managed LiteRT reranking runner is rejected;
`/v1/rerank` uses the selected main runner adapter. External runners remain
valid when `launch` is false and `upstream` is explicit.

Managed LiteRT creation, update, launch, and registry restore reject explicit
`cache=memory` settings on GPU or NPU. The error directs callers to disk, no
cache, or the upstream default. CPU memory cache remains valid.

Registry restore discards only prior supervisor-owned `--config` arguments.
It rebuilds the command with the current runtime root and preserves other args.
Registry restore clears deprecated GPU decode and custom cache-directory settings.
New explicit values are rejected because upstream does not support those controls.

For external runners (`"launch": false`), `upstream` must be an absolute
`http` or `https` URL with a scheme and host. Invalid external upstreams return
`400` and are not stored.

> **Trust boundary.** The caller-supplied `executable`, `command`, and
> `commandLine` fields on `POST /g0litellama/v1/runners` (and the subsequent
> `.../start` and `.../restart` actions) are passed through to the operating
> system and executed as-is. Any authenticated operator can launch commands with the privileges of the core process.
> The default bind is loopback. Traffic is unencrypted without a TLS proxy or a tunnel.
> See the "Security / trust boundary" note in `README.md`.

`restartPolicy` is `never` by default. `on-failure` is valid only for managed
(`launch: true`) runners; it uses a finite retry budget and bounded backoff.
`PATCH /g0litellama/v1/runners/{id}` accepts the same fields as runner create,
except `device`, `launch`, `commandLine`, `huggingfaceToken`, and `verbose` are
nullable patch fields. Returns:

```json
{ "runner": { "id": "LM-M-1" } }
```

### Service file runner edits

These routes require an operator session and a loaded service file.
Use [the service configuration contract](docs/headless-service.md#json-fields)
for the `definition` object. Responses carry `Cache-Control: no-store`.

- `GET /g0litellama/v1/runners/{id}/file-definition` returns `{path, definition}` for the locked preview.
- `POST /g0litellama/v1/runners/{id}/file-definition` returns `{path, revision, definition}`. Each unlock issues a new opaque revision for this session, runner, and file snapshot. It supersedes the previous unlock for this pair.
- `PUT /g0litellama/v1/runners/{id}/file-definition` takes `{revision, definition}` and returns `200 {}` after saving. Every successful save relocks the entry, even when its bytes stay the same. Keep the runner ID unchanged. Stop the runner before saving.
- `DELETE /g0litellama/v1/runners/{id}/file-definition` revokes the current session's unlock for this runner and returns `204`.
- A missing or superseded unlock returns `409 service_file_locked`. A changed file returns `409 service_file_conflict`. Unlock again before retrying either conflict. A running runner returns `409 runner_locked`.
- If the atomic exchange catches a concurrent edit, the conflict message gives the recovery path. Reconcile the submitted file and the displaced file before restarting or retrying. See [file ownership and editing](docs/headless-service.md#file-ownership-and-editing).
- Invalid definitions return `400`. Reads and unlocks for missing file-sourced entries return `404`. An unwritable file or failed replacement returns `500 service_file_write_failed`. The previous live definition remains in place.

The ordinary runner update, close, and public registry replacement paths
cannot alter a file-owned definition. Start, stop, restart, targeted inference,
and explicit role selection still use their normal routes.

Runner action endpoints:

```text
POST /g0litellama/v1/runners/{id}/start
POST /g0litellama/v1/runners/{id}/restart
POST /g0litellama/v1/runners/{id}/stop
POST /g0litellama/v1/runners/{id}/close
```

`start` dispatches native `runner:start` and returns action/task metadata:

```json
{ "actionId": "action-id", "taskId": "action-id", "revision": 12 }
```

`restart`, `stop`, and `close` also use the application-owned task operation
while preserving this synchronous runner response:

```json
{ "runner": { "id": "LM-M-1", "state": "running" } }
```

`POST /g0litellama/v1/runners/{id}/route` request:

```json
{ "role": "main" }
```

Returns the updated runner snapshot.

Runner snapshots are live observation, not durable intent. Their `state` is
one of `created`, `external`, `starting`, `running`, `stopped`, `exited`, or
`unavailable`. A restored runner with an invalid definition or missing managed
executable/model remains inspectable as `unavailable`; `lastError` and
`detail` explain the restore failure. `health` is `unknown`, `healthy`,
`degraded`, or `failed`; `lastHealthCheck` and `healthFailures` report the
bounded `/v1/models` probe evidence. `restartPolicy` and `restartAttempts`
report managed-runner recovery evidence.

Public status, runner, state, and event responses never serialize the computed
upstream URL. The server retains it internally for proxy resolution; request
contracts may still accept an external upstream where documented. Host and
port remain visible runner configuration evidence. Public `lastError` and
`detail` diagnostics that contain transport URLs or credentials are replaced
with `[REDACTED]`; internal diagnostics remain unchanged.

### Concrete Runner Inference

```text
POST /g0litellama/v1/runners/{id}/chat/completions
POST /g0litellama/v1/runners/{id}/embeddings
POST /g0litellama/v1/runners/{id}/rerank
POST /g0litellama/v1/runners/{id}/systemone
```

These typed routes send inference JSON to one exact runner.
They do not read or change `runners.routes`, and renderer input cannot override
the upstream URL, executable, host, port, query string, or fixed upstream path.
The server removes `Authorization`, `Proxy-Authorization`, and `Cookie` before
dialing the runner. There is no generic concrete-runner proxy route.

Only registered, launch-managed (`launch: true`), `running` runners with
`healthy` or transiently `degraded` health and a valid upstream are eligible.
The supervisor keeps transiently degraded runners running until the configured
failure threshold makes them unavailable. Chat requires role `main`; embeddings
requires `embedding`; rerank accepts `reranking` or `main`. System One requires
role `decision` and an advertised decision capability. A main runner uses
the existing chat-based rerank adapter, including its retrieval/ranking
semantics. Resolution errors are structured JSON:

| Condition | Status | Code |
| --- | --- | --- |
| Missing ID | `404` | `runner_not_found` |
| External runner | `409` | `runner_external` |
| Incompatible role | `409` | `runner_incompatible` |
| Listener origin, loopback alias, or recursive native target | `409` | `runner_self_route` |
| Non-running runner | `503` | `runner_stopped` |
| Unknown or failed health, or invalid upstream | `503` | `runner_unready` |

Requests are one JSON object, must include the `application/json` media type
(optional media parameters are accepted).
Chat and rerank requests are capped at 1 MiB. Embedding and decision requests permit 32 MiB.
Missing or
different media types return `415`. Redirects are rejected. Non-stream
responses are capped at 1 MiB and must be a JSON object or array. Targeted
proxy requests wait at most 30 seconds for response headers without imposing a
deadline on a streaming body. The main-runner rerank adapter instead has a
two-minute response-header and whole-generation deadline. Upstream transport, redirect, non-success status,
malformed-response, and oversized-response failures return structured `502`
with code `runner_upstream_error` without exposing the target or upstream
response body. This mapping applies before a streaming response is exposed.
Transparent `/v1/*` routes retain their prior transport. The global
main-model rerank adapter shares this bounded client, its two-minute
response-header and whole-generation deadlines, and its 1 MiB response cap, but keeps
OpenAI-shaped error bodies.

Only chat honors `"stream": true`. It preserves the upstream
OpenAI-compatible SSE chunks and backpressure, and request cancellation closes
the upstream request. Embeddings and rerank remain bounded non-stream JSON even
if their input contains a `stream` field. System One rejects a request to stream.

For a concrete LiteRT runner, chat maps the interactive compatibility fields
before forwarding. It maps `thinking` to `reasoning_effort`, and it maps
`max_tokens` to `max_completion_tokens`. It forwards `temperature`, `top_p`,
`top_k`, `seed`, `tools`, `tool_choice`, `response_format`, and other raw
fields. Concrete llama.cpp chat requests remain unchanged. Global
`/v1/chat/completions` proxy traffic remains byte-transparent.

### `POST /g0litellama/v1/multimodal`

Request:

```json
{
  "runnerId": "main-litert",
  "prompt": "Describe this image.",
  "modelId": "gemma4-litert",
  "backend": "gpu",
  "visionBackend": "gpu",
  "audioBackend": "cpu",
  "maxNumTokens": 256,
  "topK": 40,
  "topP": 0.95,
  "temperature": 0.7,
  "seed": 1,
  "preset": "default",
  "noTemplate": false,
  "filterChannelContentFromKvCache": false,
  "enableSpeculativeDecoding": "",
  "cache": "",
  "verbose": false,
  "fromHuggingFaceRepo": "",
  "huggingfaceToken": "hf_...",
  "attachments": [
    {
      "name": "image.png",
      "mimeType": "image/png",
      "dataBase64": "..."
    }
  ]
}
```

When present, `runnerId` selects one registered, managed, running LiteRT main
runner whose health is `healthy` or transiently `degraded`. The server always
calls that runner's fixed `/v1/chat/completions` path. Renderer input cannot
select an upstream URL or path. Listener origins, loopback aliases on the listener port, and recursive
native targets return `409` before any targeted dial. The server converts image
and audio attachments to OpenAI-compatible message parts and returns the first
assistant message as `text`. The configured legacy `MultimodalRunner` receives
the legacy one-shot request when `runnerId` is omitted. It also receives the
request when the runner controller is absent or the named runner is not found.
Every other concrete-runner error is returned without legacy fallback. Legacy
one-shot runtime options remain accepted for compatibility but do not replace
a selected runner's immutable launch configuration.

Returns:

```json
{
  "text": "A concise description.",
  "detail": "..."
}
```

Limits: request body is capped at 10 MiB; each decoded attachment is capped at
7 MiB, and at most 16 attachments are accepted per request. The attachment cap is chosen so one maximum-size attachment fits inside
the JSON body cap after base64 expansion and normal request overhead. Direct
HTTP and WebSocket `api.request` use the same multimodal caps, statuses, and
structured JSON error body: malformed JSON, malformed base64, missing prompt,
missing `runnerId` without a legacy runner, or oversized decoded attachments
return `400`. JSON bodies
above 10 MiB return `413`. Missing runners return `404`. External,
incompatible, self-recursive, or non-LiteRT runners return `409`. Non-running
runners, and runners with `unknown` or `failed` health, return
`503`. Runner inference failures return `502`. A
configured legacy runner handles missing runners instead of returning `404`.

## Action, State, Events, Tasks, Settings

These endpoints expose the shared command bus to API clients.

### `POST /g0litellama/v1/actions`

Request:

```json
{
  "id": "optional-action-id",
  "type": "ui:select-tab",
  "source": "api",
  "correlationId": "optional-correlation-id",
  "parentId": "optional-parent-id",
  "time": "2026-06-25T12:00:00Z",
  "payload": { "tab_id": "chat" }
}
```

If `id` is empty, the server generates one. If `source` is empty, the server
sets it to `api`. If `time` is empty, the command bus fills it.

Returns:

```json
{
  "actionId": "optional-action-id",
  "taskId": "task-id-for-task-actions",
  "revision": 12
}
```

`taskId` is present when an action creates or updates task-backed work.

Chat rename, close, and update actions require the session's
`expectedRevision`. A stale value returns structured `409` with code
`revision_conflict`; it does not append an event or mutate state. For a narrow
`chat:update-session`, `assistantIndex` is validated against the effective
canonical message list, including when `messages` is omitted from the payload.

`/actions` accepts only the documented public types below. It requires an
object payload with the documented shape, rejects unknown payload fields and
invalid IDs, enums, or numeric bounds, and returns structured `400`
`bad_request` before dispatching invalid actions. `projection:refresh` remains
internal-only. `runners:registry-set` is normally emitted with source `system`
by runner-controller persistence, but its documented payload is validated when
submitted through `/actions`.

Known action sources:

```text
tui
api
task
openai-proxy
system
```

Known action types and payloads:

`ActionEnvelope.type` selects the `payload` shape. The `payload` object does
not repeat the type field, so OpenAPI documents the relationship as a parent
envelope discriminator rather than a formal payload-local discriminator.

| Type | Payload |
| --- | --- |
| `chat:new-session` | `{ "label": "optional", "thinking": false }` |
| `chat:select-session` | `{ "id": "session-id" }` |
| `chat:rename-session` | `{ "id": "session-id", "expectedRevision": 7, "label": "New label" }` |
| `chat:close-session` | `{ "id": "session-id", "expectedRevision": 7 }` |
| `chat:update-session` | `{ "id": "session-id", "expectedRevision": 7, "runnerId": "LM-M-1", "messages": [ { "role": "user", "content": "Hello", "status": "final" } ], "systemPrompt": "...", "targetRole": "main", "temperature": 0.7, "topP": 0.95, "topK": 40, "seed": 1, "maxTokens": 512, "stream": true, "thinking": false, "reasoningEffort": "none", "draft": "...", "thinkingText": "...", "showThinking": true, "scrollOffset": 0, "scrollPinned": true, "busy": false, "status": "idle", "assistantIndex": -1 }`; fields other than `id` and `expectedRevision` may be omitted and then remain unchanged. `reasoningEffort` accepts empty, `none`, `minimal`, `low`, `medium`, `high`, or `xhigh`. |
| `ui:select-tab` | `{ "tab_id": "install" }`; root workspace IDs are `install`, `setup`, `wizard`, `dashboard`, `chat`, and `runners`. |
| `wizard:state` | `{ "profile": { "runtime": "llamacpp", "backend": "openvino", "device": "GPU.0", "role": "main", "modelId": "model-id", "variant": "llama-openvino", "offloadMode": "fit-to-memory", "optionOverrides": {}, "customArgs": [], "removedDefaults": [] }, "resetProfile": false }`; `resetProfile: true` deletes only the selected runtime/backend/device profile while retaining the supplied defaults as the last active wizard state. Legacy top-level runtime/backend/role fields remain accepted. |
| `settings:update` | `{ "chatDefaults": { "targetRole": "main", "stream": true, "thinking": false }, "wizardDefaults": { "runtime": "litert", "backend": "cpu", "device": "", "role": "main", "modelId": "...", "variant": "...", "offloadMode": "fit-to-memory", "optionOverrides": {}, "customArgs": [], "removedDefaults": [] }, "wizardProfiles": [], "ui": { "activeTab": "chat" } }`; all top-level sections and fields are optional. Invalid role/runtime/backend values return structured `bad_request`. |
| `proxy:request-start` | `{ "method": "POST", "path": "/v1/chat/completions", "role": "main" }` |
| `proxy:response-chunk` | Replay-compatible legacy payload: `{ "correlationId": "...", "dataBytes": 2048, "index": 0, "truncated": true }`. New streamed responses do not emit chunk actions. |
| `proxy:response-end` | `{ "correlationId": "...", "statusCode": 200, "contentType": "text/event-stream", "totalBytes": 4096, "chunkCount": 12 }`; response bytes are omitted so full chunks or model responses are not persisted. |
| `proxy:response-error` | `{ "correlationId": "...", "error": "..." }` |
| `runner:start` | `{ "runnerId": "LM-M-1" }`; creates a `runnerStart` task, schedules runner start, then records task completion, failure, or cancellation. |
| `task:create` | `{ "taskId": "optional-task-id", "parentId": "optional-parent-id", "kind": "runnerStart", "status": "running", "statePath": "runners.LM-M-1.start", "summary": "...", "message": "..." }`; runtime installer routes also create `runtimeInstall` and `runtimeDelete` tasks; backend probe routes create `backendProbe` tasks; model downloads create `modelDownload` tasks. |
| `task:progress` | `{ "taskId": "task-id", "progress": { "percent": 50, "completed": 6, "total": 12, "message": "..." }, "message": "..." }` |
| `task:complete` | `{ "taskId": "task-id", "summary": "...", "message": "..." }` |
| `task:fail` | `{ "taskId": "task-id", "error": "...", "message": "..." }` |
| `task:cancel` | `{ "taskId": "task-id", "message": "..." }` |
| `runners:registry-set` | `{ "registry": { "version": 1, "runners": [], "routes": {} } }`; normally system-emitted when runner-controller persistence records durable intent and selected routes. Runner ports must be `1` through `65535`. It can appear in persisted events or SSE; Public `/actions` accepts this type only outside service file ownership. |
| `projection:refresh` | Internal-only. Public `/actions` dispatch rejects it. Payload: `{ "runners": { "runners": [], "routes": {} }, "models": { "models": [] }, "runtime": { "state": "running" } }` |
| `backend:override` | Internal-only. Public `/actions` dispatch rejects it. Payload: `{ "runtime": "llamacpp", "backend": "cuda", "override": "disabled", "configRevision": 5 }`; emitted only after the shared override service commits the config write. |
| `models:dismiss-suggestion` | The dismissal route emits `{ "id": "model-id" }`. Public `/actions` rejects this internal action. |

`proxy:*` actions are normally emitted by the observing proxy, not manually.

### `GET /g0litellama/v1/state`

Returns the current app state projection:

```json
{
  "revision": 12,
  "viewport": { "width": 247, "height": 68 },
  "runners": {
    "runners": [
      {
        "id": "main-llama",
        "runtime": "llamacpp",
        "role": "main",
        "backend": "cpu",
        "modelId": "qwen35-08b-gguf",
        "launch": true,
        "verbose": false,
        "state": "running"
      }
    ],
    "routes": { "main": "main-llama" }
  },
  "runnerRegistry": {
    "version": 1,
    "runners": [
      {
        "id": "main-llama",
        "runtime": "llamacpp",
        "role": "main",
        "backend": "cpu",
        "executable": "/path/to/llama-server",
        "modelPath": "models/llamacpp/main/model.gguf",
        "modelId": "qwen35-08b-gguf",
        "host": "127.0.0.1",
        "port": 9482,
        "launch": true,
        "command": ["llama-server", "--model", "..."],
        "verbose": false
      }
    ],
    "routes": { "main": "main-llama" }
  },
  "models": {
    "models": [
      {
        "id": "qwen35-08b-gguf",
        "repo": "unsloth/Qwen3.5-0.8B-GGUF",
        "filename": "Qwen3.5-0.8B-UD-Q8_K_XL.gguf",
        "targetPath": "models/llamacpp/main/Qwen3.5-0.8B-UD-Q8_K_XL.gguf",
        "runtime": "llamacpp",
        "role": "main",
        "required": false,
        "state": "missing"
      }
    ]
  },
  "runtime": {
    "state": "running",
    "modelId": "qwen35-08b-gguf"
  },
  "chat": {
    "version": 1,
    "sessions": {
      "session-id": {
        "id": "session-id",
        "revision": 7,
        "label": "Chat 1",
        "source": "tui",
        "runnerId": "LM-M-1",
        "messages": [
          { "role": "user", "content": "Hello", "status": "final" },
          { "role": "assistant", "content": "Hi", "status": "final" }
        ],
        "draft": "next prompt",
        "systemPrompt": "Be concise.",
        "targetRole": "main",
        "temperature": 0.7,
        "topP": 0.95,
		"topK": 40,
		"seed": 1,
        "maxTokens": 512,
        "stream": true,
        "thinking": true,
		"reasoningEffort": "high",
        "thinkingText": "reasoning tokens",
        "showThinking": true,
        "scrollOffset": 0,
        "scrollPinned": true,
        "busy": false,
        "status": "idle",
        "assistantIndex": -1,
        "createdAt": "2026-06-25T12:00:00Z",
        "updatedAt": "2026-06-25T12:00:00Z"
      }
    },
    "activeSessionId": "session-id"
  },
  "wizard": {
    "runtime": "llamacpp",
    "backend": "metal",
    "role": "main",
    "optionOverrides": {}
  },
  "tasks": {
    "items": {}
  },
  "ui": {
    "activeTab": "chat"
  }
}
```

The server emits internal `projection:refresh` actions through the command bus
before state reads when runner, model, or runtime projections have changed.
Native HTTP clients read and write this canonical chat projection. The
`source` field records migration provenance.

Persisted legacy local and API-observed sessions migrate idempotently to
chat schema version `1`. Session IDs, labels, messages, drafts, provenance,
settings, and runner selections are retained. Startup preserves canonical chat,
settings, and durable runner intent while clearing transient live projections
and task state. An unfinished assistant message is retained with status
`interrupted`, the session is no longer busy, and that non-final assistant is
excluded from later model context. Message statuses are `final`, `partial`,
`interrupted`, or `error`.

`runnerRegistry` is the versioned durable runner intent included only in the
full state. Persisted registries currently use version `1`; version `0` means
no restored registry. Each internal definition contains `id`, `runtime`,
`role`, `backend`, `executable`, `modelPath`, `modelId`, `host`, `port`,
`launch`, `upstream`, `command`, and `verbose`. A managed runner's definition
also retains `firstHealthyAt` after its first successful health check. The
definition omits live fields such as PID, lifecycle state, version,
capabilities, errors, and log sequence. Public state responses redact the
internal `upstream` value and expose only the sanitized command preview
described above.

`runnerRegistry.routes` records explicit durable role selections. By contrast,
`runners.routes` records currently active proxy routes and includes only
routeable `running` or `external` runners. A selected managed runner restored
as `created`, or a selected `stopped` or `unavailable` runner, remains in
`runnerRegistry.routes` but is absent from `runners.routes`. Restored managed
runners discard prior process state and require explicit start; valid external
runners restore as `external`.

### State Slice Endpoints

```text
GET /g0litellama/v1/state/runners
GET /g0litellama/v1/state/models
GET /g0litellama/v1/state/chat/sessions/{id}
```

`GET /g0litellama/v1/state/runners` returns:

```json
{
  "runners": [
    {
      "id": "main-llama",
      "runtime": "llamacpp",
      "role": "main",
      "backend": "cpu",
      "launch": true,
      "verbose": false,
      "state": "running"
    }
  ],
  "routes": { "main": "main-llama" }
}
```

`GET /g0litellama/v1/state/models` returns:

```json
{
  "models": [
    {
      "id": "qwen35-08b-gguf",
      "repo": "unsloth/Qwen3.5-0.8B-GGUF",
      "filename": "Qwen3.5-0.8B-UD-Q8_K_XL.gguf",
      "targetPath": "models/llamacpp/main/Qwen3.5-0.8B-UD-Q8_K_XL.gguf",
      "runtime": "llamacpp",
      "role": "main",
      "required": false,
      "state": "missing"
    }
  ]
}
```

Chat session not found returns structured `404`.

### RESTful Shim Routes

RESTful shim mutating routes are thin wrappers over native action bus actions.
They return the same metadata shape as `POST /g0litellama/v1/actions`:

```json
{ "actionId": "action-id", "taskId": "task-id-if-any", "revision": 12 }
```

Read routes return the same projections as `/g0litellama/v1/state` slices.
`GET /g0litellama/v1/runners` returns the same projection as
`GET /g0litellama/v1/state/runners` when the action bus is configured.
The persisted `/g0litellama/v1/state/models` projection tracks the built-in suggestions.
Read `/g0litellama/v1/models` for the live folder inventory and compatible local models.

Chat session routes:

```text
GET /g0litellama/v1/chat/sessions
POST /g0litellama/v1/chat/sessions
GET /g0litellama/v1/chat/sessions/{id}
POST /g0litellama/v1/chat/sessions/{id}/select
PATCH /g0litellama/v1/chat/sessions/{id}
DELETE /g0litellama/v1/chat/sessions/{id}
```

`POST /chat/sessions` request:

```json
{ "label": "optional", "thinking": false }
```

Create returns `201`; create, select, and patch return action metadata plus the
resulting canonical `session` object.

`POST /chat/sessions/{id}/select` has no request body.

`PATCH /chat/sessions/{id}` request:

```json
{
  "expectedRevision": 7,
  "label": "New label",
  "runnerId": "LM-M-1",
  "messages": [
    { "role": "user", "content": "Hello", "status": "final" }
  ],
  "draft": "",
  "systemPrompt": "Be concise.",
  "targetRole": "main",
  "temperature": null,
  "topP": 0.95,
	"topK": 40,
	"seed": 1,
  "maxTokens": 512,
  "stream": true,
  "thinking": false,
	"reasoningEffort": "none",
  "thinkingText": "",
  "showThinking": false,
  "scrollOffset": 0,
  "scrollPinned": true,
  "busy": false,
  "status": "idle",
  "assistantIndex": -1
}
```

`expectedRevision` is the session's `revision`, not the top-level app
`revision`, and is required for patch and delete. Patch is presence-aware:
omitted fields remain unchanged; empty strings, `false`, empty arrays, and
explicit `null` for `temperature`, `topP`, `topK`, `seed`, or `maxTokens`
clear those values. Empty `reasoningEffort` restores compatibility derivation from
`thinking`. Non-`none` LiteRT efforts enable thinking; `none` disables it.
When both fields are present, a non-empty `reasoningEffort` determines the
canonical `thinking` value in action and REST responses.
A matching mutation increments the session revision atomically. A stale value
does not mutate or persist state and returns structured `409` with code
`revision_conflict`.

`DELETE /chat/sessions/{id}` request:

```json
{ "expectedRevision": 7 }
```

Delete returns action metadata plus the resulting canonical `chat` state.
Missing sessions return structured `404`.

Task cancel route:

```text
POST /g0litellama/v1/tasks/{id}/cancel
```

Request body is optional:

```json
{ "message": "stop requested" }
```

For an existing `pending` or `running` task, cancellation commits the terminal
`cancelled` state and cancels its registered operation context. Later
`task:complete` or `task:fail` actions cannot overwrite that terminal state.
Cancellation requests for missing or already terminal tasks still return action
metadata but leave task state unchanged.

Settings update route:

```text
PATCH /g0litellama/v1/settings
```

Request body is the `settings:update` payload without an action envelope:

```json
{ "ui": { "activeTab": "models" } }
```

### `GET /g0litellama/v1/tasks/{id}`

Returns one task from `state.tasks.items`.

Task shape:

```json
{
  "id": "task-id",
  "parentId": "parent-task-id",
  "kind": "runnerStart",
  "status": "running",
  "statePath": "runners.LM-M-1.start",
  "progress": { "percent": 50, "completed": 6, "total": 12, "message": "completed 6 of 12 queries" },
  "summary": "...",
  "error": "...",
  "events": [
    { "at": "2026-06-25T12:00:00Z", "message": "started" }
  ],
  "createdAt": "2026-06-25T12:00:00Z",
  "updatedAt": "2026-06-25T12:00:00Z"
}
```

Task records model parent/child work with `parentId`. Current task kinds include `runnerStart`,
`runtimeInstall`, `runtimeDelete`, `modelDownload`, `backendProbe`, and
`benchmark`.

Known task statuses: `pending`, `running`, `completed`, `failed`, `cancelled`.
`completed`, `failed`, and `cancelled` are terminal.

Public task `summary`, `error`, `progress.message`, and event `message`
diagnostics that contain transport URLs or credentials are replaced with
`[REDACTED]`. The command bus retains the original task diagnostics internally.

### `GET /g0litellama/v1/settings`

Returns versioned persisted app settings:

```json
{
  "version": 2,
  "chatDefaults": {
    "targetRole": "main",
    "stream": true,
    "thinking": false
  },
  "wizardDefaults": {
    "runtime": "litert",
    "backend": "cpu",
    "device": "",
    "role": "main",
    "modelId": "gemma",
    "variant": "",
    "offloadMode": "fit-to-memory",
    "customArgs": [],
    "removedDefaults": [],
    "optionOverrides": {}
  },
  "wizardProfiles": [
    {
      "runtime": "litert",
      "backend": "cpu",
      "device": "",
      "role": "main",
      "modelId": "gemma",
      "offloadMode": "fit-to-memory",
      "optionOverrides": {}
    }
  ],
  "ui": {
    "activeTab": "chat"
  }
}
```

### `GET /g0litellama/v1/events`

Event history can include system-generated `runners:registry-set` actions with
source `system` and payload `{ "registry": <runnerRegistry> }`. This is
durable registry persistence; current `/actions` validation also accepts the
same type. Before event payloads cross the public HTTP/SSE boundary, the server
removes upstream, command-line, and secret fields and sanitizes command arrays;
persisted event rows remain unchanged.

Query parameters:

| Name | Required | Description |
| --- | --- | --- |
| `after` | No | Return events with revision greater than this unsigned integer. Defaults to `0`. |

Returns:

```json
[
  {
    "revision": 12,
    "actionId": "action-id",
    "type": "ui:select-tab",
    "source": "api",
    "payload": { "tab_id": "chat" },
    "createdAt": 1782398400000000000
  }
]
```

If no event log backend is configured, returns an empty array.

### `GET /g0litellama/v1/events/stream`

Server-Sent Events stream. Pass `?after=<revision>` to replay persisted events
with a revision greater than `after` before live streaming. Each default event
has one `data:` payload containing a stored action:

```json
{
  "action": {
    "id": "action-id",
    "type": "ui:select-tab",
    "source": "api",
    "payload": { "tab_id": "chat" }
  },
  "revision": 12
}
```

The response header `X-G0LiteLLaMa-Event-Stream-Mode` is `replayable` when an
event log backend is configured and `best-effort` otherwise. In replayable mode,
the stream is revision-backed: clients should reconnect with the last received
`revision` as `after` to catch up after disconnects. Replayed events are
reconstructed from stored event rows, so `action.id`, `action.type`,
`action.source`, `action.payload`, `action.time`, and `revision` are reliable;
fields not stored in the event row may be empty.

Both replayed and live SSE actions use the same public event-payload redaction
as `GET /g0litellama/v1/events`.

The web client cancels a stream after malformed JSON, an invalid action, or a malformed gap.
Before reconnecting, it reads `GET /g0litellama/v1/state` and validates the authoritative revision.
It refreshes projections and reconnects using that revision.
Failed recovery retains the prior cursor and retries with capped backoff.
Callback failures remain isolated and do not replay a valid event.

In best-effort mode, if the live stream detects a revision jump while connected,
it sends a detectable gap event and closes:

```text
event: gap
data: {"after":12,"revision":15}
```

In best-effort mode, `after` cannot replay missed events, and slow clients may
miss events after a detectable gap or disconnect.

## OpenAI-Compatible Proxy

`/v1` and `/v1/*` normally proxy to the selected upstream runner.
`POST /v1/systemone` resolves the Decision target and validates the request locally.
`GET /v1/models` is served locally when a runner controller is present.
If no proxy or runner controller is configured, `/v1/models` returns a local
OpenAI-compatible error envelope. Runner upstream base paths are preserved when
forwarding proxy requests.

Local `GET /v1/models` response:

```json
{
  "object": "list",
  "data": [
    {
      "id": "qwen35-08b-gguf",
      "object": "model",
      "created": 0,
      "owned_by": "g0litellama"
    },
    {
      "id": "julia-1-gguf",
      "object": "model",
      "created": 0,
      "owned_by": "g0litellama",
      "architecture": { "input_modalities": ["text"], "output_modalities": ["decisions"] }
    }
  ]
}
```

Local `/v1/models` aggregation error response:

```json
{
  "error": {
    "message": "runner controller is not configured",
    "type": "api_error",
    "param": null,
    "code": "internal_error"
  }
}
```

Proxy role routing:

| Path | Runner role |
| --- | --- |
| `/v1/embeddings` and `/v1/embeddings/*` | `embedding` |
| `POST /v1/rerank` | `reranking`, or selected `main` through the adapter above |
| `/v1/rerank/*` | `reranking` |
| `POST /v1/systemone` | `decision` |
| Everything else under `/v1` | `main` |

The proxy observes `/v1/*` traffic and dispatches `proxy:*` actions to the
shared command bus when the bus is configured. Response body reads update
in-memory counters only; response close produces one `proxy:response-end` with
status, content type, `totalBytes`, and `chunkCount`. Older persisted
`proxy:response-chunk` events remain replay-compatible, but new streamed
responses do not emit chunk actions.

## WebSocket API

Endpoint: `GET /g0litellama/v1/ws`

The handshake requires a session. Browser logins authenticate with the session cookie.
A browser cannot set request headers on a WebSocket, so the desktop client can offer its session as the
subprotocol `g0session.<token>` in `Sec-WebSocket-Protocol`. The server echoes
that protocol on `101 Switching Protocols`. An offered desktop subprotocol with
a missing or unauthorized token returns `401` before the upgrade.
An API key alone returns `401` on this control route.

The WebSocket accepts JSON text messages plus RFC 6455 close, ping, and pong
control frames. Binary, continuation, extension, and fragmented frames are not
supported. Client frames must be masked.

Client envelope:

```json
{
  "type": "api.request",
  "id": "request-1",
  "mode": "release",
  "config": {},
  "method": "POST",
  "path": "/v1/chat/completions",
  "headers": { "content-type": "application/json" },
  "bodyBase64": "..."
}
```

Client message types:

| Type | Fields | Description |
| --- | --- | --- |
| `status.get` | none | Send one current `status` message. |
| `runtime.start` | `id`, `mode`, `config` | Deprecated compatibility message for the default LiteRT runtime. Prefer `POST /g0litellama/v1/runners/{id}/start` or `runner:start` actions. Mode must be `release` or `debug`. Optional `id` allows `api.cancel`. |
| `runtime.stop` | none | Deprecated compatibility message for the default LiteRT runtime. Prefer `POST /g0litellama/v1/runners/{id}/stop`. |
| `runtime.restart` | `id`, `mode`, `config` | Deprecated compatibility message for the default LiteRT runtime. Prefer `POST /g0litellama/v1/runners/{id}/restart`. Mode must be `release` or `debug`. Optional `id` allows `api.cancel`. |
| `logs.subscribe` | none | Replay buffered logs, then stream new logs. |
| `api.request` | `id`, `method`, `path`, `headers`, `bodyBase64` | Run an HTTP-like request through the WebSocket tunnel. |
| `api.cancel` | `id` | Cancel an active `api.request`, `runtime.start`, or `runtime.restart` with the same `id`. |

`runtime.start` and `runtime.restart` remain supported for compatibility with
older clients backed by `RuntimeController`. New clients should configure and
control the default `main-litert` runner through runner create/update/start,
restart, and stop routes; `runner:start` is also available as an action-bus
action. Compatibility config shape:

```json
{
  "upstream": "http://127.0.0.1:9381",
  "runtimeExe": "/path/to/litert-lm",
  "runtimeHost": "127.0.0.1",
  "runtimePort": 9481,
  "modelFile": "models/litert/main/gemma-4-E2B-it.litertlm",
  "modelId": "gemma4-litert",
  "huggingfaceToken": "hf_...",
  "importModel": false,
  "launchRuntime": true,
  "runtimeVerbose": true
}
```

`api.request` accepts OpenAI-compatible HTTP paths and supported native HTTP
paths:

```text
/v1
/v1/*
```

Native `/g0litellama/v1/*` support is route-specific:

| Route class | Direct HTTP | WebSocket `api.request` | Streaming | Body cap class | Public error shape |
| --- | --- | --- | --- | --- | --- |
| Native JSON/control routes such as `GET /g0litellama/v1/models`, `POST /g0litellama/v1/models/download`, `POST /g0litellama/v1/models/delete`, `POST /g0litellama/v1/maintenance/reset`, `POST /g0litellama/v1/backend-probes`, runner routes, `POST /g0litellama/v1/multimodal`, `GET /g0litellama/v1/state`, `GET /g0litellama/v1/settings`, `GET /g0litellama/v1/events`, `POST /g0litellama/v1/actions` | Yes | Yes | No | None for reads; 1 MiB for bounded control/admin request bodies; 10 MiB for multimodal; 32 MiB for embeddings | Structured JSON |
| `GET /g0litellama/v1/events/stream` | Yes | No: returns `501` | SSE | None | Structured JSON: `{"error":"streaming native route not supported through api.request","code":"unsupported"}` |
| `GET /g0litellama/v1/ws` | WebSocket upgrade endpoint | No | WebSocket frames | None | Legacy text handshake error |

OpenAI-compatible paths tunneled through `api.request` preserve runner upstream
base paths the same way direct `/v1/*` proxy requests do. Invalid selected
runner targets return an `api.response.start` envelope with status `502` and
the body `invalid upstream target`.

`/g0litellama/v1/ws` is the WebSocket upgrade endpoint itself; tunneling it
through `api.request` is unsupported.

Native `/g0litellama/v1/*` targets tunneled through `api.request` use the same
request body caps as direct native HTTP requests when that native route is
listed as WebSocket-supported. Multimodal requests are capped at 10 MiB per
JSON body and 7 MiB per decoded attachment. Oversized bounded native requests
return an `api.response.start` envelope with status `413`, followed by the
native error body.

WebSocket text frames are bounded to 16 MiB. Control frames are bounded to the
RFC 6455 control-frame maximum of 125 bytes. Oversized text frames are rejected
with a server `error` message:

```json
{
  "type": "error",
  "message": "websocket frame is too large"
}
```

The server sends periodic ping frames and expects pong responses before the
configured missed-pong deadline. A missed pong closes the connection and cancels
active `api.request`, `runtime.start`, and `runtime.restart` work owned by that
connection. Client ping frames receive matching pong frames.

Each connection also bounds concurrent `api.request` work. When the limit is
full, the server rejects the new request without closing the connection:

```json
{
  "type": "api.error",
  "id": "request-1",
  "message": "too many active api requests"
}
```

Server message types:

`status`:

```json
{
  "type": "status",
  "status": {}
}
```

`log`:

```json
{
  "type": "log",
  "entry": {
    "seq": 1,
    "source": "runtime:litert-macos-arm64",
    "stream": "stdout",
    "line": "ready"
  }
}
```

| Source | Process |
| --- | --- |
| `runner:<id>` | One managed runner and its startup helpers. |
| `runtime:<candidate key>` | Commands for a runtime candidate, such as an installer or a version check. |
| `probe:<backend>` | Commands for a backend probe. |
| `system` | Hardware scans, llama.cpp device discovery, and port recovery. |

Helper commands emit `command` before starting and `exit` after finishing.
The exit line reports the exit code and duration, or the start failure and duration.
The `stdout` and `stderr` streams carry process output. For `system`, those
streams carry output only on failure. The core redacts known environment secrets
from each published line. A line over 128 KiB appears as `[oversized log line omitted]`.
The ring retains the latest 2,000 lines until restart. A full subscriber queue drops
its oldest unsent entry. Model downloads report progress through tasks.

`error`:

```json
{
  "type": "error",
  "message": "unknown message type"
}
```

`api.error`:

```json
{
  "type": "api.error",
  "id": "request-1",
  "message": "context canceled"
}
```

`api.response.start`:

```json
{
  "type": "api.response.start",
  "id": "request-1",
  "status": 200,
  "headers": { "content-type": "application/json" }
}
```

`api.response.chunk`:

```json
{
  "type": "api.response.chunk",
  "id": "request-1",
  "dataBase64": "..."
}
```

`api.response.end`:

```json
{
  "type": "api.response.end",
  "id": "request-1"
}
```

## Error Behavior

Native model, model download, runner, multimodal, status, action, state, event,
task, and settings API errors are structured JSON, including unsupported-method
responses:

```json
{
  "error": "method not allowed",
  "code": "unsupported"
}
```

Transparent `/v1/*` proxy errors and WebSocket upgrade/handshake failures
remain legacy text responses unless otherwise stated. Local `/v1/models`
aggregation errors are the exception: direct HTTP and WebSocket `api.request`
return the same OpenAI-compatible JSON envelope with `error.message`,
`error.type`, `error.param`, and `error.code`.

Known structured error codes:

```text
bad_request
unauthorized
not_found
conflict
internal_error
unsupported
```

Proxy route errors:

- `502` when the upstream proxy is not configured, unavailable, or has an
  invalid selected runner target.
- `501` when no routed runner exists for the requested `/v1/*` path.
- `508` when the resolved target is this server itself.
- `401` with an OpenAI-compatible error when the request has neither a valid API key nor a session.
- `400` when a request reaches the HTTP or WebSocket proxy and its cleaned, decoded path falls outside `/v1`. The proxy rejects it before contacting the runner.
- Otherwise the core preserves upstream status, headers, and body subject to the CORS policy below.

## CORS

An HTTP or HTTPS Origin is same-origin when its host and port match the request Host header.
A reverse proxy must preserve that Host header. A core with embedded UI assets accepts only same-origin requests and explicitly configured origins.
A headless core without embedded UI assets or a service file uses these defaults when no origins are configured.

```text
http://127.0.0.1:5173
http://localhost:5173
```

Every request with a non-empty disallowed `Origin` returns `403` before body
reading, route dispatch, task creation, WebSocket upgrade, or upstream proxying.
This includes CORS-simple requests, not only preflight. Requests without an
`Origin` remain valid when they supply the credential required by the route.

The core returns these headers for an allowed `Origin`.

```text
Access-Control-Allow-Origin: <origin>
Vary: Origin
Access-Control-Allow-Credentials: true
Access-Control-Allow-Headers: authorization,content-type
Access-Control-Allow-Methods: GET,POST,PUT,PATCH,DELETE,OPTIONS
```

Allowed origins are normalized without trailing slashes. Requests without an
`Origin` header do not receive CORS allow headers.
The core removes all `Access-Control-*` headers from proxied runner responses.

The desktop shell adds its configured Vite origin only in `G0LITELLAMA_DESKTOP_DEV` mode.
Use the same host literal for Vite and the desktop core so the webview sends the session cookie.

## Persistence

The command bus can persist actions, events, snapshots, tasks, and settings to
SQLite. This is not a raw SQL API surface, but it backs `/events`, `/state`,
`/tasks`, and future settings behavior.

Every accepted action is appended to the event log. Full-state snapshots are
throttled: at most one snapshot is written per N accepted non-proxy actions
(default 50) plus one on graceful shutdown; `proxy:*` observation actions never
trigger a snapshot. State recovery replays the event tail on top of the latest
snapshot, so throttling does not weaken durability.

Application home resolution precedence:

1. `-app-root <path>`.
2. `G0LITELLAMA_HOME=<path>`.
3. Install-page choice stored in `~/.g0liteLLaMa/config.json`.
4. `~/.g0liteLLaMa`.

Relative flag/environment paths resolve from the launch directory and `~`
expands to the user home. Install-page changes require restart and do not move
existing files. `G0LITELLAMA_DB_PATH`, when set, remains a database-only
override.

Model folder resolution:

1. Install-page model-folder choice stored in `~/.g0liteLLaMa/config.json`.
2. `<application-home>/models`.

Database path:

- `G0LITELLAMA_DB_PATH`, when set.
- Otherwise: `<application-home>/g0litellama.db`, defaulting to
  `~/.g0liteLLaMa/g0litellama.db` on every platform.

The process normally reports `"persistence": "sqlite"` from
`GET /g0litellama/v1/status` and in WebSocket `status` messages. If the path
cannot be resolved or SQLite cannot be opened, startup continues with an
in-memory command bus and reports `"persistence": "memory"`; that mode does
not survive process exit. A SQLite backend that fails after startup remains
identified as `"sqlite"` and also reports `persistenceError` until exit.

SQLite tables:

```text
actions
events
tasks
snapshots
settings
```
