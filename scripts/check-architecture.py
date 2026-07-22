#!/usr/bin/env python3
"""Repository architecture guardrails."""

from __future__ import annotations

import json
import re
import subprocess
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
FORBIDDEN_SERVER_IMPORT = "g0litellama/internal/tui"
FORBIDDEN_TUI_IMPORTS = (
    "g0litellama/internal/server",
    "g0litellama/internal/store/sqlite",
)
SERVER_SHARED_CONTRACTS = (
    "RuntimeMode",
    "RuntimeStatus",
    "RuntimeController",
    "RunnerSpec",
    "RunnerPatch",
    "RunnerSnapshot",
    "RunnerSnapshotResponse",
    "RunnerController",
    "RuntimeInstaller",
    "RuntimeControlConfig",
)
OPERATION_BYPASS_PATTERNS = (
    ("internal/tui", re.compile(r"\brunnerAction(?:WithContext)?Cmd\b"), "uses removed direct runner action helper"),
    ("internal/tui", re.compile(r"\brunnerController\.(?:Create|Update|Route|Start|Stop|Restart|Close)Runner\b"), "calls runner mutation controller outside control.Operations"),
    ("internal/tui", re.compile(r"\bcatalog\.Download\b"), "downloads models outside control.Operations"),
    ("internal/server", re.compile(r"\brunnerController\.(?:Create|Update|Route|Start|Stop|Restart|Close)Runner\b"), "calls runner mutation controller outside control.Operations"),
    ("internal/server", re.compile(r"\bmodelCatalog\.Download\b"), "downloads models outside control.Operations"),
)


def package_imports(root: Path, package_path: str) -> list[str]:
    result = subprocess.run(
        ["go", "list", "-json", "-e", package_path],
        cwd=root,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=False,
    )
    if result.returncode != 0:
        raise RuntimeError(result.stderr.strip() or "go list failed")
    package = json.loads(result.stdout)
    imports = package.get("Imports", [])
    if not isinstance(imports, list):
        return []
    return [imported for imported in imports if isinstance(imported, str)]


def server_imports(root: Path) -> list[str]:
    return package_imports(root, "./internal/server")


def tui_imports(root: Path) -> list[str]:
    return package_imports(root, "./internal/tui")


def server_tui_import_violations(root: Path) -> list[str]:
    return [
        imported
        for imported in server_imports(root)
        if imported == FORBIDDEN_SERVER_IMPORT
        or imported.startswith(FORBIDDEN_SERVER_IMPORT + "/")
    ]


def tui_import_violations(root: Path) -> list[str]:
    return [
        imported
        for imported in tui_imports(root)
        if any(
            imported == forbidden or imported.startswith(forbidden + "/")
            for forbidden in FORBIDDEN_TUI_IMPORTS
        )
    ]


def server_shared_contract_violations(root: Path) -> list[str]:
    server_root = root / "internal" / "server"
    if not server_root.exists():
        return []

    violations = []
    for source in sorted(server_root.glob("*.go")):
        if source.name.endswith("_test.go"):
            continue
        contents = source.read_text(encoding="utf-8")
        for contract in SERVER_SHARED_CONTRACTS:
            if re.search(rf"(?m)^\s*type\s+{re.escape(contract)}\b", contents):
                violations.append(f"{source.relative_to(root)} defines {contract}")
    return violations


def operation_bypass_violations(root: Path) -> list[str]:
    violations = []
    for directory, pattern, reason in OPERATION_BYPASS_PATTERNS:
        source_root = root / directory
        if not source_root.exists():
            continue
        for source in sorted(source_root.glob("*.go")):
            if source.name.endswith("_test.go"):
                continue
            if pattern.search(source.read_text(encoding="utf-8")):
                violations.append(f"{source.relative_to(root)} {reason}")
    return violations


def main() -> int:
    server_violations = server_tui_import_violations(ROOT)
    tui_violations = tui_import_violations(ROOT)
    contract_violations = server_shared_contract_violations(ROOT)
    operation_violations = operation_bypass_violations(ROOT)
    if not server_violations and not tui_violations and not contract_violations and not operation_violations:
        print("ok: server and TUI architecture boundaries hold")
        return 0
    for imported in server_violations:
        print(f"internal/server imports forbidden package {imported}", file=sys.stderr)
    for imported in tui_violations:
        print(f"internal/tui imports forbidden package {imported}", file=sys.stderr)
    for violation in contract_violations:
        print(f"internal/server owns shared contract {violation}", file=sys.stderr)
    for violation in operation_violations:
        print(f"operation boundary violation: {violation}", file=sys.stderr)
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
