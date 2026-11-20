param(
  [switch]$Headless,
  [switch]$Desktop,
  [string]$g0liteLLaMaBin = "",
  [Parameter(ValueFromRemainingArguments = $true)]
  [string[]]$ExtraArgs = @()
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$RepoRoot = $PSScriptRoot
$Platform = switch ([System.Environment]::OSVersion.Platform) {
  "Win32NT" { "windows" }
  "Unix" {
    if ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::OSX)) { "darwin" }
    else { "linux" }
  }
  default { throw "Unsupported launcher platform: $_" }
}
$Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
  "Arm64" { "arm64" }
  "X64" { "amd64" }
  default { throw "Unsupported launcher architecture: $_" }
}
$BinaryName = if ($Platform -eq "windows") { "g0litellama.exe" } else { "g0litellama" }
$DesktopArch = if ($Arch -eq "arm64") { "aarch64" } else { "x86_64" }

$CoreArgs = @()
if ($Headless) { $CoreArgs += "--headless" }
if ($Desktop) { $CoreArgs += "--desktop" }
$ModeIsExplicit = $Headless -or $Desktop
$DesktopRequested = [bool]$Desktop
foreach ($Argument in $ExtraArgs) {
  if ($Argument -eq "--") { break }
  if ($Argument -cmatch '^--?desktop(=|$)') {
    $DesktopRequested = $Argument -cmatch '^--?desktop(=(1|t|T|true|TRUE|True))?$'
  }
  if ($Argument -cmatch '^--?(headless|desktop)(=|$)') { $ModeIsExplicit = $true }
}
if ($Platform -eq "linux" -and $DesktopRequested) {
  throw "Linux uses the headless core. Run ./launch-g0litellama.ps1 -Headless and open http://127.0.0.1:9379/"
}
if (-not $ModeIsExplicit) {
  if ($Platform -eq "linux" -or $env:G0LITELLAMA_HEADLESS -match "^(1|true|yes)$") {
    $CoreArgs += "--headless"
  } else {
    $CoreArgs += "--desktop"
    $DesktopRequested = $true
  }
}

function Add-ValueFlag {
  param([string]$EnvName, [string]$FlagName)

  $Value = [Environment]::GetEnvironmentVariable($EnvName)
  if (-not [string]::IsNullOrWhiteSpace($Value)) {
    $script:CoreArgs += @($FlagName, $Value)
  }
}

function Add-BoolFlag {
  param([string]$EnvName, [string]$FlagName)

  $Value = [Environment]::GetEnvironmentVariable($EnvName)
  if (-not [string]::IsNullOrWhiteSpace($Value)) {
    $script:CoreArgs += "$FlagName=$Value"
  }
}

# G0LITELLAMA_HOME and other core environment variables are inherited.
Add-ValueFlag "G0LITELLAMA_ADDR" "-addr"
Add-ValueFlag "G0LITELLAMA_UPSTREAM" "-upstream"
Add-ValueFlag "LITERT_LM_BIN" "-runtime-exe"
Add-ValueFlag "G0LITELLAMA_RUNTIME_HOST" "-runtime-host"
Add-ValueFlag "G0LITELLAMA_RUNTIME_PORT" "-runtime-port"
Add-ValueFlag "MODEL_FILE" "-model-file"
Add-ValueFlag "MODEL_ID" "-model-id"
Add-BoolFlag "G0LITELLAMA_LAUNCH_RUNTIME" "-launch-runtime"
Add-BoolFlag "G0LITELLAMA_IMPORT_MODEL" "-import-model"
Add-BoolFlag "G0LITELLAMA_RUNTIME_VERBOSE" "-runtime-verbose"

if ($g0liteLLaMaBin -eq "") {
  $g0liteLLaMaBin = if ($env:G0LITELLAMA_BIN) { $env:G0LITELLAMA_BIN } else { Join-Path $RepoRoot "dist/g0litellama-$Platform-$Arch/$BinaryName" }
}
$DesktopPaths = @()
if ($DesktopRequested -and $Platform -eq "windows") {
  $DesktopPaths += Join-Path $RepoRoot "dist/desktop-$DesktopArch-pc-windows-msvc/g0liteLLaMa"
  if ($Arch -eq "arm64") {
    $DesktopPaths += Join-Path $RepoRoot "dist/desktop-x86_64-pc-windows-msvc/g0liteLLaMa"
  }
  foreach ($Directory in @($env:LOCALAPPDATA, $env:ProgramFiles)) {
    if ($Directory) { $DesktopPaths += Join-Path $Directory "g0liteLLaMa" }
  }
} elseif ($DesktopRequested -and $Platform -eq "darwin") {
  $DesktopPaths += Join-Path $RepoRoot "dist/desktop-$DesktopArch-apple-darwin/g0liteLLaMa.app/Contents/MacOS"
  $DesktopPaths += "/Applications/g0liteLLaMa.app/Contents/MacOS"
}

$DesktopName = $BinaryName.Replace("g0litellama", "g0litellama-desktop")
$PreviousPath = $env:PATH
foreach ($Directory in $DesktopPaths) {
  if (Test-Path (Join-Path $Directory $DesktopName) -PathType Leaf) {
    $env:PATH = "$Directory$([IO.Path]::PathSeparator)$env:PATH"
    $BundledCore = Join-Path $Directory $BinaryName
    if (-not (Test-Path $g0liteLLaMaBin -PathType Leaf) -and (Test-Path $BundledCore -PathType Leaf)) {
      $g0liteLLaMaBin = $BundledCore
    }
    break
  }
}

try {
  if (Test-Path $g0liteLLaMaBin -PathType Leaf) {
    & $g0liteLLaMaBin @CoreArgs @ExtraArgs
    exit $LASTEXITCODE
  }

  Push-Location $RepoRoot
  try {
    $WebIndex = "web/dist/index.html"
    if (-not (Test-Path $WebIndex -PathType Leaf) -or
        -not (Select-String -LiteralPath $WebIndex -Pattern '<meta name="g0litellama-ui" content="react"' -SimpleMatch -CaseSensitive -Quiet)) {
      bun install --frozen-lockfile
      if ($LASTEXITCODE -ne 0) { throw "bun install failed" }
      bun run web:build
      if ($LASTEXITCODE -ne 0) { throw "web build failed" }
    }
    go run -tags webassets ./cmd/g0litellama @CoreArgs @ExtraArgs
    exit $LASTEXITCODE
  } finally {
    Pop-Location
  }
} finally {
  $env:PATH = $PreviousPath
}
