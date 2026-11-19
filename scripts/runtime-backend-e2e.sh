#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

cd "$root"
# The Go harness creates disposable accounts and signs in before inference.
go test -count=1 -v ./e2e "$@"
