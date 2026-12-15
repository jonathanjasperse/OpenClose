<#
.SYNOPSIS
  Downloads and prepares everything the OpenClose installer bundles, into
  build\deps\windows-amd64\ :

    llama\     llama.cpp server (Vulkan build: works on NVIDIA, AMD and Intel
               graphics, and falls back to the processor automatically)
    dictation\ offline voice prompts (Whisper)
    searxng\   private web search: portable Python + SearXNG

  Versions are pinned in scripts\deps.json. Results are cached, so re-running
  is fast. Use -Force to rebuild from scratch.
#>
param([switch]$Force)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"   # makes Invoke-WebRequest much faster
$root = Split-Path $PSScriptRoot -Parent
$deps = Get-Content (Join-Path $PSScriptRoot "deps.json") -Raw | ConvertFrom-Json
$out = Join-Path $root "build\deps\windows-amd64"
$cache = Join-Path $root "build\.cache"
New-Item -ItemType Directory -Force $out, $cache | Out-Null

function Get-File([string]$url, [string]$dest) {
    if ((Test-Path $dest) -and -not $Force) { return }
    Write-Host "  downloading $url"
    $tmp = "$dest.part"
    Invoke-WebRequest -Uri $url -OutFile $tmp -UseBasicParsing
    Move-Item -Force $tmp $dest
}

function Test-Stamp([string]$dir, [string]$stamp) {
    $f = Join-Path $dir ".version"
    return (-not $Force) -and (Test-Path $f) -and ((Get-Content $f -Raw).Trim() -eq $stamp)
}

# ---------------------------------------------------------------- llama.cpp
$llamaDir = Join-Path $out "llama"
$tag = $deps.llamaCpp
if (Test-Stamp $llamaDir $tag) {
    Write-Host "llama.cpp $tag already prepared"
} else {
    Write-Host "Preparing llama.cpp $tag ..."
    $zip = Join-Path $cache "llama-$tag-win-vulkan-x64.zip"
    Get-File "https://github.com/ggml-org/llama.cpp/releases/download/$tag/llama-$tag-bin-win-vulkan-x64.zip" $zip
    $tmp = Join-Path $cache "llama-extract"
    if (Test-Path $tmp) { Remove-Item -Recurse -Force $tmp }
    Expand-Archive -Path $zip -DestinationPath $tmp
    if (Test-Path $llamaDir) { Remove-Item -Recurse -Force $llamaDir }
    New-Item -ItemType Directory -Force $llamaDir | Out-Null
    # Only the server and its libraries are needed.
    Copy-Item (Join-Path $tmp "llama-server.exe") $llamaDir
    Get-ChildItem $tmp -Filter *.dll | Copy-Item -Destination $llamaDir
    Get-ChildItem $tmp -Filter "LICENSE*" | Copy-Item -Destination $llamaDir
    Remove-Item -Recurse -Force $tmp
    Set-Content (Join-Path $llamaDir ".version") $tag
}

# The engine needs the Microsoft Visual C++ runtime. Earlier builds copied its
# DLLs from this PC's System32; Microsoft's official installer (below) is the
# clearly permitted way to ship it, so remove any copies left from before.
foreach ($dll in "msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll") {
    $old = Join-Path $llamaDir $dll
    if (Test-Path $old) { Remove-Item -Force $old }
}

# ---------------------------------------------------------------- VC++ runtime
# Microsoft's official, signed redistributable installer. The OpenClose installer
# runs it only when the PC's runtime is missing or older than this one. It is
# kept outside build\deps\windows-amd64 so it isn't copied into the app folder.
$redistDir = Join-Path (Join-Path $root "build") "redist"
$vcredist = Join-Path $redistDir "vc_redist.x64.exe"
New-Item -ItemType Directory -Force $redistDir | Out-Null
if ($Force -and (Test-Path $vcredist)) { Remove-Item -Force $vcredist }
if (-not (Test-Path $vcredist)) {
    Write-Host "Downloading the Microsoft Visual C++ Runtime installer ..."
    Get-File $deps.vcRedistUrl $vcredist
}
$sig = Get-AuthenticodeSignature $vcredist
if ($sig.Status -ne "Valid" -or $sig.SignerCertificate.Subject -notmatch "O=Microsoft Corporation") {
    Remove-Item -Force $vcredist
    throw "vc_redist.x64.exe is not validly signed by Microsoft (status: $($sig.Status)); refusing to bundle it."
}
$vcVersion = (Get-Item $vcredist).VersionInfo.FileVersion
Write-Host "Microsoft Visual C++ Runtime $vcVersion ready (signed by Microsoft Corporation)"

