#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$repo_root"

# Release target set, kept in step with scripts/build-release.sh. A platform
# outside this list has no artifact, so the install must refuse here rather
# than run every later step and exit 0 with nothing to launch.
supported_targets="darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64"

host_goos() {
  case "$(uname -s)" in
    Darwin) printf 'darwin\n' ;;
    Linux) printf 'linux\n' ;;
    MINGW*|MSYS*|CYGWIN*|Windows_NT) printf 'windows\n' ;;
    *) return 1 ;;
  esac
}

host_goarch() {
  case "$(uname -m)" in
    x86_64|amd64) printf 'amd64\n' ;;
    arm64|aarch64) printf 'arm64\n' ;;
    *) return 1 ;;
  esac
}

require_supported_platform() {
  local goos goarch target
  goos="$(host_goos || true)"
  goarch="$(host_goarch || true)"
  target="${goos:-$(uname -s)}/${goarch:-$(uname -m)}"

  if [[ -n "$goos" && -n "$goarch" ]]; then
    for candidate in $supported_targets; do
      if [[ "$candidate" == "$goos/$goarch" ]]; then
        return 0
      fi
    done
  fi

  printf 'g0liteLLaMa has no release artifact for %s.\n' "$target" >&2
  printf 'Supported targets: %s\n' "$supported_targets" >&2
  printf 'Nothing was installed.\n' >&2
  exit 1
}

require_supported_platform

# Prints the Go install command when the mode is "print", and runs the same
# commands when the mode is "run". The plan is fixed data, so no user input
# reaches the executed argv.
install_go() {
  local mode="$1"
  local -a prepare=()
  local -a install=()

  case "$(uname -s)" in
    Darwin)
      command -v brew >/dev/null 2>&1 || return 0
      install=(brew install go)
      ;;
    Linux)
      if command -v apt-get >/dev/null 2>&1; then
        prepare=(sudo apt-get update)
        install=(sudo apt-get install -y golang-go)
      elif command -v dnf >/dev/null 2>&1; then
        install=(sudo dnf install -y golang)
      elif command -v pacman >/dev/null 2>&1; then
        install=(sudo pacman -Sy --needed --noconfirm go)
      else
        return 0
      fi
      ;;
    *)
      return 0
      ;;
  esac

  if [[ "$mode" == "print" ]]; then
    if (( ${#prepare[@]} > 0 )); then
      printf '%s && ' "${prepare[*]}"
    fi
    printf '%s\n' "${install[*]}"
    return 0
  fi

  if (( ${#prepare[@]} > 0 )); then
    "${prepare[@]}"
  fi
  "${install[@]}"
}

if ! command -v go >/dev/null 2>&1; then
  command_text="$(install_go print)"
  if [[ -z "$command_text" ]]; then
    printf 'Go is required. Install it from https://go.dev/dl/ and rerun this script.\n' >&2
    exit 1
  fi
  printf 'Go is required to build g0liteLLaMa. Run: %s [Y/n] ' "$command_text"
  read -r answer
  case "${answer:-y}" in
    y|Y|yes|YES) install_go run ;;
    *) exit 1 ;;
  esac
fi

case "$(host_goos)" in
  darwin)
    "$repo_root/scripts/build-release.sh" "$repo_root/dist"
    "$repo_root/desktop-build.sh"
    ;;
  linux) "$repo_root/scripts/build-release.sh" "$repo_root/dist" ;;
  windows) "$repo_root/desktop-build.sh" ;;
esac

case "$(host_goos)" in
  linux)
    printf '%s\n' './launch-g0litellama.sh setup' './launch-g0litellama.sh -launch-runtime=false'
    printf 'Open http://127.0.0.1:9379/ in your browser.\n'
    ;;
  darwin) printf '%s\n' './launch-g0litellama.sh' ;;
  windows) printf '%s\n' '.\launch-g0litellama.ps1' ;;
esac
