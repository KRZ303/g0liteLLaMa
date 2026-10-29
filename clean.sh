#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

if ! git -C "$repo_root" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  printf 'clean.sh must be run from inside the g0liteLLaMa Git checkout.\n' >&2
  exit 1
fi

printf 'Cleaning ignored and untracked files from %s\n' "$repo_root"
printf 'Preserving models/\n'
printf 'Running: git clean -xdf -e models/\n'

git -C "$repo_root" clean -xdf -e models/

# The Go desktop shell writes its binaries here. git clean removes them when the
# ignore rules are in place; this line also covers a stale checkout.
rm -rf "$repo_root/desktop/wails/bin"
printf 'Removed the Go desktop shell build output: desktop/wails/bin\n'
