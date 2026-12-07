"""Protect the migration boundary without rejecting historical receipts."""
import importlib.util
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location(
    "rust_free", Path(__file__).resolve().parent.parent / "scripts/check-rust-free.py"
)
rust_free = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rust_free)


class RustFreeContractTests(unittest.TestCase):
    def test_authored_rust_and_old_shell_paths_are_rejected(self):
        for name in ["new.rs", "nested/Cargo.toml", "Cargo.lock", "rust-toolchain.toml",
                     "desktop/src-tauri/config.json"]:
            with self.subTest(name=name):
                self.assertIsNotNone(rust_free.violations(Path(name)))

    def test_tauri_test_fixtures_are_rejected(self):
        self.assertIsNotNone(rust_free.violations(Path("web/e2e/test.ts"), "window.__TAURI_INTERNALS__ = {}"))
        self.assertIsNotNone(rust_free.violations(Path("package.json"), '"@tauri-apps/api": "1"'))

    def test_tauri_import_in_react_code_is_rejected(self):
        self.assertIsNotNone(rust_free.violations(Path("web/src/App.tsx"), 'import { invoke } from "@tauri-apps/api/core"'))

    def test_live_toolchain_commands_are_rejected(self):
        self.assertIsNotNone(rust_free.violations(Path("build-all.sh"), "cargo build --release"))
        self.assertIsNone(rust_free.violations(Path("build-all.sh"), "# cargo was removed"))

    def test_history_and_rust_built_tools_are_allowed(self):
        self.assertIsNone(rust_free.violations(Path("docs/history.md"), "cargo test; @tauri-apps/api"))
        self.assertIsNone(rust_free.violations(Path("package.json"), '"rolldown": "1"'))
