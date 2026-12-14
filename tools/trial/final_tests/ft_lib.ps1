# Shared helpers for the 2.1.1 final tests on the trial box (restore, Defender, scale). Windows PowerShell 5.1.
# Dot-source it. Reuses upgrade_common.ps1 (Invoke-UpgExe, Get-UpgDbRows). Nothing here deletes evidence.
. (Join-Path $PSScriptRoot 'upgrade_common.ps1')
$script:Aam = 'C:\Program Files\AAM Backup\aam.exe'
$script:DataRoot = 'C:\ProgramData\AAM'
$script:Python = 'C:\Program Files\Python312\python.exe'
$script:EvidDir = $null

function Initialize-Evidence([string]$Path) {
    New-Item -ItemType Directory -Force $Path | Out-Null
    $script:EvidDir = $Path
}
function Write-Log([string]$Msg, [string]$File = 'log.txt') {
    $line = '{0} {1}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $Msg
    Add-Content -LiteralPath (Join-Path $script:EvidDir $File) -Value $line -Encoding UTF8
    Write-Host $line
}
function Get-Runs([int]$N = 10) {
    $rows = Get-UpgDbRows -DataRoot $script:DataRoot -Into (Join-Path $script:EvidDir 'dbcopies') -Python $script:Python -Query 'runs' -Extra @("$N")
    return $rows
}
function Get-Incidents {
    return (Get-UpgDbRows -DataRoot $script:DataRoot -Into (Join-Path $script:EvidDir 'dbcopies') -Python $script:Python -Query 'incidents')
}
# Compare-Trees: SHA256 of every file in Ref against Other (same relative paths). Returns counts and writes a TSV.
function Compare-Trees {
    param([string]$Ref, [string]$Other, [string]$Report)
    $refPre = '\\?\' + $Ref.TrimEnd('\'); $othPre = '\\?\' + $Other.TrimEnd('\')
    $rf = @{}; Get-ChildItem -LiteralPath $refPre -Recurse -File -Force | ForEach-Object { $rf[$_.FullName.Substring($refPre.Length).TrimStart('\')] = $_ }
    $of = @{}; Get-ChildItem -LiteralPath $othPre -Recurse -File -Force | ForEach-Object { $of[$_.FullName.Substring($othPre.Length).TrimStart('\')] = $_ }
    $same = 0; $diff = New-Object System.Collections.ArrayList; $missing = New-Object System.Collections.ArrayList; $extra = New-Object System.Collections.ArrayList
    foreach ($k in $rf.Keys) {
        if (-not $of.ContainsKey($k)) { [void]$missing.Add($k); continue }
        $h1 = (Get-FileHash -LiteralPath $rf[$k].FullName -Algorithm SHA256).Hash
        $h2 = (Get-FileHash -LiteralPath $of[$k].FullName -Algorithm SHA256).Hash
        if ($h1 -eq $h2) { $same++ } else { [void]$diff.Add($k) }
    }
    foreach ($k in $of.Keys) { if (-not $rf.ContainsKey($k)) { [void]$extra.Add($k) } }
    $out = New-Object System.Collections.ArrayList
    [void]$out.Add("kind`tpath`tref_mtime`tother_mtime")
    foreach ($k in $diff) { [void]$out.Add("DIFFERENT`t$k`t$($rf[$k].LastWriteTime.ToString('s'))`t$($of[$k].LastWriteTime.ToString('s'))") }
    foreach ($k in $missing) { [void]$out.Add("MISSING_IN_COPY`t$k`t$($rf[$k].LastWriteTime.ToString('s'))`t") }
    foreach ($k in $extra) { [void]$out.Add("EXTRA_IN_COPY`t$k`t`t$($of[$k].LastWriteTime.ToString('s'))") }
    Set-Content -LiteralPath $Report -Value $out -Encoding UTF8
    return [pscustomobject]@{ RefCount = $rf.Count; OtherCount = $of.Count; Same = $same; Different = $diff.Count; Missing = $missing.Count; Extra = $extra.Count; Report = $Report }
}
function Get-TreeSize([string]$Path) {
    $m = Get-ChildItem -LiteralPath ('\\?\' + $Path) -Recurse -File -Force -ErrorAction SilentlyContinue | Measure-Object Length -Sum
    return [pscustomobject]@{ Files = $m.Count; Bytes = [int64]$m.Sum }
}
# Sample-Procs: one CSV line per call for aam.exe and rclone.exe (cpu seconds, working set, private bytes).
function Sample-Procs([string]$Csv) {
    if (-not (Test-Path $Csv)) { Add-Content $Csv 'time,name,pid,cpu_s,ws_mb,priv_mb,threads' }
    $t = Get-Date -Format 'HH:mm:ss'
    Get-Process aam, rclone, MsMpEng -ErrorAction SilentlyContinue | ForEach-Object {
        Add-Content $Csv ('{0},{1},{2},{3:N1},{4:N0},{5:N0},{6}' -f $t, $_.Name, $_.Id, $_.CPU, ($_.WorkingSet64 / 1MB), ($_.PrivateMemorySize64 / 1MB), $_.Threads.Count)
    }
}

# Invoke-AamRun: Run Backup Now by the CLI (`aam run backup --target <t>`). With the service running the CLI only queues the
# row; the service starts it within about a minute. So this waits for the row to end (database copy, read only) and
# samples aam.exe and rclone.exe once a second meanwhile. Returns the row, its run time from started_at to ended_at,
# the queue wait, the peaks per process and the run.jsonl summary line.
function Invoke-AamRun {
    param([string]$Target, [string]$Tag, [int]$MaxMinutes = 240, [string]$Job = 'backup')
    $csv = Join-Path $script:EvidDir "procs_$Tag.csv"
    $args1 = if ($Job -eq 'backup') { @('run', 'backup', '--target', $Target) } else { @('run', $Job, '--target', $Target) }
    $t0 = Get-Date
    $r = Invoke-UpgExe -File $script:Aam -ArgList $args1 -TimeoutSec 120
    Set-Content -LiteralPath (Join-Path $script:EvidDir "aamrun_$Tag.out") -Value ("# aam " + ($args1 -join ' ') + "`r`n# exit $($r.Exit)`r`n" + $r.Out) -Encoding UTF8
    if ($r.Exit -ne 0 -or $r.Out -notmatch 'first row (\d+)') { return [pscustomobject]@{ Exit = $r.Exit; Out = $r.Out; Row = $null } }
    $id = [int]$Matches[1]
    $row = $null; $lastPoll = Get-Date '2000-01-01'
    while (((Get-Date) - $t0).TotalMinutes -lt $MaxMinutes) {
        Sample-Procs $csv
        if (((Get-Date) - $lastPoll).TotalSeconds -ge 3) {
            $lastPoll = Get-Date
            $rows = Get-UpgDbRows -DataRoot $script:DataRoot -Into (Join-Path $script:EvidDir 'dbcopies') -Python $script:Python -Query 'run' -Extra @("$id")
            if ($rows -and $rows.Count -eq 1) { $row = $rows[0]; if ($row.status -notin @('QUEUED', 'RUNNING')) { break } }
        }
        Start-Sleep -Milliseconds 1000
    }
    $peak = @{}
    if (Test-Path $csv) {
        Import-Csv $csv | Group-Object name | ForEach-Object {
            $g = $_.Group
            $peak[$_.Name] = [pscustomobject]@{ peak_ws_mb = ($g | ForEach-Object { [double]$_.ws_mb } | Measure-Object -Maximum).Maximum; peak_priv_mb = ($g | ForEach-Object { [double]$_.priv_mb } | Measure-Object -Maximum).Maximum; cpu_s_start = [double]$g[0].cpu_s; cpu_s_end = [double]$g[-1].cpu_s; samples = $g.Count }
        }
    }
    $dur = $null; $wait = $null
    if ($row -and $row.started_at -and $row.ended_at) { $dur = [math]::Round(([datetimeoffset]$row.ended_at - [datetimeoffset]$row.started_at).TotalSeconds, 1); $wait = [math]::Round(([datetimeoffset]$row.started_at - [datetimeoffset]$row.enqueued_at).TotalSeconds, 1) }
    $sum = ''
    $dirs = Get-ChildItem (Join-Path $script:DataRoot 'run_logs') -Recurse -Directory -Filter "*_$id" -ErrorAction SilentlyContinue | Select-Object -Last 1
    if ($dirs -and (Test-Path (Join-Path $dirs.FullName 'run.jsonl'))) { $sum = (Get-Content (Join-Path $dirs.FullName 'run.jsonl') | Select-Object -Last 1) }
    return [pscustomobject]@{ Exit = $r.Exit; Row = $row; RowId = $id; RunSeconds = $dur; QueueWaitSeconds = $wait; Peak = $peak; RunSummary = $sum; RunLogDir = $(if ($dirs) { $dirs.FullName } else { '' }) }
}

# Invoke-DbQuery: a read-only SELECT on a fresh copy of aam.db; returns the text (tab separated, header first).
function Invoke-DbQuery([string]$Sql) {
    for ($i = 0; $i -lt 3; $i++) {
        $copy = Copy-UpgDb $script:DataRoot (Join-Path $script:EvidDir 'dbcopies')
        $r = Invoke-UpgExe -File $script:Python -ArgList @('-I', (Join-Path $PSScriptRoot 'ft_dbq.py'), $copy, $Sql) -TimeoutSec 60
        if ($r.Exit -eq 0) { return $r.Out }
        Start-Sleep 2
    }
    return "DBERROR $($r.Out)"
}
