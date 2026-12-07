$ErrorActionPreference = "Stop"
& (Join-Path $PSScriptRoot "scripts/run-core.ps1") debug @args
exit $LASTEXITCODE
