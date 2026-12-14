# partial_leftovers.ps1: reproduce the NAS "Couldn't move into backup dir" error after a killed sync
# (docs/experiments/2026-12-04_partial_leftovers.md). Local folders only; never the trial box.
#
#   .\partial_leftovers.ps1 -Rclone <rclone.exe> -Root <empty scratch dir> [-Suffix .partial] [-PreClean]
#
# 1. makes src with a few large files (plus a real file named "real.partial"), dst main, dst _versions;
# 2. starts the product's NAS sync argv (BuildTransfer, KindSMB) with --bwlimit so it is slow;
# 3. kills rclone once partial files exist in dst (the power cut);
# 4. changes one source file (so dst has a file that will go to the backup dir) and reruns the same sync;
# 5. prints the rerun's exit code, its ERROR lines and the trees of main and _versions.
param(
    [Parameter(Mandatory)] [string]$Rclone,
    [Parameter(Mandatory)] [string]$Root,
    [string]$Suffix = "",       # empty: rclone's default (.partial); else --partial-suffix <Suffix>
    [string]$RerunSuffix = "",  # suffix for the rerun only (old .partial leftovers + new suffix); default: $Suffix
    [switch]$PreClean,          # rclone delete of *.<8hex><Suffix> leftovers under dst before the rerun (the fix)
    [int]$SizeMB = 40,
    [string]$BwLimit = "20M"
)
$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force $Root | Out-Null
$src = Join-Path $Root "src"; $dst = Join-Path $Root "main"; $ver = Join-Path $Root "_versions"; $run = Join-Path $Root "run"
foreach ($d in $src, $dst, $ver, $run) { if (Test-Path $d) { Remove-Item -Recurse -Force $d }; New-Item -ItemType Directory $d | Out-Null }

# Source: large files in two folders, as in the trial box (a PDF and a Tally folder).
New-Item -ItemType Directory (Join-Path $src "Tally\Data\10000") | Out-Null
$buf = New-Object byte[] (1MB); (New-Object Random 7).NextBytes($buf)
function New-Big([string]$path, [int]$mb) {
    $fs = [IO.File]::Create($path); try { for ($i = 0; $i -lt $mb; $i++) { $fs.Write($buf, 0, $buf.Length) } } finally { $fs.Close() }
}
New-Big (Join-Path $src "Ledger Nov.pdf") $SizeMB
New-Big (Join-Path $src "Tally\Data\10000\LinkMgr.900") $SizeMB
New-Big (Join-Path $src "big3.bin") $SizeMB
New-Big (Join-Path $src "big4.bin") $SizeMB
Set-Content -Encoding ascii (Join-Path $src "real.partial") "a client file whose name ends in .partial"
Set-Content -Encoding ascii (Join-Path $src "small.txt") "v1"

function Get-Argv([string]$step, [string]$stamp, [string]$sfx) {
    $a = @("sync", $src, $dst, "--max-duration", "3600s", "--cutoff-mode", "SOFT",
        "--transfers", "4", "--track-renames", "--delete-after", "--create-empty-src-dirs",
        "--backup-dir", (Join-Path $ver $stamp), "--bwlimit", $BwLimit,
        "--use-json-log", "--log-file", (Join-Path $run "$step.rclone.jsonl"), "--log-level", "INFO",
        "--stats", "1m", "--stats-log-level", "NOTICE",
        "--retries", "1", "--retries-sleep", "5s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s",
        "--skip-links", "--exclude", "/.AAM_TARGET_MOUNTED", "--exclude", "~$*", "--exclude", "~WRL*.tmp",
        "--exclude", "Thumbs.db", "--exclude", "desktop.ini", "--ignore-case", "--ignore-case-sync", "--checkers", "4")
    if ($sfx -ne "") { $a += @("--partial-suffix", $sfx) }
    return $a
}

# Night 1: start, wait for partials in dst, kill.
$p = Start-Process -FilePath $Rclone -ArgumentList (Get-Argv "transfer1" "n1" $Suffix) -PassThru -WindowStyle Hidden
$deadline = (Get-Date).AddSeconds(60)
$pat = if ($Suffix -ne "") { "*$Suffix" } else { "*.partial" }
do { Start-Sleep -Milliseconds 300; $parts = @(Get-ChildItem -Recurse -File $dst -Filter $pat -ErrorAction SilentlyContinue | Where-Object Name -ne "real.partial") }
while ($parts.Count -lt 2 -and (Get-Date) -lt $deadline -and -not $p.HasExited)
Start-Sleep -Seconds 1
Stop-Process -Id $p.Id -Force
$p.WaitForExit()
Write-Output "=== after kill: dst files"
Get-ChildItem -Recurse -File $dst | ForEach-Object { "{0}  {1}" -f $_.Length, $_.FullName.Substring($dst.Length) }

# Night 2: one source file changed; optional pre-clean; rerun the same argv.
Set-Content -Encoding ascii (Join-Path $src "small.txt") "v2"
if ($RerunSuffix -eq "") { $RerunSuffix = $Suffix }
$ErrorActionPreference = "Continue"  # rclone writes INFO lines to stderr before its log file opens
if ($PreClean) {
    # The product's cleanup (rclone.BuildPartialCleanup): rclone's own delete with a regex include filter.
    $cs = if ($RerunSuffix -ne "") { $RerunSuffix } else { ".partial" }
    & $Rclone delete $dst --include ("*.{{[0-9a-f]{8}}}" + $cs) --use-json-log --log-file (Join-Path $run "partials.rclone.jsonl") --log-level INFO --retries 1 --retries-sleep 5s 2>$null
    Write-Output "=== preclean exit code: $LASTEXITCODE"
    Get-Content (Join-Path $run "partials.rclone.jsonl") | ForEach-Object { $j = $_ | ConvertFrom-Json; "preclean {0} {1} {2}" -f $j.level, $j.object, $j.msg }
}
& $Rclone @(Get-Argv "transfer2" "n2" $RerunSuffix) 2>$null
$code = $LASTEXITCODE
Write-Output "=== rerun exit code: $code"
Write-Output "=== rerun ERROR lines"
Get-Content (Join-Path $run "transfer2.rclone.jsonl") | Where-Object { $_ -match '"level":"error"' } | ForEach-Object { ($_ | ConvertFrom-Json).msg }
Write-Output "=== dst main after rerun"
Get-ChildItem -Recurse -File $dst | ForEach-Object { "{0}  {1}" -f $_.Length, $_.FullName.Substring($dst.Length) }
Write-Output "=== _versions after rerun"
Get-ChildItem -Recurse -File $ver | ForEach-Object { "{0}  {1}" -f $_.Length, $_.FullName.Substring($ver.Length) }
