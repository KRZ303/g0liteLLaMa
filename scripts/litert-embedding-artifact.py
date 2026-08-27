#!/usr/bin/env python3
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
import zipfile


REQUIRED_COMMON = (
    "LICENSES/LiteRT-LM.txt",
    "PROVENANCE.json",
    "THIRD_PARTY_NOTICES.txt",
)
GO_TARGET = "./cmd/g0litellama-litert-embedding"
BAZEL_TARGET = "//python/g0litellama_embedding:litert-embedding-engine"
EXPECTED_UPSTREAM = {
    "repository": "https://github.com/google-ai-edge/LiteRT-LM",
    "tag": "v0.15.0",
    "commit": "2117fc4314670e00047bc8469783f02a68c33f0c",
}
BUILD_INPUTS = (
    "scripts/build-litert-embedding-fixture.sh",
    "scripts/litert-embedding-artifact.py",
    "scripts/check-litert-v015-source-contract.py",
    "native/litert-embedding/source-contract.json",
    "native/litert-embedding/notice-exclusions.json",
)
SUPPORTED_PLATFORMS = {
    ("darwin", "arm64"),
    ("linux", "amd64"),
    ("linux", "arm64"),
    ("windows", "amd64"),
}
PLATFORM_LIBRARIES = {
    ("darwin", "arm64"): (
        "lib/libGemmaModelConstraintProvider.dylib",
        "lib/libLiteRt.dylib",
        "lib/libLiteRtMetalAccelerator.dylib",
        "lib/libLiteRtTopKMetalSampler.dylib",
        "lib/libLiteRtTopKWebGpuSampler.dylib",
        "lib/libLiteRtWebGpuAccelerator.dylib",
        "lib/libwebgpu_dawn.dylib",
    ),
    ("linux", "amd64"): (
        "lib/libGemmaModelConstraintProvider.so",
        "lib/libLiteRt.so",
        "lib/libLiteRtTopKWebGpuSampler.so",
        "lib/libLiteRtWebGpuAccelerator.so",
        "lib/libwebgpu_dawn.so",
    ),
    ("linux", "arm64"): (
        "lib/libGemmaModelConstraintProvider.so",
        "lib/libLiteRt.so",
        "lib/libLiteRtTopKWebGpuSampler.so",
        "lib/libLiteRtWebGpuAccelerator.so",
        "lib/libwebgpu_dawn.so",
    ),
    ("windows", "amd64"): (
        "lib/libGemmaModelConstraintProvider.dll",
        "lib/libLiteRt.dll",
        "lib/libLiteRtTopKWebGpuSampler.dll",
        "lib/libLiteRtWebGpuAccelerator.dll",
        "lib/libwebgpu_dawn.dll",
    ),
}
DARWIN_BAZEL_FLAGS = (
    "--macos_minimum_os=12.0",
    "--host_macos_minimum_os=12.0",
    "--action_env=MACOSX_DEPLOYMENT_TARGET=12.0",
    "--host_action_env=MACOSX_DEPLOYMENT_TARGET=12.0",
    "--copt=-mmacosx-version-min=12.0",
    "--linkopt=-mmacosx-version-min=12.0",
)
PLATFORM_BAZEL_FLAGS = {
    "darwin": DARWIN_BAZEL_FLAGS,
    "linux": (),
    "windows": ("--experimental_output_paths=strip",),
}
SHA256 = re.compile(r"^[0-9a-f]{64}$")
NOTICE_NAME = re.compile(r"^(?:licen[cs]e|notice|copying|copyright)(?:[._-].*)?$", re.IGNORECASE)
NONSTANDARD_NOTICE_NAME = re.compile(r"^(?:readme\.txt|.*_info\.txt)$", re.IGNORECASE)
LICENSE_TEXT = re.compile(
    r"permission is granted|licensed under|you may use,\s*copy,\s*modify|conditions? of use and distribution",
    re.IGNORECASE,
)


