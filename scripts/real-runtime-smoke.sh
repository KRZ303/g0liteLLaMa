#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
repo_root="$root"
source "$root/scripts/smoke-account.sh"

require_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    printf 'Required command not found: %s\n' "$1" >&2
    exit 1
  fi
}

pick_port() {
  local fallback="$1"

  if command -v python3 >/dev/null 2>&1; then
    python3 - <<'PY'
import socket

sock = socket.socket()
sock.bind(("127.0.0.1", 0))
print(sock.getsockname()[1])
sock.close()
PY
    return
  fi

  printf '%s\n' "$fallback"
}

require_cmd curl
require_cmd go
require_cmd bun

if [[ -n "${LITERT_LM_BIN:-}" ]]; then
  runtime_exe="$LITERT_LM_BIN"
elif command -v litert-lm >/dev/null 2>&1; then
  runtime_exe="$(command -v litert-lm)"
else
  printf 'Set LITERT_LM_BIN or install litert-lm on PATH.\n' >&2
  exit 1
fi

if [[ ! -x "$runtime_exe" ]]; then
  printf 'LiteRT-LM executable is not runnable: %s\n' "$runtime_exe" >&2
  exit 1
fi

model_file="${MODEL_FILE:-"$repo_root/models/litert/main/gemma-4-E2B-it.litertlm"}"
model_id="${MODEL_ID:-gemma4-litert}"

if [[ ! -f "$model_file" ]]; then
  printf 'Model file not found: %s\n' "$model_file" >&2
  exit 1
fi

work_dir="$(mktemp -d "${TMPDIR:-/tmp}/g0litellama-smoke.XXXXXX")"
g0liteLLaMa_log="$work_dir/g0liteLLaMa.log"
g0liteLLaMa_bin="$work_dir/g0litellama"
g0liteLLaMa_readiness="$work_dir/readiness.json"
app_home="$work_dir/app-home"
g0liteLLaMa_pid=""
g0liteLLaMa_pgid=""
owned_pids=()

if [[ -n "${LITERT_HOME:-}" ]]; then
  mkdir -p "$LITERT_HOME"
  litert_home="$(cd "$LITERT_HOME" && pwd)"
else
  litert_home="$work_dir/litert-home"
  mkdir -p "$litert_home"
fi

remember_owned_pid() {
  local candidate="$1"
  local known
  for known in "${owned_pids[@]}"; do
    [[ "$known" == "$candidate" ]] && return
  done
  owned_pids+=("$candidate")
}

