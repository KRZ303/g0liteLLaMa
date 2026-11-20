#!/usr/bin/env bash
# Run the desktop shell from source against the Vite dev server.
#
# The shell is one process: it boots the core in-process and loads the dev
# origin, so no sidecar or bundle step is needed. Vite stops when the shell
# exits. The shell is compiled from source into a temporary directory so the
# launched process is the shell itself rather than a `go run` parent.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$root"
[[ "$(uname -s)" == Darwin ]] || {
  printf 'Use desktop.sh on macOS or desktop.ps1 on Windows. On Linux, run ./launch-g0litellama.sh.\n' >&2
  exit 1
}

dev_origin="http://127.0.0.1:5173"
scratch="$(mktemp -d "${TMPDIR:-/tmp}/g0litellama-desktop-dev.XXXXXX")"
binary="$scratch/g0litellama-desktop"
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
  rm -rf "$scratch"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

command -v go >/dev/null 2>&1 || {
  printf 'The Go toolchain is not installed.\n' >&2
  exit 1
}

printf 'Building the desktop shell from source.\n'
(cd "$root/desktop/wails" && GOWORK=off go build -trimpath -o "$binary" .)

ui_dev=web:dev
[[ "${G0LITELLAMA_UI:-}" != next ]] || ui_dev=ui:dev
VITE_G0LITELLAMA_ORIGIN="http://127.0.0.1:9379" bun run "$ui_dev" &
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
