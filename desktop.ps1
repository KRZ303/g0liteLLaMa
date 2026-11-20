$ErrorActionPreference = "Stop"

if ($env:OS -ne "Windows_NT") { throw "Use desktop.ps1 on Windows or desktop.sh on macOS." }

# Run the Go desktop shell from source against the Vite dev server. Vite stops
# when the shell exits.
$Root = $PSScriptRoot
$Scratch = Join-Path ([System.IO.Path]::GetTempPath()) ("g0litellama-desktop-dev-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Force -Path $Scratch | Out-Null
$Binary = Join-Path $Scratch "g0litellama-desktop.exe"
$Vite = $null
$PreviousWork = $env:GOWORK
$PreviousDev = $env:G0LITELLAMA_DESKTOP_DEV
$PreviousOrigin = $env:VITE_G0LITELLAMA_ORIGIN

try {
  Push-Location (Join-Path $Root "desktop\wails")
  try {
    $env:GOWORK = "off"
    go build -trimpath -o $Binary .
    if ($LASTEXITCODE -ne 0) { throw "desktop shell build failed" }
  } finally {
    Pop-Location
  }

  Push-Location $Root
  try {
    $env:VITE_G0LITELLAMA_ORIGIN = "http://127.0.0.1:9379"
    $UiDev = if ($env:G0LITELLAMA_UI -ceq "next") { "ui:dev" } else { "web:dev" }
    $Vite = Start-Process -FilePath "bun" -ArgumentList "run", $UiDev -NoNewWindow -PassThru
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
  Remove-Item -Recurse -Force $Scratch -ErrorAction SilentlyContinue
}
