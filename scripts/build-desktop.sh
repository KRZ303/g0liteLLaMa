#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
out="${1:-"$root/dist"}"
target="${2:-$(rustc -vV | awk '/^host:/ { print $2 }')}"
host_os="$(uname -s)"

case "$target" in
  aarch64-apple-darwin|x86_64-apple-darwin) [[ "$host_os" == Darwin ]] || { echo "macOS bundles must be built on macOS" >&2; exit 1; } ;;
  x86_64-pc-windows-msvc) echo "use scripts/build-desktop.ps1 on native Windows" >&2; exit 1 ;;
  aarch64-unknown-linux-gnu|x86_64-unknown-linux-gnu) [[ "$host_os" == Linux ]] || { echo "Linux bundles must be built on Linux" >&2; exit 1; } ;;
  *) echo "unsupported desktop target: $target" >&2; exit 1 ;;
esac

mkdir -p "$out"
out="$(cd "$out" && pwd)"
stage="$out/desktop-$target"
if [[ -e "$stage" ]]; then
  find "$stage" -depth -delete
fi
mkdir -p "$stage"

cd "$root"
bun install --frozen-lockfile
bun run desktop:check
TAURI_ENV_TARGET_TRIPLE="$target" bun run desktop:build -- --target "$target"

bundle="$root/desktop/src-tauri/target/$target/release/bundle"
[[ -d "$bundle" ]] || { echo "desktop bundle output is missing: $bundle" >&2; exit 1; }
sidecar="$root/desktop/src-tauri/binaries/g0litellama-$target"
case "$target" in
  *-apple-darwin)
    app="$(find "$bundle/macos" -maxdepth 1 -type d -name '*.app' -print -quit)"
    dmg="$(find "$bundle/dmg" -maxdepth 1 -type f -name '*.dmg' -print -quit)"
    [[ -n "$app" && -n "$dmg" ]] || { echo "macOS .app or development DMG is missing" >&2; exit 1; }
    cmp -s "$sidecar" "$app/Contents/MacOS/g0litellama" || { echo "bundled sidecar does not match the target build" >&2; exit 1; }
    [[ -f "$app/Contents/Resources/icon.icns" ]] || { echo "bundled macOS icon is missing" >&2; exit 1; }
    cp -R "$app" "$stage/"
    cp "$dmg" "$stage/"
    ;;
  *-unknown-linux-gnu)
    staged_sidecar="$root/desktop/src-tauri/target/$target/release/g0litellama"
    cmp -s "$sidecar" "$staged_sidecar" || { echo "staged Linux sidecar does not match the target build" >&2; exit 1; }
    while IFS= read -r artifact; do cp "$artifact" "$stage/"; done < <(find "$bundle" -type f \( -name '*.AppImage' -o -name '*.deb' -o -name '*.rpm' \))
    find "$stage" -type f -print -quit | grep -q . || { echo "Linux package is missing" >&2; exit 1; }
    ;;
esac
printf 'Desktop artifacts (%s):\n' "$target"
find "$stage" -type f -print | sort
