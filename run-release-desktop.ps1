$ErrorActionPreference = "Stop"

if ($env:OS -ne "Windows_NT") { throw "Use run-release-desktop.ps1 on Windows or run-release-desktop.sh on macOS." }

$Application = Join-Path $PSScriptRoot "dist\desktop-x86_64-pc-windows-msvc\g0liteLLaMa\g0litellama-desktop.exe"
if (-not (Test-Path -LiteralPath $Application -PathType Leaf)) {
  & (Join-Path $PSScriptRoot "build-release-desktop.ps1")
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

$PreviousDev = $env:G0LITELLAMA_DESKTOP_DEV
try {
  $env:G0LITELLAMA_DESKTOP_DEV = "0"
  Start-Process -FilePath $Application
} finally {
  $env:G0LITELLAMA_DESKTOP_DEV = $PreviousDev
}
