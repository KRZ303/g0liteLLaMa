$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$RepoRoot = $PSScriptRoot
Set-Location $RepoRoot

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
  if (-not (Get-Command winget -ErrorAction SilentlyContinue)) {
    throw "Go is required. Install it from https://go.dev/dl/ and rerun this script."
  }
  $Answer = Read-Host "Go is required to build g0liteLLaMa. Install with winget? [Y/n]"
  if ((-not [string]::IsNullOrWhiteSpace($Answer)) -and $Answer -notmatch "^(y|yes)$") {
    exit 1
  }
  & winget install --id GoLang.Go --exact --accept-package-agreements --accept-source-agreements
  if ($LASTEXITCODE -ne 0) {
    throw "Go installation failed with exit code $LASTEXITCODE"
  }
	$GoBin = Join-Path $env:ProgramFiles "Go\bin"
	if (Test-Path $GoBin) {
		$env:PATH = "$GoBin$([IO.Path]::PathSeparator)$env:PATH"
	}
	if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
		throw "Go was installed but is not available in this shell. Restart the shell and rerun this script."
	}
}

& (Join-Path $RepoRoot "desktop-build.ps1")
if ($LASTEXITCODE -ne 0) {
  exit $LASTEXITCODE
}

Write-Host '.\launch-g0litellama.ps1'
exit 0
