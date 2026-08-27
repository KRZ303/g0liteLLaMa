# G0LiteLLaMa Release Artifacts

Generated CLI/TUI builds are written here by `scripts/build-release.*`.
Generated platform directories and desktop bundles are ignored by Git.

Expected artifact names:

```text
g0litellama-darwin-arm64/{g0litellama,g0litellama-tui,README.md}
g0litellama-darwin-amd64/{g0litellama,g0litellama-tui,README.md}
g0litellama-linux-amd64/{g0litellama,g0litellama-tui,README.md}
g0litellama-linux-arm64/{g0litellama,g0litellama-tui,README.md}
g0litellama-windows-amd64/{g0litellama.exe,g0litellama-tui.exe,README.md}
g0litellama-windows-arm64/{g0litellama.exe,g0litellama-tui.exe,README.md}
desktop-<target>/
```

CLI/TUI outputs are raw directories. Desktop outputs are native,
platform-specific bundles or installers. The builders do not create release
checksum manifests or signatures. Local staging does not prove remote
publication.
