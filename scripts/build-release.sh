#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
repo_root="$root"
out="${1:-"$repo_root/dist"}"

targets=(
  "darwin/arm64"
  "darwin/amd64"
  "linux/amd64"
  "linux/arm64"
  "windows/amd64"
  "windows/arm64"
)

# Version comes from the tag when the tree is tagged, from the commit when it
# is not, and from "dev" only when git has nothing to say. Override with
# G0LITELLAMA_VERSION for a source-archive build outside a git checkout.
version="${G0LITELLAMA_VERSION:-}"
if [[ -z "$version" ]]; then
  version="$(git -C "$root" describe --tags --always --dirty 2>/dev/null || true)"
fi
if [[ -z "$version" ]]; then
  version="dev"
fi
ldflags="-s -w -X main.version=$version"

mkdir -p "$out"
# Each target builds from two module directories, so a relative output path
# would resolve differently per module and scatter binaries. Pin it once.
out="$(cd "$out" && pwd)"

for target in "${targets[@]}"; do
  goos="${target%/*}"
  goarch="${target#*/}"
  dir="$out/g0litellama-$goos-$goarch"
  bin="g0litellama"
  if [[ "$goos" == "windows" ]]; then
    bin="$bin.exe"
  fi

  tui_bin="g0litellama-tui"
  if [[ "$goos" == "windows" ]]; then
    tui_bin="$tui_bin.exe"
  fi

  rm -rf "$dir"
  mkdir -p "$dir"

  (
    cd "$root"
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
      go build -trimpath -ldflags "$ldflags" -o "$dir/$bin" ./cmd/g0litellama
  )

  # The TUI is a separate Go module (see tui/go.mod); build its combined
  # binary (TUI + embedded core via pkg/coreboot) from that module.
  (
    cd "$root/tui"
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
      go build -trimpath -ldflags "$ldflags" -o "$dir/$tui_bin" ./cmd/g0litellama-tui
  )

  cp "$root/README.md" "$dir/README.md"
done

printf 'Built g0liteLLaMa release artifacts in %s\n' "$out"
