#!/usr/bin/env bash
set -euo pipefail

source_root="${LITERT_LM_V015_SOURCE:-}"
model_path="${LITERT_EMBEDDING_FIXTURE_MODEL:-}"
if [[ -z "$source_root" || -z "$model_path" ]]; then
  echo "SKIP: set LITERT_LM_V015_SOURCE and LITERT_EMBEDDING_FIXTURE_MODEL"
  exit 0
fi
if [[ ! -f "$model_path" ]]; then
  echo "SKIP: LITERT_EMBEDDING_FIXTURE_MODEL is not a readable file"
  exit 0
fi
if ! command -v bazel >/dev/null 2>&1; then
  echo "ERROR: Bazel is required for the LiteRT-LM v0.15.0 native fixture" >&2
  exit 1
fi

temp_root="$(mktemp -d)"
bridge_pid=""
cleanup() {
  if [[ -n "$bridge_pid" ]]; then
    kill -TERM "$bridge_pid" 2>/dev/null || true
    wait "$bridge_pid" 2>/dev/null || true
  fi
  rm -rf "$temp_root"
}
trap cleanup EXIT

export LITERT_EMBEDDING_FIXTURE_OUT="$temp_root/artifact"
bash scripts/build-litert-embedding-fixture.sh
port="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')"
"$temp_root/artifact/bin/g0litellama-litert-embedding" \
  -host 127.0.0.1 \
  -port "$port" \
  -engine "$temp_root/artifact/bin/litert-embedding-engine" \
  -model "$model_path" \
  -model-id fixture-embedding \
  -backend cpu \
  >"$temp_root/bridge.log" 2>&1 &
bridge_pid="$!"

python3 - "$port" <<'PY'
import json
import sys
import time
import urllib.request

base = f"http://127.0.0.1:{sys.argv[1]}"
for _ in range(120):
    try:
        urllib.request.urlopen(base + "/v1/models", timeout=1).read()
        break
    except Exception:
        time.sleep(1)
else:
    raise SystemExit("embedding bridge did not become ready")

request = urllib.request.Request(
    base + "/v1/embeddings",
        data=json.dumps({"model": "fixture-embedding", "input": ["a", "the"]}).encode(),
    headers={"Content-Type": "application/json"},
)
response = json.loads(urllib.request.urlopen(request, timeout=120).read())
vectors = [item["embedding"] for item in response["data"]]
if len(vectors) != 2 or not vectors[0] or len(vectors[0]) != len(vectors[1]):
    raise SystemExit("invalid embedding batch response")
if response["usage"]["prompt_tokens"] <= 0:
    raise SystemExit("missing token usage")
print(f"verified persistent LiteRT-LM embedding bridge: dimension={len(vectors[0])}")
PY