capture_owned_descendants() {
  local changed=1
  local child parent owner

  while (( changed )); do
    changed=0
    while read -r child parent; do
      [[ -z "$child" || -z "$parent" ]] && continue
      for owner in "${owned_pids[@]}"; do
        if [[ "$parent" == "$owner" ]]; then
          local before=${#owned_pids[@]}
          remember_owned_pid "$child"
          (( ${#owned_pids[@]} > before )) && changed=1
          break
        fi
      done
    done < <(ps -axo pid=,ppid=)
  done
}

owned_processes_alive() {
  local pid
  for pid in "${owned_pids[@]}"; do
    kill -0 "$pid" >/dev/null 2>&1 && return 0
  done
  if [[ -n "$g0liteLLaMa_pgid" && "$g0liteLLaMa_pgid" == "$g0liteLLaMa_pid" ]]; then
    kill -0 -- "-$g0liteLLaMa_pgid" >/dev/null 2>&1 && return 0
  fi
  return 1
}

signal_owned_processes() {
  local signal="$1"
  local pid

  if [[ -n "$g0liteLLaMa_pgid" && "$g0liteLLaMa_pgid" == "$g0liteLLaMa_pid" ]]; then
    kill "-$signal" -- "-$g0liteLLaMa_pgid" >/dev/null 2>&1 || true
  fi
  for pid in "${owned_pids[@]}"; do
    kill "-$signal" "$pid" >/dev/null 2>&1 || true
  done
}

terminate_owned_processes() {
  [[ -n "$g0liteLLaMa_pid" ]] || return 0
  capture_owned_descendants
  owned_processes_alive || return 0

  signal_owned_processes TERM
  local deadline=$((SECONDS + 5))
  while owned_processes_alive && (( SECONDS < deadline )); do
    sleep 0.1
  done
  if owned_processes_alive; then
    signal_owned_processes KILL
    local force_deadline=$((SECONDS + 2))
    while owned_processes_alive && (( SECONDS < force_deadline )); do
      sleep 0.1
    done
  fi
  if owned_processes_alive; then
    printf 'Owned smoke processes survived cleanup: %s\n' "${owned_pids[*]}" >&2
    return 1
  fi
  wait "$g0liteLLaMa_pid" >/dev/null 2>&1 || true
}

assert_smoke_port_released() {
  if command -v lsof >/dev/null 2>&1; then
    if lsof -nP -iTCP:"$2" -sTCP:LISTEN >/dev/null 2>&1; then
      lsof -nP -iTCP:"$2" -sTCP:LISTEN >&2
      return 1
    fi
    return 0
  fi
  command -v python3 >/dev/null 2>&1 || return 0
  python3 - "$1" "$2" <<'PY'
import socket
import sys

host, port = sys.argv[1], int(sys.argv[2])
errors = []
for family, socktype, proto, _, address in socket.getaddrinfo(host, port, type=socket.SOCK_STREAM):
    sock = socket.socket(family, socktype, proto)
    try:
        sock.bind(address)
        sys.exit(0)
    except OSError as error:
        errors.append(str(error))
    finally:
        sock.close()
raise SystemExit("listener still active on %s:%s: %s" % (host, port, "; ".join(errors)))
PY
}

wait_for_smoke_ports_release() {
  local deadline=$((SECONDS + 5))
  while (( SECONDS < deadline )); do
    if assert_smoke_port_released "$g0liteLLaMa_host" "$g0liteLLaMa_port" >/dev/null 2>&1 &&
      assert_smoke_port_released "$runtime_host" "$runtime_port" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.1
  done
  printf 'Smoke cleanup owned PIDs: %s\n' "${owned_pids[*]}" >&2
  return 1
}

cleanup() {
  local status=$?
  local cleanup_status=0

  terminate_owned_processes || cleanup_status=1
  wait_for_smoke_ports_release || cleanup_status=1
  assert_smoke_port_released "$g0liteLLaMa_host" "$g0liteLLaMa_port" || cleanup_status=1
  assert_smoke_port_released "$runtime_host" "$runtime_port" || cleanup_status=1

  if [[ "$status" -ne 0 && -f "$g0liteLLaMa_log" ]]; then
    printf '\ng0liteLLaMa log:\n' >&2
    sed -n '1,220p' "$g0liteLLaMa_log" >&2
  fi

  rm -rf "$work_dir"
  if [[ "$status" -eq 0 && "$cleanup_status" -ne 0 ]]; then
    exit "$cleanup_status"
  fi
}
trap 'exit 130' INT TERM HUP
trap cleanup EXIT

g0liteLLaMa_host="${G0LITELLAMA_HOST:-127.0.0.1}"
g0liteLLaMa_port="${G0LITELLAMA_PORT:-"$(pick_port 9479)"}"
runtime_host="${RUNTIME_HOST:-127.0.0.1}"
runtime_port="${RUNTIME_PORT:-"$(pick_port 9481)"}"
g0liteLLaMa_addr="$g0liteLLaMa_host:$g0liteLLaMa_port"
g0liteLLaMa_url="http://$g0liteLLaMa_addr"
upstream_url="http://$runtime_host:$runtime_port"
ready_timeout="${READY_TIMEOUT_SECONDS:-180}"
chat_timeout="${CHAT_TIMEOUT_SECONDS:-240}"
multimodal_timeout="${MULTIMODAL_TIMEOUT_SECONDS:-360}"

printf 'Building g0liteLLaMa...\n'
(
  cd "$root"
  go build -o "$g0liteLLaMa_bin" ./cmd/g0litellama
  mkdir -p "$app_home"
  if [[ -n "${G0LITELLAMA_HOME:-}" && -d "$G0LITELLAMA_HOME/litert-runtimes" ]]; then
    ln -s "$(cd "$G0LITELLAMA_HOME/litert-runtimes" && pwd -P)" "$app_home/litert-runtimes"
  fi
)
create_smoke_account "$g0liteLLaMa_bin" "$app_home"

g0liteLLaMa_args=(
  --headless
  -app-root "$app_home"
  -addr "$g0liteLLaMa_addr"
  -upstream "$upstream_url"
  -runtime-exe "$runtime_exe"
  -runtime-host "$runtime_host"
  -runtime-port "$runtime_port"
  -model-file "$model_file"
  -model-id "$model_id"
)

if [[ "${RUNTIME_VERBOSE:-0}" == "1" ]]; then
  g0liteLLaMa_args+=(-runtime-verbose)
fi

start_isolated_process_group() {
  if command -v python3 >/dev/null 2>&1; then
    exec python3 -c 'import os, sys
try:
    os.setsid()
except OSError:
    pass
os.execvp(sys.argv[1], sys.argv[1:])' "$@"
  fi
  if command -v setsid >/dev/null 2>&1; then
    exec setsid "$@"
  fi
  exec "$@"
}

printf 'Starting g0liteLLaMa at %s with isolated registry=%s...\n' "$g0liteLLaMa_url" "$litert_home/.litert-lm"
(
  cd "$root"
  G0LITELLAMA_HOME="$app_home" G0LITELLAMA_DB_PATH='' RUNTIME_BACKEND_CONFIG='' G0LITELLAMA_EMIT_READINESS=1 \
    LITERT_LM_DIR="$litert_home/.litert-lm" start_isolated_process_group "$g0liteLLaMa_bin" "${g0liteLLaMa_args[@]}"
) >"$g0liteLLaMa_readiness" 2>"$g0liteLLaMa_log" &
g0liteLLaMa_pid="$!"
owned_pids=("$g0liteLLaMa_pid")
g0liteLLaMa_pgid="$(ps -o pgid= -p "$g0liteLLaMa_pid" 2>/dev/null | tr -d ' ' || true)"

runtime_ready_deadline=$((SECONDS + ready_timeout))
while [[ ! -s "$g0liteLLaMa_readiness" ]]; do
  if ! kill -0 "$g0liteLLaMa_pid" >/dev/null 2>&1 || (( SECONDS >= runtime_ready_deadline )); then
    printf 'g0liteLLaMa did not become available before the readiness deadline.\n' >&2
    exit 1
  fi
  sleep 0.1
done
login_smoke_account "$g0liteLLaMa_url"

# The status route reports "starting" while the core is up but the runtime is
# not ready to serve inference, so only "available" means ready here. Keep the
# last observed state so a timeout says which state it stalled in.
wait_for_available_status() {
  local status_json
  local current_pgid
  local last_state="unknown"

  while (( SECONDS < runtime_ready_deadline )); do
    current_pgid="$(ps -o pgid= -p "$g0liteLLaMa_pid" 2>/dev/null | tr -d ' ' || true)"
    if [[ "$current_pgid" == "$g0liteLLaMa_pid" ]]; then
      g0liteLLaMa_pgid="$current_pgid"
    fi
    capture_owned_descendants
    if ! kill -0 "$g0liteLLaMa_pid" >/dev/null 2>&1; then
      printf 'g0liteLLaMa exited before becoming available.\n' >&2
      return 1
    fi

    if status_json="$(smoke_curl --max-time 5 "$g0liteLLaMa_url/g0litellama/v1/status" 2>/dev/null)"; then
      last_state="$(STATUS_JSON="$status_json" bun --eval '
        const status = JSON.parse(process.env.STATUS_JSON);
        process.stdout.write(String(status.state ?? "unknown"));
      ' 2>/dev/null || printf 'unparseable')"
      if [[ "$last_state" == "available" ]]; then
        printf '%s\n' "$status_json"
        return 0
      fi
    fi

    sleep 1
  done

  printf 'g0liteLLaMa did not become available within %s seconds (last state: %s).\n' "$ready_timeout" "$last_state" >&2
  return 1
}

status_json="$(wait_for_available_status)"
printf 'g0liteLLaMa status:\n'
STATUS_JSON="$status_json" bun --eval '
  const status = JSON.parse(process.env.STATUS_JSON);
  console.log(JSON.stringify({
    state: status.state,
    runtime: status.runtime,
    backends: status.backends,
    multimodal: status.capabilities?.multimodal,
  }, null, 2));
'

models_json="$(smoke_curl --max-time 20 "$g0liteLLaMa_url/v1/models")"
MODELS_JSON="$models_json" MODEL_ID="$model_id" bun --eval '
  const models = JSON.parse(process.env.MODELS_JSON);
  const ids = (models.data || []).map((model) => model.id);
  if (!ids.includes(process.env.MODEL_ID)) {
    console.error(`Model ${process.env.MODEL_ID} was not advertised. IDs: ${ids.join(", ")}`);
    process.exit(1);
  }
  console.log(`Advertised models: ${ids.join(", ")}`);
'

run_backend_probe() {
  local probe_payload probe_json task_id deadline state_json task_result task_status task_error
  probe_payload='{"managed":[{"runtime":"litert","backend":"cpu"}]}'
  probe_json="$(
    smoke_curl --max-time "$chat_timeout" \
      "$g0liteLLaMa_url/g0litellama/v1/backend-probes" \
      -H 'Content-Type: application/json' \
      -d "$probe_payload"
  )"
  task_id="$(PROBE_JSON="$probe_json" bun --eval '
    const response = JSON.parse(process.env.PROBE_JSON);
    process.stdout.write(String(response.taskId ?? ""));
  ')"
  if [[ -z "$task_id" ]]; then
    printf 'Backend probe did not return a task: %s\n' "$probe_json" >&2
    return 1
  fi

  deadline=$((SECONDS + ready_timeout))
  while (( SECONDS < deadline )); do
    if state_json="$(smoke_curl --max-time 5 "$g0liteLLaMa_url/g0litellama/v1/state" 2>/dev/null)"; then
      task_result="$(STATE_JSON="$state_json" TASK_ID="$task_id" bun --eval '
        const state = JSON.parse(process.env.STATE_JSON);
        const task = state.tasks?.items?.[process.env.TASK_ID];
        process.stdout.write(`${task?.status ?? "pending"}\t${task?.error ?? ""}`);
      ' 2>/dev/null || true)"
      IFS=$'\t' read -r task_status task_error <<< "$task_result"
      case "$task_status" in
        completed)
          printf 'Managed backend probe completed: litert/cpu\n'
          return 0
          ;;
        failed|cancelled)
          printf 'Backend probe %s: %s\n' "$task_status" "$task_error" >&2
          return 1
          ;;
      esac
    fi
    sleep 0.2
  done

  printf 'Backend probe did not complete within %s seconds.\n' "$ready_timeout" >&2
  return 1
}

wait_for_multimodal_capability_status() {
  local deadline=$((SECONDS + ready_timeout))
  local status_json last_state="unknown"
  while (( SECONDS < deadline )); do
    if status_json="$(smoke_curl --max-time 5 "$g0liteLLaMa_url/g0litellama/v1/status" 2>/dev/null)"; then
      last_state="$(STATUS_JSON="$status_json" bun --eval '
        const status = JSON.parse(process.env.STATUS_JSON);
        const capability = status.capabilities?.multimodal;
        const ready = capability?.state === "available" &&
          capability.imageBackends?.includes("cpu") && capability.audioBackends?.includes("cpu");
        process.stdout.write(ready ? "available" : capability?.state === "unknown" ? "text-only" : String(capability?.state ?? "missing"));
      ' 2>/dev/null || printf 'unparseable')"
      case "$last_state" in
        available)
          printf 'Multimodal capability: available (cpu)\n'
          return 0
          ;;
        text-only)
          printf 'Multimodal capability: unknown (text-only probe)\n'
          return 0
          ;;
      esac
    fi
    sleep 1
  done

  printf 'Multimodal capability did not become probe-backed within %s seconds (last state: %s).\n' "$ready_timeout" "$last_state" >&2
  return 1
}

