#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HOST="${G0LITELLAMA_SMOKE_HOST:-127.0.0.1}"
PORT="${G0LITELLAMA_SMOKE_PORT:-19379}"
BASE_URL="http://${HOST}:${PORT}"

cd "$ROOT"

tmpdir="$(mktemp -d)"
log="$tmpdir/g0litellama.log"
cleanup() {
  if [[ -n "${server_pid:-}" ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$tmpdir"
}
trap cleanup EXIT

go run ./cmd/g0litellama \
  -addr "${HOST}:${PORT}" \
  -launch-runtime=false \
  --headless >"$log" 2>&1 &
server_pid=$!

for _ in $(seq 1 80); do
  if curl -fsS "$BASE_URL/g0litellama/v1/status" >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then
    cat "$log" >&2
    exit 1
  fi
  sleep 0.25
done

echo "== hardware =="
curl -fsS "$BASE_URL/g0litellama/v1/hardware"
echo
echo "== backend readiness =="
curl -fsS "$BASE_URL/g0litellama/v1/backend-readiness"
echo
