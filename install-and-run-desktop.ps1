$ErrorActionPreference = "Stop"

& (Join-Path $PSScriptRoot "install-desktop.ps1")
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$Candidates = @(
  (Join-Path $env:LOCALAPPDATA "g0liteLLaMa\g0litellama-desktop.exe")
  (Join-Path $env:ProgramFiles "g0liteLLaMa\g0litellama-desktop.exe")
)
$Application = $Candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
if ($null -eq $Application) { throw "Installed desktop application was not found" }

Start-Process -FilePath $Application
