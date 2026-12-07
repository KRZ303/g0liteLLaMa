# g0liteLLaMa release artifacts

`scripts/build-release.*` writes the standalone core with the embedded web UI.
Generated platform directories and desktop bundles are ignored by Git.

Expected artifact names:

```text
g0litellama-darwin-arm64/{g0litellama,README.md}
g0litellama-darwin-amd64/{g0litellama,README.md}
g0litellama-linux-amd64/{g0litellama,README.md}
g0litellama-linux-arm64/{g0litellama,README.md}
g0litellama-windows-amd64/{g0litellama.exe,README.md}
g0litellama-windows-arm64/{g0litellama.exe,README.md}
desktop-<target>/
```

Core outputs are raw directories. The desktop builders stage unsigned bundles
for macOS and Windows. On Linux, open the core's web UI in a browser.

[Run a built core](../docs/release-quickstart.md)
