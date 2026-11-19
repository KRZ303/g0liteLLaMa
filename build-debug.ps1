$ErrorActionPreference = "Stop"

$Folder = Join-Path $PSScriptRoot "dist\debug"
$BinaryName = if ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Windows)) { "g0litellama.exe" } else { "g0litellama" }
$Binary = Join-Path $Folder $BinaryName

New-Item -ItemType Directory -Force -Path $Folder | Out-Null
Push-Location $PSScriptRoot
try {
  bun install --frozen-lockfile
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  bun run web:build
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  go build -tags webassets -o $Binary ./cmd/g0litellama
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
  Pop-Location
}

Write-Host "Binary folder: $Folder"
Write-Host "Run: $PSScriptRoot\debug-g0litellama.ps1"
exit $LASTEXITCODE
