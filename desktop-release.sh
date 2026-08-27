#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
"$root/desktop-install.sh"
exec open /Applications/g0liteLLaMa.app
