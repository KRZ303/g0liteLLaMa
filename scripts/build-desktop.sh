#!/usr/bin/env bash
# Build the Go + Wails desktop app for the host platform.
#
# Usage: scripts/build-desktop.sh <outdir> <target>
#
# The shell links cgo and the platform webview libraries, so this builder never
# cross-compiles. Target names keep the existing triple spelling because stage
# directories and the install wrappers already use it.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
out="${1:-"$root/dist"}"
host_os="$(uname -s)"

die() {
  echo "build-desktop: $*" >&2
  exit 1
}

[[ "$host_os" != Linux ]] || die "Linux uses the headless core. Run ./run.sh and open http://127.0.0.1:9379/"

host_target() {
  local goos goarch
  goos="$(go env GOOS)"
  goarch="$(go env GOARCH)"
  case "$goos/$goarch" in
    darwin/arm64) echo aarch64-apple-darwin ;;
    darwin/amd64) echo x86_64-apple-darwin ;;
    windows/arm64) echo aarch64-pc-windows-msvc ;;
    windows/amd64) echo x86_64-pc-windows-msvc ;;
    *) die "unsupported host platform: $goos/$goarch" ;;
  esac
}

# bundle_icon copies an existing .icns source, or builds one from a PNG source.
# The tray icon is the only icon that survived the Tauri removal, so it is the
# fallback; the builder never references a deleted path.
bundle_icon() {
  local destination="$1" candidate source="" iconset_dir="" set_dir="" size
  for candidate in \
    "$root/desktop/wails/assets/icon.icns" \
    "$root/desktop/wails/assets/app-icon.icns"; do
    if [[ -f "$candidate" ]]; then
      cp "$candidate" "$destination"
      [[ -s "$destination" ]] || die "the app icon copy is empty"
      return 0
    fi
  done
  for candidate in \
    "$root/desktop/wails/assets/app-icon.png" \
    "$root/desktop/wails/assets/icon.png" \
    "$root/desktop/wails/assets/tray-icon.png"; do
    if [[ -f "$candidate" ]]; then
      source="$candidate"
      break
    fi
  done
  [[ -n "$source" ]] || die "no desktop app icon source exists under desktop/wails/assets"
  command -v sips >/dev/null 2>&1 || die "sips is required to generate the app icon"
  command -v iconutil >/dev/null 2>&1 || die "iconutil is required to generate the app icon"

  iconset_dir="$(mktemp -d "${TMPDIR:-/tmp}/g0litellama-iconset.XXXXXX")"
  set_dir="$iconset_dir/icon.iconset"
  mkdir -p "$set_dir"
  for size in 16 32 128 256 512; do
    sips -z "$size" "$size" "$source" --out "$set_dir/icon_${size}x${size}.png" >/dev/null
    sips -z "$((size * 2))" "$((size * 2))" "$source" --out "$set_dir/icon_${size}x${size}@2x.png" >/dev/null
  done
  iconutil -c icns "$set_dir" -o "$destination"
  rm -rf "$iconset_dir"
  [[ -s "$destination" ]] || die "app icon generation produced no output"
}

command -v go >/dev/null 2>&1 || die "the Go toolchain is not installed"
command -v bun >/dev/null 2>&1 || die "bun is not installed"
target="${2:-$(host_target)}"

case "$target" in
  aarch64-apple-darwin|x86_64-apple-darwin) [[ "$host_os" == Darwin ]] || die "macOS bundles must be built on macOS" ;;
  aarch64-pc-windows-msvc|x86_64-pc-windows-msvc) [[ "$host_os" == MINGW* || "$host_os" == MSYS* || "$host_os" == CYGWIN* ]] || die "use scripts/build-desktop.ps1 on native Windows" ;;
  *) die "unsupported desktop target: $target" ;;
esac

host="$(host_target)"
[[ "$target" == "$host" ]] || die "the desktop shell links cgo; build on $host instead of cross-compiling to $target"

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
bun run web:build

case "$target" in
  *-apple-darwin)
    app="$stage/g0liteLLaMa.app"
    resources="$app/Contents/Resources"
    mkdir -p "$app/Contents/MacOS" "$resources"

    GOWORK=off go build -tags webassets -trimpath -o "$app/Contents/MacOS/g0litellama" ./cmd/g0litellama
    (cd "$root/desktop/wails" && GOWORK=off go build -tags production,webassets -trimpath -o "$app/Contents/MacOS/g0litellama-desktop" .)

    bundle_icon "$resources/icon.icns"

    cat >"$app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en</string>
	<key>CFBundleDisplayName</key>
	<string>g0liteLLaMa</string>
	<key>CFBundleExecutable</key>
	<string>g0litellama-desktop</string>
	<key>CFBundleIconFile</key>
	<string>icon.icns</string>
	<key>CFBundleIdentifier</key>
	<string>com.g0litellama.desktop</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>g0liteLLaMa</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>1.0.0</string>
	<key>CFBundleVersion</key>
	<string>1</string>
	<key>LSApplicationCategoryType</key>
	<string>public.app-category.developer-tools</string>
	<key>LSMinimumSystemVersion</key>
	<string>11.0</string>
	<key>LSEnvironment</key>
	<dict>
		<key>PATH</key>
		<string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
	</dict>
	<key>NSHighResolutionCapable</key>
	<true/>
</dict>
</plist>
PLIST

    if command -v plutil >/dev/null 2>&1; then
      plutil -lint "$app/Contents/Info.plist" >/dev/null
    fi
    [[ -x "$app/Contents/MacOS/g0litellama-desktop" ]] || die "the shell binary is missing from the app bundle"
    [[ -x "$app/Contents/MacOS/g0litellama" ]] || die "the core binary is missing from the app bundle"
    [[ -s "$resources/icon.icns" ]] || die "the app icon is missing from the app bundle"
    ;;
  *-pc-windows-msvc)
    bundle="$stage/g0liteLLaMa"
    mkdir -p "$bundle"
    GOWORK=off go build -tags webassets -trimpath -o "$bundle/g0litellama.exe" ./cmd/g0litellama
    (cd "$root/desktop/wails" && GOWORK=off go build -tags production,webassets -ldflags "-H windowsgui" -trimpath -o "$bundle/g0litellama-desktop.exe" .)
    if [[ -f "$root/desktop/wails/assets/icon.png" ]]; then
      cp "$root/desktop/wails/assets/icon.png" "$bundle/icon.png"
    elif [[ -f "$root/desktop/wails/assets/tray-icon.png" ]]; then
      cp "$root/desktop/wails/assets/tray-icon.png" "$bundle/icon.png"
    fi
    ;;
esac

printf 'Desktop artifacts (%s):\n' "$target"
find "$stage" -type f -print | sort

case "$target" in
  *-apple-darwin) printf 'Run: open %q\n' "$app" ;;
  *-pc-windows-msvc) printf 'Run: %q\n' "$bundle/g0litellama-desktop.exe" ;;
esac
