param(
    [string]$OutFile = "dist\THIRD_PARTY_LICENSES.txt"
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location (Join-Path $root "v2")
try {
    $mods = & go list -m -f '{{.Path}} {{.Version}}' all
    if ($LASTEXITCODE -ne 0) { throw "go list -m all failed" }
} finally {
    Pop-Location
}
$dir = Split-Path -Parent $OutFile
if ($dir) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }
$lines = @(
    "AAM Backup - Third-Party Components",
    "Generated: $(Get-Date -Format 'yyyy-MM-dd')",
    "",
    "Bundled external binary:",
    "- rclone v1.76.0 (MIT License) - https://rclone.org/",
    "",
    "Go module dependencies:"
) + ($mods | ForEach-Object { "- $_" })
Set-Content -Path $OutFile -Value $lines -Encoding UTF8
"Wrote $OutFile"
