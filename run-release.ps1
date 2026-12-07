$ErrorActionPreference = "Stop"
& (Join-Path $PSScriptRoot "scripts/run-core.ps1") release @args
exit $LASTEXITCODE
