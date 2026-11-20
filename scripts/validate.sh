#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

go_files=()
while IFS= read -r path; do
  go_files+=("$path")
done < <(find . -path './dist' -prune -o -path './models' -prune -o -path './litert-runtimes' -prune -o -path './llama-runtimes' -prune -o -name '*.go' -print)
for path in "${go_files[@]}"; do
  case "$path" in
    *_test.go | ./internal/platform/* | ./internal/appboot/desktop.go | ./cmd/g0litellama-desktop-fixture/* | ./e2e/*)
      continue
      ;;
  esac
  if grep -nE '(^|[^[:alnum:]_])exec[[:space:]]*\.[[:space:]]*Command(Context)?[[:space:]]*\(' "$path"; then
    printf '%s must create core commands with platform.CommandContext.\n' "$path" >&2
    exit 1
  fi
done

unformatted="$(gofmt -l "${go_files[@]}")"
if [[ -n "$unformatted" ]]; then
  printf 'gofmt needed:\n%s\n' "$unformatted" >&2
  exit 1
fi

go vet ./...
go test ./...
go test -race ./internal/server ./internal/supervisor ./internal/store/...
python3 scripts/check-rust-free.py
bun run typecheck
scripts/check-desktop.sh
python3 scripts/check-openapi.py
python3 scripts/check-architecture.py
python3 -m unittest tests.test_architecture_contract tests.test_openapi_contract tests.test_rust_free_contract
git diff --check