def payload_files(root: Path) -> list[Path]:
    files = []
    for entry in root.rglob("*"):
        if entry.is_symlink():
            raise ValueError(f"unsupported symbolic link: {entry.relative_to(root)}")
        if entry.is_file() and entry.name != "SHA256SUMS":
            files.append(entry)
    return sorted(files, key=lambda entry: entry.relative_to(root).as_posix())


def required_files(platform_value: dict[str, object]) -> tuple[str, ...]:
    suffix = ".exe" if platform_value["os"] == "windows" else ""
    return (
        f"bin/g0litellama-litert-embedding{suffix}",
        f"bin/litert-embedding-engine{suffix}",
        *REQUIRED_COMMON,
    )


def platform_library_names(platform_value: dict[str, object]) -> tuple[str, ...]:
    return PLATFORM_LIBRARIES[(platform_value["os"], platform_value["arch"])]


def require_payload(root: Path, platform_value: dict[str, object]) -> list[Path]:
    required = required_files(platform_value) + platform_library_names(platform_value)
    for name in required:
        entry = root / name
        if name.startswith("lib/") and entry.is_symlink():
            raise ValueError(f"accelerator library must not be a symbolic link: {name}")
        if not entry.is_file() or entry.stat().st_size == 0:
            raise ValueError(f"missing non-empty {name}")
    files = payload_files(root)
    names = tuple(entry.relative_to(root).as_posix() for entry in files)
    if set(names) != set(required):
        raise ValueError("artifact payload filenames differ from the platform contract")
    return files


def digest(entry: Path) -> str:
    value = hashlib.sha256()
    with entry.open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            value.update(block)
    return value.hexdigest()


def exact_object(value: object, keys: set[str], name: str) -> dict[str, object]:
    if not isinstance(value, dict) or set(value) != keys:
        raise ValueError(f"{name} fields must be exactly: {', '.join(sorted(keys))}")
    return value


def require_sha256(value: object, name: str) -> str:
    if not isinstance(value, str) or not SHA256.fullmatch(value):
        raise ValueError(f"{name} must be a lowercase SHA-256 digest")
    return value


def input_group(files: list[dict[str, str]]) -> dict[str, object]:
    ordered = sorted(files, key=lambda value: value["path"])
    aggregate = hashlib.sha256()
    for value in ordered:
        aggregate.update(value["path"].encode())
        aggregate.update(b"\0")
        aggregate.update(value["sha256"].encode())
        aggregate.update(b"\n")
    return {"sha256": aggregate.hexdigest(), "files": ordered}


def validate_input_group(value: object, name: str) -> dict[str, object]:
    group = exact_object(value, {"sha256", "files"}, f"{name} input group")
    require_sha256(group["sha256"], f"{name} aggregate")
    files = group["files"]
    if not isinstance(files, list) or not files:
        raise ValueError(f"{name} input group requires files")
    checked = []
    for entry in files:
        item = exact_object(entry, {"path", "sha256"}, f"{name} input")
        path = item["path"]
        if not isinstance(path, str) or not path or Path(path).is_absolute() or ".." in Path(path).parts:
            raise ValueError(f"{name} input path must be relative")
        checked.append({"path": path, "sha256": require_sha256(item["sha256"], f"{name} input")})
    paths = [entry["path"] for entry in checked]
    if paths != sorted(set(paths)):
        raise ValueError(f"{name} input paths must be sorted and unique")
    if input_group(checked)["sha256"] != group["sha256"]:
        raise ValueError(f"{name} aggregate SHA-256 does not match its files")
    return group


def toolchain(executable: str, version_args: list[str], cwd: Path = None) -> dict[str, str]:
    path = Path(executable).resolve()
    if not path.is_file():
        raise ValueError(f"missing toolchain executable: {path}")
    version = subprocess.run(
        [str(path), *version_args], cwd=cwd, check=True, capture_output=True, text=True
    ).stdout.strip()
    if not version:
        raise ValueError(f"toolchain produced no version: {path}")
    return {"path": str(path), "version": version, "sha256": digest(path)}


