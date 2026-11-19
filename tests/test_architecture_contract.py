import importlib.util
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch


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

    def tearDown(self):
        self.tmp.cleanup()

    def write_server_file(self, name, source):
        path = self.root / "internal" / "server" / name
        path.write_text(source, encoding="utf-8")
        return path

    def test_desktop_inspection_selects_windows_on_linux(self):
        with (
            patch.object(self.module.sys, "platform", "linux"),
            patch.dict(self.module.os.environ, {"GOOS": "linux", "GOWORK": "auto"}),
        ):
            env = self.module._desktop_env()

        self.assertEqual(env["GOOS"], "windows")
        self.assertEqual(env["GOWORK"], "off")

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
        self.write_server_file(
            "commands.go",
            'package server\n\nfunc run() { runnerController.StartRunner("runner") }\n',
        )

        violations = self.module.operation_bypass_violations(self.root)

        self.assertEqual(
            violations,
            ["internal/server/commands.go calls runner mutation controller outside control.Operations"],
        )

    def test_rejects_launch_or_recovery_logic_but_allows_adapter(self):
        self.write_server_file(
            "ports.go",
            'package server\n\nimport "os/exec"\nfunc findPortProcess() { _ = exec.Command }\n',
        )
        self.write_server_file(
            "launch.go",
            "package server\n\nfunc (s *Server) handleLaunch() {}\n",
        )

        violations = self.module.launch_ownership_violations(self.root)

        self.assertEqual(
            violations,
            [
                "internal/server/ports.go owns launch planning or recovery logic instead of using shared packages",
            ],
        )

    def write_nested_file(self, relative, source):
        path = self.root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(source, encoding="utf-8")
        return path

    def test_rejects_operation_bypass_in_server_subpackage(self):
        self.write_nested_file(
            "internal/server/modelapi/download.go",
            'package modelapi\n\nfunc download() { _ = modelCatalog.Download("model") }\n',
        )

        violations = self.module.operation_bypass_violations(self.root)

        self.assertEqual(
            violations,
            ["internal/server/modelapi/download.go downloads models outside control.Operations"],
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

    def test_rejects_launch_ownership_in_server_subpackage(self):
        self.write_nested_file(
            "internal/server/launch/plan.go",
            "package launch\n\nfunc BuildPlan() {}\n",
        )

        violations = self.module.launch_ownership_violations(self.root)

        self.assertEqual(
            violations,
            [
                "internal/server/launch/plan.go owns launch planning or recovery logic instead of using shared packages",
            ],
        )

    def test_ignores_subpackage_test_files(self):
        self.write_nested_file(
            "internal/server/modelapi/download_test.go",
            'package modelapi\n\nfunc TestDownload() { _ = modelCatalog.Download("model") }\n',
        )

        self.assertEqual(self.module.operation_bypass_violations(self.root), [])

    def test_ignores_excluded_directories(self):
        for excluded in sorted(self.module.EXCLUDED_SCAN_DIRS):
            self.write_nested_file(
                f"internal/server/{excluded}/generated.go",
                'package generated\n\nfunc sync() { _ = modelCatalog.Download("model") }\n',
            )

        self.assertEqual(self.module.operation_bypass_violations(self.root), [])


if __name__ == "__main__":
    unittest.main()
