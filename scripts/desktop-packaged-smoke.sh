#!/usr/bin/env bash
# Exercise the packaged macOS app bundle.
#
# The bundle holds one shell binary that boots the core in-process. This smoke
# check proves the bundle starts, keeps its single-instance gate, spawns no
# child core process, and leaves no listener behind.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

host_target() {
  case "$(go env GOOS)/$(go env GOARCH)" in
    darwin/arm64) echo aarch64-apple-darwin ;;
    darwin/amd64) echo x86_64-apple-darwin ;;
    *) echo "unsupported host platform: $(go env GOOS)/$(go env GOARCH)" >&2; return 1 ;;
  esac
}

target="${1:-$(host_target)}"
app="${2:-$root/dist/desktop-$target/g0liteLLaMa.app}"
launcher="$app/Contents/MacOS/g0litellama-desktop"
core="$app/Contents/MacOS/g0litellama"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/g0litellama-packaged.XXXXXX")"
log="$tmp/app.log"
pid=0
second=0

alive() { kill -0 "$1" 2>/dev/null; }

cleanup() {
  set +e
  if [[ "$second" != 0 ]] && alive "$second"; then kill -KILL "$second" 2>/dev/null; fi
  if [[ "$pid" != 0 ]] && alive "$pid"; then kill -KILL "$pid" 2>/dev/null; fi
  [[ "$pid" == 0 ]] || wait "$pid" 2>/dev/null
  [[ "$second" == 0 ]] || wait "$second" 2>/dev/null
  rm -rf "$tmp"
}
trap cleanup EXIT INT TERM

[[ "$(uname -s)" == Darwin ]] || { echo "packaged smoke requires macOS" >&2; exit 1; }
[[ -x "$launcher" ]] || { echo "packaged desktop launcher is missing: $launcher" >&2; exit 1; }
[[ -x "$core" ]] || { echo "packaged core binary is missing: $core" >&2; exit 1; }
[[ -f "$app/Contents/Resources/icon.icns" ]] || { echo "packaged icon is missing" >&2; exit 1; }

url=""
G0LITELLAMA_HOME="$tmp/home" G0LITELLAMA_DB_PATH="$tmp/home/state.db" G0LITELLAMA_BACKGROUND_TEST=1 "$launcher" >"$log" 2>&1 &
pid=$!
deadline=$((SECONDS + 40))
while (( SECONDS < deadline )); do
  if ! alive "$pid"; then
    cat "$log" >&2
    echo "packaged desktop exited during startup" >&2
    exit 1
  fi
  url="$(sed -n 's/.*desktop core listening at \(http:[^ ]*\).*/\1/p' "$log" | tail -n 1)"
  [[ -n "$url" ]] && break
  sleep 0.1
done
[[ -n "$url" ]] || { cat "$log" >&2; echo "packaged core did not report a listener" >&2; exit 1; }
port="${url##*:}"
[[ "$url" == http://127.0.0.1:9379 ]] || { echo "packaged core did not bind the default loopback origin" >&2; exit 1; }
[[ "$(curl -sS -o "$tmp/index.html" -w '%{http_code}' "$url/")" == 200 ]] || { echo "packaged SPA is unavailable" >&2; exit 1; }
grep -q '<html' "$tmp/index.html" || { echo "packaged SPA did not return HTML" >&2; exit 1; }
[[ "$(curl -sS -o /dev/null -w '%{http_code}' "$url/g0litellama/v1/health")" == 200 ]] || { echo "packaged health endpoint is unavailable" >&2; exit 1; }
[[ "$(curl -sS -o /dev/null -w '%{http_code}' "$url/g0litellama/v1/status")" == 401 ]] || { echo "packaged API accepted an unauthenticated status request" >&2; exit 1; }

count="$(ps -axo pid=,command= | awk -v bin="$launcher" '$2 == bin { count++ } END { print count + 0 }')"
[[ "$count" == 1 ]] || { echo "expected one packaged shell process, found $count" >&2; exit 1; }
[[ -z "$(pgrep -P "$pid" -f '/g0litellama$' 2>/dev/null || true)" ]] || {
  echo "the packaged shell spawned a child core process" >&2
  exit 1
}

G0LITELLAMA_HOME="$tmp/home" G0LITELLAMA_DB_PATH="$tmp/home/state.db" G0LITELLAMA_BACKGROUND_TEST=1 "$launcher" >"$tmp/second.log" 2>&1 &
second=$!
deadline=$((SECONDS + 10))
while (( SECONDS < deadline )); do
  alive "$second" || break
  sleep 0.1
done
alive "$second" && { echo "second packaged instance stayed alive" >&2; exit 1; }
second=0
count="$(ps -axo pid=,command= | awk -v bin="$launcher" '$2 == bin { count++ } END { print count + 0 }')"
[[ "$count" == 1 ]] || { echo "second instance changed the one-process invariant" >&2; exit 1; }

kill -TERM "$pid"
deadline=$((SECONDS + 25))
while (( SECONDS < deadline )); do
  alive "$pid" || break
  sleep 0.1
done
alive "$pid" && { echo "packaged desktop ignored SIGTERM" >&2; exit 1; }
status=0
wait "$pid" || status=$?
pid=0
[[ "$status" == 0 || "$status" == 143 ]] || { echo "packaged desktop exited with status $status" >&2; exit 1; }

if lsof -nP -iTCP:"$port" -sTCP:LISTEN 2>/dev/null | grep -q LISTEN; then
  echo "listener residue on 127.0.0.1:$port after packaged exit" >&2
  exit 1
fi

echo "packaged macOS app launch, single-instance, in-process core, and SIGTERM cleanup passed"
