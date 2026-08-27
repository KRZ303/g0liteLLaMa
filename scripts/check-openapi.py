#!/usr/bin/env python3
"""Check that the documented API surface matches the Go route table.

Go is the source of truth. The route set is parsed straight out of
`internal/server/routes.go` (`nativeRouteSpecs()`) plus the extra
registrations in `internal/server/server.go`, so this check never builds or
runs the server. Both `API.md` and `docs/openapi/g0litellama.openapi.json`
are then diffed against that set in both directions.
"""

import argparse
import json
import re
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]


REQUIRED_SCHEMAS = {
    "ActionEnvelope",
    "ActionPayload",
    "ActionResponse",
    "Event",
    "EventStreamEnvelope",
    "LaunchDiscovery",
    "LaunchMutation",
    "LaunchPlan",
    "LaunchRecoveryCandidate",
    "LaunchSelection",
    "Settings",
    "StateSnapshot",
    "Task",
    "WebSocketClientMessage",
    "WebSocketServerMessage",
}

ROUTES_GO = Path("internal") / "server" / "routes.go"
SERVER_GO = Path("internal") / "server" / "server.go"
SERVER_PACKAGE = Path("internal") / "server"

NATIVE_ROUTE_TABLE = re.compile(
    r"func\s+nativeRouteSpecs\(\)\s*\[\]nativeRouteSpec\s*\{(.*?)\n\}",
    re.DOTALL,
)
NATIVE_ROUTE_ENTRY = re.compile(r'\{\s*"(/[^"]*)"\s*,')
MUX_REGISTRATION = re.compile(
    r'mux\.(?:HandleFunc|Handle)\(\s*(?:"([^"]*)"|([A-Za-z_][A-Za-z0-9_]*))'
)
GO_STRING_CONST = re.compile(r'(?m)^\s*(?:const\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*"([^"]*)"')


def parse_go_routes(root):
    """Route paths registered by the Go server, parsed from source.

    Returns (paths, errors). Paths keep the Go `{wildcard}` form and any
    trailing slash, which marks a subtree (prefix) route.
    """
    errors = []
    paths = set()

    routes_source = root / ROUTES_GO
    if not routes_source.exists():
        return paths, [f"missing {ROUTES_GO}"]

    text = routes_source.read_text(encoding="utf-8")
    table = NATIVE_ROUTE_TABLE.search(text)
    if table is None:
        return paths, [f"{ROUTES_GO}: cannot parse nativeRouteSpecs() route table"]
    native = set(NATIVE_ROUTE_ENTRY.findall(table.group(1)))
    if not native:
        return paths, [f"{ROUTES_GO}: nativeRouteSpecs() route table is empty"]
    paths |= native

    server_source = root / SERVER_GO
    if not server_source.exists():
        return paths, [f"missing {SERVER_GO}"]

    constants = {}
    for source in sorted((root / SERVER_PACKAGE).rglob("*.go")):
        if source.name.endswith("_test.go"):
            continue
        for name, value in GO_STRING_CONST.findall(source.read_text(encoding="utf-8")):
            constants.setdefault(name, value)

    for literal, identifier in MUX_REGISTRATION.findall(
        server_source.read_text(encoding="utf-8")
    ):
        if literal:
            path = literal
        elif identifier in constants:
            path = constants[identifier]
        else:
            errors.append(
                f"{SERVER_GO}: cannot resolve route path constant {identifier}"
            )
            continue
        if path == "/":
            # SPA fallback, not an API route.
            continue
        paths.add(path)

    return paths, errors


def documented_to_go_path(path):
    """Normalise a documented path into the Go registration form."""
    if path == "/v1/*":
        return "/v1/"
    if path == "/v1/{path}":
        return "/v1/"
    return path


def covers(go_paths, path):
    """True when some Go route serves the documented path."""
    if path in go_paths:
        return True
    for go_path in go_paths:
        if go_path.endswith("/") and path.startswith(go_path) and path != go_path:
            return True
    return False


