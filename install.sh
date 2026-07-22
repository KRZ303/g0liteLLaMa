#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$repo_root"

install_go_command() {
  case "$(uname -s)" in
    Darwin)
      command -v brew >/dev/null 2>&1 && printf 'brew install go\n'
      ;;
    Linux)
      if command -v apt-get >/dev/null 2>&1; then
        printf 'sudo apt-get update && sudo apt-get install -y golang-go\n'
      elif command -v dnf >/dev/null 2>&1; then
        printf 'sudo dnf install -y golang\n'
      elif command -v pacman >/dev/null 2>&1; then
        printf 'sudo pacman -Sy --needed --noconfirm go\n'
      fi
      ;;
  esac
}

if ! command -v go >/dev/null 2>&1; then
  command_text="$(install_go_command)"
  if [[ -z "$command_text" ]]; then
    printf 'Go is required. Install it from https://go.dev/dl/ and rerun this script.\n' >&2
    exit 1
  fi
  printf 'Go is required to build g0liteLLaMa. Run: %s [Y/n] ' "$command_text"
  read -r answer
  case "${answer:-y}" in
    y|Y|yes|YES) eval "$command_text" ;;
    *) exit 1 ;;
  esac
fi

"$repo_root/scripts/build-release.sh" "$repo_root/dist"
