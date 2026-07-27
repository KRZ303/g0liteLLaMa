#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
manifest="$root/desktop/src-tauri/Cargo.toml"
target="$(rustc -vV | awk '/^host:/ { print $2 }')"
external="$root/desktop/src-tauri/binaries/g0litellama-$target"
adjacent="$root/desktop/src-tauri/target/debug/g0litellama"
app="$root/desktop/src-tauri/target/debug/g0litellama-desktop"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/g0litellama-desktop-e2e.XXXXXX")"
fixture="$tmp/g0litellama-fixture"
tracked=(0)
adjacent_saved=0
adjacent_mutated=0

die() {
  echo "desktop lifecycle E2E: $*" >&2
  exit 1
}

alive() {
  local state
  state="$(ps -p "$1" -o state= 2>/dev/null | tr -d ' ' || true)"
  [[ -n "$state" && "$state" != Z* ]]
}

track() {
  tracked+=("$1")
}

untrack() {
  local pid="$1" kept=(0) item
  for item in "${tracked[@]}"; do
    [[ "$item" == 0 || "$item" == "$pid" ]] || kept+=("$item")
  done
  tracked=("${kept[@]}")
}

cleanup() {
  local pid
  set +e
  for pid in "${tracked[@]}"; do
    [[ "$pid" == 0 ]] && continue
    alive "$pid" && kill -KILL "$pid"
  done
  for pid in "${tracked[@]}"; do
    [[ "$pid" == 0 ]] && continue
    wait "$pid" 2>/dev/null
  done
  if [[ "$adjacent_mutated" == 1 ]]; then
    if [[ "$adjacent_saved" == 1 ]]; then
      cp "$tmp/adjacent.saved" "$adjacent"
    else
      rm -f "$adjacent"
    fi
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

wait_event() {
  local file="$1" text="$2" seconds="$3" deadline
  deadline=$((SECONDS + seconds))
  while (( SECONDS < deadline )); do
    grep -Fq "$text" "$file" 2>/dev/null && return 0
    if grep -Fq $'\tchat-error=' "$file" 2>/dev/null; then
      die "$(awk -F '\t' '$3 ~ /^chat-error=/ { print $3; exit }' "$file")"
    fi
    sleep 0.05
  done
  [[ ! -s "$file.app.out" ]] || { echo "--- $file.app.out" >&2; tail -n 40 "$file.app.out" >&2; }
  [[ ! -s "$file.app.err" ]] || { echo "--- $file.app.err" >&2; tail -n 40 "$file.app.err" >&2; }
  [[ ! -s "$file" ]] || { echo "--- $file" >&2; tail -n 40 "$file" >&2; }
  die "timed out waiting for '$text' in $file"
}

wait_dead() {
  local pid="$1" seconds="$2" deadline
  deadline=$((SECONDS + seconds))
  while (( SECONDS < deadline )); do
    alive "$pid" || { untrack "$pid"; return 0; }
    sleep 0.05
  done
  die "PID $pid remained alive"
}

window_state() {
  /usr/bin/swift - "$1" "$2" <<'SWIFT'
import CoreGraphics
import Foundation

guard CommandLine.arguments.count == 3,
      let rawPID = Int32(CommandLine.arguments[1]),
      ["hidden", "visible"].contains(CommandLine.arguments[2]) else {
  exit(2)
}

guard let windows = CGWindowListCopyWindowInfo(
  [.optionOnScreenOnly, .excludeDesktopElements],
  kCGNullWindowID
) as? [[String: Any]] else {
  exit(2)
}

let visible = windows.contains { window in
  let owner = window[kCGWindowOwnerPID as String] as? Int
  let layer = window[kCGWindowLayer as String] as? Int
  return owner == Int(rawPID) && layer == 0
}
let expectedVisible = CommandLine.arguments[2] == "visible"
exit(visible == expectedVisible ? 0 : 1)
SWIFT
}

wait_window_state() {
  local pid="$1" expected="$2" seconds="$3" deadline
  deadline=$((SECONDS + seconds))
  while (( SECONDS < deadline )); do
    window_state "$pid" "$expected" && return 0
    sleep 0.05
  done
  die "PID $pid did not become $expected"
}

native_app_visibility() {
  /usr/bin/swift - "$1" "$2" <<'SWIFT'
import AppKit
import Foundation

guard CommandLine.arguments.count == 3,
      let rawPID = Int32(CommandLine.arguments[1]),
      let app = NSRunningApplication(processIdentifier: rawPID),
      !app.isTerminated else {
  exit(2)
}

switch CommandLine.arguments[2] {
case "hide":
  _ = app.hide()
case "show":
  _ = app.unhide()
  _ = app.activate(options: [.activateAllWindows])
default:
  exit(2)
}
exit(0)
SWIFT
}

event_pid() {
  awk -F '\t' -v event="$2" '$3 == event { print $2; exit }' "$1"
}

event_value() {
  awk -F '\t' -v prefix="$2" 'index($3, prefix) == 1 { print substr($3, length(prefix) + 1); exit }' "$1"
}

kill_app() {
  local pid="$1"
  kill -KILL "$pid"
  wait "$pid" 2>/dev/null || true
  untrack "$pid"
}

launch_app() {
  local mode="$1" log="$2" port="${3:-}" stream_ms="${4:-}"
  : >"$log"
  G0LITELLAMA_DESKTOP_FIXTURE_MODE="$mode" \
    G0LITELLAMA_DESKTOP_FIXTURE_LOG="$log" \
    G0LITELLAMA_DESKTOP_FIXTURE_PORT="$port" \
    G0LITELLAMA_DESKTOP_FIXTURE_STREAM_MS="$stream_ms" \
    "$app" >"$log.app.out" 2>"$log.app.err" &
  launched_pid=$!
  track "$launched_pid"
}

assert_exclusive() {
  local bundle_app existing
  bundle_app="$root/desktop/src-tauri/target/debug/bundle/macos/g0liteLLaMa.app/Contents/MacOS/g0litellama-desktop"
  existing="$(ps -ax -o pid=,command= | awk -v direct="$app" -v bundle="$bundle_app" '$2 == direct || $2 == bundle { print $1 }')"
  [[ -z "$existing" ]] || die "exclusive single-instance gate blocked by existing desktop PID(s): $existing"
}

prepare() {
  [[ "$(uname -s)" == Darwin ]] || die "native Tauri process gate currently requires macOS"
  [[ -f "$manifest" ]] || die "missing $manifest"
  assert_exclusive
  mkdir -p "$(dirname "$external")"
  (cd "$root" && bun run web:build)
  (cd "$root" && go build -trimpath -o "$fixture" ./cmd/g0litellama-desktop-fixture)
  (cd "$root" && scripts/build-desktop-sidecar.sh >/dev/null)
  (cd "$root" && cargo build --manifest-path "$manifest" --bin g0litellama-desktop)
  [[ -x "$app" ]] || die "native Tauri binary was not built"
  cmp -s "$external" "$adjacent" || die "Tauri did not stage the configured external binary"
  assert_exclusive
  if [[ -f "$adjacent" ]]; then
    cp "$adjacent" "$tmp/adjacent.saved"
    adjacent_saved=1
  fi
  adjacent_mutated=1
  cp "$fixture" "$adjacent"
  chmod 0755 "$adjacent"
}

healthy_case() {
  local log="$tmp/healthy.log" sidecar second starts url
  launch_app healthy "$log"
  local first="$launched_pid"
  wait_event "$log" $'\tready url=' 8
  wait_event "$log" $'\tsession' 3
  wait_event "$log" $'\thealth' 3
  sidecar="$(event_pid "$log" "start mode=healthy")"
  [[ -n "$sidecar" ]] || die "healthy sidecar PID was not recorded"
  track "$sidecar"
  [[ "$(ps -p "$sidecar" -o ppid= | tr -d ' ')" == "$first" ]] || die "Tauri does not own healthy sidecar $sidecar"

  G0LITELLAMA_DESKTOP_FIXTURE_MODE=healthy \
    G0LITELLAMA_DESKTOP_FIXTURE_LOG="$log" \
    "$app" >"$log.second.out" 2>"$log.second.err" &
  second=$!
  track "$second"
  wait_dead "$second" 6
  wait "$second" 2>/dev/null || true
  starts="$(awk -F '\t' '$3 == "start mode=healthy" { count++ } END { print count + 0 }' "$log")"
  [[ "$starts" == 1 ]] || die "second instance launched another sidecar"
  alive "$first" || die "first instance exited after second-instance signal"

  url="$(event_value "$log" "ready url=")"
  kill_app "$first"
  wait_event "$log" $'\tcontrol=eof' 5
  wait_event "$log" $'\tstopped' 5
  wait_dead "$sidecar" 5
  if curl --silent --show-error --max-time 1 "$url/g0litellama/v1/health" >/dev/null 2>&1; then
    die "healthy listener remained on $url after shell crash"
  fi
  echo "ok: launch, authenticated bootstrap, single instance, shell-crash EOF, no listener residue"
}

failure_case() {
  local mode="$1" marker="$2" timeout="$3" log sidecar app_pid
  log="$tmp/$mode.log"
  launch_app "$mode" "$log"
  app_pid="$launched_pid"
  wait_event "$log" $'\tstart mode='"$mode" "$timeout"
  sidecar="$(event_pid "$log" "start mode=$mode")"
  [[ -n "$sidecar" ]] || die "$mode sidecar PID was not recorded"
  track "$sidecar"
  wait_event "$log" $'\t'"$marker" "$timeout"
  wait_dead "$sidecar" "$timeout"
  alive "$app_pid" || die "native shell exited instead of presenting recoverable $mode state"
  kill_app "$app_pid"
  echo "ok: $mode fails bounded with no sidecar residue"
}

port_collision_case() {
  local address_file="$tmp/holder.address" holder address port log="$tmp/port-collision.log" sidecar app_pid
  "$fixture" --hold-port >"$address_file" &
  holder=$!
  track "$holder"
  wait_event "$address_file" "127.0.0.1:" 3
  address="$(head -n 1 "$address_file")"
  port="${address##*:}"
  launch_app port-collision "$log" "$port"
  app_pid="$launched_pid"
  wait_event "$log" $'\tbind-error' 5
  sidecar="$(event_pid "$log" "start mode=port-collision")"
  [[ -n "$sidecar" ]] || die "port-collision sidecar PID was not recorded"
  track "$sidecar"
  wait_dead "$sidecar" 5
  alive "$holder" || die "fixture port holder exited unexpectedly"
  alive "$app_pid" || die "native shell exited instead of presenting recoverable port-collision state"
  kill_app "$app_pid"
  kill -KILL "$holder"
  wait "$holder" 2>/dev/null || true
  untrack "$holder"
  echo "ok: occupied port fails cleanly without disturbing the exact listener owner"
}

stream_case() {
  local log="$tmp/long-stream.log" sidecar app_pid
  launch_app long-stream "$log" "" 50
  app_pid="$launched_pid"
  wait_event "$log" $'\tstream-start' 8
  wait_event "$log" $'\tstream-complete' 8
  sidecar="$(event_pid "$log" "start mode=long-stream")"
  [[ -n "$sidecar" ]] || die "stream sidecar PID was not recorded"
  track "$sidecar"
  kill_app "$app_pid"
  wait_event "$log" $'\tcontrol=eof' 5
  wait_dead "$sidecar" 5
  echo "ok: native WebView consumed the long streaming fixture"
}

chat_hide_show_case() {
  local log="$tmp/chat-hide-show.log" sidecar app_pid url requests
  local stream_ms="${G0LITELLAMA_DESKTOP_CHAT_STREAM_MS:-250}"
  local stream_timeout=$(((stream_ms * 4 + 999) / 1000 + 8))

  launch_app chat-hide-show "$log" "" "$stream_ms"
  app_pid="$launched_pid"
  wait_event "$log" $'\tready url=' 8
  wait_event "$log" $'\tchat-request' 8
  wait_event "$log" $'\tchat-first-delta-rendered' 5
  sidecar="$(event_pid "$log" "start mode=chat-hide-show")"
  url="$(event_value "$log" "ready url=")"
  [[ -n "$sidecar" && -n "$url" ]] || die "chat lifecycle fixture did not expose its PID and URL"
  track "$sidecar"

  native_app_visibility "$app_pid" hide || die "native AppKit hide rejected PID $app_pid"
  wait_window_state "$app_pid" hidden 5
  curl --silent --show-error --fail --max-time 2 --data-binary hidden "$url/fixture/window-state" >/dev/null
  wait_event "$log" $'\tchat-hidden-observed' 3
  wait_event "$log" $'\tchat-post-hide-delta-served' 3
  wait_event "$log" $'\tchat-transcript-complete=The selected runner finished.' "$stream_timeout"
  window_state "$app_pid" hidden || die "chat window became visible before the SSE transcript completed"

  native_app_visibility "$app_pid" show || die "native AppKit show rejected PID $app_pid"
  wait_window_state "$app_pid" visible 5
  curl --silent --show-error --fail --max-time 2 --data-binary shown "$url/fixture/window-state" >/dev/null
  wait_event "$log" $'\tchat-transcript-restored=The selected runner finished.' 5

  requests="$(awk -F '\t' '$3 == "chat-request" { count++ } END { print count + 0 }' "$log")"
  [[ "$requests" == 1 ]] || die "chat lifecycle issued $requests inference requests, want one"

  kill_app "$app_pid"
  wait_event "$log" $'\tcontrol=eof' 5
  wait_dead "$sidecar" 5
  echo "ok: one OpenAI SSE Chat request completed while the native Tauri window was hidden and its transcript survived Show"
}

ui_case() {
  local log="$tmp/stubborn-tree.log" sidecar tree app_pid timeout="${G0LITELLAMA_DESKTOP_UI_TIMEOUT:-120}"
  local stream_ms="${G0LITELLAMA_DESKTOP_UI_STREAM_MS:-500}"
  local stream_timeout=$(((stream_ms * 20 + 999) / 1000 + 10))
  launch_app stubborn-tree "$log"
  app_pid="$launched_pid"
  wait_event "$log" $'\tready url=' 8
  wait_event "$log" $'\ttree-pid=' 3
  sidecar="$(event_pid "$log" "start mode=stubborn-tree")"
  tree="$(event_value "$log" "tree-pid=")"
  [[ -n "$sidecar" && -n "$tree" ]] || die "stubborn process tree PIDs were not recorded"
  track "$sidecar"
  track "$tree"
  echo "UI_READY stubborn-tree app=$app_pid sidecar=$sidecar child=$tree"
  echo "Close the window; use tray Show, Hide, Show, then Quit."
  wait_dead "$app_pid" "$timeout"
  wait "$app_pid" 2>/dev/null || true
  wait_event "$log" $'\tcontrol=quit-ignored' 5
  wait_dead "$sidecar" 5
  wait_dead "$tree" 5
  echo "ok: tray Quit escalated only the owned stubborn process tree"

  log="$tmp/ui-stream.log"
  launch_app long-stream "$log" "" "$stream_ms"
  app_pid="$launched_pid"
  wait_event "$log" $'\tstream-start' 10
  sidecar="$(event_pid "$log" "start mode=long-stream")"
  track "$sidecar"
  echo "UI_READY long-stream app=$app_pid sidecar=$sidecar"
  echo "Hide now; wait for UI_STREAM_COMPLETE; Show, capture proof, then tray Quit."
  wait_window_state "$app_pid" hidden "$timeout"
  echo "UI_HIDDEN"
  wait_event "$log" $'\tstream-complete' "$stream_timeout"
  echo "UI_STREAM_COMPLETE"
  wait_dead "$app_pid" "$timeout"
  wait "$app_pid" 2>/dev/null || true
  wait_event "$log" $'\tcontrol=quit' 5
  wait_dead "$sidecar" 5
  echo "ok: stream completed while hidden and tray Quit reaped the service"
}

prepare
if [[ "${1:-}" == "--ui" ]]; then
  ui_case
  echo "desktop lifecycle native UI E2E passed"
  exit 0
fi
if [[ "${1:-}" == "--chat-hide-show" ]]; then
  chat_hide_show_case
  echo "desktop lifecycle native Chat hide/show E2E passed"
  exit 0
fi
[[ $# == 0 ]] || die "usage: scripts/desktop-lifecycle-e2e.sh [--ui|--chat-hide-show]"

healthy_case
failure_case early-exit early-exit 5
failure_case invalid-readiness invalid-readiness 5
failure_case chatty-timeout start\ mode=chatty-timeout 14
port_collision_case
stream_case
chat_hide_show_case
echo "desktop lifecycle process E2E passed"
echo "UI_REQUIRED: run scripts/desktop-lifecycle-e2e.sh --ui for manual close/tray proof"
