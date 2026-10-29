import shutil
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "scripts" / "check-openapi.py"
FIXTURE_FILES = (
    "API.md",
    "AGENTS.md",
    "docs/openapi/g0litellama.openapi.json",
    "internal/server/routes.go",
    "internal/server/server.go",
    "internal/server/desktop_session.go",
)


class OpenAPIContractTest(unittest.TestCase):
    def test_desktop_authentication_declares_reload_cookie(self):
        contract = json.loads((ROOT / "docs/openapi/g0litellama.openapi.json").read_text())
        self.assertEqual(contract["components"]["securitySchemes"]["DesktopSessionCookie"]["in"], "cookie")
        self.assertEqual(contract["components"]["securitySchemes"]["DesktopSessionCookie"]["name"], "g0litellama_session")
        alternatives = contract["x-g0litellama-mode-security"]["desktop"]["security"]
        self.assertIn({"DesktopSessionBearer": []}, alternatives)
        self.assertIn({"DesktopSessionCookie": []}, alternatives)

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        for relative in FIXTURE_FILES:
            destination = self.root / relative
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / relative, destination)
        self.routes = self.root / "internal" / "server" / "routes.go"

    def tearDown(self):
        self.tmp.cleanup()

    def run_check(self, root=None):
        return subprocess.run(
            [sys.executable, str(SCRIPT), "--root", str(root or self.root)],
            cwd=ROOT,
            text=True,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )

    def test_openapi_contract_check_passes(self):
        result = subprocess.run(
            [sys.executable, "scripts/check-openapi.py"],
            cwd=ROOT,
            text=True,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )

        self.assertEqual(
            result.returncode,
            0,
            f"stdout:\n{result.stdout}\nstderr:\n{result.stderr}",
        )

    def test_unmodified_fixture_root_passes(self):
        result = self.run_check()

        self.assertEqual(
            result.returncode,
            0,
            f"stdout:\n{result.stdout}\nstderr:\n{result.stderr}",
        )

    def test_go_route_absent_from_docs_fails(self):
        source = self.routes.read_text(encoding="utf-8")
        planted = source.replace(
            '\t\t{"/g0litellama/v1/health", (*Server).handleHealth},',
            '\t\t{"/g0litellama/v1/health", (*Server).handleHealth},\n'
            '\t\t{"/g0litellama/v1/undocumented", (*Server).handleHealth},',
            1,
        )
        self.assertNotEqual(source, planted)
        self.routes.write_text(planted, encoding="utf-8")

        result = self.run_check()

        self.assertEqual(
            result.returncode,
            1,
            f"stdout:\n{result.stdout}\nstderr:\n{result.stderr}",
        )
        self.assertIn("/g0litellama/v1/undocumented", result.stderr)
        self.assertIn("API.md", result.stderr)
        self.assertIn("g0litellama.openapi.json", result.stderr)

    def test_documented_route_without_go_route_fails(self):
        source = self.routes.read_text(encoding="utf-8")
        removed = source.replace(
            '\t\t{"/g0litellama/v1/hardware", (*Server).handleHardware},\n',
            "",
            1,
        )
        self.assertNotEqual(source, removed)
        self.routes.write_text(removed, encoding="utf-8")

        result = self.run_check()

        self.assertEqual(
            result.returncode,
            1,
            f"stdout:\n{result.stdout}\nstderr:\n{result.stderr}",
        )
        self.assertIn("/g0litellama/v1/hardware", result.stderr)

    def test_missing_route_table_fails_loudly(self):
        self.routes.write_text("package server\n", encoding="utf-8")

        result = self.run_check()

        self.assertEqual(
            result.returncode,
            1,
            f"stdout:\n{result.stdout}\nstderr:\n{result.stderr}",
        )
        self.assertIn("nativeRouteSpecs", result.stderr)


if __name__ == "__main__":
    unittest.main()
