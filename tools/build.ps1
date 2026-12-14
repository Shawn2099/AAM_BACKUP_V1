param(
    [Parameter(Mandatory = $true)]
    [string]$Version,
    [string]$OutDir = "dist",
    # Also build the Inno Setup installer dist\AAMBackupSetup-<version>.exe (needs Inno Setup 6).
    [switch]$Installer
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root $OutDir
New-Item -ItemType Directory -Force -Path $dist | Out-Null

# Verify pinned rclone.exe exists.
$rclone = Join-Path $root "v2\third_party\rclone\v1.76.1\rclone.exe"
if (-not (Test-Path $rclone)) { throw "Pinned rclone.exe not found: $rclone" }
$hash = (Get-FileHash $rclone -Algorithm SHA256).Hash
"rclone.exe SHA256: $hash"

# Version stamp, taken before the licence file is regenerated (it is tracked): short commit, "-dirty" when the
# worktree has changes, and the commit date. `aam version` prints both.
$commit = (git -C $root rev-parse --short HEAD).Trim()
# Untracked files do not change the build (tracked sources only), so they do not make it "dirty".
if (git -C $root status --porcelain --untracked-files=no) { $commit += "-dirty" }
$buildDate = (git -C $root log -1 --format=%cI).Trim()

# Generate THIRD_PARTY_LICENSES.txt
& (Join-Path $PSScriptRoot "gen-licenses.ps1") -OutFile (Join-Path $dist "THIRD_PARTY_LICENSES.txt")

# Build aam.exe for windows/amd64
Push-Location (Join-Path $root "v2")
try {
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $env:CGO_ENABLED = "0"
    $ldflags = "-s -w -X aam/internal/buildinfo.Version=$Version -X aam/internal/buildinfo.Commit=$commit -X aam/internal/buildinfo.BuildDate=$buildDate"
    & go build -trimpath -ldflags $ldflags -o (Join-Path $dist "aam.exe") ./cmd/aam
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}
"Built $(Join-Path $dist 'aam.exe')"

if (-not $Installer) { return }

# Find ISCC.exe: per-user install, machine-wide installs, then PATH.
$candidates = @(
    (Join-Path $env:LOCALAPPDATA "Programs\Inno Setup 6\ISCC.exe"),
    (Join-Path ${env:ProgramFiles(x86)} "Inno Setup 6\ISCC.exe"),
    (Join-Path $env:ProgramFiles "Inno Setup 6\ISCC.exe")
)
$iscc = $candidates | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1
if (-not $iscc) {
    $cmd = Get-Command ISCC.exe -ErrorAction SilentlyContinue
    if ($cmd) { $iscc = $cmd.Source }
}
if (-not $iscc) {
    throw "ISCC.exe (Inno Setup 6) not found. Looked in: $($candidates -join '; ') and PATH. Install Inno Setup 6 from https://jrsoftware.org/isdl.php"
}
"ISCC: $iscc"

$iss = Join-Path $root "v2\installer\aam.iss"
$setupName = "AAMBackupSetup-$Version"
& $iscc /Q "/DMyAppVersion=$Version" "/DDistDir=$dist" "/O$dist" "/F$setupName" $iss
if ($LASTEXITCODE -ne 0) { throw "ISCC failed (exit $LASTEXITCODE)" }
$setup = Join-Path $dist "$setupName.exe"
if (-not (Test-Path $setup)) { throw "Installer not found after ISCC: $setup" }
"Built $setup"
"Installer SHA256: $((Get-FileHash $setup -Algorithm SHA256).Hash)"
