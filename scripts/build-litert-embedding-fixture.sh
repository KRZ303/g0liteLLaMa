#!/usr/bin/env bash
set -euo pipefail

source_root="${LITERT_LM_V015_SOURCE:-}"
output_root="${LITERT_EMBEDDING_FIXTURE_OUT:-}"
if [[ -z "$source_root" || -z "$output_root" ]]; then
  echo "SKIP: set LITERT_LM_V015_SOURCE and LITERT_EMBEDDING_FIXTURE_OUT"
  exit 0
fi
if [[ ! -d "$source_root/.git" ]]; then
  echo "ERROR: LITERT_LM_V015_SOURCE must be a Git checkout of LiteRT-LM" >&2
  exit 1
fi

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
bazel_executable="$(command -v bazel || true)"
go_executable="$(command -v go || true)"
python_executable="$(command -v python3 || true)"
if [[ -z "$bazel_executable" ]]; then
  echo "ERROR: Bazel is required to build //python/g0litellama_embedding:litert-embedding-engine" >&2
  exit 1
fi
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    if [[ "$bazel_executable" != *.exe && -f "$bazel_executable.exe" ]]; then
      bazel_executable="$bazel_executable.exe"
    fi
    ;;
esac
if [[ -z "$go_executable" || -z "$python_executable" ]]; then
  echo "ERROR: Go and Python 3 are required to build the embedding fixture" >&2
  exit 1
fi
if [[ -e "$output_root" ]]; then
  echo "ERROR: output already exists: $output_root" >&2
  exit 1
fi
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    temp_root="/c/w"
    if [[ -e "$temp_root" ]]; then
      echo "ERROR: Windows build root already exists: $temp_root" >&2
      exit 1
    fi
    mkdir "$temp_root"
    ;;
  *)
    temp_root="$(mktemp -d)"
    ;;
esac
cleanup() {
  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*)
      (cd "$source_root" && "$bazel_executable" --output_user_root="$temp_root/bazel" --output_base="$temp_root/output" shutdown) >/dev/null 2>&1 || true
      ;;
    *)
      chmod -R u+w "$temp_root" 2>/dev/null || true
      ;;
  esac
  rm -rf "$temp_root" || true
}
trap cleanup EXIT
artifact_root="$temp_root/artifact"
mkdir -p "$artifact_root/bin" "$artifact_root/lib" "$artifact_root/LICENSES"
provenance_file="$artifact_root/PROVENANCE.json"
package_root="$repo_root/native/litert-embedding/bazel-overlay"
package_path_root="$package_root"
target="//python/g0litellama_embedding:litert-embedding-engine"
source_before="$temp_root/source-before.json"
source_after="$temp_root/source-after.json"
provenance_before="$temp_root/provenance-before.json"
provenance_after="$temp_root/provenance-after.json"
"$python_executable" "$repo_root/scripts/check-litert-v015-source-contract.py" "$source_root" \
  "$repo_root/native/litert-embedding/source-contract.json" "$source_before"

