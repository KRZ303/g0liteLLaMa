$ErrorActionPreference = "Stop"

Push-Location $PSScriptRoot
try {
  & bun run desktop:prepare
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  & bun run desktop:dev
  exit $LASTEXITCODE
} finally {
  Pop-Location
}