def decode_json_stream(contents: str) -> list[dict[str, object]]:
    decoder = json.JSONDecoder()
    values = []
    offset = 0
    while offset < len(contents):
        while offset < len(contents) and contents[offset].isspace():
            offset += 1
        if offset == len(contents):
            break
        value, offset = decoder.raw_decode(contents, offset)
        if not isinstance(value, dict):
            raise ValueError("go list returned a non-object package")
        values.append(value)
    return values


def go_inputs(repo_root: Path, go_executable: str) -> dict[str, object]:
    output = subprocess.run(
        [go_executable, "list", "-deps", "-json", GO_TARGET],
        cwd=repo_root,
        check=True,
        capture_output=True,
        text=True,
    ).stdout
    files = []
    source_fields = (
        "GoFiles", "CgoFiles", "CFiles", "CXXFiles", "MFiles", "HFiles",
        "FFiles", "SFiles", "SwigFiles", "SwigCXXFiles", "SysoFiles", "EmbedFiles",
    )
    for package in decode_json_stream(output):
        if package.get("Standard"):
            continue
        directory = Path(str(package["Dir"])).resolve()
        module = package.get("Module") or {}
        for field in source_fields:
            for filename in package.get(field, []):
                source = (directory / filename).resolve()
                try:
                    relative = source.relative_to(repo_root).as_posix()
                except ValueError:
                    module_root = Path(str(module.get("Dir", directory))).resolve()
                    module_relative = source.relative_to(module_root).as_posix()
                    identity = str(module.get("Path", package.get("ImportPath", "unknown")))
                    version = str(module.get("Version") or "local")
                    relative = f"modules/{identity}@{version}/{module_relative}"
                files.append({"path": relative, "sha256": digest(source)})
    for relative in ("go.mod", "go.sum"):
        source = repo_root / relative
        if not source.is_file():
            raise ValueError(f"missing Go module input: {relative}")
        files.append({"path": relative, "sha256": digest(source)})
    return input_group(files)


def load_source_provenance(path: Path) -> tuple[dict[str, object], dict[str, object]]:
    value = json.loads(path.read_text(encoding="utf-8"))
    source = exact_object(value, {"schemaVersion", "upstream", "overlay"}, "source provenance")
    if type(source["schemaVersion"]) is not int or source["schemaVersion"] != 1:
        raise ValueError("unsupported source provenance schema")
    upstream = exact_object(source["upstream"], {"repository", "tag", "commit"}, "upstream")
    if not all(isinstance(upstream[key], str) and upstream[key] for key in upstream):
        raise ValueError("upstream provenance values must be non-empty strings")
    if upstream != EXPECTED_UPSTREAM:
        raise ValueError("upstream provenance differs from the pinned LiteRT-LM revision")
    overlay = exact_object(source["overlay"], {"sha256", "inputs"}, "overlay")
    group = {"sha256": overlay["sha256"], "files": overlay["inputs"]}
    validate_input_group(group, "overlay")
    return upstream, group


def validate_platform(value: object) -> dict[str, object]:
    platform_value = exact_object(value, {"os", "arch", "deploymentTarget"}, "platform")
    if not isinstance(platform_value["os"], str) or not isinstance(platform_value["arch"], str):
        raise ValueError("platform OS and architecture must be strings")
    pair = (platform_value["os"], platform_value["arch"])
    if pair not in SUPPORTED_PLATFORMS:
        raise ValueError(f"unsupported provenance platform: {pair[0]}/{pair[1]}")
    expected_target = "12.0" if pair[0] == "darwin" else None
    if platform_value["deploymentTarget"] != expected_target:
        raise ValueError(f"invalid deployment target for {pair[0]}/{pair[1]}")
    return platform_value


