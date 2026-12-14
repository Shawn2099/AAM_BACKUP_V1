# Night-7 upgrade rehearsal on the trial box, on a LAB instance (P216, G6, V1_READINESS gap 2). Run ON THE BOX,
# elevated, from a folder that also holds upgrade_common.ps1 and upgrade_db_query.py. Plan and go/no-go:
# docs/experiments/NIGHT7_UPGRADE_README.md.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File upgrade_rehearsal.ps1                  print the plan, check inputs
#   powershell -NoProfile -ExecutionPolicy Bypass -File upgrade_rehearsal.ps1 -Start           start it detached
#   Get-Content C:\aam_lab\upg7\status.txt                                                     watch it
#   New-Item C:\aam_lab\upg7\stop.request                                                      stop at the next safe point
#
# Builds: KitA and KitB are LAB builds (-tags testseams) made on the dev PC, never on the box:
#   KitA = commit 45bbd4d (the build of the installed 14-night release, deploy doc), KitB = the commit of the
#   night-7 release installer. Each kit folder holds aam.exe, rclone.exe (pinned v1.76.1) and, if built,
#   THIRD_PARTY_LICENSES.txt.
#
# What it does (stages S0 to S8):
#   S0 prepare the lab folders, lab file, source (one year folder), staged B and a broken B (not a program)
#   S1 install build A as lab service AamLab_UPG7 (cloud stand-in folder, schedule "manual": never runs at night)
#   S2 one backup on A: SUCCESS; baselines (doctor FAILs, config and secrets hashes)
#   S3 upgrade A -> B over the running, idle service, run by the NEW B from its staging folder with --bin-dir
#      (as the 2.1 setup program does)
#   S4 aam rollback B -> A (the night-7 fallback)
#   S5 upgrade A -> B again over a RUNNING backup (bandwidth limit 1M makes it run long); records whether the
#      product waited, refused or cut the run (I4), then the follow-up run must end SUCCESS
#   S6 a failed upgrade B -> broken B: the old build must come back and run
#   S7 aam rollback (to A if aam.exe.prev is still there; a B without the UPG-1 fix loses it)
#   S8 uninstall the lab service (data kept), copy the evidence to C:\aam_trial_evidence, final verdict
#
# Safety: every product command runs as "<lab aam.exe> --lab-file <lab file> <verb>" with AAM_LAB_FILE set, so
# it uses lab names (AamLab_UPG7, AamLabWatchdog_UPG7, port 18490, the lab home). It never runs
# AAMBackupSetup-*.exe (the installer would find C:\ProgramData\AAM\config.toml and upgrade the REAL install).
# A fingerprint of the real install (AamBackup) is taken before and after every stage; a change stops the run.
# It refuses to run in the real install's night window (22:30-06:00) and stops by 21:30. It deletes nothing.
param(
    [string]$KitA = 'C:\aam_upg7_kits\A',
    [string]$KitB = 'C:\aam_upg7_kits\B',
    [string]$Root = 'C:\aam_lab\upg7',
    [string]$Source = 'E:\aam_lab\upg7_source',
    [string]$Python = 'C:\Program Files\Python312\python.exe',
    [int]$Port = 18490,
    [switch]$Start,
    [switch]$Worker
)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'upgrade_common.ps1')

$Lane = 'UPG7'
$SvcName = 'AamLab_UPG7'
$TaskName = 'AamLabWatchdog_UPG7'
$Bin = Join-Path $Root 'bin'
$LabHome = Join-Path $Root 'home'
$Cloud = Join-Path $Root 'cloud'
$StageB = Join-Path $Root 'stage_b'
$StageBroken = Join-Path $Root 'stage_broken'
$Secure = Join-Path $Root 'secure'
$Ev = Join-Path $Root 'evidence'
$Work = Join-Path $Root 'work'
$LabFile = Join-Path $Root 'lab.toml'
$OffsetFile = Join-Path $Root 'offset.txt'
$StatusFile = Join-Path $Root 'status.txt'
$LogFile = Join-Path $Root 'rehearsal.log'
$ResultsFile = Join-Path $Root 'results.tsv'
$StopFile = Join-Path $Root 'stop.request'
$Aam = Join-Path $Bin 'aam.exe'
$script:Results = @()
$script:RealPrint0 = $null
$script:Stopped = $false

