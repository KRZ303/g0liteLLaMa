$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$RepoRoot = $PSScriptRoot

& git -C $RepoRoot rev-parse --is-inside-work-tree | Out-Null
if ($LASTEXITCODE -ne 0) {
  throw "clean.ps1 must be run from inside the g0liteLLaMa Git checkout."
}

Write-Host "Cleaning ignored and untracked files from $RepoRoot"
Write-Host "Preserving models/"
Write-Host "Running: git clean -xdf -e models/"

& git -C $RepoRoot clean -xdf -e "models/"

# The Go desktop shell writes its binaries here.
$ShellBin = Join-Path $RepoRoot "desktop\wails\bin"
if (Test-Path $ShellBin) { Remove-Item -Recurse -Force $ShellBin }
Write-Host "Removed the Go desktop shell build output: desktop\wails\bin"