bazel_platform_flags=()
go_build_flags=(-trimpath)
deployment_target="-"
bazel_flags_json="[]"
platform_name="$(uname -s)"
platform_machine="$(uname -m)"
engine_suffix=""
platform_libraries=()
case "$platform_name" in
  Darwin)
    platform_os="darwin"
    case "$platform_machine" in
      arm64|aarch64) platform_arch="arm64" ;;
      *) echo "ERROR: unsupported Darwin build architecture: $platform_machine" >&2; exit 1 ;;
    esac
    prebuilt_relative="prebuilt/macos_arm64"
    platform_libraries=(
      libGemmaModelConstraintProvider.dylib
      libLiteRt.dylib
      libLiteRtMetalAccelerator.dylib
      libLiteRtTopKMetalSampler.dylib
      libLiteRtTopKWebGpuSampler.dylib
      libLiteRtWebGpuAccelerator.dylib
      libwebgpu_dawn.dylib
    )
    deployment_target="12.0"
    export MACOSX_DEPLOYMENT_TARGET="$deployment_target"
    bazel_platform_flags+=(
      "--macos_minimum_os=$deployment_target"
      "--host_macos_minimum_os=$deployment_target"
      "--action_env=MACOSX_DEPLOYMENT_TARGET=$deployment_target"
      "--host_action_env=MACOSX_DEPLOYMENT_TARGET=$deployment_target"
      "--copt=-mmacosx-version-min=$deployment_target"
      "--linkopt=-mmacosx-version-min=$deployment_target"
    )
    bazel_flags_json='["--macos_minimum_os=12.0","--host_macos_minimum_os=12.0","--action_env=MACOSX_DEPLOYMENT_TARGET=12.0","--host_action_env=MACOSX_DEPLOYMENT_TARGET=12.0","--copt=-mmacosx-version-min=12.0","--linkopt=-mmacosx-version-min=12.0"]'
    go_build_flags+=("-ldflags=-linkmode=external -extldflags=-mmacosx-version-min=$deployment_target")
    ;;
  Linux)
    platform_os="linux"
    case "$platform_machine" in
      x86_64|amd64) platform_arch="amd64"; prebuilt_relative="prebuilt/linux_x86_64" ;;
      arm64|aarch64) platform_arch="arm64"; prebuilt_relative="prebuilt/linux_arm64" ;;
      *) echo "ERROR: unsupported Linux build architecture: $platform_machine" >&2; exit 1 ;;
    esac
    platform_libraries=(
      libGemmaModelConstraintProvider.so
      libLiteRt.so
      libLiteRtTopKWebGpuSampler.so
      libLiteRtWebGpuAccelerator.so
      libwebgpu_dawn.so
    )
    ;;
  MINGW*|MSYS*|CYGWIN*)
    platform_os="windows"
    case "$platform_machine" in
      x86_64|amd64) platform_arch="amd64" ;;
      *) echo "ERROR: unsupported Windows build architecture: $platform_machine" >&2; exit 1 ;;
    esac
    prebuilt_relative="prebuilt/windows_x86_64"
    platform_libraries=(
      libGemmaModelConstraintProvider.dll
      libLiteRt.dll
      libLiteRtTopKWebGpuSampler.dll
      libLiteRtWebGpuAccelerator.dll
      libwebgpu_dawn.dll
    )
    package_path_root="$("$python_executable" -c 'import os, sys; print(os.path.relpath(sys.argv[2], sys.argv[1]).replace(os.sep, "/"))' "$source_root" "$package_root")"
    bazel_platform_flags+=("--experimental_output_paths=strip")
    bazel_flags_json='["--experimental_output_paths=strip"]'
    engine_suffix='.exe'
    ;;
  *)
    echo "ERROR: unsupported build platform: $platform_name" >&2
    exit 1
    ;;
esac
prebuilt_root="$source_root/$prebuilt_relative"
"$python_executable" "$repo_root/scripts/litert-embedding-artifact.py" capture \
  "$repo_root" "$source_before" "$source_root" "$bazel_executable" \
  "$platform_os/$platform_arch" "$deployment_target" "$bazel_flags_json" \
  "$provenance_before"

(
  cd "$source_root"
  "$bazel_executable" \
    --output_user_root="$temp_root/bazel" \
    --output_base="$temp_root/output" \
    build \
    "${bazel_platform_flags[@]}" \
    --symlink_prefix="$temp_root/symlinks/" \
    --package_path="%workspace%:$package_path_root" \
    "$target"
)
execution_root="$(cd "$source_root" && "$bazel_executable" --output_user_root="$temp_root/bazel" --output_base="$temp_root/output" info execution_root)"
external_root="$(cd "$source_root" && "$bazel_executable" --output_user_root="$temp_root/bazel" --output_base="$temp_root/output" info output_base)/external"
engine_output="$(cd "$source_root" && "$bazel_executable" --output_user_root="$temp_root/bazel" --output_base="$temp_root/output" cquery "${bazel_platform_flags[@]}" --package_path="%workspace%:$package_path_root" --output=files "$target")"
(cd "$source_root" && "$bazel_executable" --output_user_root="$temp_root/bazel" --output_base="$temp_root/output" cquery "${bazel_platform_flags[@]}" --package_path="%workspace%:$package_path_root" --output=label "deps($target)") >"$temp_root/closure-labels.txt"
install -m 0755 "$execution_root/$engine_output" "$artifact_root/bin/litert-embedding-engine$engine_suffix"
(cd "$repo_root" && "$go_executable" build "${go_build_flags[@]}" -o "$artifact_root/bin/g0litellama-litert-embedding$engine_suffix" ./cmd/g0litellama-litert-embedding)
chmod 0755 "$artifact_root/bin/g0litellama-litert-embedding$engine_suffix"
if [[ ! -d "$prebuilt_root" ]]; then
  echo "ERROR: missing pinned accelerator library directory: $prebuilt_root" >&2
  exit 1
