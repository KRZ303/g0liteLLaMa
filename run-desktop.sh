#!/usr/bin/env bash
# Run the debug desktop shell against the Vite dev server.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$root"
[[ "$(uname -s)" == Darwin ]] || {
  printf 'Use run-desktop.sh on macOS or run-desktop.ps1 on Windows. On Linux, run ./run.sh.\n' >&2
  exit 1
}

dev_origin="http://127.0.0.1:5173"
binary="$root/dist/debug/g0litellama-desktop"
vite_pid=0
shell_pid=0

cleanup() {
  local status=$?
  if [[ "$shell_pid" != 0 ]] && kill -0 "$shell_pid" 2>/dev/null; then
    kill "$shell_pid" 2>/dev/null || true
    wait "$shell_pid" 2>/dev/null || true
  fi
  if [[ "$vite_pid" != 0 ]] && kill -0 "$vite_pid" 2>/dev/null; then
    kill "$vite_pid" 2>/dev/null || true
    wait "$vite_pid" 2>/dev/null || true
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [[ ! -x "$binary" ]]; then
  "$root/build-debug-desktop.sh"
fi
if [[ ! -f node_modules/vite/bin/vite.js ]]; then
  bun install --frozen-lockfile
fi

VITE_G0LITELLAMA_ORIGIN="http://127.0.0.1:9379" bun run web:dev &
vite_pid=$!

if command -v curl >/dev/null 2>&1; then
  ready=0
  for _ in $(seq 1 150); do
    if ! kill -0 "$vite_pid" 2>/dev/null; then
      printf 'Vite exited before serving %s\n' "$dev_origin" >&2
      exit 1
    fi
    if curl -fsS -o /dev/null "$dev_origin/" 2>/dev/null; then
      ready=1
      break
    fi
    sleep 0.2
  done
  [[ "$ready" == 1 ]] || {
    printf 'Vite did not serve %s within 30 seconds.\n' "$dev_origin" >&2
    exit 1
  }
else
  printf 'curl is unavailable; starting the shell without waiting for Vite.\n' >&2
  sleep 3
fi

printf 'Starting the desktop shell against %s\n' "$dev_origin"
GOWORK=off G0LITELLAMA_DESKTOP_DEV=1 "$binary" &
shell_pid=$!
wait "$shell_pid"
