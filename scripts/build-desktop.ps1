param(
  [string]$OutDir = "",
  [string]$Target = "x86_64-pc-windows-msvc"
)

$ErrorActionPreference = "Stop"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$Root = Resolve-Path (Join-Path $ScriptDir "..")
if ($OutDir -eq "") { $OutDir = Join-Path $Root "dist" }
if ($env:OS -ne "Windows_NT" -or $Target -ne "x86_64-pc-windows-msvc") {
  throw "Windows desktop bundles require native Windows and target x86_64-pc-windows-msvc"
}

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$OutDir = (Resolve-Path $OutDir).Path
$Stage = Join-Path $OutDir "desktop-$Target"
if (Test-Path $Stage) { Remove-Item -Recurse -Force $Stage }
New-Item -ItemType Directory -Force -Path $Stage | Out-Null

Push-Location $Root
try {
  bun install --frozen-lockfile
  if ($LASTEXITCODE -ne 0) { throw "bun install failed" }
  bun run desktop:check
  if ($LASTEXITCODE -ne 0) { throw "desktop checks failed" }
  $PreviousTarget = [Environment]::GetEnvironmentVariable("TAURI_ENV_TARGET_TRIPLE")
  $env:TAURI_ENV_TARGET_TRIPLE = $Target
  try {
    bun run desktop:build -- --target $Target
    if ($LASTEXITCODE -ne 0) { throw "desktop build failed" }
  } finally {
    if ($null -eq $PreviousTarget) { Remove-Item Env:TAURI_ENV_TARGET_TRIPLE -ErrorAction SilentlyContinue }
    else { $env:TAURI_ENV_TARGET_TRIPLE = $PreviousTarget }
  }
} finally {
  Pop-Location
}

$Bundle = Join-Path $Root "desktop/src-tauri/target/$Target/release/bundle"
if (-not (Test-Path $Bundle)) { throw "desktop bundle output is missing: $Bundle" }
$SourceSidecar = Join-Path $Root "desktop/src-tauri/binaries/g0litellama-$Target.exe"
$StagedSidecar = Join-Path $Root "desktop/src-tauri/target/$Target/release/g0litellama.exe"
if ((Get-FileHash $SourceSidecar).Hash -ne (Get-FileHash $StagedSidecar).Hash) { throw "bundled sidecar does not match the target build" }
$Artifacts = @(Get-ChildItem -Recurse -File $Bundle | Where-Object { $_.Extension -in ".exe", ".msi" })
if ($Artifacts.Count -eq 0) { throw "Windows installer is missing" }
$Artifacts | ForEach-Object { Copy-Item -Force $_.FullName $Stage }
Write-Host "Desktop artifacts ($Target):"
Get-ChildItem -File $Stage | ForEach-Object { Write-Host $_.FullName }
