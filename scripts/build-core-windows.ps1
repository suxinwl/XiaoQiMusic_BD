param(
    [string]$OutDir = "",
    [string]$CC = "gcc"
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if (-not $OutDir) { $OutDir = Join-Path $RepoRoot "client\windows\native" }
$CoreDir = Join-Path $RepoRoot "core"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$OutDll = Join-Path $OutDir "xiaoqi_core.dll"

Push-Location $CoreDir
try {
    $env:CGO_ENABLED = "1"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $env:CC = $CC
    Write-Host "[build-core-windows] Compiling $OutDll ..."
    & go build -trimpath -ldflags "-s -w" -buildmode=c-shared -o $OutDll ./bridge
    if ($LASTEXITCODE -ne 0) {
        throw "go build windows c-shared failed with exit code $LASTEXITCODE"
    }
    $hash = (Get-FileHash -Algorithm SHA256 $OutDll).Hash
    $sizeMB = [Math]::Round((Get-Item $OutDll).Length / 1MB, 2)
    Write-Host "[build-core-windows] OK: $OutDll ($sizeMB MB) SHA256=$hash"
} finally {
    Pop-Location
}
