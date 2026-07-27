#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
target="${1:-$(rustc -vV | awk '/^host:/ { print $2 }')}"
app="${2:-$root/desktop/src-tauri/target/$target/release/bundle/macos/g0liteLLaMa.app}"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/g0litellama-packaged.XXXXXX")"
launcher="$app/Contents/MacOS/g0litellama-desktop"
app_pid=0
sidecar_pid=0
second_pid=0

alive() { kill -0 "$1" 2>/dev/null; }
cleanup() {
  set +e
  (( app_pid > 0 )) && alive "$app_pid" && kill -KILL "$app_pid"
  (( sidecar_pid > 0 )) && alive "$sidecar_pid" && kill -KILL "$sidecar_pid"
  (( second_pid > 0 )) && alive "$second_pid" && kill -KILL "$second_pid"
  find "$tmp" -depth -delete
}
trap cleanup EXIT INT TERM

[[ "$(uname -s)" == Darwin ]] || { echo "packaged smoke requires macOS" >&2; exit 1; }
[[ -x "$launcher" ]] || { echo "packaged desktop launcher is missing: $launcher" >&2; exit 1; }

G0LITELLAMA_HOME="$tmp/home" "$launcher" >"$tmp/app.out" 2>"$tmp/app.err" &
app_pid=$!
for _ in {1..160}; do
  sidecar_pid="$(pgrep -P "$app_pid" -f '/g0litellama($| )' | head -n 1 || true)"
  [[ -n "$sidecar_pid" ]] && break
  alive "$app_pid" || { cat "$tmp/app.err" >&2; echo "packaged desktop exited during startup" >&2; exit 1; }
  sleep 0.05
done
[[ -n "$sidecar_pid" ]] || { echo "packaged sidecar did not start" >&2; exit 1; }

"$app/Contents/MacOS/g0litellama" --desktop
sleep 0.5
[[ "$(pgrep -P "$app_pid" -f '/g0litellama($| )' | wc -l | tr -d ' ')" == 1 ]] || { echo "installed CLI desktop entrypoint started another service" >&2; exit 1; }

G0LITELLAMA_HOME="$tmp/home" "$launcher" >"$tmp/second.out" 2>"$tmp/second.err" &
second_pid=$!
for _ in {1..100}; do
  alive "$second_pid" || break
  sleep 0.05
done
alive "$second_pid" && { echo "second desktop instance stayed alive" >&2; exit 1; }
second_pid=0
[[ "$(pgrep -P "$app_pid" -f '/g0litellama($| )' | wc -l | tr -d ' ')" == 1 ]] || { echo "second instance started another service" >&2; exit 1; }

kill -KILL "$app_pid"
wait "$app_pid" 2>/dev/null || true
app_pid=0
for _ in {1..100}; do
  alive "$sidecar_pid" || break
  sleep 0.05
done
alive "$sidecar_pid" && { echo "packaged sidecar survived shell crash" >&2; exit 1; }
sidecar_pid=0
echo "packaged macOS app/CLI launch, single-instance, and shell-crash cleanup passed"
