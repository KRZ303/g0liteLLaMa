#!/usr/bin/env python3
import json
import re
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
API_DOC = ROOT / "API.md"
AGENTS_DOC = ROOT / "AGENTS.md"
OPENAPI_DOC = ROOT / "docs" / "openapi" / "g0litellama.openapi.json"


REQUIRED_SCHEMAS = {
    "ActionEnvelope",
    "ActionPayload",
    "ActionResponse",
    "Event",
    "EventStreamEnvelope",
    "Settings",
    "StateSnapshot",
    "Task",
    "WebSocketClientMessage",
    "WebSocketServerMessage",
}


def route_rows(api_text):
    pattern = re.compile(r"^\|\s*`(GET|POST|PATCH|ANY)`\s*\|\s*`([^`]+)`\s*\|")
    for line in api_text.splitlines():
        match = pattern.match(line)
        if match:
            yield match.group(1), match.group(2)


def proxy_paths(api_text):
    pattern = re.compile(r"^\|\s*`(/v1[^`]+)`\s*\|")
    for line in api_text.splitlines():
        match = pattern.match(line)
        if match and not match.group(1).endswith("*"):
            yield match.group(1)


def openapi_path(path):
    if path == "/v1/*":
        return "/v1/{path}"
    return path


def main():
    errors = []
    api_text = API_DOC.read_text(encoding="utf-8")
    agents_text = AGENTS_DOC.read_text(encoding="utf-8")

    if not OPENAPI_DOC.exists():
        errors.append(f"missing {OPENAPI_DOC.relative_to(ROOT)}")
        return report(errors)

    try:
        spec = json.loads(OPENAPI_DOC.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        errors.append(f"invalid JSON: {exc}")
        return report(errors)

    if not str(spec.get("openapi", "")).startswith("3."):
        errors.append("openapi must be 3.x")
    if not spec.get("info", {}).get("title"):
        errors.append("info.title is required")

    paths = spec.get("paths")
    if not isinstance(paths, dict):
        errors.append("paths must be an object")
        paths = {}

    schemas = spec.get("components", {}).get("schemas", {})
    missing_schemas = sorted(REQUIRED_SCHEMAS - set(schemas))
    if missing_schemas:
        errors.append("missing schemas: " + ", ".join(missing_schemas))

    for method, documented_path in route_rows(api_text):
        path = openapi_path(documented_path)
        item = paths.get(path)
        if item is None:
            errors.append(f"missing path from API.md route map: {path}")
            continue
        if method == "ANY":
            if not item.get("x-any-method"):
                errors.append(f"{path} must declare x-any-method for API.md ANY route")
            continue
        operation = item.get(method.lower())
        if not isinstance(operation, dict):
            errors.append(f"missing operation from API.md route map: {method} {path}")
            continue
        if "responses" not in operation:
            errors.append(f"missing responses for {method} {path}")

    documented_proxy_paths = sorted(proxy_paths(api_text))
    spec_proxy_paths = sorted(
        entry.get("path")
        for entry in spec.get("x-g0litellama-proxy-paths", [])
        if isinstance(entry, dict)
    )
    if documented_proxy_paths != spec_proxy_paths:
        errors.append(
            "proxy path drift: API.md has "
            + repr(documented_proxy_paths)
            + ", OpenAPI has "
            + repr(spec_proxy_paths)
        )

    for doc_name, text in (("API.md", api_text), ("AGENTS.md", agents_text)):
        for needle in (str(OPENAPI_DOC.relative_to(ROOT)), "scripts/check-openapi.py"):
            if needle not in text:
                errors.append(f"{doc_name} must mention {needle}")

    return report(errors)


def report(errors):
    if errors:
        for error in errors:
            print(error, file=sys.stderr)
        return 1
    print(f"ok: {OPENAPI_DOC.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
