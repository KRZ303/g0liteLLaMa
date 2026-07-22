#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
repo_root="$root"
out="${1:-"$repo_root/dist"}"

targets=(
  "darwin/arm64"
  "darwin/amd64"
  "windows/amd64"
  "windows/arm64"
)

mkdir -p "$out"

for target in "${targets[@]}"; do
  goos="${target%/*}"
  goarch="${target#*/}"
  dir="$out/g0litellama-$goos-$goarch"
  bin="g0litellama"
  if [[ "$goos" == "windows" ]]; then
    bin="$bin.exe"
  fi

  rm -rf "$dir"
  mkdir -p "$dir"

  (
    cd "$root"
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
      go build -trimpath -ldflags "-s -w" -o "$dir/$bin" ./cmd/g0litellama
  )

  cp "$root/README.md" "$dir/README.md"
done

printf 'Built g0liteLLaMa release artifacts in %s\n' "$out"
