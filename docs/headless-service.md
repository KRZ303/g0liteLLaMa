# Headless service configuration

Use the [sample config](examples/headless-service.json) and [systemd unit](examples/g0litellama.service)
on Ubuntu 26.04 LTS amd64. The config declares a Qwen Vulkan embedding runner
that starts automatically. It also declares Gemma Vulkan, Qwen OpenVINO,
Qwen SYCL FP16, and Gemma LiteRT runners for manual testing.

## Set up the service

1. Install the release binary with its embedded web UI at `/usr/local/bin/g0litellama`.
2. Install the model files, runtime builds, and drivers that each declaration needs.
3. Create a dedicated `g0litellama` user and group.
   For GPU profiles, grant that identity access to the render device used by the driver.
4. Create `/var/lib/g0litellama` with that identity as owner.
5. Copy the sample JSON to `/etc/g0litellama/config.json`.
6. Replace the documentation IP addresses and the model and executable paths.
7. Give the service identity read access to the config.
8. Run the account command and follow its terminal prompts.

```bash
sudo -u g0litellama -H env G0LITELLAMA_HOME=/var/lib/g0litellama /usr/local/bin/g0litellama set-password
```

9. Install the sample unit as `/etc/systemd/system/g0litellama.service`.
10. Run `sudo systemctl daemon-reload`.
11. Run `sudo systemctl enable --now g0litellama`.

The unit runs independently of the web UI. A service browser opens on Runners.
A successful `GET /g0litellama/v1/health` from an admitted client confirms the listener
is responding. Open **Runners** to see whether the selected runner is serving.
The core logs startup failures to the service journal. A runner with a
missing model, executable, or required projector remains listed as
**Unavailable** with the missing artifact in its detail.

Run `api-key` with the same service identity and application home to retrieve
the inference key. Supply the key to the kAI client in its secret store.
Keep the password, inference key, and session cookie out of the JSON file,
command arguments, and logs. An inference key can call `/v1/embeddings` but
cannot change runners or routes.

From an admitted client, replace the documented IP with the listener address.
Paste the key when `read` waits for input.

```bash
read -r -s G0LITELLAMA_INFERENCE_KEY
printf 'header = "Authorization: Bearer %s"\n' "$G0LITELLAMA_INFERENCE_KEY" |
  curl --config - --fail-with-body http://192.0.2.20:9379/v1/embeddings \
    -H 'Content-Type: application/json' \
    --data '{"model":"qwen3-embedding","input":"service check"}'
unset G0LITELLAMA_INFERENCE_KEY
```

## JSON fields

| Field | Meaning |
| --- | --- |
| `listen.address` | Numeric IP and port for the HTTP listener. Use brackets around IPv6. |
| `listen.allowedClients` | Required array of IP addresses or CIDR ranges. An empty array denies every peer. |
| `listen.trustedOperators` | Optional exact addresses. Each address must also be admitted. |
| `runners` | Required array of managed runner definitions. Use an empty array for zero declarations. |
| `routes` | Initial role selections keyed by `main`, `embedding`, `reranking`, or `decision`. Each value names a declared runner of the same role. Use an empty object for no initial pins. |
| `settings` | Optional initial settings in the shape of `PATCH /g0litellama/v1/settings`. Existing saved settings take precedence. |

Each runner requires `id`, `role`, `runtime`, `backend`, and a distinct
`port`. The core binds the runner to loopback. Supply `modelId` to resolve an
installed catalog model. Supply `modelPath` to use an exact file. When both
are present, the file supplies the artifact and the ID supplies the API
model name. With only a path, the runner ID supplies the model name.

Supply `executable` to use an exact binary. For llama.cpp, `variant` selects
an installed folder name or installer key. If both are absent, the core
uses an installed managed candidate for the backend and prefers the selected
one. LiteRT-LM follows the validated managed selection when `executable`
is absent. Relative paths resolve from the config file's directory.

