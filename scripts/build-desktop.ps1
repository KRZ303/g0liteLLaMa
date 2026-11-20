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
$Bundle = Join-Path $Stage "g0liteLLaMa"
New-Item -ItemType Directory -Force -Path $Bundle | Out-Null

Push-Location $Root
try {
  bun install --frozen-lockfile
  if ($LASTEXITCODE -ne 0) { throw "bun install failed" }
  bun run desktop:check
  if ($LASTEXITCODE -ne 0) { throw "desktop checks failed" }
  $UiBuild = if ($env:G0LITELLAMA_UI -ceq "next") { "ui:build" } else { "web:build" }
  bun run $UiBuild
  if ($LASTEXITCODE -ne 0) { throw "$UiBuild failed" }

  $PreviousWork = $env:GOWORK
  $env:GOWORK = "off"
  try {
    go build -tags webassets -trimpath -o (Join-Path $Bundle "g0litellama.exe") ./cmd/g0litellama
    if ($LASTEXITCODE -ne 0) { throw "core build failed" }
    Push-Location (Join-Path $Root "desktop\wails")
    try {
      go build -tags production,webassets -ldflags "-H windowsgui" -trimpath -o (Join-Path $Bundle "g0litellama-desktop.exe") .
      if ($LASTEXITCODE -ne 0) { throw "desktop shell build failed" }
    } finally {
      Pop-Location
    }
  } finally {
    if ($null -eq $PreviousWork) { Remove-Item Env:GOWORK -ErrorAction SilentlyContinue } else { $env:GOWORK = $PreviousWork }
  }

  $Icon = Join-Path $Root "desktop\wails\assets\icon.png"
  if (-not (Test-Path $Icon)) { $Icon = Join-Path $Root "desktop\wails\assets\tray-icon.png" }
  if (Test-Path $Icon) { Copy-Item -Force $Icon (Join-Path $Bundle "icon.png") }
} finally {
  Pop-Location
}

if (-not (Test-Path (Join-Path $Bundle "g0litellama-desktop.exe"))) {
  throw "desktop shell binary is missing: $Bundle"
}
if (-not (Test-Path (Join-Path $Bundle "g0litellama.exe"))) {
  throw "desktop core binary is missing: $Bundle"
}
Write-Host "Desktop artifacts ($Target):"
Get-ChildItem -Recurse -File $Stage | ForEach-Object { Write-Host $_.FullName }
