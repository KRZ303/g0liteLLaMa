param(
  [Parameter(ValueFromRemainingArguments = $true)]
  [string[]]$ExtraArgs = @()
)

$ErrorActionPreference = "Stop"
$BinaryName = if ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Windows)) { "g0litellama.exe" } else { "g0litellama" }
$Binary = Join-Path $PSScriptRoot "dist\debug\$BinaryName"
if (-not (Test-Path $Binary)) {
  throw "Debug binary not found. Run $PSScriptRoot\build-debug.ps1 first."
}

$PreviousHeadless = $env:G0LITELLAMA_HEADLESS
try {
  $env:G0LITELLAMA_HEADLESS = "1"
  & (Join-Path $PSScriptRoot "launch-g0litellama.ps1") -g0liteLLaMaBin $Binary @ExtraArgs
  exit $LASTEXITCODE
} finally {
  $env:G0LITELLAMA_HEADLESS = $PreviousHeadless
}
