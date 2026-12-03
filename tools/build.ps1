param(
    [string]$Version = "2.0.0",
    [string]$OutDir = "dist"
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root $OutDir
New-Item -ItemType Directory -Force -Path $dist | Out-Null

# Verify pinned rclone.exe exists.
$rclone = Join-Path $root "v2\third_party\rclone\v1.76.0\rclone.exe"
if (-not (Test-Path $rclone)) { throw "Pinned rclone.exe not found: $rclone" }
$hash = (Get-FileHash $rclone -Algorithm SHA256).Hash
"rclone.exe SHA256: $hash"

# Generate THIRD_PARTY_LICENSES.txt
& (Join-Path $PSScriptRoot "gen-licenses.ps1") -OutFile (Join-Path $dist "THIRD_PARTY_LICENSES.txt")

# Build aam.exe for windows/amd64
Push-Location (Join-Path $root "v2")
try {
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $env:CGO_ENABLED = "0"
    $ldflags = "-s -w -X aam/internal/buildinfo.Version=$Version"
    & go build -trimpath -ldflags $ldflags -o (Join-Path $dist "aam.exe") ./cmd/aam
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}
"Built $(Join-Path $dist 'aam.exe')"
