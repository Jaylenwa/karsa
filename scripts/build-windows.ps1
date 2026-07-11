<#
.SYNOPSIS
    Build a self-contained Windows installer for Karsa (amd64 or arm64).

.DESCRIPTION
    Wails Windows packages MUST be built on Windows (WebView2 bindings, go-winres,
    NSIS) — this cannot be cross-built from macOS. This script:
      1. Installs frontend + LLM sidecar npm dependencies.
      2. Downloads an official Node.js Windows build for the target arch and stages
         the full runtime (node.exe/npm.cmd/npx.cmd) so the app is self-contained.
      3. Builds Karsa.exe via Wails and generates the NSIS templates.
      4. Stages the sidecar runtime + Node runtime next to the binary.
      5. Compiles the final installer (which bundles everything) with makensis.

    Output: build\bin\Karsa-<arch>-installer.exe

    Run this on a host whose architecture matches -Arch: Wails generates bindings
    by compiling and running a target-arch helper exe, so an arm64 build must run
    on an arm64 Windows host (e.g. the windows-11-arm CI runner), not via
    cross-compilation from amd64.

.NOTES
    Prerequisites: Go 1.25+, Node.js (for npm), the Wails CLI
    (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.10.1`), and NSIS
    (`choco install nsis`).
#>

[CmdletBinding()]
param(
    # Target architecture: amd64 or arm64.
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    # Node.js version to bundle. Keep on an active LTS line.
    [string]$NodeVersion = "22.19.0",
    # ripgrep version to bundle. Keep on the latest stable line.
    [string]$RgVersion = "15.1.0"
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

# Map Go arch -> Node.js Windows distribution arch.
$nodeArch = if ($Arch -eq "arm64") { "arm64" } else { "x64" }

# --- Paths -------------------------------------------------------------------
$RepoRoot   = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$BinDir     = Join-Path $RepoRoot "build\bin"
$SidecarSrc = Join-Path $RepoRoot "sidecar\llm-runtime"
$NsiFile    = Join-Path $RepoRoot "build\windows\installer\project.nsi"
$AppExe     = Join-Path $BinDir "Karsa.exe"
$Installer  = Join-Path $BinDir "Karsa-$Arch-installer.exe"

function Write-Step($msg) { Write-Host "`n==> $msg" -ForegroundColor Cyan }

Push-Location $RepoRoot
try {
    # --- 1. Dependencies -----------------------------------------------------
    Write-Step "Installing frontend + sidecar dependencies"
    node "frontend\scripts\wails-install.mjs"

    # --- 2. Download + stage bundled Node ------------------------------------
    Write-Step "Fetching Node.js v$NodeVersion (win-$nodeArch)"
    $nodeZipName = "node-v$NodeVersion-win-$nodeArch"
    $nodeZipUrl  = "https://nodejs.org/dist/v$NodeVersion/$nodeZipName.zip"
    $tmp         = Join-Path ([System.IO.Path]::GetTempPath()) "karsa-node-$NodeVersion-$nodeArch"
    $nodeZip     = "$tmp.zip"
    if (-not (Test-Path (Join-Path $tmp "$nodeZipName\node.exe"))) {
        if (Test-Path $tmp) { Remove-Item $tmp -Recurse -Force }
        Invoke-WebRequest -Uri $nodeZipUrl -OutFile $nodeZip
        Expand-Archive -Path $nodeZip -DestinationPath $tmp -Force
        Remove-Item $nodeZip -Force
    }
    $bundledNode = Join-Path $tmp "$nodeZipName\node.exe"
    if (-not (Test-Path $bundledNode)) { throw "node.exe not found after extracting $nodeZipUrl" }

    # --- 3. Download bundled ripgrep --------------------------------------------
    Write-Step "Fetching ripgrep v$RgVersion (win-$nodeArch)"
    $rgArch = if ($Arch -eq "arm64") { "aarch64" } else { "x86_64" }
    $rgZipName = "ripgrep-$RgVersion-$rgArch-pc-windows-msvc"
    $rgZipUrl  = "https://github.com/BurntSushi/ripgrep/releases/download/$RgVersion/$rgZipName.zip"
    $rgTmp     = Join-Path ([System.IO.Path]::GetTempPath()) "karsa-rg-$RgVersion-$rgArch"
    $rgZip     = "$rgTmp.zip"
    if (-not (Test-Path (Join-Path $rgTmp "$rgZipName\rg.exe"))) {
        if (Test-Path $rgTmp) { Remove-Item $rgTmp -Recurse -Force }
        Invoke-WebRequest -Uri $rgZipUrl -OutFile $rgZip
        Expand-Archive -Path $rgZip -DestinationPath $rgTmp -Force
        Remove-Item $rgZip -Force
    }
    $bundledRg = Join-Path $rgTmp "$rgZipName\rg.exe"
    if (-not (Test-Path $bundledRg)) { throw "rg.exe not found after extracting $rgZipUrl" }

    # --- 4. Build the binary + generate NSIS templates -----------------------
    # `--nsis` makes Wails template wails_tools.nsh (resolving {{.Name}} etc.) and
    # leaves our committed project.nsi untouched. The installer it produces here
    # lacks the sidecar/node payload and is overwritten in step 5.
    $appVersion = if ($env:KARSA_VERSION) { $env:KARSA_VERSION } elseif ($env:GITHUB_REF_NAME) { $env:GITHUB_REF_NAME } else { "0.0.1" }
    $appVersion = $appVersion.TrimStart('v')
    $versionLdflags = "-X github.com/jaylen/karsa/internal/app.version=$appVersion"
    Write-Step "Building Karsa.exe v$appVersion (wails build windows/$Arch, webview2 embedded)"
    wails build -platform "windows/$Arch" -webview2 embed -nsis -ldflags $versionLdflags
    if (-not (Test-Path $AppExe)) { throw "wails build did not produce $AppExe" }

    # --- 4. Stage self-contained payload next to the binary ------------------
    Write-Step "Staging sidecar runtime + node/npm/npx + rg.exe"
    $sidecarDst = Join-Path $BinDir "sidecar\llm-runtime"
    if (Test-Path $sidecarDst) { Remove-Item $sidecarDst -Recurse -Force }
    New-Item -ItemType Directory -Path $sidecarDst -Force | Out-Null
    # Robocopy mirrors the tree; exclude the npm cache. Exit codes < 8 are success.
    robocopy $SidecarSrc $sidecarDst /MIR /XD ".cache" /NFL /NDL /NJH /NJS /NP | Out-Null
    if ($LASTEXITCODE -ge 8) { throw "robocopy failed staging sidecar (code $LASTEXITCODE)" }
    $global:LASTEXITCODE = 0

    $nodeDst = Join-Path $BinDir "node"
    $nodeSrc = Join-Path $tmp $nodeZipName
    if (Test-Path $nodeDst) { Remove-Item $nodeDst -Recurse -Force }
    New-Item -ItemType Directory -Path $nodeDst -Force | Out-Null
    Copy-Item -Path (Join-Path $nodeSrc "*") -Destination $nodeDst -Recurse -Force

    # resolveRipgrep finds rg at <exeDir>/rg/rg.exe.
    $rgDst = Join-Path $BinDir "rg"
    New-Item -ItemType Directory -Path $rgDst -Force | Out-Null
    Copy-Item $bundledRg (Join-Path $rgDst "rg.exe") -Force

    # --- 5. Compile the final installer with the full payload ----------------
    Write-Step "Compiling installer with makensis"
    $makensis = Get-Command makensis -ErrorAction SilentlyContinue
    if (-not $makensis) {
        foreach ($p in @(
            "${env:ProgramFiles(x86)}\NSIS\makensis.exe",
            "${env:ProgramFiles}\NSIS\makensis.exe")) {
            if (Test-Path $p) { $makensis = $p; break }
        }
    } else { $makensis = $makensis.Source }
    if (-not $makensis) { throw "makensis not found. Install NSIS (e.g. choco install nsis)." }

    $binaryArg = if ($Arch -eq "arm64") { "/DARG_WAILS_ARM64_BINARY=$AppExe" } else { "/DARG_WAILS_AMD64_BINARY=$AppExe" }
    & $makensis $binaryArg $NsiFile
    if ($LASTEXITCODE -ne 0) { throw "makensis failed (code $LASTEXITCODE)" }
    if (-not (Test-Path $Installer)) { throw "installer not produced at $Installer" }

    Write-Step "Done"
    Write-Host "Installer: $Installer" -ForegroundColor Green
}
finally {
    Pop-Location
}
