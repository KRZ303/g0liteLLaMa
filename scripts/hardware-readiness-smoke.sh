#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HOST="${G0LITELLAMA_SMOKE_HOST:-127.0.0.1}"
PORT="${G0LITELLAMA_SMOKE_PORT:-19379}"
BASE_URL="http://${HOST}:${PORT}"

cd "$ROOT"
source "$ROOT/scripts/smoke-account.sh"

tmpdir="$(mktemp -d)"
log="$tmpdir/g0litellama.log"
readiness="$tmpdir/readiness.json"
executable="$tmpdir/g0litellama"
app_home="$tmpdir/app-home"
cleanup() {
  if [[ -n "${server_pid:-}" ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$tmpdir"
}
trap 'exit 130' INT TERM HUP
trap cleanup EXIT

go build -o "$executable" ./cmd/g0litellama
create_smoke_account "$executable" "$app_home"
G0LITELLAMA_HOME="$app_home" G0LITELLAMA_DB_PATH='' G0LITELLAMA_EMIT_READINESS=1 "$executable" \
  -app-root "$app_home" \
  -addr "${HOST}:${PORT}" \
  -launch-runtime=false \
  --headless >"$readiness" 2>"$log" &
server_pid=$!

for _ in $(seq 1 80); do
  if [[ -s "$readiness" ]]; then
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then
    cat "$log" >&2
    exit 1
  fi
  sleep 0.25
done
if [[ ! -s "$readiness" ]]; then
  printf 'The headless core did not report readiness.\n' >&2
  exit 1
fi
login_smoke_account "$BASE_URL"

echo "== hardware =="
smoke_curl "$BASE_URL/g0litellama/v1/hardware"
echo
echo "== backend readiness =="
smoke_curl "$BASE_URL/g0litellama/v1/backend-readiness"
echo
