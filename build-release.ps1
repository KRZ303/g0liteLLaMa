$ErrorActionPreference = "Stop"

& (Join-Path $PSScriptRoot "scripts\build-release.ps1") -OutDir (Join-Path $PSScriptRoot "dist")
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
  "Arm64" { "arm64" }
  "X64" { "amd64" }
  default { "" }
}
if ($Arch -eq "") {
  Write-Host "Release built, but no release target matches this architecture."
  exit 0
}

if ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Windows)) {
  $Binary = Join-Path $PSScriptRoot "dist\g0litellama-windows-$Arch\g0litellama.exe"
} elseif ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::OSX)) {
  $Binary = Join-Path $PSScriptRoot "dist/g0litellama-darwin-$Arch/g0litellama"
} elseif ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Linux)) {
  $Binary = Join-Path $PSScriptRoot "dist/g0litellama-linux-$Arch/g0litellama"
} else {
  Write-Host "Release built, but no release target matches this platform."
  exit 0
}

Write-Host "Binary folder: $(Split-Path -Parent $Binary)"
Write-Host "Run: $PSScriptRoot/launch-g0litellama.ps1 -Headless"
