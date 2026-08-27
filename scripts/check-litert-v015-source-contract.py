#!/usr/bin/env python3
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys


def git(source: Path, *args: str) -> str:
    return subprocess.run(
        ["git", "-C", str(source), *args],
        check=True,
        capture_output=True,
        text=True,
    ).stdout.strip()


def build_file(source: Path, package: str) -> Path:
    for name in ("BUILD", "BUILD.bazel"):
        candidate = source / package / name
        if candidate.is_file():
            return candidate
    raise ValueError(f"missing BUILD file for //{package}")


def file_digest(path: Path) -> str:
    value = hashlib.sha256()
    with path.open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            value.update(block)
    return value.hexdigest()


def overlay_provenance(root: Path) -> dict[str, object]:
    inputs = []
    aggregate = hashlib.sha256()
    for entry in sorted(root.rglob("*"), key=lambda path: path.relative_to(root).as_posix()):
        relative = entry.relative_to(root).as_posix()
        if entry.is_symlink():
            raise ValueError(f"overlay contains a symbolic link: {relative}")
        if not entry.is_file():
            continue
        digest = file_digest(entry)
        inputs.append({"path": relative, "sha256": digest})
        aggregate.update(relative.encode())
        aggregate.update(b"\0")
        aggregate.update(digest.encode())
        aggregate.update(b"\n")
    if not inputs:
        raise ValueError("overlay has no build inputs")
    return {"sha256": aggregate.hexdigest(), "inputs": inputs}


