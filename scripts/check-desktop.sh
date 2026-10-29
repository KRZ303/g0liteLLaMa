#!/usr/bin/env bash
# Compile and test the separate shell module without generated frontend assets.
set -euo pipefail
cd "$(dirname "$0")/.."

case "$(uname -s)" in
  Darwin)
    if ! xcrun --find clang >/dev/null 2>&1; then
      echo "desktop checks skipped: Xcode command line tools are unavailable"
      exit 0
    fi
    ;;
  Linux)
    if ! command -v pkg-config >/dev/null 2>&1 || ! pkg-config --exists gtk4 webkitgtk-6.0; then
      echo "desktop checks skipped: GTK4 and WebKitGTK 6 development libraries are unavailable"
      exit 0
    fi
    ;;
  MINGW*|MSYS*|CYGWIN*) ;;
  *) echo "desktop checks skipped: unsupported native host"; exit 0 ;;
esac

scratch="$(mktemp -d "${TMPDIR:-/tmp}/g0litellama-desktop-check.XXXXXX")"
trap 'rm -rf "$scratch"' EXIT
(
  cd desktop/wails
  export GOWORK=off
  go vet ./...
  go test -race ./...
  go build -tags production -trimpath -o "$scratch/g0litellama-desktop" .
)
echo "desktop module vet, race tests, and production build passed"
