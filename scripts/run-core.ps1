param([string]$Build)

$ErrorActionPreference = "Stop"
$ExtraArgs = $args
$Root = Join-Path $PSScriptRoot ".."
$IsWindowsHost = [System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Windows)
$BinaryName = if ($IsWindowsHost) { "g0litellama.exe" } else { "g0litellama" }

switch ($Build) {
  "debug" { $Folder = "debug" }
  "release" {
    $Platform = if ($IsWindowsHost) {
      "windows"
    } elseif ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::OSX)) {
      "darwin"
    } elseif ([System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Linux)) {
      "linux"
    } else {
      throw "No core release for this operating system."
    }
    $Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
      "Arm64" { "arm64" }
      "X64" { "amd64" }
      default { throw "No core release for this architecture." }
    }
    $Folder = "g0litellama-$Platform-$Arch"
  }
  default { throw "Unknown core build: $Build" }
}

$Binary = Join-Path $Root "dist/$Folder/$BinaryName"
if (-not (Test-Path -LiteralPath $Binary -PathType Leaf)) {
  & (Join-Path $Root "build-$Build.ps1")
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

$CoreArgs = @("--headless")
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

& $Binary @CoreArgs @ExtraArgs
exit $LASTEXITCODE
