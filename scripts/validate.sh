#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

go_files=()
while IFS= read -r path; do
  go_files+=("$path")
done < <(find . -path './dist' -prune -o -path './models' -prune -o -path './litert-runtimes' -prune -o -path './llama-runtimes' -prune -o -name '*.go' -print)
unformatted="$(gofmt -l "${go_files[@]}")"
if [[ -n "$unformatted" ]]; then
  printf 'gofmt needed:\n%s\n' "$unformatted" >&2
  exit 1
fi

go vet ./...
go test ./...
go test -race ./internal/server ./internal/supervisor ./internal/store/...
(cd tui && go vet ./... && go test ./... && go test -race ./clientstate/...)
python3 scripts/check-rust-free.py
scripts/check-desktop.sh
python3 scripts/check-openapi.py
python3 scripts/check-architecture.py
python3 -m unittest tests.test_architecture_contract tests.test_openapi_contract tests.test_rust_free_contract
git diff --check
