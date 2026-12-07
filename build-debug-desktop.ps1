$ErrorActionPreference = "Stop"

if ($env:OS -ne "Windows_NT") { throw "Use build-debug-desktop.ps1 on Windows or build-debug-desktop.sh on macOS." }

$Folder = Join-Path $PSScriptRoot "dist\debug"
$Binary = Join-Path $Folder "g0litellama-desktop.exe"
New-Item -ItemType Directory -Force -Path $Folder | Out-Null
$PreviousWork = $env:GOWORK
Push-Location (Join-Path $PSScriptRoot "desktop\wails")
try {
  $env:GOWORK = "off"
  go build -trimpath -o $Binary .
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
  if ($null -eq $PreviousWork) { Remove-Item Env:GOWORK -ErrorAction SilentlyContinue } else { $env:GOWORK = $PreviousWork }
  Pop-Location
}
Write-Host "Built: $Binary"
exit 0