function Log([string]$m) {
    $line = '{0}  {1}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $m
    Add-Content -LiteralPath $LogFile -Value $line -Encoding UTF8
    Write-Host $line
}
function Set-Status([string]$m) {
    Write-UpgUtf8 $StatusFile ("{0}  {1}`r`n" -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $m)
    Log "STATUS $m"
}
# Check records one check: State is PASS, FAIL or NOTE (a NOTE records behaviour without judging it).
function Check([string]$Stage, [string]$Name, [string]$State, [string]$Detail) {
    $script:Results += [pscustomobject]@{ Stage = $Stage; Check = $Name; State = $State; Detail = $Detail }
    Add-Content -LiteralPath $ResultsFile -Value ("{0}`t{1}`t{2}`t{3}`t{4}" -f (Get-Date -Format 'HH:mm:ss'), $Stage, $Name, $State, ($Detail -replace "[`r`n`t]+", ' ')) -Encoding UTF8
    Log ("CHECK {0} {1}: {2} {3}" -f $Stage, $Name, $State, $Detail)
}
function Test-Stop {
    if (Test-Path -LiteralPath $StopFile) { Log 'stop.request found'; $script:Stopped = $true; return $true }
    $n = Get-Date
    if (($n.Hour * 60 + $n.Minute) -ge (21 * 60 + 30) -or $n.Hour -lt 6) { Log 'past 21:30: stopping before the night window'; $script:Stopped = $true; return $true }
    return $false
}
function Lab([string[]]$Verb, [string]$Exe = $Aam, [string]$StdIn = '', [int]$TimeoutSec = 900) {
    $r = Invoke-UpgExe -File $Exe -ArgList (@('--lab-file', $LabFile) + $Verb) -EnvAdd @{ AAM_LAB_FILE = $LabFile } -StdIn $StdIn -TimeoutSec $TimeoutSec
    Log ("lab {0}: exit {1}" -f ($Verb -join ' '), $r.Exit)
    Add-Content -LiteralPath $LogFile -Value $r.Out -Encoding UTF8
    return $r
}
function Assert-RealUnchanged([string]$Stage) {
    $p = Get-UpgRealPrint
    $a = Format-UpgPrint $script:RealPrint0
    $b = Format-UpgPrint $p
    if ($a -ne $b) {
        Check $Stage 'real install untouched' 'FAIL' "before: $a | now: $b"
        throw "REAL INSTALL CHANGED during $Stage; stopping. before: $a | now: $b"
    }
}
function Get-Runs([int]$N = 20) { return Get-UpgDbRows -DataRoot $LabHome -Into $Work -Python $Python -Query 'runs' -Extra @([string]$N) }
function Get-MaxRunId {
    $rows = Get-Runs 1
    if ($null -eq $rows) { throw 'lab database not readable' }
    if ($rows.Count -eq 0) { return 0 }
    return [int]$rows[-1].id
}
# Wait-Backup waits until every backup row of the cloud target newer than SinceId has ended (at least one).
function Wait-Backup([int]$SinceId, [int]$TimeoutSec = 900) {
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    while ((Get-Date) -lt $deadline) {
        $rows = Get-Runs 40
        if ($null -ne $rows) {
            $mine = @($rows | Where-Object { [int]$_.id -gt $SinceId -and $_.job -eq 'backup' -and $_.target -eq 'cloud' })
            if ($mine.Count -gt 0 -and @($mine | Where-Object { $_.status -in @('QUEUED', 'RUNNING') }).Count -eq 0) { return , $mine }
        }
        if (Test-Path -LiteralPath $StopFile) { return $null }
        Start-Sleep -Seconds 10
    }
    return $null
}
function Run-Backup([string]$Stage, [string]$ExpectVersion) {
    $since = Get-MaxRunId
    $r = Lab @('run', 'backup', '--target', 'cloud')
    if ($r.Exit -ne 0) { Check $Stage 'run backup queued' 'FAIL' $r.Out; return $false }
    $rows = Wait-Backup $since
    if ($null -eq $rows) { Check $Stage 'backup ended' 'FAIL' 'not ended in 15 minutes (or stop.request)'; return $false }
    $bad = @($rows | Where-Object { $_.status -ne 'SUCCESS' })
    Check $Stage 'backup SUCCESS' $(if ($bad.Count -eq 0) { 'PASS' } else { 'FAIL' }) (Format-UpgRuns $rows)
    if ($ExpectVersion) {
        $wrong = @($rows | Where-Object { $_.app_version -ne $ExpectVersion })
        Check $Stage "runs.app_version = $ExpectVersion" $(if ($wrong.Count -eq 0) { 'PASS' } else { 'FAIL' }) (($rows | ForEach-Object { $_.app_version }) -join ',')
    }
    return ($bad.Count -eq 0)
}
function Wait-ServiceRunning([int]$TimeoutSec = 120) {
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    while ((Get-Date) -lt $deadline) {
        $s = Get-Service -Name $SvcName -ErrorAction SilentlyContinue
        if ($s -and $s.Status -eq 'Running') { return $true }
        Start-Sleep -Seconds 3
    }
    return $false
}
# Check-Healthy: service running, heartbeat written after $Since, maintenance.flag gone, binary hashes.
function Check-Healthy([string]$Stage, [datetime]$Since, [string]$WantAam, [string]$WantPrev) {
    Check $Stage 'service running' $(if (Wait-ServiceRunning) { 'PASS' } else { 'FAIL' }) (Get-Service $SvcName -ErrorAction SilentlyContinue | ForEach-Object { $_.Status })
    $hb = Join-Path $LabHome 'run\heartbeat'
    $flag = Join-Path $LabHome 'run\maintenance.flag'
    $deadline = (Get-Date).AddSeconds(180)
    $hbOk = $false; $flagGone = $false
    while ((Get-Date) -lt $deadline -and -not ($hbOk -and $flagGone)) {
        $hbOk = (Test-Path $hb) -and ((Get-Item $hb).LastWriteTime -gt $Since)
        $flagGone = -not (Test-Path $flag)
        if (-not ($hbOk -and $flagGone)) { Start-Sleep -Seconds 5 }
    }
    Check $Stage 'heartbeat fresh after the step' $(if ($hbOk) { 'PASS' } else { 'FAIL' }) $(if (Test-Path $hb) { (Get-Item $hb).LastWriteTime.ToString('HH:mm:ss') } else { 'no heartbeat file' })
    Check $Stage 'maintenance.flag gone' $(if ($flagGone) { 'PASS' } else { 'FAIL' }) $flag
    $h = Get-UpgHash $Aam
    Check $Stage 'aam.exe is the expected build' $(if ($h -eq $WantAam) { 'PASS' } else { 'FAIL' }) "have $h want $WantAam"
    if ($WantPrev) {
        $hp = Get-UpgHash ($Aam + '.prev')
        Check $Stage 'aam.exe.prev is the expected build' $(if ($hp -eq $WantPrev) { 'PASS' } else { 'FAIL' }) "have $hp want $WantPrev"
    }
}
function Check-Doctor([string]$Stage, $BaseFails) {
    $r = Lab @('doctor') -TimeoutSec 600
    $f = Get-UpgDoctorFails $r.Out
    Write-UpgUtf8 (Join-Path $Ev "doctor_$Stage.txt") $r.Out
    if ($null -eq $BaseFails) { return , $f }
    $new = @($f | Where-Object { $BaseFails -notcontains $_ })
    Check $Stage 'doctor: no FAIL beyond the build-A baseline' $(if ($new.Count -eq 0) { 'PASS' } else { 'FAIL' }) ("FAIL now: [{0}] baseline: [{1}] new: [{2}]" -f ($f -join ','), ($BaseFails -join ','), ($new -join ','))
    return , $f
}
function Check-Kept([string]$Stage, [string]$CfgHash, [string]$SecHash) {
    $c = Get-UpgHash (Join-Path $LabHome 'config.toml')
    $s = Get-UpgHash (Join-Path $LabHome 'secrets.dpapi')
    Check $Stage 'config.toml kept' $(if ($c -eq $CfgHash) { 'PASS' } else { 'FAIL' }) "have $c want $CfgHash"
    Check $Stage 'secrets.dpapi kept' $(if ($s -eq $SecHash) { 'PASS' } else { 'FAIL' }) "have $s want $SecHash"
}
function Get-Version([string]$Exe = $Aam) {
    $r = Lab @('version') -Exe $Exe
    return ($r.Out -split "`r?`n" | Where-Object { $_ -match '^aam ' } | Select-Object -First 1)
}
# Version string the product writes into runs.app_version: the word after "aam " in `aam version`.
function Get-AppVersion([string]$VersionLine) { if ($VersionLine -match '^aam (\S+)') { return $Matches[1] } return '' }
# Upgrade runs the upgrade as the 2.1 setup program does: the NEW aam.exe from the staging folder, with --bin-dir
# naming the installed folder (#58; needs a build B of 2.1 or later). -ByInstalled runs it with the installed
# aam.exe instead (S6: the broken B is not a program).
function Upgrade([string]$Stage, [string]$NewBin, [switch]$ByInstalled) {
    $t0 = Get-Date
    $argv = @('install', '--upgrade', '--quiet', '--new-bin', $NewBin, '--report', (Join-Path $Ev "upgrade_report_$Stage.txt"))
    if ($ByInstalled) {
        $r = Lab $argv -TimeoutSec 1200
    } else {
        $r = Lab ($argv + @('--bin-dir', $Bin)) -Exe (Join-Path $NewBin 'aam.exe') -TimeoutSec 1200
    }
    $secs = [int]((Get-Date) - $t0).TotalSeconds
    Write-UpgUtf8 (Join-Path $Ev "upgrade_output_$Stage.txt") $r.Out
    Log "upgrade $Stage took $secs s, exit $($r.Exit)"
    return [pscustomobject]@{ Exit = $r.Exit; Out = $r.Out; Start = $t0; End = (Get-Date); Seconds = $secs }
}
function Set-CloudBwLimit([string]$Value) {
    $cfg = Join-Path $LabHome 'config.toml'
    $lines = [System.Collections.Generic.List[string]]@(Get-Content -LiteralPath $cfg -Encoding UTF8)
    $inCloud = $false; $done = $false; $hdr = -1
    for ($i = 0; $i -lt $lines.Count; $i++) {
        $t = $lines[$i].Trim()
        if ($t -match '^\[') { $inCloud = ($t -eq '[cloud]'); if ($inCloud) { $hdr = $i }; continue }
        if ($inCloud -and $t -match '^bwlimit\s*=') { $lines[$i] = "bwlimit = '$Value'"; $done = $true; break }
    }
    if (-not $done) {
        if ($hdr -lt 0) { throw 'config.toml has no [cloud] table' }
        $lines.Insert($hdr + 1, "bwlimit = '$Value'")
    }
    # LF, UTF-8 without BOM: the way the product's config.Save writes it. A CRLF file made `aam rollback` (which
    # re-saves config.toml, keeping config.toml.bak) look like a changed config in the S4/S6 hash check.
    Write-UpgUtf8 $cfg (($lines -join "`n") + "`n")
    Log "cloud.bwlimit set to '$Value'"
}
function New-SourceFiles([string]$Dir, [int]$Count, [int]$SizeKB, [string]$Prefix) {
    New-Item -ItemType Directory -Force $Dir | Out-Null
    $rnd = New-Object System.Random
    for ($i = 1; $i -le $Count; $i++) {
        $b = New-Object byte[] ($SizeKB * 1024)
        $rnd.NextBytes($b)
        [System.IO.File]::WriteAllBytes((Join-Path $Dir ('{0}_{1:D3}.bin' -f $Prefix, $i)), $b)
    }
}
function Get-FYName([datetime]$d) {
    $y = $d.Year % 100
    if ($d.Month -ge 4) { return ('FY{0:D2}-{1:D2}' -f $y, (($y + 1) % 100)) }
    return ('FY{0:D2}-{1:D2}' -f (($y + 99) % 100), $y)
}
# Check-CloudCopy: every source file of the year folder is in the cloud stand-in with the same size.
function Check-CloudCopy([string]$Stage, [string]$FY) {
    $src = Join-Path $Source $FY
    $dst = Get-ChildItem -LiteralPath $Cloud -Recurse -Directory -Filter $FY -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $dst) { Check $Stage 'cloud copy matches the source' 'FAIL' "no $FY folder under $Cloud"; return }
    $miss = @()
    foreach ($f in Get-ChildItem -LiteralPath $src -Recurse -File) {
        $rel = $f.FullName.Substring($src.Length)
        $d = Join-Path $dst.FullName $rel
        if (-not (Test-Path -LiteralPath $d) -or (Get-Item -LiteralPath $d).Length -ne $f.Length) { $miss += $rel }
    }
    Check $Stage 'cloud copy matches the source' $(if ($miss.Count -eq 0) { 'PASS' } else { 'FAIL' }) ("{0} missing or different: {1}" -f $miss.Count, (($miss | Select-Object -First 5) -join ', '))
}

