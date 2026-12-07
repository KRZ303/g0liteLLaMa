#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [[ "$(uname -s)" != Darwin ]]; then
  printf 'Use build-debug-desktop.sh on macOS or build-debug-desktop.ps1 on Windows.\n' >&2
  exit 1
fi

folder="$root/dist/debug"
binary="$folder/g0litellama-desktop"
mkdir -p "$folder"
cd "$root/desktop/wails"
GOWORK=off go build -trimpath -o "$binary" .
printf 'Built: %s\n' "$binary"