fi
for library_name in "${platform_libraries[@]}"; do
  library="$prebuilt_root/$library_name"
  if [[ -L "$library" ]]; then
    echo "ERROR: pinned accelerator library must not be a symlink: $library" >&2
    exit 1
  fi
  if [[ ! -f "$library" ]]; then
    echo "ERROR: missing pinned accelerator library: $library" >&2
    exit 1
  fi
  if [[ ! -s "$library" ]]; then
    echo "ERROR: empty pinned accelerator library: $library" >&2
    exit 1
  fi
  install -m 0644 "$library" "$artifact_root/lib/$library_name"
done
if [[ "$platform_os" == "darwin" ]]; then
  verify_macos_target() {
    "$python_executable" - "$1" "$deployment_target" <<'PY'
import re
import subprocess
import sys

binary, expected = sys.argv[1:]
output = subprocess.run(["otool", "-l", binary], check=True, capture_output=True, text=True).stdout
versions = []
for block in output.split("Load command"):
    if "cmd LC_BUILD_VERSION" in block and re.search(r"\bplatform 1\b", block):
        match = re.search(r"\bminos ([0-9.]+)", block)
        if match:
            versions.append(match.group(1))
    elif "cmd LC_VERSION_MIN_MACOSX" in block:
        match = re.search(r"\bversion ([0-9.]+)", block)
        if match:
            versions.append(match.group(1))
if not versions or set(versions) != {expected}:
    raise SystemExit(f"ERROR: {binary} macOS load-command targets {versions}; want {expected}")
print(f"verified macOS deployment target {expected}: {binary}")
PY
  }
  verify_macos_target "$artifact_root/bin/litert-embedding-engine$engine_suffix"
  verify_macos_target "$artifact_root/bin/g0litellama-litert-embedding$engine_suffix"
fi
install -m 0644 "$source_root/LICENSE" "$artifact_root/LICENSES/LiteRT-LM.txt"
"$python_executable" "$repo_root/scripts/litert-embedding-artifact.py" notices \
  "$temp_root/closure-labels.txt" "$external_root" \
  "$repo_root/native/litert-embedding/notice-exclusions.json" \
  "$artifact_root/THIRD_PARTY_NOTICES.txt"
chmod 0644 "$artifact_root/THIRD_PARTY_NOTICES.txt"
"$python_executable" "$repo_root/scripts/check-litert-v015-source-contract.py" "$source_root" \
  "$repo_root/native/litert-embedding/source-contract.json" "$source_after"
"$python_executable" "$repo_root/scripts/litert-embedding-artifact.py" capture \
  "$repo_root" "$source_after" "$source_root" "$bazel_executable" \
  "$platform_os/$platform_arch" "$deployment_target" "$bazel_flags_json" \
  "$provenance_after"
if ! cmp -s "$provenance_before" "$provenance_after"; then
  echo "ERROR: an artifact-affecting input changed during the build" >&2
  exit 1
fi
"$python_executable" "$repo_root/scripts/litert-embedding-artifact.py" finalize \
  "$provenance_after" "$temp_root/closure-labels.txt" "$artifact_root"
if [[ ! -s "$provenance_file" ]]; then
  echo "ERROR: provenance finalization did not create PROVENANCE.json" >&2
  exit 1
fi
"$python_executable" "$repo_root/scripts/litert-embedding-artifact.py" prepare "$artifact_root"
mkdir -p "$(dirname "$output_root")"
mv "$artifact_root" "$output_root"
echo "built LiteRT-LM v0.15.0 embedding fixture: $output_root"
