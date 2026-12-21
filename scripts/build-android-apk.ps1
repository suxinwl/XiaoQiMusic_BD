param(
    [string]$Version = "1.1.0",
    [string]$OutRoot = "F:\SuxinBuild\Artifacts\XiaoQiMusic_BD",
    [switch]$SkipCoreBuild
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$ClientDir = Join-Path $RepoRoot "client"

$envDir = $env:SUXIN_ENV_DIR
if (-not $envDir) { $envDir = "E:\.ENV" }
$signingJson = Join-Path $envDir "xiaoqi-music-local-signing.json"
if (-not (Test-Path $signingJson) -and -not $env:ANDROID_LOCAL_KEYSTORE_PATH -and -not (Test-Path (Join-Path $ClientDir "android\key.properties"))) {
    throw "Android release signing config missing ($signingJson). Refusing to fall back to debug signing."
}

if (-not $SkipCoreBuild) {
    & (Join-Path $PSScriptRoot "build-core-android.ps1")
    if ($LASTEXITCODE -ne 0) { throw "build-core-android.ps1 failed" }
}

Push-Location $ClientDir
try {
    & flutter build apk --release
    if ($LASTEXITCODE -ne 0) { throw "flutter build apk --release failed" }
} finally {
    Pop-Location
}

$BuiltApk = Join-Path $ClientDir "build\app\outputs\flutter-apk\app-release.apk"
if (-not (Test-Path $BuiltApk)) { throw "Built APK not found: $BuiltApk" }

New-Item -ItemType Directory -Force -Path $OutRoot | Out-Null
$OutApk = Join-Path $OutRoot "XiaoQiMusic_Local_V${Version}.apk"
Copy-Item -Path $BuiltApk -Destination $OutApk -Force

$hash = (Get-FileHash -Algorithm SHA256 $OutApk).Hash
$sizeMB = [Math]::Round((Get-Item $OutApk).Length / 1MB, 2)
Write-Host "[build-android-apk] OK: $OutApk ($sizeMB MB) SHA256=$hash"
