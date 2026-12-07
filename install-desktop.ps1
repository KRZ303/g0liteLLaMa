$ErrorActionPreference = "Stop"

& (Join-Path $PSScriptRoot "build-release-desktop.ps1")
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$Stage = Join-Path $PSScriptRoot "dist\desktop-x86_64-pc-windows-msvc\g0liteLLaMa"
if (-not (Test-Path $Stage)) { throw "Desktop bundle is missing: $Stage" }

$Destination = Join-Path $env:LOCALAPPDATA "g0liteLLaMa"
if (Test-Path $Destination) { Remove-Item -Recurse -Force $Destination }
New-Item -ItemType Directory -Force -Path $Destination | Out-Null
Copy-Item -Recurse -Force (Join-Path $Stage "*") $Destination
Write-Host "Installed: $Destination"