payload="$(
  MODEL_ID="$model_id" bun --eval '
    console.log(JSON.stringify({
      model: process.env.MODEL_ID,
      messages: [{ role: "user", content: "Say OK." }],
      stream: false,
    }));
  '
)"
chat_json="$(
  smoke_curl --max-time "$chat_timeout" \
    "$g0liteLLaMa_url/v1/chat/completions" \
    -H 'Content-Type: application/json' \
    -d "$payload"
)"
CHAT_JSON="$chat_json" bun --eval '
  const response = JSON.parse(process.env.CHAT_JSON);
  const text = response.choices?.[0]?.message?.content;
  if (typeof text !== "string" || text.length === 0) {
    console.error("Chat response did not include assistant text.");
    process.exit(1);
  }
  console.log(`Assistant: ${text}`);
'

run_backend_probe
wait_for_multimodal_capability_status

sample_image="$work_dir/sample.png"
SAMPLE_IMAGE="$sample_image" bun --eval '
  const fs = require("fs");
  const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMB/6X+XioAAAAASUVORK5CYII=";
  fs.writeFileSync(process.env.SAMPLE_IMAGE, Buffer.from(png, "base64"));
'
multimodal_payload="$(
  SAMPLE_IMAGE="$sample_image" bun --eval "$(cat <<'BUN'
const fs = require("fs");
console.log(JSON.stringify({
  prompt: "Describe this image in three words.",
  backend: "cpu",
  visionBackend: "cpu",
  attachments: [
    {
      name: "sample.png",
      mimeType: "image/png",
      dataBase64: fs.readFileSync(process.env.SAMPLE_IMAGE).toString("base64"),
    },
  ],
}));
BUN
)"
)"
multimodal_json="$(
  smoke_curl --max-time "$multimodal_timeout" \
    "$g0liteLLaMa_url/g0litellama/v1/multimodal" \
    -H 'Content-Type: application/json' \
    -d "$multimodal_payload"
)"
MULTIMODAL_JSON="$multimodal_json" bun --eval '
  const response = JSON.parse(process.env.MULTIMODAL_JSON);
  const text = response.text;
  if (typeof text !== "string" || text.length === 0) {
    console.error(`Multimodal response did not include text: ${JSON.stringify(response)}`);
    process.exit(1);
  }
  console.log(`Multimodal assistant: ${text}`);
'

printf 'Real LiteRT-LM g0liteLLaMa smoke passed.\n'
