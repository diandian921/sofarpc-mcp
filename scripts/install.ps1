# Network bootstrap. Designed to be served and piped to PowerShell:
#
#   iwr -useb https://raw.githubusercontent.com/diandian921/sofarpc-mcp/main/scripts/install.ps1 | iex
#   & ([scriptblock]::Create((iwr -useb https://raw.githubusercontent.com/diandian921/sofarpc-mcp/main/scripts/install.ps1))) codex
#
# Acquires the release zip (detect arch, download, verify SHA256, extract)
# and hands control to .\sofarpc.exe install <host>. Knows nothing about
# host config formats and duplicates no install logic.
#
# Falls back to a local from-repo build when run inside a working tree that
# contains cmd/sofarpc/.
$ErrorActionPreference = "Stop"

# Windows PowerShell 5.1 negotiates TLS 1.0 by default, which GitHub rejects.
try {
  [Net.ServicePointManager]::SecurityProtocol = `
    [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {}

$Repo = "diandian921/sofarpc-mcp"

function Show-Usage {
@"
Usage: install.ps1 [-Version vX.Y.Z] [claude|codex|all]

  (no host)        Install the binary or upgrade existing managed Skills.
  claude           Install MCP and its Skill for Claude Code.
  codex            Install MCP and its Skill for Codex.
  all              Install MCP and its Skill for both hosts.
  -Version TAG     Pin a release tag instead of resolving the latest.
"@
}

# Parse args manually so we can also be invoked via iex with arguments.
$Version = $null
$TargetHost = $null
$i = 0
while ($i -lt $args.Count) {
  switch ($args[$i]) {
    "-h"        { Show-Usage; exit 0 }
    "--help"    { Show-Usage; exit 0 }
    { $_ -eq "-Version" -or $_ -eq "--version" } {
      $i++
      if ($i -ge $args.Count) {
        [Console]::Error.WriteLine("-Version requires a tag value")
        exit 2
      }
      $Version = $args[$i]
    }
    "claude"    { $TargetHost = "claude" }
    "codex"     { $TargetHost = "codex"  }
    "all"       { $TargetHost = "all"    }
    default {
      # Write-Error would throw under $ErrorActionPreference=Stop, skipping the
      # usage text and exit code; write to stderr directly instead.
      [Console]::Error.WriteLine("unknown argument $($args[$i])")
      Show-Usage
      exit 2
    }
  }
  $i++
}

# Dev path: invoked from a repo checkout that has cmd/sofarpc/.
$ScriptDir = if ($MyInvocation.MyCommand.Path) { Split-Path -Parent $MyInvocation.MyCommand.Path } else { $null }
if ($ScriptDir) {
  $RepoRoot = Split-Path -Parent $ScriptDir
  if ((Test-Path (Join-Path $RepoRoot "cmd/sofarpc")) -and (Get-Command go -ErrorAction SilentlyContinue)) {
    try { $BinVersion = (git -C $RepoRoot describe --tags --match 'v*' --always --dirty 2>$null) } catch { $BinVersion = "dev" }
    if (-not $BinVersion) { $BinVersion = "dev" }
    $BuildDir = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([System.Guid]::NewGuid())) -Force
    $Cli = Join-Path $BuildDir "sofarpc.exe"
    Push-Location $RepoRoot
    try {
      & go build -ldflags "-X main.BuildVersion=$BinVersion" -o $Cli ./cmd/sofarpc
      if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    } finally { Pop-Location }
    if ($TargetHost) { & $Cli install $TargetHost } else { & $Cli install }
    exit $LASTEXITCODE
  }
}

# Network path: detect arch.
# PowerShell itself may be running under x64 emulation on Windows ARM64.
$Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
  "X64"   { "amd64" }
  "Arm64" { "arm64" }
  default { throw "unsupported architecture $($_)" }
}

# Resolve latest tag via the redirect.
if (-not $Version) {
  $resp = Invoke-WebRequest -UseBasicParsing -Uri "https://github.com/$Repo/releases/latest"
  $location = $null
  if ($resp.BaseResponse.RequestMessage -and $resp.BaseResponse.RequestMessage.RequestUri) {
    # PowerShell 7 / .NET Core exposes the final URI through HttpResponseMessage.
    $location = $resp.BaseResponse.RequestMessage.RequestUri.AbsoluteUri
  } elseif ($resp.BaseResponse.ResponseUri) {
    # Windows PowerShell 5.1 / .NET Framework compatibility.
    $location = $resp.BaseResponse.ResponseUri.AbsoluteUri
  }
  if ($location -match "/tag/(.+)$") { $Version = $matches[1] }
  if (-not $Version) { throw "could not resolve latest release tag" }
}

$Archive = "sofarpc-$Version-windows-$Arch.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Version"
$Tmp     = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([System.Guid]::NewGuid())) -Force

try {
  Write-Host "Downloading $Archive ..."
  Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/$Archive"   -OutFile (Join-Path $Tmp $Archive)
  Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/SHA256SUMS" -OutFile (Join-Path $Tmp "SHA256SUMS")

  Write-Host "Verifying SHA256 ..."
  $expected = $null
  Get-Content (Join-Path $Tmp "SHA256SUMS") | ForEach-Object {
    $parts = ($_ -split "\s+")
    if ($parts.Count -ge 2 -and ($parts[1] -eq $Archive -or $parts[1] -eq "*$Archive")) {
      $expected = $parts[0]
    }
  }
  if (-not $expected) { throw "$Archive missing from SHA256SUMS" }
  $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $Tmp $Archive)).Hash.ToLower()
  if ($actual -ne $expected.ToLower()) { throw "checksum mismatch for $Archive" }

  Write-Host "Extracting ..."
  Expand-Archive -Path (Join-Path $Tmp $Archive) -DestinationPath $Tmp -Force
  $Cli = Join-Path $Tmp "sofarpc-$Version-windows-$Arch/sofarpc.exe"
  if (-not (Test-Path $Cli)) { throw "archive did not contain sofarpc.exe" }

  if ($TargetHost) { & $Cli install $TargetHost } else { & $Cli install }
  exit $LASTEXITCODE
} finally {
  Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $Tmp
}