function Show-Plan {
    @"
Night-7 upgrade rehearsal (lab instance $SvcName, never AamBackup)
  Kit A (installed first): $KitA
  Kit B (upgrade target):  $KitB
  Lab root: $Root   (bin, home, cloud stand-in, stage_b, stage_broken, evidence, status.txt, results.tsv)
  Source:   $Source   Dashboard port: $Port   Python: $Python
Stages: S0 prepare; S1 install A; S2 backup on A; S3 upgrade A->B idle (run by installed A); S4 aam rollback;
        S5 upgrade A->B over a running backup; S6 failed upgrade B->broken; S7 aam rollback; S8 uninstall lab
        service (data kept), copy evidence to C:\aam_trial_evidence\upg7_rehearsal_<time>.
Expected time: about 45 minutes (budget 90). Start it with -Start; stop with: New-Item $StopFile
"@
}

function Test-Inputs {
    $errs = @()
    if (-not (Test-UpgElevated)) { $errs += 'not elevated: run as administrator' }
    if ($Root -match '[\s"]') { $errs += "Root '$Root' may not contain spaces or quotes" }
    $segs = $Root.ToLowerInvariant() -split '[\\/]'
    if ($segs -notcontains 'aam_lab') { $errs += "Root '$Root' must be inside an aam_lab folder (lab contract)" }
    foreach ($p in @($Root, $Source, $KitA, $KitB)) {
        $l = $p.ToLowerInvariant().TrimEnd('\')
        foreach ($prod in @('c:\program files\aam backup', 'c:\programdata\aam', 'c:\aambackup', 'e:\v2trial_source')) {
            if ($l -eq $prod -or $l.StartsWith($prod + '\')) { $errs += "$p is a production folder" }
        }
    }
    foreach ($k in @($KitA, $KitB)) {
        foreach ($f in @('aam.exe', 'rclone.exe')) { if (-not (Test-Path (Join-Path $k $f))) { $errs += "missing $(Join-Path $k $f)" } }
    }
    if ((Test-Path (Join-Path $KitA 'aam.exe')) -and (Test-Path (Join-Path $KitB 'aam.exe')) -and
        ((Get-UpgHash (Join-Path $KitA 'aam.exe')) -eq (Get-UpgHash (Join-Path $KitB 'aam.exe')))) { $errs += 'kit A and kit B aam.exe are the same file' }
    if (-not (Test-Path -LiteralPath $Python)) { $errs += "python not found: $Python" }
    if ($Port -eq 8443) { $errs += 'port 8443 is the production port' }
    if (Get-Service -Name $SvcName -ErrorAction SilentlyContinue) { $errs += "service $SvcName already exists: a previous rehearsal is installed (uninstall it, or use a new -Root and keep the old one as evidence)" }
    if (Test-Path (Join-Path $LabHome 'config.toml')) { $errs += "$LabHome already holds an install: use a new -Root (the old one stays as evidence)" }
    if (Test-UpgNightWindow (Get-Date)) { $errs += 'inside the night window 22:30-06:00' }
    if ((Get-Date).Hour -ge 20) { $errs += 'too late in the day: it must end before 21:30' }
    if (-not (Test-Path (Join-Path $PSScriptRoot 'upgrade_db_query.py'))) { $errs += 'upgrade_db_query.py is not next to this script' }
    return , $errs
}

# ------------------------------------------------------------------ entry
if (-not $Worker) {
    Show-Plan
    $errs = Test-Inputs
    if ($errs.Count -gt 0) { 'NOT READY:'; $errs | ForEach-Object { "  - $_" }; exit 1 }
    'Inputs look ready.'
    if (-not $Start) { 'Nothing started (add -Start).'; exit 0 }
    New-Item -ItemType Directory -Force $Root | Out-Null
    $wargs = @('-KitA', $KitA, '-KitB', $KitB, '-Root', $Root, '-Source', $Source, '-Python', $Python, '-Port', [string]$Port, '-Worker')
    $procId = Start-UpgDetached -ScriptPath $PSCommandPath -ScriptArgs $wargs -WorkDir $Root -ConsoleLog (Join-Path $Root 'worker_console.log')
    "started worker (cmd.exe pid $procId); status: $StatusFile; log: $LogFile; console: $(Join-Path $Root 'worker_console.log'); stop: New-Item $StopFile"
    exit 0
}

# ------------------------------------------------------------------ worker
foreach ($d in @($Root, $Bin, $LabHome, $Cloud, $StageB, $StageBroken, $Secure, $Ev, $Work)) { New-Item -ItemType Directory -Force $d | Out-Null }
$t00 = Get-Date
try {
    $errs = Test-Inputs
    if ($errs.Count -gt 0) { throw ('not ready: ' + ($errs -join '; ')) }
    $script:RealPrint0 = Get-UpgRealPrint
    Log ('real install fingerprint: ' + (Format-UpgPrint $script:RealPrint0))

    # ---------------- S0 prepare
    Set-Status 'S0 prepare'
    Write-UpgUtf8 $OffsetFile "0`n"
    $q = { param($s) '"' + ($s -replace '\\', '\\' -replace '"', '\"') + '"' }
    $lab = @(
        '# Lab file of the night-7 upgrade rehearsal (tools/trial/upgrade_rehearsal.ps1)',
        ('lane = ' + (& $q $Lane)), ('service_name = ' + (& $q $SvcName)), ('task_name = ' + (& $q $TaskName)),
        ('home = ' + (& $q $LabHome)), ('dashboard_port = ' + $Port), ('clock_offset_file = ' + (& $q $OffsetFile)),
        'nettime_url = ""', 'nettime_ca = ""', 'nas_local_ok = false', 'shutdown_exe = ""', 'wake_addr = ""',
        ('cloud_root = ' + (& $q $Cloud)), 'mail_ca = ""')
    Write-UpgUtf8 $LabFile (($lab -join "`n") + "`n")
    foreach ($f in @('aam.exe', 'rclone.exe', 'THIRD_PARTY_LICENSES.txt')) {
        if (Test-Path (Join-Path $KitA $f)) { Copy-Item (Join-Path $KitA $f) (Join-Path $Bin $f) -Force }
        if (Test-Path (Join-Path $KitB $f)) { Copy-Item (Join-Path $KitB $f) (Join-Path $StageB $f) -Force }
    }
    Copy-Item (Join-Path $KitB 'rclone.exe') (Join-Path $StageBroken 'rclone.exe') -Force
    Write-UpgUtf8 (Join-Path $StageBroken 'aam.exe') ('BROKEN BUILD B FOR THE UPGRADE REHEARSAL: NOT A PROGRAM. ' * 64)
    $HashA = Get-UpgHash (Join-Path $KitA 'aam.exe')
    $HashB = Get-UpgHash (Join-Path $KitB 'aam.exe')
    $FY = Get-FYName (Get-Date)
    New-SourceFiles (Join-Path $Source "$FY\Clients\Alpha") 20 512 'alpha'
    New-SourceFiles (Join-Path $Source "$FY\Daily Work") 10 256 'daily'
    Log "A=$HashA B=$HashB FY=$FY"

    # Lab-build check: without AAM_LAB_FILE a release build fails on --lab-file (labinstall.go step 1).
    foreach ($k in @(@('A', $Aam), @('B', (Join-Path $StageB 'aam.exe')))) {
        $r = Invoke-UpgExe -File $k[1] -ArgList @('--lab-file', $LabFile, 'version')
        Add-Content -LiteralPath $LogFile -Value $r.Out -Encoding UTF8
        if ($r.Exit -ne 0) { throw "kit $($k[0]) is not a lab build (or the lab file is refused): $($r.Out)" }
    }
    $VerA = Get-Version; $VerB = Get-Version -Exe (Join-Path $StageB 'aam.exe')
    $AppA = Get-AppVersion $VerA; $AppB = Get-AppVersion $VerB
    Log "version A: $VerA | version B: $VerB"
    Check 'S0' 'kits are lab builds' 'PASS' "$VerA | $VerB"

    # ---------------- S1 install A
    if (Test-Stop) { throw 'stopped' }
    Set-Status 'S1 install build A as the lab service'
    & icacls.exe $Secure /inheritance:r /grant:r '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' | Out-Null
    $fake = [ordered]@{
        type = 'service_account'; project_id = 'aamsim-lab-not-real'; private_key_id = 'aamsim-fake-upg7'
        private_key = "-----BEGIN PRIVATE KEY-----`nAAMSIM-LAB-FAKE-KEY-NOT-A-REAL-KEY`n-----END PRIVATE KEY-----`n"
        client_email = 'aamsim-upg7@lab.invalid'; client_id = '0'; note = 'AAMSIM LAB STAND-IN for the bucket stand-in only. AAMSIM-LAB-FAKE-KEY-NOT-A-REAL-KEY'
    }
    $adminPw = -join ((48..57) + (65..90) + (97..122) | Get-Random -Count 24 | ForEach-Object { [char]$_ })
    $answers = [ordered]@{
        firm_name = 'AAM Lab UPG7'; source_mode = 'fy'; source_path = $Source; cloud_bucket = 'aamsim-lab-upg7'
        cloud_schedule = 'manual'; smtp_host = '127.0.0.1'; smtp_port = 18690; smtp_username = 'upg7@lab.invalid'
        sender = 'upg7@lab.invalid'; alerts = @('upg7@lab.invalid'); smtp_password = 'lab-not-a-real-password'
        admin_password = $adminPw; dashboard_listen = "0.0.0.0:$Port"; gcs_key_json = ($fake | ConvertTo-Json -Compress)
    }
    $ansFile = Join-Path $Secure 'answers.json'
    Write-UpgUtf8 $ansFile ($answers | ConvertTo-Json -Depth 4)
    $r = Lab @('install', '--answers', $ansFile, '--quiet', '--report', (Join-Path $Ev 'install_report_A.txt'))
    Check 'S1' 'install A exit 0' $(if ($r.Exit -eq 0) { 'PASS' } else { 'FAIL' }) "exit $($r.Exit)"
    if ($r.Exit -ne 0) { throw 'install of build A failed' }
    Check 'S1' 'lab service running' $(if (Wait-ServiceRunning) { 'PASS' } else { 'FAIL' }) $SvcName
    # cloud.bwlimit 1M for every run, so the S5 backup runs long enough to be cut. The service reads config.toml
    # only at start (P227), so it is set now, with a restart, before any baseline is taken.
    Stop-Service -Name $SvcName
    (Get-Service -Name $SvcName).WaitForStatus('Stopped', [TimeSpan]::FromMinutes(6))
    Set-CloudBwLimit '1M'
    Start-Service -Name $SvcName
    Check 'S1' 'lab service running with cloud.bwlimit 1M' $(if (Wait-ServiceRunning) { 'PASS' } else { 'FAIL' }) $SvcName
    Assert-RealUnchanged 'S1'

    # ---------------- S2 backup on A, baselines
    if (Test-Stop) { throw 'stopped' }
    Set-Status 'S2 first backup on build A'
    Start-Sleep -Seconds 20
    if (-not (Run-Backup 'S2' $AppA)) { throw 'first backup on A did not succeed' }
    Check-CloudCopy 'S2' $FY
    $BaseFails = Check-Doctor 'S2' $null
    Check 'S2' 'doctor baseline on A' 'NOTE' ("FAIL rows: [{0}]" -f ($BaseFails -join ','))
    $CfgHash = Get-UpgHash (Join-Path $LabHome 'config.toml')
    $SecHash = Get-UpgHash (Join-Path $LabHome 'secrets.dpapi')
    Assert-RealUnchanged 'S2'

    # ---------------- S3 upgrade A -> B, idle (the night-7 case)
    if (Test-Stop) { throw 'stopped' }
    Set-Status 'S3 upgrade A -> B over the running idle service (run by the staged B)'
    $busy = Get-UpgDbRows -DataRoot $LabHome -Into $Work -Python $Python -Query 'busy'
    if ($null -eq $busy -or $busy.Count -gt 0) { throw ("S3 refused: RUNNING or QUEUED rows, or database not readable:`n" + (Format-UpgRuns $busy)) }
    $u = Upgrade 'S3' $StageB
    Check 'S3' 'upgrade exit 0' $(if ($u.Exit -eq 0) { 'PASS' } else { 'FAIL' }) "exit $($u.Exit) in $($u.Seconds) s"
    Check-Healthy 'S3' $u.End $HashB $HashA
    Check 'S3' 'rclone.exe.prev kept' $(if (Test-Path (Join-Path $Bin 'rclone.exe.prev')) { 'PASS' } else { 'FAIL' }) ''
    Check-Kept 'S3' $CfgHash $SecHash
    $null = Check-Doctor 'S3' $BaseFails
    $null = Run-Backup 'S3' $AppB
    Assert-RealUnchanged 'S3'

    # ---------------- S4 aam rollback B -> A
    if (Test-Stop) { throw 'stopped' }
    Set-Status 'S4 aam rollback B -> A (the night-7 fallback)'
    $t = Get-Date
    $r = Lab @('rollback') -TimeoutSec 900
    Write-UpgUtf8 (Join-Path $Ev 'rollback_output_S4.txt') $r.Out
    Check 'S4' 'rollback exit 0' $(if ($r.Exit -eq 0) { 'PASS' } else { 'FAIL' }) "exit $($r.Exit) in $([int]((Get-Date) - $t).TotalSeconds) s"
    Check-Healthy 'S4' (Get-Date) $HashA ''
    Check-Kept 'S4' $CfgHash $SecHash
    $null = Check-Doctor 'S4' $BaseFails
    $null = Run-Backup 'S4' $AppA
    Assert-RealUnchanged 'S4'

    # ---------------- S5 upgrade A -> B over a running backup
    if (Test-Stop) { throw 'stopped' }
    Set-Status 'S5 upgrade A -> B over a running backup'
    # A failure inside S5 is recorded and the rehearsal goes on to S6 (unless the real install changed).
    try {
        New-SourceFiles (Join-Path $Source "$FY\Clients\Beta") 120 1024 'beta'
        $since = Get-MaxRunId
        $r = Lab @('run', 'backup', '--target', 'cloud')
        if ($r.Exit -ne 0) { throw "run backup not queued: $($r.Out)" }
        $deadline = (Get-Date).AddSeconds(300); $running = @()
        while ((Get-Date) -lt $deadline) {
            $rows = Get-Runs 10
            $running = @($rows | Where-Object { [int]$_.id -gt $since -and $_.status -eq 'RUNNING' })
            if ($running.Count -gt 0 -and (Get-UpgRcloneProcs $Bin).Count -gt 0) { break }
            Start-Sleep -Seconds 3
        }
        if ($running.Count -eq 0) { throw 'the backup did not reach RUNNING with rclone copying within 5 minutes' }
        Start-Sleep -Seconds 15
        $cutId = [int]$running[0].id
        # Re-read the row right before the upgrade: the case is only conclusive if it is still RUNNING.
        $pre = Get-UpgDbRows -DataRoot $LabHome -Into $Work -Python $Python -Query 'run' -Extra @([string]$cutId)
        $stillRunning = ($null -ne $pre -and $pre.Count -gt 0 -and $pre[0].status -eq 'RUNNING' -and (Get-UpgRcloneProcs $Bin).Count -gt 0)
        Check 'S5' 'backup RUNNING with rclone copying right before the upgrade' $(if ($stillRunning) { 'PASS' } else { 'FAIL' }) ("run id $cutId (if FAIL the case is inconclusive)`n" + (Format-UpgRuns $pre))
        $u = Upgrade 'S5' $StageB
        Check 'S5' 'upgrade exit 0' $(if ($u.Exit -eq 0) { 'PASS' } else { 'FAIL' }) "exit $($u.Exit) in $($u.Seconds) s"
        Check-Healthy 'S5' $u.End $HashB $HashA
        Check-Kept 'S5' $CfgHash $SecHash
        Start-Sleep -Seconds 60
        $cut = Get-UpgDbRows -DataRoot $LabHome -Into $Work -Python $Python -Query 'run' -Extra @([string]$cutId)
        $cutRow = $null
        if ($null -ne $cut -and $cut.Count -gt 0) { $cutRow = $cut[0] }
        $how = 'unknown'
        if ($cutRow) {
            $endedBefore = $false
            if ($cutRow.ended_at) { try { $endedBefore = ([datetime]::Parse($cutRow.ended_at) -lt $u.Start) } catch { } }
            if (-not $stillRunning) { $how = 'inconclusive: the run was no longer running when the upgrade started' }
            elseif ($cutRow.status -eq 'SUCCESS' -and -not $endedBefore) { $how = 'the product WAITED: the run finished during the upgrade, before the service stopped' }
            elseif ($cutRow.status -in @('RUNNING', 'QUEUED')) { $how = 'the run row is still ' + $cutRow.status + ' after the upgrade' }
            else { $how = "the product did NOT wait: the run was cut ($($cutRow.status), reason $($cutRow.status_reason)) (I4)" }
        }
        Check 'S5' 'upgrade over a running backup: behaviour' 'NOTE' ("$how; upgrade took $($u.Seconds) s`n" + (Format-UpgRuns $cut))
        Check 'S5' 'cut run row ended (not left RUNNING)' $(if ($cutRow -and $cutRow.status -notin @('RUNNING', 'QUEUED')) { 'PASS' } else { 'FAIL' }) (Format-UpgRuns $cut)
        # Follow-up: the product's own retry (reason upgrade) or, if none was queued, a manual run.
        $rows = $null
        if ($cutRow -and $cutRow.status -ne 'SUCCESS') { $rows = Wait-Backup $cutId 1200 }
        if ($null -ne $rows -and $rows.Count -gt 0) {
            $bad = @($rows | Where-Object { $_.status -ne 'SUCCESS' })
            Check 'S5' 'follow-up run after the cut ended SUCCESS' $(if ($bad.Count -eq 0) { 'PASS' } else { 'FAIL' }) (Format-UpgRuns $rows)
        } else {
            Check 'S5' 'product queued a follow-up run' 'NOTE' 'no follow-up row (or the run was not cut); running one by hand'
            $null = Run-Backup 'S5' $AppB
        }
        Check-CloudCopy 'S5' $FY
        $null = Check-Doctor 'S5' $BaseFails
    } catch {
        Check 'S5' 'stage completed' 'FAIL' $_.Exception.Message
    }
    Assert-RealUnchanged 'S5'
    # S6 needs build B installed; if S5 left A in place, put B on first.
    if ((Get-UpgHash $Aam) -ne $HashB) {
        $u = Upgrade 'S5b' $StageB
        Check 'S5' 'B installed before S6 (repair upgrade)' $(if ($u.Exit -eq 0 -and (Get-UpgHash $Aam) -eq $HashB) { 'PASS' } else { 'FAIL' }) "exit $($u.Exit)"
        if ((Get-UpgHash $Aam) -ne $HashB) { throw 'build B is not installed: S6 and S7 cannot run' }
    }

    # ---------------- S6 failed upgrade B -> broken
    if (Test-Stop) { throw 'stopped' }
    Set-Status 'S6 failed upgrade B -> broken B (run by the installed B)'
    $prevBefore = Get-UpgHash ($Aam + '.prev')
    $u = Upgrade 'S6' $StageBroken -ByInstalled
    Check 'S6' 'failed upgrade exits non-zero' $(if ($u.Exit -ne 0) { 'PASS' } else { 'FAIL' }) "exit $($u.Exit) in $($u.Seconds) s"
    Check 'S6' 'report says the earlier program files are back' $(if ($u.Out -match 'Setup restored the earlier program files') { 'PASS' } else { 'FAIL' }) ''
    Check-Healthy 'S6' $u.End $HashB ''
    Check-Kept 'S6' $CfgHash $SecHash
    $prevAfter = Get-UpgHash ($Aam + '.prev')
    Check 'S6' 'aam.exe.prev still holds build A after the failed upgrade (finding UPG-1)' $(if ($prevAfter -eq $prevBefore) { 'PASS' } else { 'FAIL' }) "before $prevBefore after $prevAfter"
    $null = Run-Backup 'S6' $AppB
    Assert-RealUnchanged 'S6'

    # ---------------- S7 aam rollback
    if (Test-Stop) { throw 'stopped' }
    Set-Status 'S7 aam rollback'
    $hasPrev = Test-Path ($Aam + '.prev')
    $t = Get-Date
    $r = Lab @('rollback') -TimeoutSec 900
    $t = Get-Date
    Write-UpgUtf8 (Join-Path $Ev 'rollback_output_S7.txt') $r.Out
    if ($hasPrev) {
        Check 'S7' 'rollback exit 0' $(if ($r.Exit -eq 0) { 'PASS' } else { 'FAIL' }) "exit $($r.Exit)"
        Check-Healthy 'S7' $t $HashA ''
        $null = Run-Backup 'S7' $AppA
    } else {
        Check 'S7' 'rollback refused: nothing to roll back to (consequence of UPG-1)' $(if ($r.Exit -ne 0 -and $r.Out -match 'no previous version to install again') { 'NOTE' } else { 'FAIL' }) "exit $($r.Exit): $($r.Out)"
        Check-Healthy 'S7' $t $HashB ''
    }
    Assert-RealUnchanged 'S7'
} catch {
    Log "ERROR: $($_.Exception.Message)"
    if ($_.Exception.Message -ne 'stopped') { Check 'run' 'no unexpected error' 'FAIL' $_.Exception.Message }
} finally {
    # ---------------- S8 wrap up: never leave a lab service that could run at night
    Set-Status 'S8 uninstall the lab service (data kept), copy evidence'
    if (Get-Service -Name $SvcName -ErrorAction SilentlyContinue) {
        $exe = $Aam
        if ((Get-UpgHash $exe) -notin @((Get-UpgHash (Join-Path $KitA 'aam.exe')), (Get-UpgHash (Join-Path $KitB 'aam.exe')))) { $exe = Join-Path $KitB 'aam.exe' }
        $r = Invoke-UpgExe -File $exe -ArgList @('--lab-file', $LabFile, 'uninstall', '--keep-data') -EnvAdd @{ AAM_LAB_FILE = $LabFile } -TimeoutSec 900
        Add-Content -LiteralPath $LogFile -Value $r.Out -Encoding UTF8
        $gone = -not (Get-Service -Name $SvcName -ErrorAction SilentlyContinue)
        Check 'S8' 'lab service removed (data kept)' $(if ($gone) { 'PASS' } else { 'FAIL' }) "exit $($r.Exit)"
        if (-not $gone) { Log "LAB SERVICE STILL INSTALLED: remove it before 22:30 (sc.exe stop $SvcName; sc.exe delete $SvcName)" }
    }
    if ($script:RealPrint0) {
        $p = Format-UpgPrint (Get-UpgRealPrint); $a = Format-UpgPrint $script:RealPrint0
        Check 'S8' 'real install untouched (end)' $(if ($p -eq $a) { 'PASS' } else { 'FAIL' }) "before: $a | now: $p"
    }
    $dst = "C:\aam_trial_evidence\upg7_rehearsal_$(Get-Date -Format yyyyMMdd_HHmm)"
    New-Item -ItemType Directory -Force $dst | Out-Null
    foreach ($x in @($Ev, $LogFile, $ResultsFile, $LabFile)) { Copy-Item -LiteralPath $x -Destination $dst -Recurse -Force -ErrorAction SilentlyContinue }
    foreach ($x in @('logs', 'trace', 'run_logs')) { Copy-Item -LiteralPath (Join-Path $LabHome $x) -Destination $dst -Recurse -Force -ErrorAction SilentlyContinue }
    $fails = @($script:Results | Where-Object { $_.State -eq 'FAIL' })
    $mins = [int]((Get-Date) - $t00).TotalMinutes
    $verdict = 'PASS'
    if ($script:Stopped) { $verdict = 'STOPPED' }
    if ($fails.Count -gt 0) { $verdict = 'FAIL' }
    $summary = "DONE verdict $verdict in $mins min; $($fails.Count) FAIL: " + (($fails | ForEach-Object { "$($_.Stage) $($_.Check)" }) -join '; ') + "; evidence $dst"
    Set-Status $summary
}
