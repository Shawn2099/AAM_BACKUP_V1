# Makes a small FAKE gcloud folder for the support kit tests (build_kit.ps1 -TestGcloudDir, which zips it like Google's
# zip, with the top folder google-cloud-sdk). It has the shape that AAMCloudSetup.exe looks for (lib\gcloud.py and platform\bundledpython\python.exe), the pinned VERSION and a LICENSE.
# Its python.exe is tools\cloudsetup\testtools\fakepython: it answers "gcloud version" and nothing else of use. A kit
# built with it says TEST KIT and can never set up a client.
#   .\tools\support_kit\make_fake_gcloud.ps1 -Out <empty folder>
param([Parameter(Mandatory = $true)][string]$Out)
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent (Split-Path -Parent $here)
$pin = @{}
foreach ($l in Get-Content (Join-Path $root "tools\cloudsetup\gcloud.pin")) { if ($l -match '^([a-z0-9]+)=(.+)$') { $pin[$Matches[1]] = $Matches[2].Trim() } }
New-Item -ItemType Directory -Force -Path (Join-Path $Out "lib"), (Join-Path $Out "platform\bundledpython"), (Join-Path $Out "bin") | Out-Null
Push-Location (Join-Path $root "tools\cloudsetup")
try {
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    go build -trimpath -o (Join-Path $Out "platform\bundledpython\python.exe") ./testtools/fakepython
    if ($LASTEXITCODE -ne 0) { throw "go build of fakepython failed" }
} finally { Pop-Location }
[IO.File]::WriteAllText((Join-Path $Out "lib\gcloud.py"), "# FAKE gcloud of a test kit`n")
[IO.File]::WriteAllText((Join-Path $Out "VERSION"), $pin['version'] + "`n")
[IO.File]::WriteAllText((Join-Path $Out "LICENSE"), "FAKE gcloud of a test kit. Not Google's gcloud.`n")
[IO.File]::WriteAllText((Join-Path $Out "bin\gcloud.cmd"), "@echo FAKE gcloud of a test kit`r`n")
"Fake gcloud: $Out (version $($pin['version']))"
