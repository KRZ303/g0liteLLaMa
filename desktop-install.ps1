$ErrorActionPreference = "Stop"

& (Join-Path $PSScriptRoot "desktop-build.ps1")
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$Stage = Join-Path $PSScriptRoot "dist\desktop-x86_64-pc-windows-msvc"
$Installer = Get-ChildItem -File $Stage -Filter *.exe | Select-Object -First 1
if ($null -eq $Installer) { throw "Desktop installer is missing: $Stage" }

$Process = Start-Process -FilePath $Installer.FullName -Wait -PassThru
if ($Process.ExitCode -ne 0) { throw "Desktop installer failed with exit code $($Process.ExitCode)" }
