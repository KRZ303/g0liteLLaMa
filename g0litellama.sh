#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
"$root/build-debug.sh"
exec "$root/debug-g0litellama.sh" "$@"
