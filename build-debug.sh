#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
folder="$root/dist/debug"
binary="$folder/g0litellama"

mkdir -p "$folder"
cd "$root"
bun install --frozen-lockfile
bun run web:build
go build -tags webassets -o "$binary" ./cmd/g0litellama

printf 'Binary folder: %s\nRun: %s\n' "$folder" "$root/debug-g0litellama.sh"