def load_notice_exclusions(policy: Path) -> dict[str, str]:
    contents = json.loads(policy.read_text(encoding="utf-8"))
    if contents.get("schemaVersion") != 1 or not isinstance(contents.get("repositories"), dict):
        raise ValueError("unsupported third-party notice policy")
    exclusions = {}
    current_platform = platform.system().casefold()
    for repository, policy_entry in contents["repositories"].items():
        if not isinstance(repository, str) or not repository:
            raise ValueError("third-party notice exclusions require repository names and reasons")
        if isinstance(policy_entry, str):
            reason = policy_entry
            platforms = None
        elif isinstance(policy_entry, dict):
            reason = policy_entry.get("reason")
            platforms = policy_entry.get("platforms")
            if (
                not isinstance(platforms, list)
                or not platforms
                or any(value not in {"darwin", "linux", "windows"} for value in platforms)
            ):
                raise ValueError("platform-specific notice exclusions require supported platforms")
        else:
            raise ValueError("third-party notice exclusions require repository names and reasons")
        if not isinstance(reason, str) or not reason.strip():
            raise ValueError("third-party notice exclusions require repository names and reasons")
        if platforms is None or current_platform in platforms:
            exclusions[repository] = reason
    return exclusions


def generate_notices(closure: Path, external_root: Path, policy: Path, output: Path) -> None:
    labels = sorted(set(closure.read_text(encoding="utf-8").splitlines()))
    repositories = sorted(
        {
            match.group(1)
            for label in labels
            if (match := re.match(r"^@{1,2}([^/]+)//", label))
        }
    )
    exclusions = load_notice_exclusions(policy)
    unknown_exclusions = sorted(set(exclusions) - set(repositories))
    if unknown_exclusions:
        raise ValueError(f"notice policy names repositories outside the closure: {', '.join(unknown_exclusions)}")
    sections = []
    notice_repositories = 0
    excluded_repositories = 0
    notice_files = 0
    missing_roots = []
    unaccounted = []
    for repository in repositories:
        root = external_root / repository
        if not root.is_dir():
            missing_roots.append(repository)
            continue
        repository_sections = []
        for directory, names, files in os.walk(root, followlinks=False):
            names[:] = sorted(name for name in names if name != ".git")
            for name in sorted(files):
                entry = Path(directory) / name
                standard_name = NOTICE_NAME.match(name) or entry.parent.name.casefold() == "licenses"
                if not standard_name and not NONSTANDARD_NOTICE_NAME.match(name):
                    continue
                relative = entry.relative_to(root).as_posix()
                contents = entry.read_text(encoding="utf-8").rstrip()
                if not standard_name and not LICENSE_TEXT.search(contents):
                    continue
                if contents:
                    repository_sections.append(
                        f"Repository: @{repository}\nPath: {relative}\n\n{contents}"
                    )
        if repository_sections:
            if repository in exclusions:
                raise ValueError(f"notice policy excludes @{repository}, but readable notices exist")
            notice_repositories += 1
            notice_files += len(repository_sections)
            sections.extend(repository_sections)
        elif repository in exclusions:
            excluded_repositories += 1
            sections.append(
                f"Repository: @{repository}\nAudited exclusion: {exclusions[repository].strip()}"
            )
        else:
            unaccounted.append(repository)
    if missing_roots:
        raise ValueError(f"missing Bazel external repository roots: {', '.join('@' + name for name in missing_roots)}")
    if unaccounted:
        raise ValueError(f"Bazel dependency repositories have no readable notice or audited exclusion: {', '.join('@' + name for name in unaccounted)}")
    if not sections:
        raise ValueError("Bazel dependency closure has no readable third-party notices")
    closure_hash = hashlib.sha256(("\n".join(labels) + "\n").encode()).hexdigest()
    output.write_text(
        "Generated from the Bazel configured dependency closure.\n"
        f"Closure labels SHA-256: {closure_hash}\n\n"
        f"Dependency repositories: {len(repositories)}\n"
        f"Repositories with notices: {notice_repositories}\n"
        f"Repositories with audited exclusions: {excluded_repositories}\n"
        f"Notice files: {notice_files}\n\n"
        + "\n\n================================================================================\n\n".join(sections)
        + "\n",
        encoding="utf-8",
    )


