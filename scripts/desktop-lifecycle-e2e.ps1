param(
  [string]$Target = "x86_64-pc-windows-msvc",
  [Alias("AppPath")]
  [string]$DesktopPath = "",
  [string]$CliPath = "",
  [int]$StartupTimeoutSeconds = 15,
  [int]$ExitTimeoutSeconds = 8
)

$ErrorActionPreference = "Stop"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$Root = Resolve-Path (Join-Path $ScriptDir "..")
if ($env:OS -ne "Windows_NT") { throw "Windows lifecycle proof must run on native Windows" }
$SourceBinaryMode = $DesktopPath -eq ""
if ($SourceBinaryMode) { $DesktopPath = Join-Path $Root "desktop/src-tauri/target/$Target/release/g0litellama-desktop.exe" }
if (-not (Test-Path $DesktopPath -PathType Leaf)) { throw "desktop executable is missing: $DesktopPath" }
$DesktopPath = (Resolve-Path $DesktopPath).Path
if ($CliPath -eq "") { $CliPath = Join-Path (Split-Path -Parent $DesktopPath) "g0litellama.exe" }
if (-not (Test-Path $CliPath -PathType Leaf)) { throw "desktop CLI is missing: $CliPath" }
$CliPath = (Resolve-Path $CliPath).Path
if ($StartupTimeoutSeconds -lt 1 -or $ExitTimeoutSeconds -lt 1) { throw "lifecycle timeouts must be positive" }

$Scratch = Join-Path ([System.IO.Path]::GetTempPath()) ("g0litellama-native-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Force -Path $Scratch | Out-Null
$PreviousHome = [Environment]::GetEnvironmentVariable("G0LITELLAMA_HOME")
$env:G0LITELLAMA_HOME = Join-Path $Scratch "home"
$App = $null
$Sidecar = $null
$Second = $null
try {
  $App = Start-Process -FilePath $DesktopPath -PassThru
  $Deadline = (Get-Date).AddSeconds($StartupTimeoutSeconds)
  do {
    Start-Sleep -Milliseconds 100
    $Sidecar = Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq $App.Id -and $_.Name -eq "g0litellama.exe" } | Select-Object -First 1
  } until ($null -ne $Sidecar -or (Get-Date) -ge $Deadline -or $App.HasExited)
  if ($null -eq $Sidecar) { throw "packaged sidecar did not start" }

  $CliLaunch = Start-Process -FilePath $CliPath -ArgumentList "--desktop" -PassThru
  if (-not $CliLaunch.WaitForExit($ExitTimeoutSeconds * 1000)) {
    Stop-Process -Id $CliLaunch.Id -Force -ErrorAction SilentlyContinue
    throw "desktop CLI entrypoint did not exit within $ExitTimeoutSeconds seconds"
  }
  if ($CliLaunch.ExitCode -ne 0) { throw "installed CLI desktop entrypoint failed" }
  $Children = @(Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq $App.Id -and $_.Name -eq "g0litellama.exe" })
  if ($Children.Count -ne 1) { throw "installed CLI desktop entrypoint changed the one-service invariant" }

  $Second = Start-Process -FilePath $DesktopPath -PassThru
  if (-not $Second.WaitForExit($ExitTimeoutSeconds * 1000)) { throw "second instance did not exit within $ExitTimeoutSeconds seconds" }
  $Children = @(Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq $App.Id -and $_.Name -eq "g0litellama.exe" })
  if ($Children.Count -ne 1) { throw "second instance changed the one-service invariant" }

  Stop-Process -Id $App.Id -Force
  $App.WaitForExit()
  $Deadline = (Get-Date).AddSeconds($ExitTimeoutSeconds)
  do { Start-Sleep -Milliseconds 100; $Remaining = Get-Process -Id $Sidecar.ProcessId -ErrorAction SilentlyContinue } until ($null -eq $Remaining -or (Get-Date) -ge $Deadline)
  if ($null -ne $Remaining) { throw "sidecar survived shell crash timeout" }
  $Listeners = Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue | Where-Object OwningProcess -eq $Sidecar.ProcessId
  if ($null -ne $Listeners) { throw "sidecar listener survived shell crash" }
  $Mode = if ($SourceBinaryMode) { "source binary" } else { "installed binary" }
  Write-Host "Windows $Mode app/CLI launch, startup timeout, single-instance, and shell-crash residue checks passed"
} finally {
  if ($null -ne $App -and -not $App.HasExited) { Stop-Process -Id $App.Id -Force -ErrorAction SilentlyContinue }
  if ($null -ne $Second -and -not $Second.HasExited) { Stop-Process -Id $Second.Id -Force -ErrorAction SilentlyContinue }
  if ($null -ne $Sidecar) { Stop-Process -Id $Sidecar.ProcessId -Force -ErrorAction SilentlyContinue }
  if ($null -eq $PreviousHome) { Remove-Item Env:G0LITELLAMA_HOME -ErrorAction SilentlyContinue } else { $env:G0LITELLAMA_HOME = $PreviousHome }
  Remove-Item -Recurse -Force $Scratch -ErrorAction SilentlyContinue
}
