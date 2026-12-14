# Builds dist\AAMCloudSetup.exe (windows/amd64, CGO off). Run from anywhere.
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
Push-Location $here
try {
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    go build -trimpath -ldflags '-s -w' -o dist\AAMCloudSetup.exe .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
    Write-Host "Built $here\dist\AAMCloudSetup.exe"
} finally { Pop-Location }
