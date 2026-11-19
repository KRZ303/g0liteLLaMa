#!/usr/bin/env python3
"""Repository architecture guardrails."""

from __future__ import annotations

import json
import os
import re
import subprocess
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
# The desktop shell is a separate Go module because it links Wails and cgo
# platform libraries. It reaches the core only through the public boot facade.
DESKTOP_MODULE = ROOT / "desktop" / "wails"
DESKTOP_ALLOWED_CORE_IMPORTS = frozenset({"g0litellama/pkg/desktopboot"})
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
    (re.compile(r"\bplatform\.(?:SaveApplicationHome|SaveModelPath)\b"), "mutates bootstrap config outside shared host configuration service"),
    (re.compile(r"\brunnerController\.(?:Create|Update|Route|Start|Stop|Restart|Close)Runner\b"), "calls runner mutation controller outside control.Operations"),
    (re.compile(r"\bmodelCatalog\.Download\b"), "downloads models outside control.Operations"),
    (re.compile(r"\bruntimeconfig\.(?:SetBackendWorking|SetBackendOverride)\b"), "mutates backend overrides outside shared control service"),
)
# Directories that never hold first-party Go sources subject to these
# guardrails. Scans exclude by this explicit named list, never by glob depth,
# so every other subpackage is walked recursively.
EXCLUDED_SCAN_DIRS = frozenset({
    ".git",
    "dist",
    "node_modules",
    "vendor",
    "models",
    "litert-runtimes",
    "llama-runtimes",
    "runtime-config",
})
LAUNCH_OWNERSHIP_DEFINITIONS = re.compile(
    r"(?m)^\s*func\s+(?:\([^)]*\)\s*)?"
    r"(?:BuildPlan|BuildArgv|SelectPort|DiscoverDevices|findPortProcess(?:Lsof|SS|Windows)?|isKnownRunnerCommand)\b"
)


def iter_go_sources(source_root: Path) -> list[Path]:
    """Every non-test .go file under source_root, recursively.

    Directories named in EXCLUDED_SCAN_DIRS are pruned; nothing else is.
    """
    sources: list[Path] = []
    for current, directories, files in os.walk(source_root):
        directories[:] = sorted(d for d in directories if d not in EXCLUDED_SCAN_DIRS)
        for name in sorted(files):
            if not name.endswith(".go") or name.endswith("_test.go"):
                continue
            sources.append(Path(current) / name)
    return sources


def package_imports(root: Path, package_path: str) -> list[str]:
    result = subprocess.run(
        ["go", "list", "-json", "-e", package_path],
        cwd=root,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=False,
        env=_desktop_env(),
    )
    if result.returncode != 0:
        raise RuntimeError(result.stderr.strip() or "go list failed")
    package = json.loads(result.stdout)
    imports = package.get("Imports", [])
    if not isinstance(imports, list):
        return []
    return [imported for imported in imports if isinstance(imported, str)]


def _go_list(module: Path, *args: str) -> list[str]:
    result = subprocess.run(
        ["go", "list", *args],
        cwd=module,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=False,
        env=_desktop_env(),
    )
    if result.returncode != 0:
        raise RuntimeError(result.stderr.strip() or "go list failed")
    return [line for line in result.stdout.splitlines() if line]


def _desktop_env() -> dict[str, str]:
    """Inspect a supported shell target even on headless development hosts."""
    env = {**os.environ, "GOWORK": "off"}
    native_target = {"darwin": "darwin", "win32": "windows"}.get(sys.platform, "windows")
    if env.get("GOOS") not in {"darwin", "windows"}:
        env["GOOS"] = native_target
    return env


def server_shared_contract_violations(root: Path) -> list[str]:
    server_root = root / "internal" / "server"
    if not server_root.exists():
        return []

    violations = []
    for source in iter_go_sources(server_root):
        contents = source.read_text(encoding="utf-8")
        for contract in SERVER_SHARED_CONTRACTS:
            if re.search(rf"(?m)^\s*type\s+{re.escape(contract)}\b", contents):
                violations.append(f"{source.relative_to(root)} defines {contract}")
    return violations


def operation_bypass_violations(root: Path) -> list[str]:
    server_root = root / "internal" / "server"
    violations = []
    for source in iter_go_sources(server_root):
        contents = source.read_text(encoding="utf-8")
        for pattern, reason in OPERATION_BYPASS_PATTERNS:
            if pattern.search(contents):
                violations.append(f"{source.relative_to(root)} {reason}")
    return violations


def launch_ownership_violations(root: Path) -> list[str]:
    return [
        f"{source.relative_to(root)} owns launch planning or recovery logic instead of using shared packages"
        for source in iter_go_sources(root / "internal" / "server")
        if LAUNCH_OWNERSHIP_DEFINITIONS.search(source.read_text(encoding="utf-8"))
    ]


def desktop_import_violations(module: Path) -> list[str]:
    """The desktop shell module may reach the core only through desktopboot."""
    if not (module / "go.mod").exists():
        return []
    violations: list[str] = []
    for pkg in _go_list(module, "./..."):
        for imported in package_imports(module, pkg):
            if imported == "g0litellama" or imported.startswith("g0litellama/desktop/wails"):
                continue
            if imported.startswith("g0litellama/internal"):
                violations.append(f"{pkg} imports internal package {imported}")
            elif (
                imported.startswith("g0litellama/")
                and imported not in DESKTOP_ALLOWED_CORE_IMPORTS
            ):
                violations.append(f"{pkg} imports non-bridge core package {imported}")
    return violations


def main() -> int:
    desktop_violations = desktop_import_violations(DESKTOP_MODULE)
    contract_violations = server_shared_contract_violations(ROOT)
    operation_violations = operation_bypass_violations(ROOT)
    launch_violations = launch_ownership_violations(ROOT)
    if (
        not desktop_violations
        and not contract_violations
        and not operation_violations
        and not launch_violations
    ):
        print("ok: server and desktop architecture boundaries hold")
        return 0
    for violation in desktop_violations:
        print(f"desktop shell boundary violation: {violation}", file=sys.stderr)
    for violation in contract_violations:
        print(f"internal/server owns shared contract {violation}", file=sys.stderr)
    for violation in operation_violations:
        print(f"operation boundary violation: {violation}", file=sys.stderr)
    for violation in launch_violations:
        print(f"launch ownership violation: {violation}", file=sys.stderr)
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
