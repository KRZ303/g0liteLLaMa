$ErrorActionPreference = "Stop"

$Folder = Join-Path $PSScriptRoot "dist\debug"
$BinaryName = if ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Windows)) { "g0litellama.exe" } else { "g0litellama" }
$Binary = Join-Path $Folder $BinaryName

$TuiBinaryName = if ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Windows)) { "g0litellama-tui.exe" } else { "g0litellama-tui" }
$TuiBinary = Join-Path $Folder $TuiBinaryName

New-Item -ItemType Directory -Force -Path $Folder | Out-Null
Push-Location $PSScriptRoot
try {
  & go build -o $Binary .\cmd\g0litellama
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
  Pop-Location
}
Push-Location (Join-Path $PSScriptRoot "tui")
try {
  & go build -o $TuiBinary .\cmd\g0litellama-tui
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
  Pop-Location
}

Write-Host "Binary folder: $Folder"
Write-Host "Run: $PSScriptRoot\debug-g0litellama.ps1"
exit $LASTEXITCODE
