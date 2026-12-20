# Build the personal sideload or an x86-64 debug APK for a local emulator.
param([switch]$Emulator, [switch]$Offline)
$ErrorActionPreference = "Stop"
Set-Location (Split-Path $PSScriptRoot -Parent)
$local = Join-Path $HOME "android-toolchain"
if (!$env:JAVA_HOME -and (Test-Path "$local\jdk")) { $env:JAVA_HOME = "$local\jdk" }
if (!$env:ANDROID_HOME -and (Test-Path "$local\sdk")) { $env:ANDROID_HOME = "$local\sdk" }
$env:PATH = "$env:JAVA_HOME\bin;$local\gradle\bin;$env:PATH"
$v = (Get-Content scripts/deps.json -Raw | ConvertFrom-Json).dictation
$cache = "build/.cache"
$stage = "android/app/build/phone"
New-Item -ItemType Directory -Force "$stage/assets","$stage/res/drawable-nodpi","$cache/phone-whisper","dist" | Out-Null
function Get-VerifiedFile($url, $path, $sha) {
    if (!(Test-Path $path)) {
        if ($Offline) { throw "Missing $path" }
        curl.exe -fL --retry 2 -o "$path.part" $url
        if ($LASTEXITCODE -ne 0) { throw "Download failed for $path" }
        Move-Item -LiteralPath "$path.part" -Destination $path
    }
    if ((Get-FileHash $path -Algorithm SHA256).Hash -ne $sha) { throw "Checksum mismatch for $path" }
}
$tar = "$cache/whisper-$($v.version).tar.gz"
Get-VerifiedFile "https://codeload.github.com/ggml-org/whisper.cpp/tar.gz/refs/tags/$($v.version)" $tar $v.sourceSHA256
Get-VerifiedFile "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/$($v.model)" "$cache/$($v.model)" $v.modelSHA256
tar.exe -xzf $tar --strip-components 1 -C "$cache/phone-whisper"
if ($LASTEXITCODE -ne 0) { throw "Couldn't extract Whisper." }
Copy-Item "$cache/$($v.model)" "$stage/assets/speech.bin" -Force
Copy-Item branding/icon.png "$stage/res/drawable-nodpi/openclose.png" -Force
Copy-Item scripts/dictation-LICENSE.txt,LICENSE,THIRD_PARTY_NOTICES.md,EULA.txt "$stage/assets" -Force
Push-Location frontend
try {
    if (!(Test-Path node_modules/.bin/vite.cmd)) {
        npm.cmd ci
        if ($LASTEXITCODE -ne 0) { throw "Install the frontend dependencies first." }
    }
    foreach ($pkg in "react","react-dom","scheduler","marked","dompurify","highlight.js") {
        Copy-Item "node_modules/$pkg/LICENSE" "../$stage/assets/$pkg-LICENSE.txt" -Force
    }
    npx.cmd tsc --noEmit
    if ($LASTEXITCODE -ne 0) { throw "Check the TypeScript errors above." }
    npx.cmd vite build src/mobile --config vite.config.ts --outDir "../../../$stage/web" --emptyOutDir
    if ($LASTEXITCODE -ne 0) { throw "Phone interface build failed." }
} finally { Pop-Location }
$gradleArgs = @("-p","android")
if ($Offline) { $gradleArgs += "--offline" }
if ($Emulator) {
    $gradleArgs += @("-PphoneAbi=x86_64",":app:assembleDebug")
    $variant = "debug"
    $name = "Emulator"
} else {
    # Keep this key and password together privately for future updates.
    if (!(Test-Path android/openclose.jks)) {
        $secret = New-Object byte[] 32
        [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($secret)
        [Convert]::ToBase64String($secret) | Set-Content android/openclose.password -Encoding ASCII
        $env:OPENCLOSE_APK_PASSWORD = (Get-Content android/openclose.password -Raw).Trim()
        keytool.exe -genkeypair -keystore android/openclose.jks -storepass:env OPENCLOSE_APK_PASSWORD -keypass:env OPENCLOSE_APK_PASSWORD -keyalg RSA -keysize 3072 -validity 10000 -alias openclose -dname "CN=OpenClose Personal"
        if ($LASTEXITCODE -ne 0) { throw "Couldn't create the Android signing key." }
    }
    $env:OPENCLOSE_APK_PASSWORD = (Get-Content android/openclose.password -Raw).Trim()
    $gradleArgs += ":app:assembleRelease"
    $variant = "release"
    $name = "OnePlus"
}
try {
    gradle.bat @gradleArgs
    if ($LASTEXITCODE -ne 0) { throw "Android build failed." }
} finally { Remove-Item Env:OPENCLOSE_APK_PASSWORD -ErrorAction SilentlyContinue }
Copy-Item "android/app/build/outputs/apk/$variant/app-$variant.apk" "dist/OpenClose-$name.apk" -Force
Write-Host "Ready in dist/OpenClose-$name.apk"
