#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
binary="$root/dist/debug/g0litellama"
if [[ ! -x "$binary" ]]; then
  printf 'Debug binary not found. Run %s/build-debug.sh first.\n' "$root" >&2
  exit 1
fi

G0LITELLAMA_HEADLESS=1 G0LITELLAMA_BIN="$binary" exec "$root/launch-g0litellama.sh" "$@"
