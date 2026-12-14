# Builds AAMCloudSetup.exe (windows/amd64, CGO off). The program has no Google sign-in ID built in: it signs in with
# Google's own gcloud tool, which the support kit carries in its gcloud folder (P309). The pinned gcloud version is in
# gcloud.pin, which is built into the exe (AAMCloudSetup.exe -check compares it with the gcloud folder).
#   -OutDir   where to write AAMCloudSetup.exe (default: tools\cloudsetup\dist)
param(
    [string]$OutDir = ""
)
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
if (-not $OutDir) { $OutDir = Join-Path $here "dist" }
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
Push-Location $here
try {
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    $exe = Join-Path $OutDir "AAMCloudSetup.exe"
    go build -trimpath -ldflags "-s -w" -o $exe .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
    Write-Host "Built $exe"
} finally { Pop-Location }