# ---------------------------------------------------------------- SearXNG
$sxDir = Join-Path $out "searxng"
$py = $deps.pythonStandalone
$sxStamp = "py$($py.version)+$($py.release)/searxng-$($deps.searxngCommit)"
if (Test-Stamp $sxDir $sxStamp) {
    Write-Host "SearXNG already prepared"
} else {
    Write-Host "Preparing private web search (portable Python $($py.version) + SearXNG) ..."
    if (Test-Path $sxDir) { Remove-Item -Recurse -Force $sxDir }
    New-Item -ItemType Directory -Force $sxDir | Out-Null

    # Portable Python (python-build-standalone).
    $pyName = "cpython-$($py.version)+$($py.release)-x86_64-pc-windows-msvc-install_only_stripped.tar.gz"
    $pyTar = Join-Path $cache $pyName
    Get-File "https://github.com/astral-sh/python-build-standalone/releases/download/$($py.release)/$([uri]::EscapeDataString($pyName))" $pyTar
    tar -xzf $pyTar -C $sxDir          # creates searxng\python\
    if ($LASTEXITCODE -ne 0) { throw "could not unpack Python" }
    $python = Join-Path $sxDir "python\python.exe"

    # SearXNG source at the pinned commit.
    $commit = $deps.searxngCommit
    $sxZip = Join-Path $cache "searxng-$commit.zip"
    Get-File "https://github.com/searxng/searxng/archive/$commit.zip" $sxZip
    # Short temp path + tar: SearXNG's deep folders overflow Windows' 260-char
    # path limit with Expand-Archive.
    $tmp = Join-Path $env:TEMP "openclose-sx"
    if (Test-Path $tmp) { Remove-Item -Recurse -Force $tmp }
    New-Item -ItemType Directory -Force $tmp | Out-Null
    # Only the parts we ship (the rest has symlinks Windows can't create).
    $top = "searxng-$commit"
    tar -xf $sxZip -C $tmp "$top/searx" "$top/requirements.txt" "$top/LICENSE"
    if ($LASTEXITCODE -ne 0) { throw "could not unpack SearXNG" }
    $src = Get-ChildItem $tmp -Directory | Select-Object -First 1
    $app = Join-Path $sxDir "app"
    New-Item -ItemType Directory -Force $app | Out-Null
    Copy-Item -Recurse (Join-Path $src.FullName "searx") $app
    Copy-Item (Join-Path $src.FullName "requirements.txt") $app
    Copy-Item (Join-Path $src.FullName "LICENSE") $app
    Remove-Item -Recurse -Force $tmp

    # Freeze the version so SearXNG never tries to call git on users' PCs.
    $short = $commit.Substring(0, 7)
    @"
VERSION_STRING = "openclose+$short"
VERSION_TAG = "openclose+$short"
DOCKER_TAG = "openclose-$short"
GIT_URL = "https://github.com/searxng/searxng"
GIT_BRANCH = "master"
"@ | Set-Content -Encoding UTF8 (Join-Path $app "searx\version_frozen.py")

    # Python packages SearXNG needs, installed into the portable Python.
    & $python -m ensurepip --upgrade 2>$null | Out-Null
    & $python -m pip install --disable-pip-version-check --no-warn-script-location -q -r (Join-Path $app "requirements.txt")
    if ($LASTEXITCODE -ne 0) { throw "installing SearXNG's Python packages failed" }

    # SearXNG imports the Unix-only `pwd` module; a tiny shim makes it run on Windows.
    $shim = Join-Path $sxDir "shim"
    New-Item -ItemType Directory -Force $shim | Out-Null
    @'
"""Windows shim: SearXNG imports the Unix-only `pwd` module for a log message."""
import collections, getpass
struct_passwd = collections.namedtuple("struct_passwd", "pw_name pw_passwd pw_uid pw_gid pw_gecos pw_dir pw_shell")
def getpwuid(uid):
    return struct_passwd(getpass.getuser(), "x", uid, 0, "", "", "")
'@ | Set-Content -Encoding UTF8 (Join-Path $shim "pwd.py")

    # Pre-compile so the first search starts quickly (the install folder is read-only).
    & $python -m compileall -q $app $shim | Out-Null

    # Trim things the app never uses.
    foreach ($p in "python\Lib\test", "python\Lib\idlelib", "python\Lib\tkinter", "python\tcl", "python\Lib\ensurepip") {
        $full = Join-Path $sxDir $p
        if (Test-Path $full) { Remove-Item -Recurse -Force $full }
    }
    Get-ChildItem $sxDir -Recurse -Directory -Filter "tests" | Where-Object { $_.FullName -like "*site-packages*" } | Remove-Item -Recurse -Force

    # Smoke test: SearXNG must import (the app writes real settings at runtime).
    $testSettings = Join-Path $env:TEMP "openclose-sx-check.yml"
    "use_default_settings: true`nserver:`n  secret_key: `"build-check-only`"`n  limiter: false`nvalkey:`n  url: false`n" |
        Set-Content -Encoding UTF8 $testSettings
    $env:PYTHONPATH = "$shim;$app"
    $env:SEARXNG_SETTINGS_PATH = $testSettings
    $prev = $ErrorActionPreference; $ErrorActionPreference = "Continue"   # SearXNG logs to stderr
    & $python -c "import searx.webapp" *> $null
    $ok = ($LASTEXITCODE -eq 0)
    $ErrorActionPreference = $prev
    Remove-Item Env:\PYTHONPATH, Env:\SEARXNG_SETTINGS_PATH
    Remove-Item $testSettings -ErrorAction SilentlyContinue
    if (-not $ok) { throw "SearXNG failed its import check" }

    Set-Content (Join-Path $sxDir ".version") $sxStamp
}

# ---------------------------------------------------------------- PDF reader
# pypdf (BSD licence) reads PDF text correctly, including fonts with custom
# character maps that the built-in Go reader turns into gibberish. It runs on
# the same portable Python as the search service.
$python = Join-Path $sxDir "python\python.exe"
$pdfDir = Join-Path $out "pdf"
New-Item -ItemType Directory -Force $pdfDir | Out-Null
Copy-Item -Force (Join-Path $PSScriptRoot "pdftext.py") $pdfDir
$prev = $ErrorActionPreference; $ErrorActionPreference = "Continue"
& $python -c "import pypdf, sys; sys.exit(0 if pypdf.__version__ == '$($deps.pypdf)' else 1)" *> $null
$have = ($LASTEXITCODE -eq 0)
$ErrorActionPreference = $prev
if (-not $have) {
    Write-Host "Installing the PDF reader (pypdf $($deps.pypdf)) ..."
    & $python -m pip install --disable-pip-version-check --no-warn-script-location -q "pypdf==$($deps.pypdf)"
    if ($LASTEXITCODE -ne 0) { throw "installing pypdf failed" }
}

# Keep Whisper's libraries separate from llama.cpp's namesake DLLs.
$voice = $deps.dictation
$voiceDir = Join-Path $out "dictation"
New-Item -ItemType Directory -Force $voiceDir | Out-Null
$archive = Join-Path $cache "whisper-$($voice.version)-win-x64.zip"
Get-File "https://github.com/ggml-org/whisper.cpp/releases/download/$($voice.version)/whisper-bin-x64.zip" $archive
if ((Get-FileHash -Algorithm SHA256 $archive).Hash -ne $voice.windowsSHA256) { throw "Whisper archive failed verification" }
$voiceTmp = Join-Path $cache "whisper-$($voice.version)-win-x64"
if (-not (Test-Stamp $voiceDir $voice.version) -or -not (Test-Path (Join-Path $voiceDir "whisper-cli.exe"))) {
    Expand-Archive -Path $archive -DestinationPath $voiceTmp -Force
    foreach ($pattern in "whisper-cli.exe", "whisper.dll", "ggml*.dll") {
        Copy-Item -Path (Join-Path $voiceTmp "Release\$pattern") -Destination $voiceDir -Force
    }
    Set-Content (Join-Path $voiceDir ".version") $voice.version
}
$model = Join-Path $cache $voice.model
Get-File "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/$($voice.model)" $model
if ((Get-FileHash -Algorithm SHA256 $model).Hash -ne $voice.modelSHA256) { throw "Voice model failed verification" }
Copy-Item -LiteralPath $model -Destination (Join-Path $voiceDir "model.bin") -Force
Copy-Item -LiteralPath (Join-Path $PSScriptRoot "dictation-LICENSE.txt") -Destination $voiceDir -Force
# Windows PowerShell 5 treats Whisper's startup notices on stderr as errors.
$previousPreference = $ErrorActionPreference
try {
    $ErrorActionPreference = "Continue"
    & (Join-Path $voiceDir "whisper-cli.exe") --help *> $null
} finally {
    $ErrorActionPreference = $previousPreference
}
if ($LASTEXITCODE -ne 0) { throw "The speech reader could not start" }

$size = (Get-ChildItem $out -Recurse -File | Measure-Object Length -Sum).Sum / 1MB
Write-Host ("Bundled dependencies ready in build\deps\windows-amd64 ({0:N0} MB)" -f $size)
