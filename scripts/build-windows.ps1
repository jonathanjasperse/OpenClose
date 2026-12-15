<#
.SYNOPSIS
  Builds the full OpenClose Windows installer:  dist\OpenClose-Setup-<version>.exe

  Steps: check tools -> fetch bundled engines -> render icons -> wails build
  with NSIS. Run from VS Code with Ctrl+Shift+B, or:
      powershell -ExecutionPolicy Bypass -File scripts\build-windows.ps1
#>
param(
    [switch]$SkipDeps,   # reuse build\deps as-is
    [switch]$NoInstaller # build only the .exe (faster, for testing)
)

$ErrorActionPreference = "Stop"
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root
$version = (Get-Content (Join-Path $root "wails.json") -Raw | ConvertFrom-Json).info.productVersion

function Need([string]$cmd, [string]$hint) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) { throw "$cmd was not found. $hint" }
}

Write-Host "== OpenClose $version - Windows build ==" -ForegroundColor Cyan
Need go   "Install Go from https://go.dev/dl/"
Need node "Install Node.js from https://nodejs.org/"
if (-not (Get-Command wails -ErrorAction SilentlyContinue)) {
    Write-Host "Installing the Wails CLI..."
    go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
    $env:PATH = "$(go env GOPATH)\bin;$env:PATH"
}

if (-not $NoInstaller) {
    $nsisDirs = @("${env:ProgramFiles(x86)}\NSIS", "$env:ProgramFiles\NSIS")
    foreach ($d in $nsisDirs) { if (Test-Path "$d\makensis.exe") { $env:PATH = "$d;$env:PATH" } }
    if (-not (Get-Command makensis -ErrorAction SilentlyContinue)) {
        Write-Host "Installing NSIS (needed to make the installer)..."
        winget install --id NSIS.NSIS -e --silent --accept-source-agreements --accept-package-agreements | Out-Host
        foreach ($d in $nsisDirs) { if (Test-Path "$d\makensis.exe") { $env:PATH = "$d;$env:PATH" } }
        Need makensis "Install NSIS from https://nsis.sourceforge.io/ and try again."
    }
}

if (-not $SkipDeps) {
    Write-Host "`n-- Bundled engines" -ForegroundColor Cyan
    & (Join-Path $PSScriptRoot "fetch-deps.ps1")
}

Write-Host "`n-- Icons (from branding\icon.png)" -ForegroundColor Cyan
go run ./tools/iconkit branding/icon.png
if ($LASTEXITCODE -ne 0) { throw "icon generation failed" }

Write-Host "`n-- Tests" -ForegroundColor Cyan
go test ./internal/...
if ($LASTEXITCODE -ne 0) { throw "tests failed" }

Write-Host "`n-- Building the app" -ForegroundColor Cyan
$wailsArgs = @("build", "-clean", "-platform", "windows/amd64", "-trimpath", "-ldflags", "-X main.Version=$version")
if (-not $NoInstaller) { $wailsArgs += "-nsis" }
wails @wailsArgs
if ($LASTEXITCODE -ne 0) { throw "wails build failed" }

$dist = Join-Path $root "dist"
New-Item -ItemType Directory -Force $dist | Out-Null
if (-not $NoInstaller) {
    $installer = Get-ChildItem (Join-Path $root "build\bin") -Filter "*installer*.exe" | Sort-Object LastWriteTime -Descending | Select-Object -First 1
    if (-not $installer) { throw "installer not found in build\bin" }
    $final = Join-Path $dist "OpenClose-Setup-$version.exe"
    Copy-Item -Force $installer.FullName $final
    $mb = (Get-Item $final).Length / 1MB
    Write-Host ("`nDone: {0} ({1:N0} MB)" -f $final, $mb) -ForegroundColor Green
} else {
    Write-Host "`nDone: build\bin\OpenClose.exe (run it from the repo; it finds build\deps automatically)" -ForegroundColor Green
}
