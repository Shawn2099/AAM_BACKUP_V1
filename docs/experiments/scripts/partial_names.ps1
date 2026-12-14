# partial_names.ps1: how rclone v1.76 names its partial files, and which names the cleanup filter matches
# (docs/experiments/2026-12-04_partial_leftovers.md). Local folders only.
#
#   .\partial_names.ps1 -Rclone <rclone.exe> -Root <empty scratch dir>
#
# Part 1 (determinism): copy one 30 MB file slowly and kill rclone twice; then change the source file's time, and
# then the source root's name, killing each time. Lists the partial names after each kill.
# Part 2 (filter): lists which names `--include "*.{{[0-9a-f]{8}}}.aampartial"` selects, and what
# `rclone delete` does on a missing folder.
param(
    [Parameter(Mandatory)] [string]$Rclone,
    [Parameter(Mandatory)] [string]$Root
)
$ErrorActionPreference = "Continue"
$R = $Rclone

# Part 1
$d = Join-Path $Root "det"
if (Test-Path $d) { Remove-Item -Recurse -Force $d }
New-Item -ItemType Directory "$d\src", "$d\dst" | Out-Null
$buf = New-Object byte[] (1MB)
$fs = [IO.File]::Create("$d\src\a.bin"); for ($i = 0; $i -lt 30; $i++) { $fs.Write($buf, 0, $buf.Length) }; $fs.Close()
function Invoke-KilledCopy([string]$src) {
    $p = Start-Process $R -ArgumentList @("copy", $src, "$d\dst", "--bwlimit", "5M") -PassThru -WindowStyle Hidden
    Start-Sleep 2; Stop-Process -Id $p.Id -Force; $p.WaitForExit()
}
foreach ($k in 1, 2) { Invoke-KilledCopy "$d\src"; "try $k :"; Get-ChildItem "$d\dst" | ForEach-Object Name }
(Get-Item "$d\src\a.bin").LastWriteTime = (Get-Date).AddDays(-1)
Invoke-KilledCopy "$d\src"; "after modtime change:"; Get-ChildItem "$d\dst" | ForEach-Object Name
Rename-Item "$d\src" "$d\src2"
Invoke-KilledCopy "$d\src2"; "after src root rename:"; Get-ChildItem "$d\dst" | ForEach-Object Name

# Part 2
$f = Join-Path $Root "flt"
if (Test-Path $f) { Remove-Item -Recurse -Force $f }
New-Item -ItemType Directory "$f\sub" | Out-Null
"a.bin.896cbb0e.aampartial", "sub\Ledger Nov.pdf.1e051f76.aampartial", "x.aampartial", "y.1234567.aampartial",
"z.123456789.aampartial", "w.ABCDEF01.aampartial", "v.896cbb0e.partial", "real.partial", "q.896cbb0e.aampartial.txt",
"p.896cbb0g.aampartial", ".896cbb0e.aampartial" | ForEach-Object { Set-Content -Encoding ascii "$f\$_" "x" }
"--- all names:"; & $R lsf -R --files-only $f 2>$null
"--- selected by the cleanup filter:"; & $R lsf -R --files-only $f --include "*.{{[0-9a-f]{8}}}.aampartial" 2>$null
"--- rclone delete on a missing folder (retries 1):"
& $R delete "$f\nonexist" --include "*.{{[0-9a-f]{8}}}.aampartial" --retries 1 --retries-sleep 1s 2>&1 | ForEach-Object { "$_" }
"exit $LASTEXITCODE"