def is_covered_by_docs(documented, go_path):
    """True when the docs describe the Go route (subtree routes need a child)."""
    if go_path in documented:
        return True
    if not go_path.endswith("/"):
        return False
    return any(path.startswith(go_path) and path != go_path for path in documented)


def route_rows(api_text):
    pattern = re.compile(
        r"^\|\s*`(GET|POST|PATCH|DELETE|ANY)`\s*\|\s*`([^`]+)`\s*\|"
    )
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


def run_checks(root):
    errors = []
    api_doc = root / "API.md"
    agents_doc = root / "AGENTS.md"
    openapi_doc = root / "docs" / "openapi" / "g0litellama.openapi.json"
    openapi_name = openapi_doc.relative_to(root).as_posix()

    api_text = api_doc.read_text(encoding="utf-8")
    agents_text = agents_doc.read_text(encoding="utf-8")

    if not openapi_doc.exists():
        errors.append(f"missing {openapi_name}")
        return errors, openapi_name

    try:
        spec = json.loads(openapi_doc.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        errors.append(f"invalid JSON: {exc}")
        return errors, openapi_name

    if not str(spec.get("openapi", "")).startswith("3."):
        errors.append("openapi must be 3.x")
    if not spec.get("info", {}).get("title"):
        errors.append("info.title is required")

    bridge = spec.get("x-g0litellama-litert-embedding-bridge", {})
    if bridge.get("productionAvailability") != "unavailable":
        errors.append("LiteRT embedding bridge must declare productionAvailability unavailable")
    reason = str(bridge.get("unavailableReason", "")).lower()
    for required in ("artifact", "checksum", "compatible", "model bundle"):
        if required not in reason:
            errors.append(f"LiteRT embedding unavailableReason must mention {required}")

    paths = spec.get("paths")
    if not isinstance(paths, dict):
        errors.append("paths must be an object")
        paths = {}

    schemas = spec.get("components", {}).get("schemas", {})
    missing_schemas = sorted(REQUIRED_SCHEMAS - set(schemas))
    if missing_schemas:
        errors.append("missing schemas: " + ", ".join(missing_schemas))

    documented_api_paths = set()
    for method, documented_path in route_rows(api_text):
        documented_api_paths.add(documented_path)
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

    go_paths, go_errors = parse_go_routes(root)
    errors.extend(go_errors)

    if go_paths and not go_errors:
        normalised_api = {documented_to_go_path(path) for path in documented_api_paths}
        normalised_openapi = {documented_to_go_path(path) for path in paths}

        for go_path in sorted(go_paths):
            if not is_covered_by_docs(normalised_api, go_path):
                errors.append(
                    f"route {go_path} is registered in {ROUTES_GO.as_posix()} "
                    f"or {SERVER_GO.as_posix()} but absent from API.md"
                )
            if not is_covered_by_docs(normalised_openapi, go_path):
                errors.append(
                    f"route {go_path} is registered in {ROUTES_GO.as_posix()} "
                    f"or {SERVER_GO.as_posix()} but absent from {openapi_name}"
                )

        for documented_path in sorted(normalised_api):
            if not covers(go_paths, documented_path):
                errors.append(
                    f"API.md documents route {documented_path} with no Go registration"
                )
        for documented_path in sorted(normalised_openapi):
            if not covers(go_paths, documented_path):
                errors.append(
                    f"{openapi_name} documents route {documented_path} "
                    "with no Go registration"
                )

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
        for needle in (openapi_name, "scripts/check-openapi.py"):
            if needle not in text:
                errors.append(f"{doc_name} must mention {needle}")

    return errors, openapi_name


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--root",
        default=str(ROOT),
        help="repository root to check (defaults to this checkout)",
    )
    args = parser.parse_args(argv)

    errors, openapi_name = run_checks(Path(args.root).resolve())
    return report(errors, openapi_name)


def report(errors, openapi_name):
    if errors:
        for error in errors:
            print(error, file=sys.stderr)
        return 1
    print(f"ok: {openapi_name}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
