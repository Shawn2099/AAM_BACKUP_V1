# partial_midfail.ps1: does rclone v1.76 remove its partial file when a transfer fails in the middle and rclone
# exits by itself (no kill)? (docs/experiments/2026-12-04_partial_leftovers.md). Local folders only.
#
#   .\partial_midfail.ps1 -Rclone <rclone.exe> -Root <empty scratch dir>
#
# A 40 MB source file has a byte-range lock at 20 MB (as an application holding part of a file locked does), so
# rclone's read fails mid-file. Prints rclone's last lines, its exit code and what is left in the destination.
param(
    [Parameter(Mandatory)] [string]$Rclone,
    [Parameter(Mandatory)] [string]$Root
)
$ErrorActionPreference = "Continue"
$d = Join-Path $Root "midfail"
if (Test-Path $d) { Remove-Item -Recurse -Force $d }
New-Item -ItemType Directory "$d\src", "$d\dst" | Out-Null
$buf = New-Object byte[] (1MB)
$fs = [IO.File]::Create("$d\src\big.bin"); for ($i = 0; $i -lt 40; $i++) { $fs.Write($buf, 0, $buf.Length) }; $fs.Close()
$h = [IO.File]::Open("$d\src\big.bin", 'Open', 'ReadWrite', 'ReadWrite'); $h.Lock(20MB, 1MB)
try {
    & $Rclone sync "$d\src" "$d\dst" --partial-suffix .aampartial --retries 1 --low-level-retries 1 --bwlimit 20M 2>&1 |
        ForEach-Object { "$_" } | Select-Object -Last 6
    "exit $LASTEXITCODE"
} finally { $h.Unlock(20MB, 1MB); $h.Close() }
"dst (empty means the partial was removed):"
Get-ChildItem -Force "$d\dst" | ForEach-Object { "{0} {1}" -f $_.Length, $_.Name }
