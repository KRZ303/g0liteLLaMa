#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
folder="$root/dist/debug"
binary="$folder/g0litellama"

mkdir -p "$folder"
(cd "$root" && go build -o "$binary" ./cmd/g0litellama)
(cd "$root/tui" && go build -o "$folder/g0litellama-tui" ./cmd/g0litellama-tui)

printf 'Binary folder: %s\nRun: %s\n' "$folder" "$root/debug-g0litellama.sh"
