# Builds AAMCloudSetup.exe (windows/amd64, CGO off) with the OAuth client BUILT IN, so that the program needs
# no file next to it on site.
#   -OAuthClient  the Desktop-app client JSON from the Google console (default: tools\cloudsetup\oauth_client.json,
#                 which is not in git). The build FAILS when the file is missing or has no client_id.
#   -OutDir       where to write AAMCloudSetup.exe (default: tools\cloudsetup\dist)
#   -NoEmbed      developer build WITHOUT the client (the exe then needs -oauth-client). Never use it for the kit.
param(
    [string]$OAuthClient = "",
    [string]$OutDir = "",
    [switch]$NoEmbed
)
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
if (-not $OAuthClient) { $OAuthClient = Join-Path $here "oauth_client.json" }
if (-not $OutDir) { $OutDir = Join-Path $here "dist" }
$ld = "-s -w"
if ($NoEmbed) {
    Write-Warning "-NoEmbed: this exe has NO OAuth client. It is for development only."
} else {
    if (-not (Test-Path $OAuthClient)) {
        throw "oauth_client.json not found: $OAuthClient`nThe Cloud Setup exe has the Google OAuth client built in, so the build needs that file. Make the client once (docs\handover\CLOUD_SETUP_TOOL.md, section 2), save the JSON as tools\cloudsetup\oauth_client.json (it is not in git) or give -OAuthClient <file>."
    }
    $j = Get-Content -Raw -Path $OAuthClient | ConvertFrom-Json
    $c = if ($j.installed) { $j.installed } elseif ($j.web) { $j.web } else { $null }
    if (-not $c -or -not $c.client_id) { throw "$OAuthClient has no client_id. Use the JSON of a Desktop app client." }
    $id = [string]$c.client_id
    $sec = [string]$c.client_secret
    if ($id -notmatch '^[A-Za-z0-9._-]+$' -or $sec -notmatch '^[A-Za-z0-9._-]*$') { throw "The client ID or secret has unexpected characters; cannot embed it." }
    $ld = "$ld -X main.embeddedClientID=$id -X main.embeddedClientSecret=$sec"
}
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
Push-Location $here
try {
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    $exe = Join-Path $OutDir "AAMCloudSetup.exe"
    go build -trimpath -ldflags $ld -o $exe .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
    Write-Host "Built $exe$(if ($NoEmbed) { ' (no OAuth client)' } else { ' (OAuth client built in)' })"
} finally { Pop-Location }
