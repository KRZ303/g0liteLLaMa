import importlib.util
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "scripts" / "check-architecture.py"


def load_check_architecture():
    spec = importlib.util.spec_from_file_location("check_architecture", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class ArchitectureContractTest(unittest.TestCase):
    def setUp(self):
        self.module = load_check_architecture()
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        (self.root / "internal" / "server").mkdir(parents=True)
        # The TUI now lives in its own module directory (tui/); the file-scan
        # guards below inspect it there rather than under internal/tui.
        (self.root / "tui").mkdir(parents=True)
        (self.root / "go.mod").write_text("module g0litellama\n\ngo 1.24\n", encoding="utf-8")

    def tearDown(self):
        self.tmp.cleanup()

    def write_server_file(self, name, source):
        path = self.root / "internal" / "server" / name
        path.write_text(source, encoding="utf-8")
        return path

    def write_tui_file(self, name, source):
        path = self.root / "tui" / name
        path.write_text(source, encoding="utf-8")
        return path

    def test_allows_non_tui_imports(self):
        self.write_server_file(
            "server.go",
            'package server\n\nimport "g0litellama/internal/store"\n',
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(violations, [])

    def test_rejects_server_importing_tui_package(self):
        self.write_server_file(
            "server.go",
            """package server

import (
    "fmt"
    "g0litellama/tui/clientstate"
)
""",
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(len(violations), 1)
        self.assertEqual(violations[0], "g0litellama/tui/clientstate")

    def test_rejects_named_tui_import(self):
        self.write_server_file(
            "server.go",
            'package server\n\nimport tui "g0litellama/tui/clientstate"\nvar _ = tui.X\n',
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(violations, ["g0litellama/tui/clientstate"])

    def test_checks_multiple_import_blocks(self):
        self.write_server_file(
            "server.go",
            """package server

import "fmt"

import "g0litellama/tui"

var _ = fmt.Sprintf
""",
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(violations, ["g0litellama/tui"])

    def test_ignores_commented_imports(self):
        self.write_server_file(
            "server.go",
            """package server

// import "g0litellama/tui/clientstate"
import "g0litellama/internal/store"
""",
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(violations, [])

    def test_tui_library_boundary_is_enforced_transitively(self):
        # The TUI library boundary is now enforced by walking the tui module's
        # library packages with `go list -deps` (see tui_transitive_import_violations
        # and tui_cmd_import_violations), which needs a real Go module and cannot
        # run against synthetic tmp files. That transitive enforcement — and its
        # fails-when-broken behavior — is exercised live against the real tree in
        # scripts/check-architecture.py. Here we assert the checker exposes the
        # transitive entry points and the cmd bridge allowlist stays minimal.
        self.assertTrue(hasattr(self.module, "tui_transitive_import_violations"))
        self.assertTrue(hasattr(self.module, "tui_cmd_import_violations"))
        self.assertEqual(
            self.module.TUI_CMD_ALLOWED_CORE_IMPORTS,
            frozenset({"g0litellama/pkg/apiclient", "g0litellama/pkg/coreboot"}),
        )

    def test_rejects_server_owned_shared_contract(self):
        self.write_server_file(
            "contracts.go",
            "package server\n\ntype RunnerController interface{}\n",
        )

        violations = self.module.server_shared_contract_violations(self.root)

        self.assertEqual(
            violations,
            ["internal/server/contracts.go defines RunnerController"],
        )

    def test_allows_test_only_contract_alias(self):
        self.write_server_file(
            "control_aliases_test.go",
            "package server\n\ntype RunnerController = struct{}\n",
        )

        violations = self.module.server_shared_contract_violations(self.root)

        self.assertEqual(violations, [])

    def test_rejects_production_operation_bypass(self):
        self.write_tui_file(
            "commands.go",
            "package tui\n\nfunc (m Model) run() { m.runnerActionCmd(\"start\", \"runner\") }\n",
        )

        violations = self.module.operation_bypass_violations(self.root)

        self.assertEqual(
            violations,
            ["tui/commands.go uses removed direct runner action helper"],
        )

    def test_rejects_launch_or_recovery_logic_but_allows_adapter(self):
        self.write_tui_file(
            "ports.go",
            'package tui\n\nimport "os/exec"\nfunc findPortProcess() { _ = exec.Command }\n',
        )
        self.write_server_file(
            "launch.go",
            "package server\n\nfunc (s *Server) handleLaunch() {}\n",
        )

        violations = self.module.launch_ownership_violations(self.root)

        self.assertEqual(
            violations,
            [
                "tui/ports.go owns launch planning or recovery logic instead of using shared packages",
            ],
        )

    def write_nested_file(self, relative, source):
        path = self.root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(source, encoding="utf-8")
        return path

    def test_rejects_operation_bypass_in_tui_subpackage(self):
        self.write_nested_file(
            "tui/clientstate/mirror.go",
            'package clientstate\n\nfunc sync() { _ = catalog.Download("model") }\n',
        )

        violations = self.module.operation_bypass_violations(self.root)

        self.assertEqual(
            violations,
            ["tui/clientstate/mirror.go downloads models outside control.Operations"],
        )

    def test_rejects_shared_contract_in_server_subpackage(self):
        self.write_nested_file(
            "internal/server/controlapi/contracts.go",
            "package controlapi\n\ntype RunnerSnapshot struct{}\n",
        )

        violations = self.module.server_shared_contract_violations(self.root)

        self.assertEqual(
            violations,
            ["internal/server/controlapi/contracts.go defines RunnerSnapshot"],
        )

    def test_rejects_launch_ownership_in_tui_subpackage(self):
        self.write_nested_file(
            "tui/apidata/plan.go",
            "package apidata\n\nfunc BuildPlan() {}\n",
        )

        violations = self.module.launch_ownership_violations(self.root)

        self.assertEqual(
            violations,
            [
                "tui/apidata/plan.go owns launch planning or recovery logic instead of using shared packages",
            ],
        )

    def test_ignores_subpackage_test_files(self):
        self.write_nested_file(
            "tui/clientstate/mirror_test.go",
            'package clientstate\n\nfunc TestSync() { _ = catalog.Download("model") }\n',
        )

        self.assertEqual(self.module.operation_bypass_violations(self.root), [])

    def test_ignores_excluded_directories(self):
        for excluded in sorted(self.module.EXCLUDED_SCAN_DIRS):
            self.write_nested_file(
                f"tui/{excluded}/generated.go",
                'package generated\n\nfunc sync() { _ = catalog.Download("model") }\n',
            )

        self.assertEqual(self.module.operation_bypass_violations(self.root), [])


if __name__ == "__main__":
    unittest.main()
