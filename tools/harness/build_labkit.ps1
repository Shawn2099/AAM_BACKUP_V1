# Builds the harness lab kit for a trial-box lane (docs/HARNESS.md): aamsim.exe and aamsim-nasoff.exe
# (-tags sim), the lab build of the product aam.exe (-tags testseams, CGO off, windows/amd64), the pinned
# rclone v1.76.0 and the scenario files. Run from the repo root on the dev PC:
#   .\tools\harness\build_labkit.ps1 [-Out <folder>] [-Rclone <path to rclone.exe>]
# Then copy the folder to the box (e.g. scp -r <Out> innoviztawinserver2016:C:/aam_labkit) and start a lane
# with tools/harness/box_lane.ps1. The kit holds no secrets: aamsim makes the lane's passwords on the box.
param(
    [string]$Out = (Join-Path $env:TEMP 'aam_labkit'),
    [string]$Rclone = ''
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$v2 = Join-Path $repo 'v2'
if (-not $Rclone) {
    $Rclone = Join-Path $v2 'third_party\rclone\v1.76.0\rclone.exe'
    if (-not (Test-Path $Rclone)) {
        # A worktree has no untracked rclone: fall back to the main checkout's copy.
        $main = (git -C $repo worktree list --porcelain | Select-Object -First 1) -replace '^worktree ', ''
        $Rclone = Join-Path $main 'v2\third_party\rclone\v1.76.0\rclone.exe'
    }
}
if (-not (Test-Path $Rclone)) { throw "rclone.exe v1.76.0 not found: pass -Rclone" }
New-Item -ItemType Directory -Force $Out | Out-Null
$env:CGO_ENABLED = '0'; $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
$rev = (git -C $repo rev-parse --short HEAD)
$commit = $rev
if (git -C $repo status --porcelain) { $commit += '-dirty' }
$buildDate = (git -C $repo log -1 --format=%cI).Trim()
Push-Location $v2
try {
    & go build -trimpath -tags sim -o (Join-Path $Out 'aamsim.exe') ./cmd/aamsim
    if ($LASTEXITCODE) { throw 'aamsim build failed' }
    & go build -trimpath -tags sim -o (Join-Path $Out 'aamsim-nasoff.exe') ./cmd/aamsim-nasoff
    if ($LASTEXITCODE) { throw 'aamsim-nasoff build failed' }
    & go build -trimpath -o (Join-Path $Out 'nasprobe.exe') ./cmd/nasprobe
    if ($LASTEXITCODE) { throw 'nasprobe build failed' }
    & go build -trimpath -tags testseams -ldflags "-s -w -X aam/internal/buildinfo.Version=lab-$rev -X aam/internal/buildinfo.Commit=$commit -X aam/internal/buildinfo.BuildDate=$buildDate" -o (Join-Path $Out 'aam.exe') ./cmd/aam
    if ($LASTEXITCODE) { throw 'lab aam build failed' }
} finally { Pop-Location }
Copy-Item $Rclone (Join-Path $Out 'rclone.exe') -Force
Copy-Item (Join-Path $v2 'internal\sim\scenarios\*.toml') $Out -Force
Copy-Item (Join-Path $PSScriptRoot 'box_lane*.ps1') $Out -Force
& (Join-Path $Out 'rclone.exe') version | Select-Object -First 1
"lab kit at $Out (HEAD $rev)"
Get-ChildItem $Out | Format-Table Name, Length
