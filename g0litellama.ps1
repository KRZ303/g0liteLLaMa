param(
  [Parameter(ValueFromRemainingArguments = $true)]
  [string[]]$ExtraArgs = @()
)

$ErrorActionPreference = "Stop"
& (Join-Path $PSScriptRoot "build-debug.ps1")
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

& (Join-Path $PSScriptRoot "debug-g0litellama.ps1") @ExtraArgs
exit $LASTEXITCODE
