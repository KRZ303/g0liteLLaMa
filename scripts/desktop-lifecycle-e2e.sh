#!/usr/bin/env bash
# Desktop shell lifecycle E2E.
#
# One process boots the core in-process: no sidecar, no readiness protocol.
# This check builds the shell from source, starts it with a temporary
# application root, and proves the single-process, single-listener, clean-signal
# contract. It is non-interactive and needs only ps, and optionally lsof and
# curl. It exits 0 with a skip message when the platform libraries are missing.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
platform="$(uname -s)"
if [[ "$platform" != Darwin ]]; then
  echo "desktop lifecycle E2E: skipped: run this script on macOS or use desktop-lifecycle-e2e.ps1 on Windows"
  exit 0
fi
tmp="$(mktemp -d "${TMPDIR:-/tmp}/g0litellama-desktop-e2e.XXXXXX")"
binary="$tmp/g0litellama-desktop"
build_log="$tmp/build.log"
log="$tmp/desktop.log"
pid=0

die() {
  echo "desktop lifecycle E2E: $*" >&2
  exit 1
}

skip() {
  echo "desktop lifecycle E2E: skipped: $*"
  exit 0
}

alive() {
  kill -0 "$1" 2>/dev/null
}

cleanup() {
  set +e
  if [[ "$pid" != 0 ]] && alive "$pid"; then
    kill -KILL "$pid" 2>/dev/null
  fi
  if [[ "$pid" != 0 ]]; then
    wait "$pid" 2>/dev/null
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

command -v go >/dev/null 2>&1 || skip "the Go toolchain is not installed"
xcrun --find clang >/dev/null 2>&1 || skip "the macOS build toolchain is not installed"

echo "desktop lifecycle E2E: building the shell from source"
if ! (cd "$root/desktop/wails" && GOWORK=off go build -tags production -trimpath -o "$binary" .) >"$build_log" 2>&1; then
  if grep -qE '(cannot find -l|library not found|pkg-config|Package .* was not found)' "$build_log"; then
    tail -n 40 "$build_log" >&2
    die "the installed Wails platform libraries are not linkable on $platform"
  fi
  tail -n 40 "$build_log" >&2
  die "the desktop shell did not build"
fi
[[ -x "$binary" ]] || die "the desktop shell binary is missing"

G0LITELLAMA_HOME="$tmp/home" G0LITELLAMA_DB_PATH="$tmp/home/state.db" G0LITELLAMA_BACKGROUND_TEST=1 "$binary" >"$log" 2>&1 &
pid=$!

url=""
deadline=$((SECONDS + 40))
while (( SECONDS < deadline )); do
  if ! alive "$pid"; then
    tail -n 40 "$log" >&2
    die "the shell exited before the core reported a listener"
  fi
  url="$(sed -n 's/.*desktop core listening at \(http:[^ ]*\).*/\1/p' "$log" | tail -n 1)"
  [[ -n "$url" ]] && break
  sleep 0.1
done
if [[ -z "$url" ]]; then
  tail -n 40 "$log" >&2
  die "the desktop core did not report a loopback listener"
fi

[[ "$url" == http://127.0.0.1:9379 ]] || die "the core reported an unexpected origin: $url"
port="${url##*:}"
echo "desktop lifecycle E2E: core listening at $url"

processes="$(ps -axo pid=,command= | awk -v bin="$binary" '$2 == bin { count++ } END { print count + 0 }')"
[[ "$processes" == 1 ]] || die "expected one desktop shell process, found $processes"

children="$(pgrep -P "$pid" 2>/dev/null || true)"
for child in $children; do
  command_line="$(ps -o command= -p "$child" 2>/dev/null || true)"
  name="${command_line%% *}"
  case "$(basename "${name:-child}")" in
    g0litellama|g0litellama.exe) die "the shell spawned a child core process: $command_line" ;;
  esac
done

if command -v lsof >/dev/null 2>&1; then
  listeners="$(lsof -nP -iTCP -sTCP:LISTEN -a -p "$pid" 2>/dev/null | awk 'NR > 1')"
  count="$(printf '%s' "$listeners" | grep -c . || true)"
  [[ "$count" == 1 ]] || {
    printf '%s\n' "$listeners" >&2
    die "expected one loopback listener, found ${count:-0}"
  }
  echo "$listeners" | grep -q "127.0.0.1:$port" || die "the listener does not own $url"
elif command -v curl >/dev/null 2>&1; then
  echo "desktop lifecycle E2E: lsof is missing; listener count was not asserted"
else
  echo "desktop lifecycle E2E: lsof and curl are missing; listener count was not asserted"
fi

if command -v curl >/dev/null 2>&1; then
  curl -fsS -o /dev/null --max-time 2 "$url/g0litellama/v1/health" || die "public health did not respond"
  [[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 2 "$url/g0litellama/v1/status")" == 401 ]] || die "the core did not reject unauthenticated status"
fi

if grep -qE '(^panic:|^fatal error:|goroutine [0-9]+ \[running\]:)' "$log"; then
  tail -n 40 "$log" >&2
  die "the desktop shell panicked"
fi

kill -TERM "$pid"
deadline=$((SECONDS + 25))
while (( SECONDS < deadline )); do
  alive "$pid" || break
  sleep 0.1
done
alive "$pid" && die "the desktop shell ignored SIGTERM"

status=0
wait "$pid" || status=$?
pid=0
[[ "$status" == 0 || "$status" == 143 ]] || die "SIGTERM produced exit status $status"

if grep -qE '(^panic:|^fatal error:|goroutine [0-9]+ \[running\]:)' "$log"; then
  die "the desktop shell panicked during shutdown"
fi

if command -v lsof >/dev/null 2>&1; then
  if lsof -nP -iTCP:"$port" -sTCP:LISTEN 2>/dev/null | grep -q LISTEN; then
    die "listener residue on 127.0.0.1:$port after SIGTERM"
  fi
fi

residual="$(ps -axo pid=,command= | awk -v bin="$binary" '$2 == bin { count++ } END { print count + 0 }')"
[[ "$residual" == 0 ]] || die "desktop shell process residue after SIGTERM"

echo "ok: one process, one loopback listener, no child core process"
echo "ok: clean SIGTERM exit with no listener or process residue"
echo "desktop lifecycle E2E passed"
