#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
"$root/scripts/build-release.sh" "$root/dist"

case "$(uname -s)/$(uname -m)" in
  Darwin/arm64) binary="$root/dist/g0litellama-darwin-arm64/g0litellama" ;;
  Darwin/x86_64) binary="$root/dist/g0litellama-darwin-amd64/g0litellama" ;;
  Linux/arm64|Linux/aarch64) binary="$root/dist/g0litellama-linux-arm64/g0litellama" ;;
  Linux/x86_64|Linux/amd64) binary="$root/dist/g0litellama-linux-amd64/g0litellama" ;;
  *) printf 'Release built, but no release target matches this platform.\n'; exit 0 ;;
esac

printf 'Binary folder: %s\nRun: %s --headless\n' "$(dirname "$binary")" "$root/launch-g0litellama.sh"
