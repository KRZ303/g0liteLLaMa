#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
build="$1"
shift

system="$(uname -s)"
case "$system" in
  Darwin) platform=darwin ;;
  Linux) platform=linux ;;
  MINGW*|MSYS*|CYGWIN*|Windows_NT) platform=windows ;;
  *) platform= ;;
esac

case "$build" in
  debug) folder=debug ;;
  release)
    machine="$(uname -m)"
    case "$machine" in
      amd64|x86_64) arch=amd64 ;;
      arm64|aarch64) arch=arm64 ;;
      *) arch= ;;
    esac
    if [[ -z "$platform" || -z "$arch" ]]; then
      printf 'No core release for %s/%s.\n' "$system" "$machine" >&2
      exit 1
    fi
    folder="g0litellama-$platform-$arch"
    ;;
  *) printf 'Unknown core build: %s\n' "$build" >&2; exit 1 ;;
esac

binary="$root/dist/$folder/g0litellama"
if [[ "$platform" == windows ]]; then
  binary+=.exe
fi
if [[ ! -x "$binary" ]]; then
  "$root/build-$build.sh"
fi

args=(--headless)
add_value_flag() {
  local env_name="$1" flag_name="$2"
  local value="${!env_name:-}"
  if [[ -n "$value" ]]; then
    args+=("$flag_name" "$value")
  fi
}

add_bool_flag() {
  local env_name="$1" flag_name="$2"
  local value="${!env_name:-}"
  if [[ -n "$value" ]]; then
    args+=("$flag_name=$value")
  fi
}

add_value_flag G0LITELLAMA_ADDR -addr
add_value_flag G0LITELLAMA_UPSTREAM -upstream
add_value_flag LITERT_LM_BIN -runtime-exe
add_value_flag G0LITELLAMA_RUNTIME_HOST -runtime-host
add_value_flag G0LITELLAMA_RUNTIME_PORT -runtime-port
add_value_flag MODEL_FILE -model-file
add_value_flag MODEL_ID -model-id
add_bool_flag G0LITELLAMA_LAUNCH_RUNTIME -launch-runtime
add_bool_flag G0LITELLAMA_IMPORT_MODEL -import-model
add_bool_flag G0LITELLAMA_RUNTIME_VERBOSE -runtime-verbose

exec "$binary" "${args[@]}" "$@"
