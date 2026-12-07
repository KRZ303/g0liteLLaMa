#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
case "$(uname -s)/$(uname -m)" in
  Darwin/arm64) target=aarch64-apple-darwin ;;
  Darwin/x86_64) target=x86_64-apple-darwin ;;
  *)
    printf 'Use run-release-desktop.ps1 on Windows. On Linux, run ./run-release.sh.\n' >&2
    exit 1
    ;;
esac

app="$root/dist/desktop-$target/g0liteLLaMa.app"
if [[ ! -x "$app/Contents/MacOS/g0litellama-desktop" || ! -f "$app/Contents/Info.plist" ]]; then
  "$root/build-release-desktop.sh"
fi

G0LITELLAMA_DESKTOP_DEV=0 exec open "$app"