def capture(
    repo_root: Path,
    source_provenance: Path,
    source_workspace: Path,
    bazel_executable: Path,
    platform_name: str,
    deployment_target: str,
    bazel_flags_json: str,
    output: Path,
) -> None:
    try:
        os_name, arch = platform_name.split("/", 1)
    except ValueError as error:
        raise ValueError("platform must use os/arch") from error
    platform_value = validate_platform(
        {
            "os": os_name,
            "arch": arch,
            "deploymentTarget": None if deployment_target == "-" else deployment_target,
        }
    )
    flags = json.loads(bazel_flags_json)
    expected_flags = list(PLATFORM_BAZEL_FLAGS[os_name])
    if flags != expected_flags:
        raise ValueError(f"Bazel flags differ from the frozen {platform_name} flags")
    upstream, overlay = load_source_provenance(source_provenance)
    go_executable = shutil.which("go")
    if not go_executable:
        raise ValueError("Go is required to capture build provenance")
    build_files = []
    for relative in BUILD_INPUTS:
        entry = repo_root / relative
        if not entry.is_file():
            raise ValueError(f"missing build input: {relative}")
        build_files.append({"path": relative, "sha256": digest(entry)})
    snapshot = {
        "snapshotVersion": 1,
        "platform": platform_value,
        "upstream": upstream,
        "inputs": {
            "overlay": overlay,
            "go": go_inputs(repo_root, go_executable),
            "build": input_group(build_files),
        },
        "toolchains": {
            "bazel": toolchain(str(bazel_executable), ["--version"], source_workspace),
            "go": toolchain(go_executable, ["version"]),
            "python": toolchain(sys.executable, ["--version"]),
        },
        "bazel": {"target": BAZEL_TARGET, "flags": flags},
    }
    validate_snapshot(snapshot)
    output.write_text(json.dumps(snapshot, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def validate_toolchain(value: object, name: str) -> dict[str, object]:
    tool = exact_object(value, {"path", "version", "sha256"}, f"{name} toolchain")
    if not isinstance(tool["path"], str) or not Path(tool["path"]).is_absolute():
        raise ValueError(f"{name} toolchain path must be absolute")
    if not isinstance(tool["version"], str) or not tool["version"]:
        raise ValueError(f"{name} toolchain version must be non-empty")
    require_sha256(tool["sha256"], f"{name} toolchain")
    return tool


def validate_snapshot(value: object) -> dict[str, object]:
    snapshot = exact_object(
        value,
        {"snapshotVersion", "platform", "upstream", "inputs", "toolchains", "bazel"},
        "input snapshot",
    )
    if type(snapshot["snapshotVersion"]) is not int or snapshot["snapshotVersion"] != 1:
        raise ValueError("unsupported input snapshot schema")
    platform_value = validate_platform(snapshot["platform"])
    upstream = exact_object(snapshot["upstream"], {"repository", "tag", "commit"}, "upstream")
    if not all(isinstance(upstream[key], str) and upstream[key] for key in upstream):
        raise ValueError("upstream provenance values must be non-empty strings")
    if upstream != EXPECTED_UPSTREAM:
        raise ValueError("upstream provenance differs from the pinned LiteRT-LM revision")
    inputs = exact_object(snapshot["inputs"], {"overlay", "go", "build"}, "inputs")
    overlay_group = validate_input_group(inputs["overlay"], "overlay")
    overlay_paths = {entry["path"] for entry in overlay_group["files"]}
    required_overlay = {
        "python/g0litellama_embedding/BUILD",
        "python/g0litellama_embedding/main.cc",
    }
    if not required_overlay.issubset(overlay_paths):
        raise ValueError("overlay provenance omits required consumer inputs")
    go_group = validate_input_group(inputs["go"], "Go")
    go_paths = {entry["path"] for entry in go_group["files"]}
    required_go = {
        "cmd/g0litellama-litert-embedding/main.go",
        "internal/litertembedding/bridge.go",
        "go.mod",
        "go.sum",
    }
    if not required_go.issubset(go_paths):
        raise ValueError("Go provenance omits required wrapper or module inputs")
    build_group = validate_input_group(inputs["build"], "build")
    if {entry["path"] for entry in build_group["files"]} != set(BUILD_INPUTS):
        raise ValueError("build provenance filenames differ from the build contract")
    toolchains = exact_object(snapshot["toolchains"], {"bazel", "go", "python"}, "toolchains")
    for name in sorted(toolchains):
        validate_toolchain(toolchains[name], name)
    bazel = exact_object(snapshot["bazel"], {"target", "flags"}, "Bazel build")
    if bazel["target"] != BAZEL_TARGET:
        raise ValueError("unexpected Bazel target")
    expected_flags = list(PLATFORM_BAZEL_FLAGS[platform_value["os"]])
    if bazel["flags"] != expected_flags:
        raise ValueError("Bazel flags differ from the frozen platform flags")
    return snapshot


def expected_output_names(platform_value: dict[str, object]) -> tuple[str, ...]:
    suffix = ".exe" if platform_value["os"] == "windows" else ""
    return (
        "LICENSES/LiteRT-LM.txt",
        "THIRD_PARTY_NOTICES.txt",
        f"bin/g0litellama-litert-embedding{suffix}",
        f"bin/litert-embedding-engine{suffix}",
        *platform_library_names(platform_value),
    )


def output_entries(root: Path, platform_value: dict[str, object]) -> list[dict[str, str]]:
    entries = []
    for relative in expected_output_names(platform_value):
        entry = root / relative
        if not entry.is_file() or entry.stat().st_size == 0:
            raise ValueError(f"missing non-empty provenance output: {relative}")
        expected_mode = "0755" if relative.startswith("bin/") else "0644"
        actual_mode = f"{stat.S_IMODE(entry.stat().st_mode):04o}"
        if platform_value["os"] != "windows" and actual_mode != expected_mode:
            raise ValueError(f"invalid mode for {relative}: {actual_mode}; want {expected_mode}")
        entries.append({"path": relative, "sha256": digest(entry), "mode": expected_mode})
    return entries


def closure_digest(closure: Path) -> str:
    labels = sorted(set(closure.read_text(encoding="utf-8").splitlines()))
    if not labels:
        raise ValueError("Bazel closure has no labels")
    return hashlib.sha256(("\n".join(labels) + "\n").encode()).hexdigest()


def finalize(snapshot_path: Path, closure: Path, root: Path) -> None:
    snapshot = validate_snapshot(json.loads(snapshot_path.read_text(encoding="utf-8")))
    provenance = {
        "schemaVersion": 2,
        "platform": snapshot["platform"],
        "upstream": snapshot["upstream"],
        "inputs": snapshot["inputs"],
        "toolchains": snapshot["toolchains"],
        "bazel": {
            "target": snapshot["bazel"]["target"],
            "flags": snapshot["bazel"]["flags"],
            "closureLabelsSha256": closure_digest(closure),
        },
        "outputs": output_entries(root, snapshot["platform"]),
    }
    validate_provenance(provenance, root)
    output = root / "PROVENANCE.json"
    output.write_text(json.dumps(provenance, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    output.chmod(0o644)


def validate_provenance(value: object, root: Path) -> dict[str, object]:
    if isinstance(value, dict) and "schemaVersion" in value:
        schema_version = value["schemaVersion"]
        if type(schema_version) is not int or schema_version != 2:
            raise ValueError("unsupported provenance schema")
    provenance = exact_object(
        value,
        {"schemaVersion", "platform", "upstream", "inputs", "toolchains", "bazel", "outputs"},
        "provenance",
    )
    snapshot = {
        "snapshotVersion": 1,
        "platform": provenance["platform"],
        "upstream": provenance["upstream"],
        "inputs": provenance["inputs"],
        "toolchains": provenance["toolchains"],
        "bazel": {
            "target": exact_object(
                provenance["bazel"], {"target", "flags", "closureLabelsSha256"}, "Bazel provenance"
            )["target"],
            "flags": provenance["bazel"]["flags"],
        },
    }
    validate_snapshot(snapshot)
    require_sha256(provenance["bazel"]["closureLabelsSha256"], "Bazel closure labels")
    outputs = provenance["outputs"]
    if not isinstance(outputs, list):
        raise ValueError("provenance outputs must be a list")
    expected = expected_output_names(provenance["platform"])
    if len(outputs) != len(expected):
        raise ValueError("provenance output filenames differ from the platform contract")
    for item, relative in zip(outputs, expected):
        output = exact_object(item, {"path", "sha256", "mode"}, "provenance output")
        if output["path"] != relative:
            raise ValueError("provenance output filenames differ from the platform contract")
        expected_mode = "0755" if relative.startswith("bin/") else "0644"
        if output["mode"] != expected_mode:
            raise ValueError(f"invalid provenance mode for {relative}")
        require_sha256(output["sha256"], f"output digest for {relative}")
        entry = root / relative
        if not entry.is_file() or digest(entry) != output["sha256"]:
            raise ValueError(f"output digest mismatch for {relative}")
        actual_mode = f"{stat.S_IMODE(entry.stat().st_mode):04o}"
        if provenance["platform"]["os"] != "windows" and actual_mode != expected_mode:
            raise ValueError(f"invalid mode for {relative}: {actual_mode}; want {expected_mode}")
    return provenance


def read_provenance(root: Path) -> dict[str, object]:
    for relative in REQUIRED_COMMON:
        entry = root / relative
        if not entry.is_file() or entry.stat().st_size == 0:
            raise ValueError(f"missing non-empty {relative}")
    path = root / "PROVENANCE.json"
    provenance = validate_provenance(json.loads(path.read_text(encoding="utf-8")), root)
    if provenance["platform"]["os"] != "windows" and stat.S_IMODE(path.stat().st_mode) != 0o644:
        raise ValueError("invalid mode for PROVENANCE.json; want 0644")
    return provenance


def prepare(root: Path) -> None:
    provenance = read_provenance(root)
    files = require_payload(root, provenance["platform"])
    lines = [f"{digest(entry)}  {entry.relative_to(root).as_posix()}" for entry in files]
    manifest = root / "SHA256SUMS"
    manifest.write_text("\n".join(lines) + "\n", encoding="utf-8")
    manifest.chmod(0o644)
    verify(root)


def verify(root: Path) -> None:
    provenance = read_provenance(root)
    files = require_payload(root, provenance["platform"])
    manifest = root / "SHA256SUMS"
    if not manifest.is_file():
        raise ValueError("missing SHA256SUMS")
    if provenance["platform"]["os"] != "windows" and stat.S_IMODE(manifest.stat().st_mode) != 0o644:
        raise ValueError("invalid mode for SHA256SUMS; want 0644")
    checksums: dict[str, str] = {}
    for number, line in enumerate(manifest.read_text(encoding="utf-8").splitlines(), 1):
        fields = line.split()
        if len(fields) != 2 or not SHA256.fullmatch(fields[0]):
            raise ValueError(f"invalid SHA256SUMS line {number}")
        if fields[1] in checksums:
            raise ValueError(f"duplicate SHA256SUMS entry {fields[1]}")
        checksums[fields[1]] = fields[0]
    names = [entry.relative_to(root).as_posix() for entry in files]
    if set(checksums) != set(names):
        raise ValueError("SHA256SUMS does not cover the complete artifact payload")
    manifest_names = sorted(checksums)
    if len(files) != len(manifest_names):
        raise ValueError("artifact payload and checksum filename counts differ")
    for entry, name in zip(files, manifest_names):
        if digest(entry) != checksums[name]:
            raise ValueError(f"checksum mismatch for {name}")


def package(root: Path, output: Path) -> None:
    verify(root)
    if output.exists() or Path(str(output) + ".sha256").exists():
        raise ValueError(f"output already exists: {output}")
    output.parent.mkdir(parents=True, exist_ok=True)
    descriptor, temporary_name = tempfile.mkstemp(prefix=f".{output.name}.", dir=output.parent)
    os.close(descriptor)
    temporary = Path(temporary_name)
    try:
        if output.name.endswith(".zip"):
            with zipfile.ZipFile(temporary, "w", compression=zipfile.ZIP_DEFLATED) as archive:
                for entry in sorted(root.rglob("*")):
                    if entry.is_file():
                        archive.write(entry, entry.relative_to(root).as_posix())
        elif output.name.endswith(".tar.gz"):
            with tarfile.open(temporary, "w:gz") as archive:
                for entry in sorted(root.rglob("*")):
                    archive.add(entry, arcname=entry.relative_to(root).as_posix(), recursive=False)
        else:
            raise ValueError("package output must end in .zip or .tar.gz")
        archive_digest = digest(temporary)
        checksum = Path(str(output) + ".sha256")
        checksum_temporary = Path(str(temporary) + ".sha256")
        checksum_temporary.write_text(f"{archive_digest}  {output.name}\n", encoding="utf-8")
        os.replace(checksum_temporary, checksum)
        os.replace(temporary, output)
    finally:
        temporary.unlink(missing_ok=True)
        Path(str(temporary) + ".sha256").unlink(missing_ok=True)


def main() -> None:
    if len(sys.argv) not in (3, 4, 5, 6, 10):
        raise SystemExit(
            "usage: litert-embedding-artifact.py prepare|verify ROOT | package ROOT OUTPUT | "
            "notices CQUERY EXTERNAL_ROOT POLICY OUTPUT | capture REPO SOURCE_PROVENANCE "
            "SOURCE_WORKSPACE BAZEL PLATFORM DEPLOYMENT_TARGET BAZEL_FLAGS_JSON OUTPUT | "
            "finalize SNAPSHOT CQUERY ROOT"
        )
    action = sys.argv[1]
    root = Path(sys.argv[2]).resolve()
    try:
        if action == "prepare" and len(sys.argv) == 3:
            prepare(root)
        elif action == "verify" and len(sys.argv) == 3:
            verify(root)
        elif action == "package" and len(sys.argv) == 4:
            package(root, Path(sys.argv[3]).resolve())
        elif action == "notices" and len(sys.argv) == 6:
            generate_notices(root, Path(sys.argv[3]).resolve(), Path(sys.argv[4]).resolve(), Path(sys.argv[5]).resolve())
        elif action == "capture" and len(sys.argv) == 10:
            capture(
                root,
                Path(sys.argv[3]).resolve(),
                Path(sys.argv[4]).resolve(),
                Path(sys.argv[5]).resolve(),
                sys.argv[6],
                sys.argv[7],
                sys.argv[8],
                Path(sys.argv[9]).resolve(),
            )
        elif action == "finalize" and len(sys.argv) == 5:
            finalize(root, Path(sys.argv[3]).resolve(), Path(sys.argv[4]).resolve())
        else:
            raise ValueError("invalid artifact command")
    except (json.JSONDecodeError, OSError, ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(f"ERROR: {error}") from error


if __name__ == "__main__":
    main()
