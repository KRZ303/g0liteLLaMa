param(
  [string]$OutDir = ""
)

$ErrorActionPreference = "Stop"

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$Root = Resolve-Path (Join-Path $ScriptDir "..")
if ($OutDir -eq "") {
  $RepoRoot = $Root
  $OutDir = Join-Path $RepoRoot "dist"
}

$Targets = @(
  @{ GOOS = "darwin"; GOARCH = "arm64"; Suffix = "darwin-arm64"; Binary = "g0litellama"; TuiBinary = "g0litellama-tui" },
  @{ GOOS = "darwin"; GOARCH = "amd64"; Suffix = "darwin-amd64"; Binary = "g0litellama"; TuiBinary = "g0litellama-tui" },
  @{ GOOS = "linux"; GOARCH = "amd64"; Suffix = "linux-amd64"; Binary = "g0litellama"; TuiBinary = "g0litellama-tui" },
  @{ GOOS = "linux"; GOARCH = "arm64"; Suffix = "linux-arm64"; Binary = "g0litellama"; TuiBinary = "g0litellama-tui" },
  @{ GOOS = "windows"; GOARCH = "amd64"; Suffix = "windows-amd64"; Binary = "g0litellama.exe"; TuiBinary = "g0litellama-tui.exe" },
  @{ GOOS = "windows"; GOARCH = "arm64"; Suffix = "windows-arm64"; Binary = "g0litellama.exe"; TuiBinary = "g0litellama-tui.exe" }
)

# Version comes from the tag when the tree is tagged, from the commit when it
# is not, and from "dev" only when git has nothing to say. Override with
# G0LITELLAMA_VERSION for a source-archive build outside a git checkout.
$Version = $env:G0LITELLAMA_VERSION
if ([string]::IsNullOrEmpty($Version)) {
  try {
    $Version = (git -C $Root describe --tags --always --dirty 2>$null | Select-Object -First 1)
  } catch {
    $Version = ""
  }
}
if ([string]::IsNullOrEmpty($Version)) {
  $Version = "dev"
}
$LdFlags = "-s -w -X main.version=$Version"

function Set-GoEnv {
  param(
    [string]$Name,
    [string]$Value
  )

  Set-Item -Path "Env:$Name" -Value $Value
}

function Restore-GoEnv {
  param(
    [hashtable]$PreviousGoEnv
  )

  foreach ($Name in $PreviousGoEnv.Keys) {
    if ($null -eq $PreviousGoEnv[$Name]) {
      Remove-Item -Path "Env:$Name" -ErrorAction SilentlyContinue
    } else {
      Set-GoEnv -Name $Name -Value $PreviousGoEnv[$Name]
    }
  }
}

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
# Each target builds from two module directories, so a relative output path
# would resolve differently per module and scatter binaries. Pin it once.
$OutDir = (Resolve-Path $OutDir).Path

foreach ($Target in $Targets) {
  $Dir = Join-Path $OutDir ("g0litellama-" + $Target.Suffix)
  if (Test-Path $Dir) {
    Remove-Item -Recurse -Force $Dir
  }
  New-Item -ItemType Directory -Force -Path $Dir | Out-Null

  $PreviousGoEnv = @{
    CGO_ENABLED = [Environment]::GetEnvironmentVariable("CGO_ENABLED")
    GOOS = [Environment]::GetEnvironmentVariable("GOOS")
    GOARCH = [Environment]::GetEnvironmentVariable("GOARCH")
  }

  Push-Location $Root
  try {
    Set-GoEnv -Name "CGO_ENABLED" -Value "0"
    Set-GoEnv -Name "GOOS" -Value $Target.GOOS
    Set-GoEnv -Name "GOARCH" -Value $Target.GOARCH
    go build -trimpath -ldflags $LdFlags -o (Join-Path $Dir $Target.Binary) .\cmd\g0litellama
  } finally {
    Pop-Location
    Restore-GoEnv -PreviousGoEnv $PreviousGoEnv
  }

  # The TUI is a separate Go module (see tui/go.mod); build its combined
  # binary (TUI + embedded core via pkg/coreboot) from that module.
  Push-Location (Join-Path $Root "tui")
  try {
    Set-GoEnv -Name "CGO_ENABLED" -Value "0"
    Set-GoEnv -Name "GOOS" -Value $Target.GOOS
    Set-GoEnv -Name "GOARCH" -Value $Target.GOARCH
    go build -trimpath -ldflags $LdFlags -o (Join-Path $Dir $Target.TuiBinary) .\cmd\g0litellama-tui
  } finally {
    Pop-Location
    Restore-GoEnv -PreviousGoEnv $PreviousGoEnv
  }

  Copy-Item (Join-Path $Root "README.md") (Join-Path $Dir "README.md")
}

Write-Host "Built g0liteLLaMa release artifacts in $OutDir"
exit 0
