$ErrorActionPreference = "Stop"

if ($env:OS -ne "Windows_NT") { throw "Use run-desktop.ps1 on Windows or run-desktop.sh on macOS." }

# Run the debug desktop shell against the Vite dev server.
$Root = $PSScriptRoot
$Binary = Join-Path $Root "dist\debug\g0litellama-desktop.exe"
if (-not (Test-Path -LiteralPath $Binary -PathType Leaf)) {
  & (Join-Path $Root "build-debug-desktop.ps1")
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}
$Vite = $null
$PreviousWork = $env:GOWORK
$PreviousDev = $env:G0LITELLAMA_DESKTOP_DEV
$PreviousOrigin = $env:VITE_G0LITELLAMA_ORIGIN

try {
  Push-Location $Root
  try {
    if (-not (Test-Path -LiteralPath 'node_modules/vite/bin/vite.js' -PathType Leaf)) {
      bun install --frozen-lockfile
      if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }
    $env:VITE_G0LITELLAMA_ORIGIN = "http://127.0.0.1:9379"
    $Vite = Start-Process -FilePath "bun" -ArgumentList "run", "web:dev" -NoNewWindow -PassThru
    $Ready = $false
    $Deadline = (Get-Date).AddSeconds(30)
    do {
      Start-Sleep -Milliseconds 200
      if ($Vite.HasExited) { throw "Vite exited before serving http://127.0.0.1:5173" }
      try {
        $null = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:5173/" -TimeoutSec 1
        $Ready = $true
      } catch {
      }
    } until ($Ready -or (Get-Date) -ge $Deadline)
    if (-not $Ready) { throw "Vite did not serve http://127.0.0.1:5173 within 30 seconds" }

    $env:GOWORK = "off"
    $env:G0LITELLAMA_DESKTOP_DEV = "1"
    & $Binary
    exit $LASTEXITCODE
  } finally {
    Pop-Location
  }
} finally {
  if ($null -ne $Vite -and -not $Vite.HasExited) {
    & taskkill /T /F /PID $Vite.Id | Out-Null
  }
  if ($null -eq $PreviousWork) { Remove-Item Env:GOWORK -ErrorAction SilentlyContinue } else { $env:GOWORK = $PreviousWork }
  if ($null -eq $PreviousDev) { Remove-Item Env:G0LITELLAMA_DESKTOP_DEV -ErrorAction SilentlyContinue } else { $env:G0LITELLAMA_DESKTOP_DEV = $PreviousDev }
  if ($null -eq $PreviousOrigin) { Remove-Item Env:VITE_G0LITELLAMA_ORIGIN -ErrorAction SilentlyContinue } else { $env:VITE_G0LITELLAMA_ORIGIN = $PreviousOrigin }
}
