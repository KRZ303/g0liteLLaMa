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
        (self.root / "internal" / "tui").mkdir(parents=True)
        (self.root / "go.mod").write_text("module g0litellama\n\ngo 1.24\n", encoding="utf-8")

    def tearDown(self):
        self.tmp.cleanup()

    def write_server_file(self, name, source):
        path = self.root / "internal" / "server" / name
        path.write_text(source, encoding="utf-8")
        return path

    def write_tui_file(self, name, source):
        path = self.root / "internal" / "tui" / name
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
    "g0litellama/internal/tui/store"
)
""",
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(len(violations), 1)
        self.assertEqual(violations[0], "g0litellama/internal/tui/store")

    def test_rejects_named_tui_import(self):
        self.write_server_file(
            "server.go",
            'package server\n\nimport tui "g0litellama/internal/tui/store"\nvar _ = tui.X\n',
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(violations, ["g0litellama/internal/tui/store"])

    def test_checks_multiple_import_blocks(self):
        self.write_server_file(
            "server.go",
            """package server

import "fmt"

import "g0litellama/internal/tui"

var _ = fmt.Sprintf
""",
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(violations, ["g0litellama/internal/tui"])

    def test_ignores_commented_imports(self):
        self.write_server_file(
            "server.go",
            """package server

// import "g0litellama/internal/tui/store"
import "g0litellama/internal/store"
""",
        )

        violations = self.module.server_tui_import_violations(self.root)

        self.assertEqual(violations, [])

    def test_rejects_tui_importing_server_or_sqlite(self):
        self.write_tui_file(
            "model.go",
            """package tui

import (
    _ "g0litellama/internal/server"
    _ "g0litellama/internal/store/sqlite"
)
""",
        )

        violations = self.module.tui_import_violations(self.root)

        self.assertEqual(
            violations,
            [
                "g0litellama/internal/server",
                "g0litellama/internal/store/sqlite",
            ],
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
            ["internal/tui/commands.go uses removed direct runner action helper"],
        )


if __name__ == "__main__":
    unittest.main()
