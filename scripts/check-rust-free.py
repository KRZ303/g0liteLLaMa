#!/usr/bin/env python3
"""Reject first-party Rust source and Tauri frontend dependencies.

Historical documentation and Rust-built third-party frontend tools are allowed.
"""
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parent.parent
RUST_NAMES = {"Cargo.toml", "Cargo.lock", "rust-toolchain", "rust-toolchain.toml"}
JS_SUFFIXES = {".js", ".ts", ".mjs", ".cjs", ".svelte", ".json"}
TAURI_IMPORT = re.compile(
    r"""(?:\bfrom\s*|\bimport\s*(?:\(\s*)?|\brequire\s*\(\s*)['"]@tauri-apps[/\w-]*|__TAURI[A-Z_]*__"""
)
RUST_COMMAND = re.compile(r"\b(?:cargo|rustc|rustup)\s+[\w-]+")


def violations(path, content=""):
    if path.suffix == ".rs" or path.name in RUST_NAMES or "src-tauri" in path.parts:
        return "Rust/Tauri source path"
    if (path.suffix in JS_SUFFIXES and TAURI_IMPORT.search(content)) or (
        (path.suffix == ".json" or path.name == "bun.lock") and "@tauri-apps/" in content
    ):
        return "Tauri dependency, import, or runtime global"
    if path.suffix in {".sh", ".ps1"}:
        commands = "\n".join(line for line in content.splitlines() if not line.lstrip().startswith("#"))
        if RUST_COMMAND.search(commands):
            return "Rust toolchain command"
    return None


def main():
    files = subprocess.check_output(
        ["git", "ls-files", "--cached", "--others", "--exclude-standard", "-z"], cwd=ROOT
    ).decode().split("\0")
    errors = []
    for name in sorted(set(files) - {""}):
        path = Path(name)
        full = ROOT / path
        if not full.is_file():
            continue
        content = full.read_text(errors="replace") if path.suffix in JS_SUFFIXES | {".sh", ".ps1"} or path.name == "bun.lock" else ""
        error = violations(path, content)
        if error:
            errors.append(f"{name}: {error}")
    if errors:
        print("\n".join(errors), file=sys.stderr)
        return 1
    print("ok: no first-party Rust source or Tauri frontend dependency")
    return 0


if __name__ == "__main__":
    sys.exit(main())
