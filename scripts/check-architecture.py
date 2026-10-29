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
TUI_MODULE = ROOT / "tui"
# The desktop shell is a separate Go module because it links Wails and cgo
# platform libraries. It reaches the core only through the public boot facade,
# so the same module-boundary rule as the TUI applies to it.
DESKTOP_MODULE = ROOT / "desktop" / "wails"
DESKTOP_ALLOWED_CORE_IMPORTS = frozenset({"g0litellama/pkg/desktopboot"})
# The server (root module) MUST NOT import the extracted TUI module.
FORBIDDEN_SERVER_IMPORT = "g0litellama/tui"

# The TUI module lives in its own Go module (tui/go.mod). Its library packages
# MUST NOT transitively depend on any core internal package; the Go compiler
# already forbids importing g0litellama/internal/... from another module, and
# this check makes that boundary explicit and resistant to re-export laundering
# (a public pkg/... that re-exports internals would surface here transitively).
#
# The one sanctioned exception is the TUI binary's cmd main, which embeds the
# core for the -headless sidecar spawn. It reaches internals ONLY through the
# public bridge packages below; its DIRECT imports are allowlisted accordingly.
TUI_INTERNAL_PREFIX = "g0litellama/internal"
TUI_CMD_ALLOWED_CORE_IMPORTS = frozenset({
    "g0litellama/pkg/apiclient",
    "g0litellama/pkg/coreboot",
})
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
    ("tui", re.compile(r"\bplatform\.(?:SaveApplicationHome|SaveModelPath)\b"), "mutates bootstrap config outside shared host configuration service"),
    ("internal/server", re.compile(r"\bplatform\.(?:SaveApplicationHome|SaveModelPath)\b"), "mutates bootstrap config outside shared host configuration service"),
    ("tui", re.compile(r"\brunnerAction(?:WithContext)?Cmd\b"), "uses removed direct runner action helper"),
    ("tui", re.compile(r"\brunnerController\.(?:Create|Update|Route|Start|Stop|Restart|Close)Runner\b"), "calls runner mutation controller outside control.Operations"),
    ("tui", re.compile(r"\bcatalog\.Download\b"), "downloads models outside control.Operations"),
    ("internal/server", re.compile(r"\brunnerController\.(?:Create|Update|Route|Start|Stop|Restart|Close)Runner\b"), "calls runner mutation controller outside control.Operations"),
    ("internal/server", re.compile(r"\bmodelCatalog\.Download\b"), "downloads models outside control.Operations"),
    ("tui", re.compile(r"\bruntimeconfig\.(?:SetBackendWorking|SetBackendOverride)\b"), "mutates backend overrides outside shared control service"),
    ("internal/server", re.compile(r"\bruntimeconfig\.(?:SetBackendWorking|SetBackendOverride)\b"), "mutates backend overrides outside shared control service"),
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
        env=_go_env(root),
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


def server_tui_import_violations(root: Path) -> list[str]:
    return [
        imported
        for imported in server_imports(root)
        if imported == FORBIDDEN_SERVER_IMPORT
        or imported.startswith(FORBIDDEN_SERVER_IMPORT + "/")
    ]


def _go_list(module: Path, *args: str) -> list[str]:
    result = subprocess.run(
        ["go", "list", *args],
        cwd=module,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=False,
        env=_go_env(module),
    )
    if result.returncode != 0:
        raise RuntimeError(result.stderr.strip() or "go list failed")
    return [line for line in result.stdout.splitlines() if line]


def _go_env(module: Path) -> dict[str, str]:
    """Isolate a module that is deliberately absent from go.work."""
    if module == DESKTOP_MODULE:
        return {**os.environ, "GOWORK": "off"}
    return dict(os.environ)


def tui_library_packages(module: Path) -> list[str]:
    """TUI-module packages that must stay free of core internals.

    Every g0litellama/tui/... package except the cmd main(s), which embed the
    core through the sanctioned pkg/coreboot bridge.
    """
    return [
        pkg
        for pkg in _go_list(module, "./...")
        if pkg.startswith("g0litellama/tui")
        and "/cmd/" not in pkg
    ]


def tui_transitive_import_violations(module: Path) -> list[str]:
    """Any transitive core-internal dependency of a TUI library package."""
    violations: list[str] = []
    for pkg in tui_library_packages(module):
        for dep in _go_list(module, "-deps", pkg):
            if dep == TUI_INTERNAL_PREFIX or dep.startswith(TUI_INTERNAL_PREFIX + "/"):
                violations.append(f"{pkg} transitively imports {dep}")
    return violations


def tui_cmd_import_violations(module: Path) -> list[str]:
    """The shipped TUI binary may reach core internals only via the bridge
    packages. The rendered-E2E fixture command (`-fixture`) is test scaffolding,
    not a shipped artifact: it embeds a real core (server + launch service +
    fake controllers) so the TUI can be driven over HTTP, and is exempt.
    """
    violations: list[str] = []
    cmd_packages = [
        pkg
        for pkg in _go_list(module, "./...")
        if pkg.startswith("g0litellama/tui")
        and "/cmd/" in pkg
        and "-fixture" not in pkg
    ]
    for pkg in cmd_packages:
        for imported in package_imports(module, pkg):
            if not imported.startswith("g0litellama/"):
                continue
            if imported.startswith(TUI_INTERNAL_PREFIX):
                violations.append(f"{pkg} directly imports internal package {imported}")
            elif (
                imported.startswith("g0litellama/pkg/")
                and imported not in TUI_CMD_ALLOWED_CORE_IMPORTS
            ):
                violations.append(f"{pkg} imports non-bridge core package {imported}")
    return violations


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
    violations = []
    for directory, pattern, reason in OPERATION_BYPASS_PATTERNS:
        source_root = root / directory
        if not source_root.exists():
            continue
        for source in iter_go_sources(source_root):
            if pattern.search(source.read_text(encoding="utf-8")):
                violations.append(f"{source.relative_to(root)} {reason}")
    return violations


def launch_ownership_violations(root: Path) -> list[str]:
    violations = []
    for directory in ("tui", "internal/server"):
        source_root = root / directory
        if not source_root.exists():
            continue
        for source in iter_go_sources(source_root):
            contents = source.read_text(encoding="utf-8")
            if LAUNCH_OWNERSHIP_DEFINITIONS.search(contents):
                violations.append(f"{source.relative_to(root)} owns launch planning or recovery logic instead of using shared packages")
    return violations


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
    server_violations = server_tui_import_violations(ROOT)
    tui_transitive_violations = tui_transitive_import_violations(TUI_MODULE)
    tui_cmd_violations = tui_cmd_import_violations(TUI_MODULE)
    desktop_violations = desktop_import_violations(DESKTOP_MODULE)
    contract_violations = server_shared_contract_violations(ROOT)
    operation_violations = operation_bypass_violations(ROOT)
    launch_violations = launch_ownership_violations(ROOT)
    if (
        not server_violations
        and not tui_transitive_violations
        and not tui_cmd_violations
        and not desktop_violations
        and not contract_violations
        and not operation_violations
        and not launch_violations
    ):
        print("ok: server, TUI, and desktop architecture boundaries hold")
        return 0
    for imported in server_violations:
        print(f"internal/server imports forbidden package {imported}", file=sys.stderr)
    for violation in tui_transitive_violations:
        print(f"tui library boundary violation: {violation}", file=sys.stderr)
    for violation in tui_cmd_violations:
        print(f"tui cmd boundary violation: {violation}", file=sys.stderr)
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
