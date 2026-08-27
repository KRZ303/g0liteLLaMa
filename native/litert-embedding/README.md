# LiteRT-LM 0.15 embedding engine

This target keeps one upstream `EmbeddingEngine` alive and accepts JSONL on
standard input. The Go sidecar exposes `/v1/models` and `/v1/embeddings`.

The worker requires a bundle containing both `TF_LITE_EMBEDDER` and
`TF_LITE_TEXT_ENCODER` graphs. The official production EmbeddingGemma bundle
does not contain that pair. No production bridge artifact or compatible model
is published, so the runtime catalog reports both gates as unavailable.

The JSONL protocol accepts at most 1 MiB per request line, 128 inputs, 32 KiB
per input, and 512 KiB across inputs. Output accepts at most 128 vectors, 8192
dimensions per vector, and 16 MiB per response line. The Go bridge applies the
same limits before native work and before HTTP serialization.

Run `bash scripts/build-litert-embedding-fixture.sh` and
`bash scripts/verify-litert-embedding-fixture.sh` only with the pinned upstream
source, Bazel, and a compatible local fixture bundle.

The build pins LiteRT-LM tag `v0.15.0` at commit
`2117fc4314670e00047bc8469783f02a68c33f0c`. It uses the overlay target
`//python/g0litellama_embedding:litert-embedding-engine`. Upstream restricts
`//runtime/core:embedding_engine_impl` to named consumers, including
`//python/...`, but excluding `//native/...`.

Run the source contract check before a native build:

```bash
python3 scripts/check-litert-v015-source-contract.py "$LITERT_LM_V015_SOURCE"
```

The build accounts for every external repository in the resolved Bazel target
closure. It includes each readable notice or one tracked audited exclusion.
Unknown and skipped roots fail the build. The artifact includes exact repository
counts, the upstream license, source and overlay provenance, generated notices,
and `SHA256SUMS` for every payload file.

The build compares complete input snapshots before and after compilation. Each
snapshot binds the upstream commit, overlay, Go sources, module files, build
scripts, closure policy, tool executables, tool versions, platform, deployment
target, and Bazel flags. `PROVENANCE.json` schema version 2 adds the configured
closure digest and every output digest. Verification rejects unknown fields,
wrong filenames, unsupported platforms, checksum drift, and executable mode
drift.

Darwin builds pin macOS 12.0, the minimum supported by the repository's Go 1.26
toolchain. The build verifies both produced Mach-O load commands before packaging.

Package a validated build without changing it:

```bash
python3 scripts/litert-embedding-artifact.py package "$LITERT_EMBEDDING_FIXTURE_OUT" embedding.zip
```

## Ready but unpublished fixture archives

WU-09 produced validated native fixture archives with Bazel 7.6.1.
They remain unpublished. No upload occurred.

- `darwin/arm64`: `g0litellama-litert-embedding-darwin-arm64.tar.gz`,
  36,004,137 bytes, SHA-256
  `719513b95cab1938d712fb75f2c4a2336e3495ca1ae33cdc4196761219a3c259`.
- `linux/arm64`: `g0litellama-litert-embedding-linux-arm64.tar.gz`,
  12,258,650 bytes, SHA-256
  `15ef6a19f0a11f7fdc95ebd6e181550f613563916398218bc5906fa66ba62bb2`.
- `windows/amd64`: `g0litellama-litert-embedding-windows-amd64.zip`,
  33,125,404 bytes, SHA-256
  `01bc11ce1c27696a6119954a5a3e251aa40256698be319635c2d56212891aabf`.

Each archive contains the LiteRT-LM license, generated notices,
`SHA256SUMS`, `PROVENANCE.json`, the wrapper, the engine, and exact
platform accelerator libraries. `artifacts.json` records the archive,
provenance, notices, and closure hashes.

Native macOS physical GPU inference returned one finite 768-dimensional
vector. The final metadata refresh did not rebuild or change payload binaries
or libraries.

Native Linux CPU HTTP inference returned two finite 768-dimensional vectors.
Its final configured closure contained 14,508 labels. The metadata refresh did
not change the payload.

Native Windows build, verification, and CPU HTTP inference passed. Both
executables and all five accelerator DLLs are PE `0x8664`. The ARM64 Windows
host validated the x64 artifact. The bridge prepended its artifact library
directory when the caller `PATH` omitted it.

Publication destination and authority remain open. Every release `url` and
`sha256` field remains empty. The WU-02 fixture was retired from its original
cache path and remains non-publishable. Use the corrected WU-09 archives listed
above for any authorized publication.

Managed installs apply the schema-v2 exact-hash contract in
`internal/runtimeinstaller/litert-v015-gpu-decode-compat.json`. Its ordered
transaction retains the normal-engine GPU decode setter and adds explicit disk
cache directory plumbing to the CLI schema, model config, and server lifecycle.
The C setter still changes only `GpuArtisanConfig`. The native engine and
`common.py` remain unchanged. Source or result hash drift blocks install and
rolls back every file changed by the transaction.
