#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
"$root/scripts/build-release.sh" "$root/dist"

host="$(uname -s)/$(uname -m)"
binary=""
case "$host" in
  Darwin/arm64) binary="$root/dist/g0litellama-darwin-arm64/g0litellama" ;;
  Darwin/x86_64) binary="$root/dist/g0litellama-darwin-amd64/g0litellama" ;;
  Linux/arm64|Linux/aarch64) binary="$root/dist/g0litellama-linux-arm64/g0litellama" ;;
  Linux/x86_64|Linux/amd64) binary="$root/dist/g0litellama-linux-amd64/g0litellama" ;;
  MINGW*/*|MSYS*/*|CYGWIN*/*|Windows_NT/*)
    case "${host#*/}" in
      amd64|x86_64) binary="$root/dist/g0litellama-windows-amd64/g0litellama.exe" ;;
      arm64|aarch64) binary="$root/dist/g0litellama-windows-arm64/g0litellama.exe" ;;
    esac
    ;;
esac

if [[ -z "$binary" ]]; then
  printf 'Release built, but no release target matches this platform.\n'
  exit 0
fi

printf 'Binary folder: %s\nRun: %q\n' "$(dirname "$binary")" "$binary"
