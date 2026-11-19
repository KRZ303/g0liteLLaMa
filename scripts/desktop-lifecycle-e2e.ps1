param(
  [string]$DesktopPath = "",
  [int]$StartupTimeoutSeconds = 40,
  [int]$ExitTimeoutSeconds = 10
)

$ErrorActionPreference = "Stop"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$Root = Resolve-Path (Join-Path $ScriptDir "..")
if ($env:OS -ne "Windows_NT") { throw "Windows lifecycle proof must run on native Windows" }
if ($StartupTimeoutSeconds -lt 1 -or $ExitTimeoutSeconds -lt 1) { throw "lifecycle timeouts must be positive" }

$Scratch = Join-Path ([System.IO.Path]::GetTempPath()) ("g0litellama-desktop-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Force -Path $Scratch | Out-Null
if ($DesktopPath -eq "") {
  $DesktopPath = Join-Path $Scratch "g0litellama-desktop.exe"
  Push-Location (Join-Path $Root "desktop\wails")
  try {
    $env:GOWORK = "off"
    go build -tags production -trimpath -o $DesktopPath .
    if ($LASTEXITCODE -ne 0) { throw "desktop shell build failed" }
  } finally {
    Remove-Item Env:GOWORK -ErrorAction SilentlyContinue
    Pop-Location
  }
}
if (-not (Test-Path $DesktopPath -PathType Leaf)) { throw "desktop executable is missing: $DesktopPath" }
$DesktopPath = (Resolve-Path $DesktopPath).Path

$Log = Join-Path $Scratch "desktop.log"
$PreviousHome = [Environment]::GetEnvironmentVariable("G0LITELLAMA_HOME")
$PreviousDB = [Environment]::GetEnvironmentVariable("G0LITELLAMA_DB_PATH")
$PreviousTest = [Environment]::GetEnvironmentVariable("G0LITELLAMA_BACKGROUND_TEST")
$App = $null
try {
  $env:G0LITELLAMA_HOME = Join-Path $Scratch "home"
  $env:G0LITELLAMA_DB_PATH = Join-Path $env:G0LITELLAMA_HOME "state.db"
  $env:G0LITELLAMA_BACKGROUND_TEST = "1"
  $App = Start-Process -FilePath $DesktopPath -RedirectStandardOutput $Log -RedirectStandardError "$Log.err" -PassThru

  $Url = $null
  $Deadline = (Get-Date).AddSeconds($StartupTimeoutSeconds)
  do {
    Start-Sleep -Milliseconds 100
    if ($App.HasExited) { throw "the shell exited before the core reported a listener" }
    foreach ($File in @($Log, "$Log.err")) {
      if (-not (Test-Path $File)) { continue }
      $Match = Select-String -Path $File -Pattern 'desktop core listening at (http://\S+)' | Select-Object -Last 1
      if ($null -ne $Match) { $Url = $Match.Matches[0].Groups[1].Value }
    }
  } until ($null -ne $Url -or (Get-Date) -ge $Deadline)
  if ($null -eq $Url) { throw "the desktop core did not report a loopback listener" }
  if ($Url -ne "http://127.0.0.1:9379") { throw "the core reported an unexpected origin: $Url" }
  $Port = [int]($Url.Split(':')[-1])

  $Processes = @(Get-Process -Name "g0litellama-desktop" -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $DesktopPath })
  if ($Processes.Count -ne 1) { throw "expected one desktop shell process, found $($Processes.Count)" }

  $Children = @(Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq $App.Id -and $_.Name -eq "g0litellama.exe" })
  if ($Children.Count -ne 0) { throw "the shell spawned a child core process" }

  $Listeners = @(Get-NetTCPConnection -State Listen -LocalAddress "127.0.0.1" -LocalPort $Port -ErrorAction SilentlyContinue)
  if ($Listeners.Count -ne 1) { throw "expected one loopback listener, found $($Listeners.Count)" }
  if ($Listeners[0].OwningProcess -ne $App.Id) { throw "the listener is not owned by the shell process" }

  foreach ($File in @($Log, "$Log.err")) {
    if (-not (Test-Path $File)) { continue }
    if (Select-String -Path $File -Pattern '(^panic:|^fatal error:|goroutine \d+ \[running\]:)' -Quiet) {
      throw "the desktop shell panicked"
    }
  }

  Stop-Process -Id $App.Id -Force
  $App.WaitForExit()
  $Deadline = (Get-Date).AddSeconds($ExitTimeoutSeconds)
  do {
    Start-Sleep -Milliseconds 100
    $Remaining = @(Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue)
  } until ($Remaining.Count -eq 0 -or (Get-Date) -ge $Deadline)
  if ($Remaining.Count -ne 0) { throw "listener residue after shell exit" }

  Write-Host "Windows desktop lifecycle check passed: one process, one loopback listener, no child core, no listener residue"
} finally {
  if ($null -ne $App -and -not $App.HasExited) { Stop-Process -Id $App.Id -Force -ErrorAction SilentlyContinue }
  if ($null -eq $PreviousHome) { Remove-Item Env:G0LITELLAMA_HOME -ErrorAction SilentlyContinue } else { $env:G0LITELLAMA_HOME = $PreviousHome }
  if ($null -eq $PreviousDB) { Remove-Item Env:G0LITELLAMA_DB_PATH -ErrorAction SilentlyContinue } else { $env:G0LITELLAMA_DB_PATH = $PreviousDB }
  if ($null -eq $PreviousTest) { Remove-Item Env:G0LITELLAMA_BACKGROUND_TEST -ErrorAction SilentlyContinue } else { $env:G0LITELLAMA_BACKGROUND_TEST = $PreviousTest }
  Remove-Item -Recurse -Force $Scratch -ErrorAction SilentlyContinue
}
