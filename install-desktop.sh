#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
destination="/Applications/g0liteLLaMa.app"

[[ "$(uname -s)" == Darwin ]] || {
  printf 'Desktop installation is supported only on macOS.\n' >&2
  exit 1
}

case "$(go env GOOS)/$(go env GOARCH)" in
  darwin/arm64) target="aarch64-apple-darwin" ;;
  darwin/amd64) target="x86_64-apple-darwin" ;;
  *)
    printf 'Unsupported host platform for the desktop app: %s/%s\n' "$(go env GOOS)" "$(go env GOARCH)" >&2
    exit 1
    ;;
esac

"$root/build-release-desktop.sh"
app="$root/dist/desktop-$target/g0liteLLaMa.app"
[[ -d "$app" ]] || {
  printf 'Desktop application is missing: %s\n' "$app" >&2
  exit 1
}

rm -rf "$destination"
ditto "$app" "$destination"
printf 'Installed: %s\n' "$destination"
