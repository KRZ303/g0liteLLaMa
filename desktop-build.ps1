$ErrorActionPreference = "Stop"

& (Join-Path $PSScriptRoot "scripts\build-desktop.ps1") `
  -OutDir (Join-Path $PSScriptRoot "dist")
exit $LASTEXITCODE
