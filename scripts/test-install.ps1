# Offline Windows smoke test. A trusted cross-build can be tested without Go.
param(
  [string]$PrebuiltBinary,
  [ValidateSet('amd64', 'arm64')][string]$ExpectedArch
)
$ErrorActionPreference = 'Stop'
if ($PrebuiltBinary) {
  if (-not $ExpectedArch) { throw 'Provide -ExpectedArch for a prebuilt binary' }
} else {
  $ExpectedArch = go env GOHOSTARCH
  if ($LASTEXITCODE -ne 0) { throw 'Cannot identify the Go host architecture' }
}
$work = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid()))
$savedHome = $env:SOFARPC_HOME
$env:SOFARPC_HOME = Join-Path $work 'install & test'
$installed = Join-Path $env:SOFARPC_HOME 'bin/sofarpc.exe'
$tag = 'v0.0.0-test'
$base = "sofarpc-$tag-windows-$ExpectedArch"

# Only intercept transport. A wrong architecture or release URL must fail.
function Invoke-WebRequest {
  param([switch]$UseBasicParsing, [string]$Uri, [string]$OutFile)
  $prefix = "https://github.com/diandian921/sofarpc-mcp/releases/download/$tag"
  if ($Uri -notin @("$prefix/$base.zip", "$prefix/SHA256SUMS")) {
    throw "Unexpected download: $Uri"
  }
  Copy-Item -LiteralPath (Join-Path $work (Split-Path $Uri -Leaf)) -Destination $OutFile
}

try {
  # Outside a checkout the installer takes the download and checksum path.
  $installer = Join-Path $work 'install.ps1'
  Copy-Item -LiteralPath "$PSScriptRoot/install.ps1" -Destination $installer
  & $installer -h
  if ($LASTEXITCODE -ne 0) { throw 'Help failed' }

  $folder = New-Item -ItemType Directory -Path (Join-Path $work $base)
  $binary = Join-Path $folder 'sofarpc.exe'
  if ($PrebuiltBinary) {
    Copy-Item -LiteralPath $PrebuiltBinary -Destination $binary
  } else {
    go build -ldflags "-X main.BuildVersion=$tag" -o $binary ./cmd/sofarpc
    if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
  }
  $zip = Join-Path $work "$base.zip"
  Compress-Archive -LiteralPath $folder -DestinationPath $zip
  $sums = Join-Path $work 'SHA256SUMS'
  Set-Content $sums "bad  $base.zip"
  try {
    & $installer -Version $tag
    throw 'Installer accepted an invalid checksum'
  } catch {
    if ($_.Exception.Message -ne "checksum mismatch for $base.zip") { throw }
  }
  if (Test-Path $installed) { throw 'Failed verification left an executable' }

  Set-Content $sums "$((Get-FileHash $zip).Hash.ToLower())  $base.zip"
  & $installer -Version $tag
  if ($LASTEXITCODE -ne 0 -or (Get-FileHash $installed).Hash -ne (Get-FileHash $binary).Hash) {
    throw 'Installed binary differs from the package'
  }
  & $installed mcp --selftest
  if ($LASTEXITCODE -ne 0) { throw 'MCP self-test failed' }
  & $installed uninstall
  if ($LASTEXITCODE -ne 0 -or (Test-Path $installed)) { throw 'Self-uninstall failed' }
  # The Windows helper can only delete the renamed executable after the CLI exits.
  $pending = Join-Path $env:SOFARPC_HOME 'bin/sofarpc-uninstall-*.tmp'
  $deadline = (Get-Date).AddSeconds(10)
  while (Test-Path $pending) {
    if ((Get-Date) -gt $deadline) { throw 'Uninstall left a temporary binary' }
    Start-Sleep -Milliseconds 100
  }
} finally {
  $env:SOFARPC_HOME = $savedHome
  Remove-Item -LiteralPath $work -Recurse -Force
}