def verify(source: Path, contract_path: Path) -> dict[str, object]:
    contract = json.loads(contract_path.read_text(encoding="utf-8"))
    if contract.get("schemaVersion") != 1:
        raise ValueError("unsupported source contract schema")
    upstream = contract["upstream"]
    head = git(source, "rev-parse", "HEAD")
    tag = git(source, "rev-parse", f"{upstream['tag']}^{{commit}}")
    if head != upstream["commit"] or tag != upstream["commit"]:
        raise ValueError(
            f"source is {head} with tag commit {tag}; want {upstream['commit']}"
        )
    if git(source, "status", "--short", "--untracked-files=all"):
        raise ValueError("source checkout has tracked or untracked changes")

    for label in contract.get("labels", []):
        match = re.fullmatch(r"//([^:]+):([^:]+)", label)
        if not match:
            raise ValueError(f"invalid upstream label {label}")
        contents = build_file(source, match.group(1)).read_text(encoding="utf-8")
        if not re.search(rf'name\s*=\s*"{re.escape(match.group(2))}"', contents):
            raise ValueError(f"upstream label does not exist: {label}")

    for header in contract.get("headers", []):
        if not (source / header).is_file():
            raise ValueError(f"upstream header does not exist: {header}")

    for relative in contract.get("absentPaths", []):
        if (source / relative).exists():
            raise ValueError(f"unexpected upstream path exists: {relative}")

    workspace = (source / "WORKSPACE").read_text(encoding="utf-8") if contract.get("repositories") else ""
    for repository in contract.get("repositories", []):
        if not re.search(rf'name\s*=\s*"{re.escape(repository)}"', workspace):
            raise ValueError(f"upstream repository is not pinned: @{repository}")

    for proof in contract.get("proofs", []):
        proof_path = source / proof["path"]
        contents = proof_path.read_text(encoding="utf-8")
        if "sha256" in proof and file_digest(proof_path) != proof["sha256"]:
            raise ValueError(f"source proof SHA-256 differs for {proof['path']}")
        for value in proof.get("contains", []):
            if value not in contents:
                raise ValueError(f"missing source proof in {proof['path']}: {value}")
        for value in proof.get("absent", []):
            if value in contents:
                raise ValueError(f"unexpected source value in {proof['path']}: {value}")

    compatibility_patches = list(contract.get("compatibilityPatches", []))
    for relative in contract.get("compatibilityPatchContracts", []):
        compatibility_patches.append(
            json.loads((contract_path.parent / relative).read_text(encoding="utf-8"))
        )
    for compatibility_contract in compatibility_patches:
        if compatibility_contract.get("schemaVersion") != 2:
            raise ValueError("unsupported compatibility patch schema")
        if compatibility_contract.get("packageVersion") != upstream["tag"].removeprefix("v"):
            raise ValueError("compatibility patch package version differs from upstream tag")
        if compatibility_contract.get("upstreamCommit") != upstream["commit"]:
            raise ValueError("compatibility patch upstream commit differs from source contract")
        patches = compatibility_contract.get("patches")
        if not isinstance(patches, list) or not patches:
            raise ValueError("compatibility patch list is empty")
        source_paths: set[str] = set()
        module_paths: set[str] = set()
        for patch in patches:
            relative = patch["sourcePath"]
            module = patch["installedModulePath"]
            for label, value in (("source", relative), ("module", module)):
                path = PurePosixPath(value)
                if not value or "\\" in value or path.is_absolute() or path.as_posix() != value or ".." in path.parts:
                    raise ValueError(f"unsafe compatibility patch {label} path: {value}")
            if relative in source_paths or module in module_paths:
                raise ValueError("duplicate compatibility patch source or module path")
            source_paths.add(relative)
            module_paths.add(module)
            contents = (source / relative).read_bytes()
            before = hashlib.sha256(contents).hexdigest()
            if before != patch["beforeSha256"]:
                raise ValueError(
                    f"compatibility patch {relative} before SHA-256 is {before}; "
                    f"want {patch['beforeSha256']}"
                )
            postimage = contents
            replacements = patch.get("replacements")
            if not isinstance(replacements, list) or not replacements:
                raise ValueError(f"compatibility patch {relative} has no replacements")
            for replacement in replacements:
                old = replacement["old"].encode()
                new = replacement["new"].encode()
                if not old or old == new:
                    raise ValueError(f"compatibility patch {relative} has an invalid replacement")
                if postimage.count(old) != 1:
                    raise ValueError(
                        f"compatibility patch {relative} replacement count is "
                        f"{postimage.count(old)}; want 1"
                    )
                postimage = postimage.replace(old, new, 1)
            after = hashlib.sha256(postimage).hexdigest()
            if after != patch["afterSha256"]:
                raise ValueError(
                    f"compatibility patch {relative} after SHA-256 is {after}; "
                    f"want {patch['afterSha256']}"
                )

    consumer = contract.get("consumer")
    provenance: dict[str, object] = {
        "schemaVersion": 1,
        "upstream": {
            "repository": upstream["repository"],
            "tag": upstream["tag"],
            "commit": upstream["commit"],
        },
    }
    if consumer:
        base = contract_path.parent
        overlay_root = (base / consumer["overlayRoot"]).resolve()
        package_match = re.fullmatch(r"//([^:]+):([^:]+)", consumer["target"])
        if not package_match:
            raise ValueError("invalid consumer target")
        for name in ("BUILD", "BUILD.bazel"):
            if (source / package_match.group(1) / name).exists():
                raise ValueError(f"upstream package shadows the consumer overlay: //{package_match.group(1)}")
        build_contents = (base / consumer["buildFile"]).read_text(encoding="utf-8")
        source_contents = (base / consumer["sourceFile"]).read_text(encoding="utf-8")
        local_labels = sorted(
            label
            for label in set(re.findall(r'"(//[^"\s]+:[^"\s]+)"', build_contents))
            if not label.startswith("//visibility:")
        )
        local_headers = sorted(set(re.findall(r'#include "((?:runtime)/[^"]+)"', source_contents)))
        if local_labels != sorted(contract.get("labels", [])):
            raise ValueError("consumer local labels differ from the checked upstream labels")
        if local_headers != sorted(contract.get("headers", [])):
            raise ValueError("consumer local headers differ from the checked upstream headers")
        for value in consumer.get("sourceContains", []):
            if value not in source_contents:
                raise ValueError(f"missing consumer source proof: {value}")
        for value in consumer.get("sourceAbsent", []):
            if value in source_contents:
                raise ValueError(f"unexpected consumer source value: {value}")
        overlay = overlay_provenance(overlay_root)
        input_paths = {entry["path"] for entry in overlay["inputs"]}
        for relative in (Path(consumer["buildFile"]), Path(consumer["sourceFile"])):
            overlay_relative = relative.relative_to(consumer["overlayRoot"]).as_posix()
            if overlay_relative not in input_paths:
                raise ValueError(f"consumer overlay input is not hashed: {overlay_relative}")
        provenance["overlay"] = overlay
    return provenance


def main() -> None:
    if len(sys.argv) not in (2, 3, 4):
        raise SystemExit("usage: check-litert-v015-source-contract.py SOURCE [CONTRACT] [PROVENANCE_OUT]")
    source = Path(sys.argv[1]).resolve()
    contract = (
        Path(sys.argv[2]).resolve()
        if len(sys.argv) >= 3
        else Path(__file__).resolve().parent.parent / "native/litert-embedding/source-contract.json"
    )
    try:
        provenance = verify(source, contract)
        if len(sys.argv) == 4:
            output = Path(sys.argv[3]).resolve()
            output.write_text(json.dumps(provenance, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    except (KeyError, OSError, ValueError, subprocess.CalledProcessError, json.JSONDecodeError) as error:
        raise SystemExit(f"ERROR: {error}") from error
    overlay = provenance.get("overlay", {})
    print(f"verified LiteRT-LM v0.15.0 source contract; overlay SHA-256 {overlay.get('sha256', 'none')}")


if __name__ == "__main__":
    main()
