# t08_cloud_timing.ps1 - generated test data set and timed real upload to the trial bucket prefix (not the client's).
# Purpose: first real GCS timing (rows 8 and 12): GB per hour, so a budget-stop night can be estimated. Also the data
# set that t05 (kill mid backup) and t08b (cloud blocked) use.
# Design: FEW big files (default 6 files x 1 GB = 6 GB), because deleting them later must stay under the deletion guard
# floor (20 files, config guards.min_delete_floor_files), so no AAM-DEL-01 is raised. The files are zero-filled with a
# random 4 KB head each (fsutil file createnew), unique names, so rclone transfers every byte.
# Where: <source>\<newest FY folder>\_T21_testdata\<set>\ (inside the trial source, so the nightly picks it up too).
# Preconditions: 2.1 installed; free space on the source drive >= size + 2 GB; free space on the NAS destination >= size
#   + 10 GB (guard floor 5 GiB); cloud and NAS were SUCCESS last night; time 09:00-16:00; no RUNNING row.
# Actions: Generate | Run | Report | Cleanup (each needs -Confirm).
#   Run     queues `aam run backup --target cloud`, polls until the run ends, writes timing (wall clock, GB/h, MiB/s).
#   Cleanup removes _T21_testdata (only that folder), then you MUST run -Action Propagate so cloud and NAS mirror the
#           deletion (the files go to the NAS _versions folder and to old bucket versions) BEFORE 18:00.
#   Propagate runs a manual nas and a manual cloud backup and waits for both.
param([Parameter(Mandatory)][ValidateSet('Generate', 'Run', 'Report', 'Cleanup', 'Propagate')][string]$Action,
      [string]$Set = 'set1', [int]$Files = 6, [int]$FileMB = 1024, [string]$Target = 'cloud', [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $Confirm.IsPresent) { return }
$cfg = Get-T21Cfg
$fy = Get-ChildItem -LiteralPath $cfg.SourcePath -Directory | Where-Object { $_.Name -match '^FY\d\d-\d\d$' } | Sort-Object Name | Select-Object -Last 1
if (-not $fy) { throw "No FYnn-nn folder under $($cfg.SourcePath)." }
$tdRoot = Assert-T21NotProd (Join-Path $fy.FullName '_T21_testdata')
$dir = Join-Path $tdRoot $Set
New-T21Evidence -Test "cloud_$($Action.ToLower())_$Set" | Out-Null
function Invoke-TimedRun {
    param([string]$T)
    $t0 = Get-Date
    if (Test-T21RunActive) { throw 'A run is active or queued.' }
    if (-not (Start-T21Run $T)) { throw "aam refused the $T run (see log)." }
    [void](Wait-T21RunEnd -AppearSeconds 180 -MaxMinutes 360)
    $t1 = Get-Date
    return @{ Start = $t0; End = $t1 }
}
switch ($Action) {
  'Generate' {
    if (-not (Show-T21Plan "Generate $Files x $FileMB MB under $dir" @('Check free space.', 'fsutil file createnew per file, random 4 KB head.') $Confirm)) { return }
    $need = [int64]$Files * $FileMB * 1MB + 2GB
    if ((Get-PSDrive -Name $fy.FullName.Substring(0, 1)).Free -lt $need) { throw 'Not enough free space on the source drive.' }
    New-Item -ItemType Directory -Force $dir | Out-Null
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    1..$Files | ForEach-Object {
        $p = Join-Path $dir ("T21_{0}_{1:00}.bin" -f $Set, $_)
        $f = Invoke-T21Native -Exe 'fsutil.exe' -ArgList @('file', 'createnew', $p, "$([int64]$FileMB * 1MB)"); if ($f.Exit -ne 0) { throw "fsutil failed: $($f.Out)" }
        $h = New-Object byte[] 4096; $rng.GetBytes($h)
        $fs = [IO.File]::Open($p, 'Open', 'Write'); $fs.Write($h, 0, $h.Length); $fs.Close()
    }
    $tot = (Get-ChildItem $dir -Recurse -File | Measure-Object Length -Sum).Sum
    Write-T21Log ("generated {0} files, {1:N2} GB at {2}" -f $Files, ($tot / 1GB), $dir)
  }
  'Run' {
    if (-not (Show-T21Plan "Timed $Target backup of $Set" @("aam run backup --target $Target", 'poll until no run is active (max 6 h)', 'write timing and snapshot') $Confirm)) { return }
    Write-T21Log "cloud bwlimit/schedule in config: $((Select-String -InputObject $cfg.Raw -Pattern 'bwlimit.*' -AllMatches).Matches.Value -join ' ; ')"
    $r = Invoke-TimedRun $Target
    $bytes = (Get-ChildItem $dir -Recurse -File -ErrorAction SilentlyContinue | Measure-Object Length -Sum).Sum
    $sec = ($r.End - $r.Start).TotalSeconds
    Write-T21Log ("{0} run wall clock {1:N1} min for {2:N2} GB -> {3:N2} GB/h, {4:N1} MiB/s (includes ~1 min start delay and the rest of the tree's compare)" -f $Target, ($sec / 60), ($bytes / 1GB), (($bytes / 1GB) / ($sec / 3600)), (($bytes / 1MB) / $sec))
    Save-T21Snapshot -Label "after_$Target" -Doctor | Out-Null
    Write-Host 'Estimate a client night: GB per hour x the run budget (cloud_max_hours, default 7 h of window) = GB per night; 366 GB / that = nights for the first upload.'
  }
  'Report' {
    if (-not (Show-T21Plan 'Read-only report' @('Size of the prefix in the bucket from the evidence dumps (see snapshots).') $Confirm)) { return }
    Save-T21Snapshot -Label 'report' | Out-Null
  }
  'Cleanup' {
    if (-not (Show-T21Plan 'Remove the generated data from the source' @("Remove $tdRoot (a _T21_ folder, ours) - $Files files or fewer, below the deletion floor.", 'Then run -Action Propagate before 18:00.') $Confirm)) { return }
    $n = @(Get-ChildItem $tdRoot -Recurse -File -ErrorAction SilentlyContinue).Count
    if ($n -gt 18) { throw "$n files: above the safe size for the deletion guard floor (20). Stop." }
    Remove-T21Item $tdRoot -Recurse
    Write-T21Log "removed $tdRoot ($n files). Next: -Action Propagate"
  }
  'Propagate' {
    if (-not (Show-T21Plan 'Mirror the deletion to NAS and cloud' @('manual nas run, then manual cloud run; wait for both.') $Confirm)) { return }
    foreach ($t in 'nas', 'cloud') { $r = Invoke-TimedRun $t; Write-T21Log ("{0} propagate run took {1:N1} min" -f $t, (($r.End - $r.Start).TotalMinutes)) }
    Save-T21Snapshot -Label 'propagated' -Doctor | Out-Null
    Write-Host 'PASS: both runs SUCCESS; no AAM-DEL-01; bucket prefix and NAS no longer hold _T21_testdata (old copies sit in _versions / old versions).'
  }
}
