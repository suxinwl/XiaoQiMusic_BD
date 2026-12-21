param(
    [string]$OutRoot = "",
    [string]$NdkDir = "",
    [int]$ApiLevel = 24,
    [string[]]$Abis = @("arm64-v8a", "armeabi-v7a", "x86_64")
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if (-not $OutRoot) { $OutRoot = Join-Path $RepoRoot "client\android\app\src\main\jniLibs" }
$CoreDir = Join-Path $RepoRoot "core"

if (-not $NdkDir) {
    $sdk = $env:ANDROID_SDK_ROOT
    if (-not $sdk) { $sdk = $env:ANDROID_HOME }
    if (-not $sdk) { $sdk = "D:\tools\android-sdk" }
    $ndkParent = Join-Path $sdk "ndk"
    if (Test-Path $ndkParent) {
        $latest = Get-ChildItem -Path $ndkParent -Directory | Sort-Object Name -Descending | Select-Object -First 1
        if ($latest) { $NdkDir = $latest.FullName }
    }
}
if (-not $NdkDir -or -not (Test-Path $NdkDir)) {
    throw "Android NDK not found. Pass -NdkDir or set ANDROID_SDK_ROOT."
}

$ToolchainBin = Join-Path $NdkDir "toolchains\llvm\prebuilt\windows-x86_64\bin"
if (-not (Test-Path $ToolchainBin)) {
    throw "NDK llvm bin not found at $ToolchainBin"
}

$targets = @{
    "arm64-v8a"   = @{ GOARCH = "arm64"; GOARM = "";  CC = "aarch64-linux-android$ApiLevel-clang.cmd" }
    "armeabi-v7a" = @{ GOARCH = "arm";   GOARM = "7"; CC = "armv7a-linux-androideabi$ApiLevel-clang.cmd" }
    "x86_64"      = @{ GOARCH = "amd64"; GOARM = "";  CC = "x86_64-linux-android$ApiLevel-clang.cmd" }
}

Push-Location $CoreDir
try {
    foreach ($abi in $Abis) {
        $t = $targets[$abi]
        if (-not $t) { throw "Unsupported ABI: $abi" }
        $ccPath = Join-Path $ToolchainBin $t.CC
        if (-not (Test-Path $ccPath)) { throw "Compiler not found: $ccPath" }

        $abiDir = Join-Path $OutRoot $abi
        New-Item -ItemType Directory -Force -Path $abiDir | Out-Null
        $outSo = Join-Path $abiDir "libxiaoqi_core.so"

        $env:CGO_ENABLED = "1"
        $env:GOOS = "android"
        $env:GOARCH = $t.GOARCH
        if ($t.GOARM) { $env:GOARM = $t.GOARM } else { Remove-Item Env:GOARM -ErrorAction SilentlyContinue }
        $env:CC = $ccPath
        # Enable 16KB page alignment for Android 15+ compatibility.
        $env:CGO_LDFLAGS = "-Wl,-z,max-page-size=16384"

        Write-Host "[build-core-android] Compiling $abi -> $outSo ..."
        & go build -trimpath -ldflags "-s -w" -buildmode=c-shared -o $outSo ./bridge
        if ($LASTEXITCODE -ne 0) {
            throw "go build android/$abi failed with exit code $LASTEXITCODE"
        }
        # Remove generated .h next to .so so Gradle doesn't package header files into APK.
        $hdr = Join-Path $abiDir "libxiaoqi_core.h"
        if (Test-Path $hdr) { Remove-Item $hdr -Force }

        $hash = (Get-FileHash -Algorithm SHA256 $outSo).Hash
        $sizeMB = [Math]::Round((Get-Item $outSo).Length / 1MB, 2)
        Write-Host "[build-core-android] OK ($abi): $outSo ($sizeMB MB) SHA256=$hash"
    }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:GOARM, Env:CC, Env:CGO_LDFLAGS -ErrorAction SilentlyContinue
    Pop-Location
}