`device` selects the runtime device. For Vulkan and SYCL, match any `--device`
argument in `args` to the `device` field.
Use the exact installed SYCL variant and precision for the target.
The sample uses the official Qwen3 0.6B Q8 GGUF and a pinned runtime path. [Qwen model files](https://huggingface.co/Qwen/Qwen3-Embedding-0.6B-GGUF/tree/main)

The pinned llama.cpp b12359 test on the Intel N100 used
`GGML_OPENVINO_DEVICE=GPU` and `--device OPENVINO1`.
List devices with the installed OpenVINO binary and the same environment as the service.

```bash
sudo -u g0litellama env GGML_OPENVINO_DEVICE=GPU GGML_OPENVINO_DISABLE_CACHE=1 \
  /opt/llama.cpp/openvino/bin/llama-server --list-devices
```

Use the ID reported for the GPU as the `--device` argument in `args`.
If the runtime falls back to CPU, fix GPU access before starting the runner.
Set `GGML_OPENVINO_DEVICE` in the runner's `env` to the OpenVINO target used for discovery.
Omit the `device` field for this profile. That field makes the core select `OPENVINO0`.

Omit `args` to use the core's llama.cpp defaults. Set an array to replace
the default launch options. Each string passes as one exact argument.
The core supplies the model, alias, loopback address, and port. Place a
required projector path in `projector`. To use a BF16 projector in the
Gemma Vulkan example, remove `--no-mmproj` and set `projector` to the
installed BF16 GGUF. Keep `--no-mmproj` for the text-only profile.
The `env` object supplies child-only overrides. The long Vulkan examples
set the submission limit separately for Qwen and Gemma.

`litert` supplies the existing managed LiteRT-LM settings. It accepts
`upstreamDefaults` for settings delegated to the runtime. For a legacy
LiteRT embedding graph, supply its tokenizer with `tokenizer` or use a
catalog entry with a tokenizer companion.

`autostart` defaults to false. `restartPolicy` defaults to `never` and accepts
`on-failure` for bounded recovery. A route selection does not start its
runner. When a selected runner is unavailable or stopped, its global route
stays unavailable. Starting a test runner leaves an existing pin in place.
Use **API routes** to switch the pin explicitly. Use a runner-specific endpoint
to test another running model without switching the pin.

### Serve System One decisions

Download `julia-1-gguf` in **Library → Suggestions** or place the verified catalog file
under `<model folder>/llamacpp/decision/Julia-1-Q8_0.gguf`.
Append this example to `runners`. Ensure its port is available on the service host.

```json
{
  "id": "LM-D-1",
  "role": "decision",
  "runtime": "llamacpp",
  "backend": "cpu",
  "modelId": "julia-1-gguf",
  "port": 9486,
  "autostart": true
}
```

Add `"decision": "LM-D-1"` to `routes` to seed a new database.
On an existing installation, select the runner under **Runners → API routes**.
The runtime must advertise `decisions` for the configured model ID before the runner can serve requests.
To use a different GGUF, supply `modelPath` and its `projector` if the model needs one.
Video input requires FFmpeg and FFprobe in the runner's environment.

Call `POST /v1/systemone` with the inference key and `model: "julia-1-gguf"` in the request body.
Omit `model` to use the Decision route. [System One request and media contract](../API.md#system-one-decisions)

## File ownership and editing

On startup the file replaces matching runner definitions by stable ID and
preserves ordinary runners with other IDs. Removing a declaration removes
its registered runner and any selection that points at it. Model, runtime,
and projector files stay on disk. Later saved Settings and explicit role
changes survive boot. They use the application database. The file remains
sufficient to seed a new database.

File-driven startup removes saved implicit boot runners. An older
`main-litert` definition can lack provenance. If it matches the old default
and its endpoint overlaps the service, the definition stays unavailable.
Edit the retained runner to use an available endpoint.

The **Configuration** tab displays a file-sourced runner in a locked state.
Select **Unlock** and confirm the runner ID and file path. Stop a running
runner before saving changes. **Save** writes its entry to the service file
and revokes the unlock for the current session and runner, even if the file
bytes stay the same. **Cancel** revokes the unlock before discarding the draft.
If the file has changed, reload the definition and apply the edit again.

For UI editing, grant the service identity write access to both the file and
its parent directory. The service must be able to reproduce the file's owner,
group, and access metadata on the replacement. Make the service identity the
file owner when it cannot preserve a different owner. Give write access only
to operators and the service identity. This file controls executable paths and
arguments.

```bash
sudo chgrp g0litellama /etc/g0litellama
sudo chown g0litellama:g0litellama /etc/g0litellama/config.json
sudo chmod 2770 /etc/g0litellama
sudo chmod 0660 /etc/g0litellama/config.json
```

UI saves require a regular file with one hard link on a Linux or macOS
filesystem that supports atomic file exchange. On Linux, saves preserve the
owner, group, mode, and file attributes exposed to the service, including
POSIX access control lists (ACLs). On macOS, saves preserve the owner, group,
mode, and exposed file attributes. Edit externally if the macOS file has an
ACL or file flags. Unsupported exchange or metadata errors during preparation
leave the original file untouched.

The service prepares the replacement in a private sibling directory named
`.g0litellama-recovery-*`. It checks the original before the exchange and
verifies the displaced file afterward. The submitted file has mode `000`
during the exchange. The service restores the verified permissions after
the displaced file passes verification.

A conflict detected before the exchange leaves the service path untouched.
After an exchange conflict, the recovery directory retains the displaced file
with its permissions. The service writes the submitted version to an owner-only
`submitted-*.json` file in that directory. The conflict reports the recovery
paths or reports a failure to copy the submitted version. The service path
may hold the sealed replacement or a later external edit. The live runner
keeps its previous definition.

Use the service identity or an administrator account to open the recovery
directory. Compare the recovery files with the service file before retrying
or restarting. Restore the intended contents and access metadata at the
service path. If publication fails after restoring permissions, the service
attempts to seal the submitted file again.

The exchange protects independent replacements present at the instant of the
exchange. An editor can still replace the service path after the exchange.
After verification, an editor with an open descriptor can still change the
displaced file's contents or permissions. The service may already have
removed its name. Serialize in-place edits and permission changes with
service saves.
A crash during publication can leave the service path inaccessible and the
displaced file in the recovery directory. Atomic exchange does not guarantee
crash durability.

A read-only file remains usable at startup. Restart the service after
editing the listener, access policy, or runner list externally.

## Direct LAN access

The example admits the kAI container, the operator's Mac, and the Fedora VM.
Only the Mac and Fedora addresses can open an operator session without a
password. Open the UI at the numeric listener address for passwordless sign-in.
The listener uses the direct TCP peer for every request and WebSocket upgrade.
It ignores forwarded address headers and applies browser origin checks.
The service rejects IPv6 link-local literals and ranges within `fe80::/10` in `allowedClients`.
It rejects IPv6 link-local addresses in `trustedOperators`.
Broader IPv6 ranges exclude link-local peers. Use a non-link-local IPv6 address or IPv4.

Clients behind the same NAT share one IP identity. Keep a reverse proxy's
address out of `trustedOperators` when it forwards traffic for other clients.
Direct HTTP carries credentials in cleartext. Use this policy on a controlled
LAN where each trusted address belongs to an authorized operator.
