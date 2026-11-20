#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
case "$(uname -s)" in
  Darwin) platform=darwin; binary_name=g0litellama ;;
  Linux) platform=linux; binary_name=g0litellama ;;
  MINGW*|MSYS*|CYGWIN*) platform=windows; binary_name=g0litellama.exe ;;
  *) printf 'Unsupported launcher platform: %s\n' "$(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  arm64|aarch64) arch=arm64; desktop_arch=aarch64 ;;
  x86_64|amd64) arch=amd64; desktop_arch=x86_64 ;;
  *) printf 'Unsupported launcher architecture: %s\n' "$(uname -m)" >&2; exit 1 ;;
esac

args=()
mode_is_explicit=0
desktop_requested=0
for argument in "$@"; do
  case "$argument" in
    --) break ;;
    -desktop|--desktop|-desktop=*|--desktop=*)
      mode_is_explicit=1
      case "${argument#*=}" in
        -desktop|--desktop|1|[tT]|true|True|TRUE) desktop_requested=1 ;;
        *) desktop_requested=0 ;;
      esac
      ;;
    -headless|--headless|-headless=*|--headless=*)
      mode_is_explicit=1
      ;;
  esac
done
if [[ "$mode_is_explicit" == 0 ]]; then
  case "$platform:${G0LITELLAMA_HEADLESS:-}" in
    linux:*|*:1|*:true|*:TRUE|*:yes|*:YES) args+=("--headless") ;;
    *) args+=("--desktop"); desktop_requested=1 ;;
  esac
fi
if [[ "$platform" == linux && "$desktop_requested" == 1 ]]; then
  printf 'Linux uses the headless core. Run ./launch-g0litellama.sh --headless and open http://127.0.0.1:9379/\n' >&2
  exit 1
fi

add_value_flag() {
  local env_name="$1"
  local flag_name="$2"
  local value="${!env_name:-}"
  if [[ -n "$value" ]]; then
    args+=("$flag_name" "$value")
  fi
}

add_bool_flag() {
  local env_name="$1"
  local flag_name="$2"
  local value="${!env_name:-}"
  if [[ -n "$value" ]]; then
    args+=("$flag_name=$value")
  fi
}

# G0LITELLAMA_HOME and other core environment variables are inherited.
add_value_flag "G0LITELLAMA_ADDR" "-addr"
add_value_flag "G0LITELLAMA_UPSTREAM" "-upstream"
add_value_flag "LITERT_LM_BIN" "-runtime-exe"
add_value_flag "G0LITELLAMA_RUNTIME_HOST" "-runtime-host"
add_value_flag "G0LITELLAMA_RUNTIME_PORT" "-runtime-port"
add_value_flag "MODEL_FILE" "-model-file"
add_value_flag "MODEL_ID" "-model-id"
add_bool_flag "G0LITELLAMA_LAUNCH_RUNTIME" "-launch-runtime"
add_bool_flag "G0LITELLAMA_IMPORT_MODEL" "-import-model"
add_bool_flag "G0LITELLAMA_RUNTIME_VERBOSE" "-runtime-verbose"
args+=("$@")

core="${G0LITELLAMA_BIN:-$repo_root/dist/g0litellama-$platform-$arch/$binary_name}"
desktop_paths=()
case "$platform:$desktop_requested" in
  darwin:1)
    desktop_paths=(
      "$repo_root/dist/desktop-$desktop_arch-apple-darwin/g0liteLLaMa.app/Contents/MacOS"
      "/Applications/g0liteLLaMa.app/Contents/MacOS"
    )
    ;;
  windows:1)
    desktop_paths=("$repo_root/dist/desktop-$desktop_arch-pc-windows-msvc/g0liteLLaMa")
    for directory in "${LOCALAPPDATA:-}" "${ProgramFiles:-}"; do
      if [[ -n "$directory" ]]; then
        desktop_paths+=("$(cygpath -u "$directory")/g0liteLLaMa")
      fi
    done
    ;;
esac
for directory in "${desktop_paths[@]+"${desktop_paths[@]}"}"; do
  companion="$directory/${binary_name/g0litellama/g0litellama-desktop}"
  if [[ -x "$companion" ]]; then
    export PATH="$directory:$PATH"
    if [[ ! -x "$core" && -x "$directory/$binary_name" ]]; then
      core="$directory/$binary_name"
    fi
    break
  fi
done
if [[ -x "$core" ]]; then
  exec "$core" "${args[@]}"
fi

cd "$repo_root"
if [[ ! -f web/dist/index.html ]] || ! grep -Fq '<meta name="g0litellama-ui" content="react"' web/dist/index.html; then
  bun install --frozen-lockfile
  bun run web:build
fi
exec go run -tags webassets ./cmd/g0litellama "${args[@]}"
