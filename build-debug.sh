#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
folder="$root/dist/debug"
binary="$folder/g0litellama"
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*|Windows_NT) binary+=.exe ;; esac

mkdir -p "$folder"
cd "$root"
bun install --frozen-lockfile
bun run web:build
go build -tags webassets -o "$binary" ./cmd/g0litellama

printf 'Debug core: %s\nRun from the checkout: ./run.sh\n' "$binary"
