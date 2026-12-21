param(
    [string]$Version = "1.0.0",
    [string]$OutRoot = "F:\SuxinBuild\Artifacts\XiaoQiMusic_BD",
    [switch]$SkipCoreBuild
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$ClientDir = Join-Path $RepoRoot "client"

if (-not $SkipCoreBuild) {
    & (Join-Path $PSScriptRoot "build-core-windows.ps1")
    if ($LASTEXITCODE -ne 0) { throw "build-core-windows.ps1 failed" }
}

Push-Location $ClientDir
try {
    & flutter build windows --release
    if ($LASTEXITCODE -ne 0) { throw "flutter build windows --release failed" }
} finally {
    Pop-Location
}

$ReleaseDir = Join-Path $ClientDir "build\windows\x64\runner\Release"
$ExePath = Join-Path $ReleaseDir "xiaoqi_music_local.exe"
$CoreDll = Join-Path $ReleaseDir "xiaoqi_core.dll"
if (-not (Test-Path $ExePath)) { throw "Missing built exe: $ExePath" }
if (-not (Test-Path $CoreDll)) { throw "Missing bundled xiaoqi_core.dll: $CoreDll" }

New-Item -ItemType Directory -Force -Path $OutRoot | Out-Null
$ZipPath = Join-Path $OutRoot "XiaoQiMusic_Local_V${Version}_win_x64.zip"
if (Test-Path $ZipPath) { Remove-Item $ZipPath -Force }
Compress-Archive -Path (Join-Path $ReleaseDir "*") -DestinationPath $ZipPath -CompressionLevel Optimal

$hash = (Get-FileHash -Algorithm SHA256 $ZipPath).Hash
$sizeMB = [Math]::Round((Get-Item $ZipPath).Length / 1MB, 2)
Write-Host "[build-windows-app] OK: $ZipPath ($sizeMB MB) SHA256=$hash"
