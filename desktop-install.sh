#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
destination="/Applications/g0liteLLaMa.app"

[[ "$(uname -s)" == Darwin ]] || {
  printf 'Desktop installation is supported only on macOS.\n' >&2
  exit 1
}

"$root/desktop-build.sh"
target="$(rustc -vV | awk '/^host:/ { print $2 }')"
app="$root/dist/desktop-$target/g0liteLLaMa.app"
[[ -d "$app" ]] || {
  printf 'Desktop application is missing: %s\n' "$app" >&2
  exit 1
}

ditto "$app" "$destination"
printf 'Installed: %s\n' "$destination"
