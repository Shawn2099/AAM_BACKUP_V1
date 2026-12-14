# Night-7 upgrade of the REAL 14-night install (service AamBackup) on the trial box (P216, gates G4 and G6).
# Run ON THE BOX, elevated, from a folder that also holds upgrade_common.ps1 and upgrade_db_query.py.
# Plan, go/no-go and rollback: docs/experiments/NIGHT7_UPGRADE_README.md. Run the rehearsal
# (upgrade_rehearsal.ps1) first.
#
# Without -Confirm it only prints the plan and runs the read-only pre-checks (go/no-go); it changes nothing.
#   powershell -NoProfile -ExecutionPolicy Bypass -File upgrade_real_night7.ps1 -Installer C:\v2trial_stage\AAMBackupSetup-2.0.1.exe `
#       -InstallerSha256 <hex> -NewAamSha256 <hex of dist\aam.exe of build B> -MorningCheckDone
# With -Confirm it starts the upgrade detached (it survives the end of the ssh session) and follows its status:
#   ... same ... -Confirm
# Rollback (prints the plan without -Confirm, acts with it):
#   powershell -NoProfile -ExecutionPolicy Bypass -File upgrade_real_night7.ps1 -Rollback [-EvidenceDir <night7 folder>] [-Confirm]
#
# Evidence: C:\aam_trial_evidence\night7_upgrade_<time>\ (status.txt, upgrade.log, results.tsv, pre\, post\).
# Stop before the upgrade starts: New-Item <evidence folder>\stop.request (checked until the installer runs;
# an upgrade that has started is never interrupted). Nothing is deleted; maintenance.flag is moved, not deleted.
param(
    [string]$Installer = '',
    [string]$InstallerSha256 = '',
    [string]$NewAamSha256 = '',
    [string]$Python = 'C:\Program Files\Python312\python.exe',
    [string]$EvidenceDir = '',
    [switch]$MorningCheckDone,
    [switch]$AcceptOpenIncidents,
    [switch]$PostRun,
    [switch]$Rollback,
    [switch]$Confirm,
    [switch]$Worker,
    [switch]$AllowNightWindow,   # owner override (2026-12-09, trial box): run inside 22:30-06:00 when no night run is due
    [switch]$AnyTime,   # owner override (2026-12-04, trial box): skip the 10:00-12:30 daytime window; the 22:30-06:00 refusal stays
    [switch]$ReplacePrev   # a second upgrade (2.1.1-rc1 -> rc4, 2026-12-14): build A already has an aam.exe.prev from the earlier
                           # upgrade. The upgrade overwrites it with build A; the old .prev files are kept in <evidence>\pre\old_prev\.
)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'upgrade_common.ps1')

$BinDir = $script:UpgRealBin
$DataRoot = $script:UpgRealRoot
$Svc = $script:UpgRealService
$AamExe = Join-Path $BinDir 'aam.exe'
$RcloneExe = Join-Path $BinDir 'rclone.exe'
$FlagFile = Join-Path $DataRoot 'run\maintenance.flag'
$HeartbeatFile = Join-Path $DataRoot 'run\heartbeat'
$EvRoot = 'C:\aam_trial_evidence'
$Results = New-Object System.Collections.ArrayList
$WindowStart = 10 * 60      # 10:00
$LatestStart = 12 * 60 + 30 # 12:30: leaves 30 minutes for a rollback before 13:00
$WindowEnd = 13 * 60

if (-not $EvidenceDir) {
    if ($Rollback) {
        $last = Get-ChildItem -LiteralPath $EvRoot -Directory -Filter 'night7_upgrade_*' -ErrorAction SilentlyContinue |
            Where-Object { Test-Path (Join-Path $_.FullName 'pre\hashes.txt') } | Sort-Object Name | Select-Object -Last 1
        if ($last) { $EvidenceDir = $last.FullName }
    } else {
        $EvidenceDir = Join-Path $EvRoot ('night7_upgrade_' + (Get-Date -Format 'yyyyMMdd_HHmmss'))
        if (-not $Confirm) { $EvidenceDir += '_dryrun' }
    }
}
if (-not $EvidenceDir) {
    'Refused: no night-7 evidence folder with pre\hashes.txt found under C:\aam_trial_evidence; pass -EvidenceDir.'
    'By hand (README section 6): & "C:\Program Files\AAM Backup\aam.exe" rollback   - or: Stop-Service AamBackup;'
    'copy aam.exe.prev over aam.exe and rclone.exe.prev over rclone.exe; move run\maintenance.flag away; Start-Service AamBackup.'
    exit 1
}
$StatusFile = Join-Path $EvidenceDir 'status.txt'
$LogFile = Join-Path $EvidenceDir 'upgrade.log'
$ResultsFile = Join-Path $EvidenceDir 'results.tsv'
$StopFile = Join-Path $EvidenceDir 'stop.request'
$PreDir = Join-Path $EvidenceDir 'pre'
$Scratch = Join-Path $EvidenceDir 'dbcopies'

function Log([string]$m) {
    $line = '{0}  {1}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $m
    if (Test-Path -LiteralPath $EvidenceDir) { Add-Content -LiteralPath $LogFile -Value $line -Encoding UTF8 }
    Write-Host $line
}
function Set-Status([string]$m) {
    if (Test-Path -LiteralPath $EvidenceDir) { Write-UpgUtf8 $StatusFile ("{0}  {1}`r`n" -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $m) }
    Log "STATUS $m"
}
function Check([string]$Group, [string]$Name, [bool]$Ok, [string]$Detail) {
    $state = $(if ($Ok) { 'PASS' } else { 'FAIL' })
    [void]$Results.Add([pscustomobject]@{ Group = $Group; Check = $Name; State = $state; Detail = $Detail })
    if (Test-Path -LiteralPath $EvidenceDir) {
        Add-Content -LiteralPath $ResultsFile -Value ("{0}`t{1}`t{2}`t{3}`t{4}" -f (Get-Date -Format 'HH:mm:ss'), $Group, $Name, $state, ($Detail -replace "[`r`n`t]+", ' ')) -Encoding UTF8
    }
    Log ("{0} [{1}] {2}: {3}" -f $state, $Group, $Name, $Detail)
}
function Aam([string[]]$ArgList, [int]$TimeoutSec = 600) {
    $r = Invoke-UpgExe -File $AamExe -ArgList $ArgList -TimeoutSec $TimeoutSec
    Log ("aam {0}: exit {1}" -f ($ArgList -join ' '), $r.Exit)
    if (Test-Path -LiteralPath $EvidenceDir) { Add-Content -LiteralPath $LogFile -Value $r.Out -Encoding UTF8 }
    return $r
}
function Get-Rows([string]$Query, [string[]]$Extra = @()) {
    New-Item -ItemType Directory -Force $Scratch | Out-Null
    return Get-UpgDbRows -DataRoot $DataRoot -Into $Scratch -Python $Python -Query $Query -Extra $Extra
}
# Invoke-DoctorAsSystem runs `aam doctor` as SYSTEM (the service's account) through the task AAMTrialDoctor,
# as tools/trial/doctor_as_system.ps1 does, and returns its output.
function Invoke-DoctorAsSystem([string]$OutFile) {
    $cmd = "& '$AamExe' doctor *> '$OutFile'"
    $a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument "-NoProfile -ExecutionPolicy Bypass -Command `"$cmd`""
    $p = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
    Register-ScheduledTask -TaskName 'AAMTrialDoctor' -TaskPath '\' -Action $a -Principal $p -Force | Out-Null
    Start-ScheduledTask -TaskName 'AAMTrialDoctor'
    for ($i = 0; $i -lt 150; $i++) {
        Start-Sleep -Seconds 2
        if ((Get-ScheduledTask -TaskName 'AAMTrialDoctor').State -eq 'Ready' -and (Test-Path $OutFile) -and (Get-Item $OutFile).Length -gt 200) { break }
    }
    if (-not (Test-Path $OutFile)) { return '' }
    return (Get-Content -LiteralPath $OutFile -Raw)
}
# Get-SvcState is what the upgrade re-applies and must leave as it was: service account and start type, the
# watchdog task's program and arguments, and whether port 8443 listens. Spaces become '_' (hashes.txt format).
function Get-SvcState {
    $s = Get-CimInstance Win32_Service -Filter "Name='$Svc'" -ErrorAction SilentlyContinue
    $task = Get-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog' -ErrorAction SilentlyContinue
    $act = '-'
    if ($task) { $act = ($task.Actions | ForEach-Object { "$($_.Execute) $($_.Arguments)" }) -join ';' }
    $l = [bool](Get-NetTCPConnection -LocalPort 8443 -State Listen -ErrorAction SilentlyContinue)
    $v = $(if ($s) { "account=$($s.StartName)|start=$($s.StartMode)|delayed=$($s.DelayedAutoStart)" } else { 'service=absent' }) + "|task=$act|listen8443=$l"
    return ($v -replace '\s', '_')
}
function Read-PreHashes {
    $f = Join-Path $PreDir 'hashes.txt'
    $h = @{}
    if (Test-Path $f) { foreach ($ln in Get-Content $f) { if ($ln -match '^([^=\s]+)=(\S+)$') { $h[$Matches[1]] = $Matches[2] } } }
    return $h
}

# ------------------------------------------------------------------ plan text
function Show-UpgradePlan {
    @"
NIGHT-7 UPGRADE OF THE REAL INSTALL (service $Svc) - P216, gates G4 and G6
Installer:          $Installer
Installer SHA-256:  $InstallerSha256 (must match)
New aam.exe SHA-256: $NewAamSha256 (dist\aam.exe of build B; checked after the upgrade)
Evidence folder:    $EvidenceDir
Steps:
  1. Pre-checks (read-only; any FAIL is NO-GO): elevated; box time 10:00 to 12:30;
     -MorningCheckDone given (night-6 morning check ticked in the deploy doc); last night's scheduled backup rows
     of nas and cloud SUCCESS; no RUNNING or QUEUED row of any job; no rclone.exe running from the install folder;
     no open incident (or -AcceptOpenIncidents); service Running, heartbeat under 2 minutes old, no maintenance.flag;
     installer hash; installed aam.exe is not already build B; no aam.exe.prev yet; 2 GB free on C:.
  2. Evidence snapshot to $PreDir (database copy, config.toml, logs, trace, run logs, reports, service and task
     settings, aam.exe and rclone.exe of build A for a hand rollback, hashes, doctor as SYSTEM, run rows).
  3. Upgrade: Start-Process '$Installer' /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /LOG=<evidence>\setup_upgrade.log -Wait
     (the INSTALLED build A runs 'aam.exe install --upgrade --quiet --new-bin <staging>'; it does not wait for a
     running backup, which is why step 1 refuses one).
  4. Post-checks (any FAIL means roll back): installer exit 0; aam.exe = build B hash; aam.exe.prev and
     rclone.exe.prev = the build-A hashes; service Running; service account, start type, watchdog task action
     and the 8443 listener the same as before the upgrade; heartbeat written after the upgrade; maintenance.flag
     gone; config.toml and secrets.dpapi unchanged; doctor as SYSTEM has no FAIL beyond the pre-upgrade list;
     no new open incident; $(if ($PostRun) { 'one manual backup each to nas and cloud ends SUCCESS with runs.app_version of build B (-PostRun)' } else { 'no manual backups (add -PostRun; otherwise night 7 is the first run on B)' }).
  5. On a FAIL: the rollback commands are printed; run this script with -Rollback -Confirm (README section 6).
"@
}
function Show-RollbackPlan {
    @"
ROLLBACK OF THE NIGHT-7 UPGRADE (service $Svc)
Evidence folder of the upgrade: $EvidenceDir
Automatic choice, in this order:
  a. aam.exe is build B and aam.exe.prev exists:  & '$AamExe' rollback
     (build B's rollback: stop service, swap .prev back, start; config.toml.bak only if its schema differs)
  b. otherwise, by hand: Stop-Service $Svc (wait up to 6 min); copy aam.exe.prev (or $PreDir\aam.exe) over
     aam.exe and rclone.exe.prev (or $PreDir\rclone.exe) over rclone.exe; move a leftover maintenance.flag into
     the evidence folder; Start-Service $Svc
Then: aam.exe = the pre-upgrade hash; service Running; heartbeat fresh; flag gone; doctor as SYSTEM no new FAIL;
$(if ($PostRun) { 'one manual backup each to nas and cloud SUCCESS (-PostRun)' } else { 'no manual backups (add -PostRun)' }).
"@
}

# ------------------------------------------------------------------ pre-checks (read-only)
function Invoke-PreChecks {
    $g = 'pre'
    Check $g 'elevated' (Test-UpgElevated) ''
    $now = Get-Date; $m = $now.Hour * 60 + $now.Minute
    Check $g 'box time 10:00 to 12:30 (or -AnyTime)' ([bool]$AnyTime -or ($m -ge $WindowStart -and $m -lt $LatestStart)) $now.ToString('yyyy-MM-dd HH:mm')
    $night = [int][math]::Floor(($now.Date - [datetime]'2026-12-04').TotalDays)
    Log "nights completed since the 2026-12-04 install: $night (P216 plans the upgrade after night 6, before night 7)"
    Check $g 'night-6 morning check done (-MorningCheckDone)' ([bool]$MorningCheckDone) 'tick the deploy doc checklist first'
    $s = Get-CimInstance Win32_Service -Filter "Name='$Svc'"
    Check $g 'service running' ($s -and $s.State -eq 'Running') $(if ($s) { "$($s.State) $($s.StartName) $($s.StartMode)" } else { 'absent' })
    $hbAge = 99999
    if (Test-Path $HeartbeatFile) { $hbAge = [int]((Get-Date) - (Get-Item $HeartbeatFile).LastWriteTime).TotalSeconds }
    Check $g 'heartbeat under 2 minutes old' ($hbAge -lt 120) "$hbAge s"
    Check $g 'no maintenance.flag' (-not (Test-Path $FlagFile)) $FlagFile
    $rows = Get-Rows 'runs' @('40')
    if ($null -eq $rows) {
        Check $g 'database readable (copy)' $false 'NO-GO: run state not known'
    } else {
        $yday = (Get-Date).Date.AddDays(-1).ToString('yyyy-MM-dd')
        foreach ($t in @('nas', 'cloud')) {
            $last = $rows | Where-Object { $_.job -eq 'backup' -and $_.target -eq $t -and $_.trigger -eq 'scheduled' } | Select-Object -Last 1
            # -AnyTime (owner fast-forward, trial box): the latest scheduled row counts even when it ran today.
            $ok = $last -and $last.status -eq 'SUCCESS' -and ($last.scheduled_for.StartsWith($yday) -or [bool]$AnyTime)
            Check $g "last night's scheduled $t backup SUCCESS" ([bool]$ok) $(if ($last) { (Format-UpgRuns @($last)).Trim() } else { 'no scheduled row' })
        }
    }
    $busy = Get-Rows 'busy'
    Check $g 'no RUNNING or QUEUED run (any job)' ($null -ne $busy -and $busy.Count -eq 0) (Format-UpgRuns $busy)
    $rc = Get-UpgRcloneProcs $BinDir
    Check $g 'no rclone.exe running from the install folder' ($rc.Count -eq 0) "$($rc.Count) running"
    $inc = Get-Rows 'incidents'
    $incText = $(if ($null -eq $inc) { 'not readable' } else { (($inc | ForEach-Object { "$($_.fault_code) $($_.target) opened $($_.opened_at)" }) -join '; ') })
    Check $g 'no open incident (or -AcceptOpenIncidents)' ($null -ne $inc -and ($inc.Count -eq 0 -or $AcceptOpenIncidents)) $incText
    $ih = Get-UpgHash $Installer
    Check $g 'installer present, SHA-256 matches' ($Installer -ne '' -and $ih -ne 'absent' -and $ih -eq $InstallerSha256.ToUpperInvariant()) "have $ih"
    Check $g '-NewAamSha256 given' ($NewAamSha256 -match '^[0-9A-Fa-f]{64}$') $NewAamSha256
    $cur = Get-UpgHash $AamExe
    Check $g 'installed aam.exe is not already build B' ($cur -ne 'absent' -and $cur -ne $NewAamSha256.ToUpperInvariant()) $cur
    $hasPrev = Test-Path ($AamExe + '.prev')
    Check $g 'no aam.exe.prev yet (build A would overwrite it; or -ReplacePrev)' ((-not $hasPrev) -or [bool]$ReplacePrev) $(if ($hasPrev) { 'present: ' + (Get-UpgHash ($AamExe + '.prev')) } else { '' })
    $free = (Get-PSDrive C).Free
    Check $g '2 GB free on C:' ($free -gt 2GB) ('{0:N1} GB' -f ($free / 1GB))
    Check $g 'python for the read-only database copy' (Test-Path -LiteralPath $Python) $Python
    # Recorded, not judged: the post-checks compare these with the values taken right before the upgrade.
    Log ('service and task state now: ' + (Get-SvcState))
}

# ------------------------------------------------------------------ evidence snapshot
function Save-Evidence([string]$Into) {
    New-Item -ItemType Directory -Force $Into | Out-Null
    New-Item -ItemType Directory -Force (Join-Path $Into 'db') | Out-Null
    Copy-Item (Join-Path $DataRoot 'aam.db*') (Join-Path $Into 'db') -ErrorAction SilentlyContinue
    Copy-Item (Join-Path $DataRoot 'config.toml') $Into -ErrorAction SilentlyContinue
    foreach ($x in @('logs', 'trace', 'run_logs')) { Copy-Item (Join-Path $DataRoot $x) (Join-Path $Into $x) -Recurse -ErrorAction SilentlyContinue }
    Copy-Item (Join-Path $DataRoot 'install-report-*.txt') $Into -ErrorAction SilentlyContinue
    Copy-Item (Join-Path $DataRoot 'upgrade-report-*.txt') $Into -ErrorAction SilentlyContinue
    Copy-Item (Join-Path $DataRoot 'run\commands.jsonl') $Into -ErrorAction SilentlyContinue
    Copy-Item (Join-Path $DataRoot 'run\watchdog_state.json') $Into -ErrorAction SilentlyContinue
    & sc.exe qc $Svc > (Join-Path $Into 'sc_qc.txt')
    & sc.exe qfailure $Svc > (Join-Path $Into 'sc_qfailure.txt')
    & schtasks.exe /query /tn '\AAM\Watchdog' /xml > (Join-Path $Into 'watchdog_task.xml')
    Get-ChildItem -LiteralPath $BinDir | Select-Object Name, Length, LastWriteTime | Format-Table -AutoSize | Out-String | Out-File (Join-Path $Into 'bin_listing.txt') -Encoding utf8
    $py = Join-Path $PSScriptRoot 'upgrade_db_query.py'
    foreach ($q in @('runs', 'incidents')) {
        $r = Invoke-UpgExe -File $Python -ArgList @('-I', $py, (Join-Path $Into 'db'), $q, '60')
        Write-UpgUtf8 (Join-Path $Into "db_$q.tsv") $r.Out
    }
    $v = Aam @('version')
    Write-UpgUtf8 (Join-Path $Into 'version.txt') $v.Out
}

# ------------------------------------------------------------------ post-checks
function Invoke-PostChecks([string]$Group, [datetime]$Since, [string]$WantAam, $Pre, [bool]$CheckPrev) {
    $deadline = (Get-Date).AddSeconds(180)
    $running = $false; $hbOk = $false; $flagGone = $false
    while ((Get-Date) -lt $deadline -and -not ($running -and $hbOk -and $flagGone)) {
        $s = Get-Service -Name $Svc -ErrorAction SilentlyContinue
        $running = $s -and $s.Status -eq 'Running'
        $hbOk = (Test-Path $HeartbeatFile) -and ((Get-Item $HeartbeatFile).LastWriteTime -gt $Since)
        $flagGone = -not (Test-Path $FlagFile)
        if (-not ($running -and $hbOk -and $flagGone)) { Start-Sleep -Seconds 5 }
    }
    $s = Get-CimInstance Win32_Service -Filter "Name='$Svc'"
    Check $Group 'service Running' $running $(if ($s) { "$($s.State) $($s.StartName) $($s.StartMode)" } else { 'absent' })
    $st = Get-SvcState
    Check $Group 'service account, start type, watchdog task action, 8443 listener: same as before' ($st -eq $Pre['svc_state']) "now $st before $($Pre['svc_state'])"
    Check $Group 'heartbeat written after the step' $hbOk $(if (Test-Path $HeartbeatFile) { (Get-Item $HeartbeatFile).LastWriteTime.ToString('HH:mm:ss') } else { 'none' })
    Check $Group 'maintenance.flag gone' $flagGone ''
    $h = Get-UpgHash $AamExe
    Check $Group 'aam.exe is the expected build' ($h -eq $WantAam.ToUpperInvariant()) "have $h want $WantAam"
    if ($CheckPrev) {
        Check $Group 'aam.exe.prev = build A' ((Get-UpgHash ($AamExe + '.prev')) -eq $Pre['aam.exe']) ''
        Check $Group 'rclone.exe.prev = build A rclone' ((Get-UpgHash ($RcloneExe + '.prev')) -eq $Pre['rclone.exe']) ''
    }
    Check $Group 'config.toml unchanged' ((Get-UpgHash (Join-Path $DataRoot 'config.toml')) -eq $Pre['config.toml']) ''
    Check $Group 'secrets.dpapi unchanged' ((Get-UpgHash (Join-Path $DataRoot 'secrets.dpapi')) -eq $Pre['secrets.dpapi']) ''
    $docOut = Invoke-DoctorAsSystem (Join-Path $EvidenceDir "doctor_system_$Group.txt")
    $fails = Get-UpgDoctorFails $docOut
    $base = @(($Pre['doctor_fails'] -split ',') | Where-Object { $_ -ne '' -and $_ -ne '-' })
    $new = @($fails | Where-Object { $base -notcontains $_ })
    Check $Group 'doctor as SYSTEM: no FAIL beyond the pre-upgrade list' ($docOut -ne '' -and $new.Count -eq 0) ("now [{0}] before [{1}]" -f ($fails -join ','), ($base -join ','))
    $inc = Get-Rows 'incidents'
    $preInc = @(($Pre['open_incidents'] -split ',') | Where-Object { $_ -ne '' -and $_ -ne '-' })
    $newInc = @($inc | Where-Object { $preInc -notcontains $_.key })
    Check $Group 'no new open incident' ($null -ne $inc -and $newInc.Count -eq 0) (($newInc | ForEach-Object { "$($_.fault_code) $($_.target)" }) -join '; ')
    if ($PostRun) {
        $max = 0
        $rows = Get-Rows 'runs' @('1')
        if ($rows -and $rows.Count -gt 0) { $max = [int]$rows[-1].id }
        foreach ($t in @('nas', 'cloud')) { $null = Aam @('run', 'backup', '--target', $t) }
        $deadline = (Get-Date).AddMinutes(20); $mine = @()
        while ((Get-Date) -lt $deadline) {
            Start-Sleep -Seconds 15
            $rows = Get-Rows 'runs' @('20')
            if ($null -eq $rows) { continue }
            $mine = @($rows | Where-Object { [int]$_.id -gt $max -and $_.job -eq 'backup' })
            if ($mine.Count -ge 2 -and @($mine | Where-Object { $_.status -in @('QUEUED', 'RUNNING') }).Count -eq 0) { break }
        }
        $v = Aam @('version'); $app = ''
        if ($v.Out -match 'aam (\S+)') { $app = $Matches[1] }
        foreach ($t in @('nas', 'cloud')) {
            $tr = @($mine | Where-Object { $_.target -eq $t })
            $ok = $tr.Count -gt 0 -and @($tr | Where-Object { $_.status -ne 'SUCCESS' -or $_.app_version -ne $app }).Count -eq 0
            Check $Group "manual $t backup SUCCESS on the running build ($app)" $ok ((Format-UpgRuns $tr).Trim())
        }
    }
}

function Show-RollbackCommands {
    @"
=== ROLLBACK (a post-check failed) ===
Preferred, detached, with checks:
  powershell -NoProfile -ExecutionPolicy Bypass -File $PSCommandPath -Rollback -EvidenceDir $EvidenceDir -Confirm
The same by hand, elevated:
  & '$AamExe' rollback                                   # when aam.exe is build B and aam.exe.prev exists
  # otherwise:
  Stop-Service $Svc                                      # already stopped is fine
  Copy-Item '$AamExe.prev' '$AamExe' -Force              # or $PreDir\aam.exe
  Copy-Item '$RcloneExe.prev' '$RcloneExe' -Force        # or $PreDir\rclone.exe
  if (Test-Path '$FlagFile') { Move-Item '$FlagFile' '$EvidenceDir\maintenance.flag.moved' }
  Start-Service $Svc
Then check: Get-Service $Svc; Get-FileHash '$AamExe' (= aam.exe in $PreDir\hashes.txt); tools/trial/doctor_as_system.ps1
"@
}

# ------------------------------------------------------------------ rollback worker
function Invoke-RollbackWork {
    $pre = Read-PreHashes
    if (-not $pre['aam.exe']) { throw "no pre-upgrade hashes in $PreDir\hashes.txt: pass -EvidenceDir of the night-7 upgrade" }
    Set-Status 'rollback: evidence snapshot'
    Save-Evidence (Join-Path $EvidenceDir ('rollback_pre_' + (Get-Date -Format 'HHmmss')))
    $cur = Get-UpgHash $AamExe
    $t0 = Get-Date
    $done = $false
    if ($NewAamSha256 -and $cur -eq $NewAamSha256.ToUpperInvariant() -and (Test-Path ($AamExe + '.prev'))) {
        Set-Status 'rollback: aam rollback (build B)'
        $r = Aam @('rollback') 900
        $done = ($r.Exit -eq 0)
        if (-not $done) { Log 'aam rollback failed: falling back to the hand steps' }
    } elseif ((Test-Path ($AamExe + '.prev')) -and $cur -ne $pre['aam.exe']) {
        Set-Status 'rollback: aam rollback (installed build, .prev present)'
        $r = Aam @('rollback') 900
        $done = ($r.Exit -eq 0)
        if (-not $done) { Log 'aam rollback failed: falling back to the hand steps' }
    }
    if (-not $done) {
        Set-Status 'rollback: hand steps'
        $s = Get-Service -Name $Svc
        if ($s.Status -ne 'Stopped') {
            Stop-Service -Name $Svc -ErrorAction SilentlyContinue
            $s.WaitForStatus('Stopped', [TimeSpan]::FromMinutes(6))
        }
        if ((Get-UpgHash $AamExe) -ne $pre['aam.exe']) {
            $srcA = $(if ((Get-UpgHash ($AamExe + '.prev')) -eq $pre['aam.exe']) { $AamExe + '.prev' } else { Join-Path $PreDir 'aam.exe' })
            if ((Get-UpgHash $srcA) -ne $pre['aam.exe']) { throw "no copy of build A's aam.exe with hash $($pre['aam.exe'])" }
            if (Test-Path $AamExe) { Copy-Item $AamExe (Join-Path $EvidenceDir 'aam.exe.replaced') -Force }
            Copy-Item $srcA $AamExe -Force
        }
        if ((Get-UpgHash $RcloneExe) -ne $pre['rclone.exe']) {
            $srcR = $(if ((Get-UpgHash ($RcloneExe + '.prev')) -eq $pre['rclone.exe']) { $RcloneExe + '.prev' } else { Join-Path $PreDir 'rclone.exe' })
            if ((Get-UpgHash $srcR) -eq $pre['rclone.exe']) { Copy-Item $srcR $RcloneExe -Force }
        }
        if (Test-Path $FlagFile) { Move-Item $FlagFile (Join-Path $EvidenceDir ('maintenance.flag.moved_' + (Get-Date -Format 'HHmmss'))) }
        Start-Service -Name $Svc
    }
    Log ("rollback steps took {0} s" -f [int]((Get-Date) - $t0).TotalSeconds)
    # Heartbeat must be newer than the end of the rollback steps (the restarted service writes it every 30 s).
    Invoke-PostChecks 'rollback' (Get-Date) $pre['aam.exe'] $pre $false
}

# ------------------------------------------------------------------ upgrade worker
function Invoke-UpgradeWork {
    Set-Status 'pre-checks'
    Invoke-PreChecks
    $f = @($Results | Where-Object { $_.State -eq 'FAIL' })
    if ($f.Count -gt 0) { Set-Status ('NO-GO: ' + (($f | ForEach-Object { $_.Check }) -join '; ')); return }
    if (Test-Path $StopFile) { Set-Status 'stop.request: not started'; return }
    Set-Status 'evidence snapshot'
    Save-Evidence $PreDir
    Copy-Item $AamExe (Join-Path $PreDir 'aam.exe') -Force
    Copy-Item $RcloneExe (Join-Path $PreDir 'rclone.exe') -Force
    if ($ReplacePrev) {
        # Keep the earlier upgrade's .prev files: the upgrade overwrites them with build A.
        $old = Join-Path $PreDir 'old_prev'
        New-Item -ItemType Directory -Force -Path $old | Out-Null
        foreach ($f in @(($AamExe + '.prev'), ($RcloneExe + '.prev'))) { if (Test-Path $f) { Copy-Item $f $old -Force } }
    }
    $docOut = Invoke-DoctorAsSystem (Join-Path $PreDir 'doctor_system.txt')
    $fails = Get-UpgDoctorFails $docOut
    $inc = Get-Rows 'incidents'
    $pre = [ordered]@{
        'aam.exe'        = Get-UpgHash $AamExe
        'rclone.exe'     = Get-UpgHash $RcloneExe
        'config.toml'    = Get-UpgHash (Join-Path $DataRoot 'config.toml')
        'secrets.dpapi'  = Get-UpgHash (Join-Path $DataRoot 'secrets.dpapi')
        'doctor_fails'   = $(if ($fails.Count) { $fails -join ',' } else { '-' })
        'open_incidents' = $(if ($inc -and $inc.Count) { ($inc | ForEach-Object { $_.key }) -join ',' } else { '-' })
        'svc_state'      = Get-SvcState
    }
    Write-UpgUtf8 (Join-Path $PreDir 'hashes.txt') ((($pre.Keys | ForEach-Object { "$_=$($pre[$_] -replace '\s', '_')" }) -join "`r`n") + "`r`n")
    Log ('pre: ' + (($pre.Keys | ForEach-Object { "$_=$($pre[$_])" }) -join '; '))
    if ($docOut -eq '') { Set-Status 'NO-GO: doctor as SYSTEM gave no output'; return }
    # Re-check the run state right before the installer (a run could have been queued meanwhile).
    $busy = Get-Rows 'busy'
    if ($null -eq $busy -or $busy.Count -gt 0 -or (Get-UpgRcloneProcs $BinDir).Count -gt 0) { Set-Status ("NO-GO: a backup is running or queued`n" + (Format-UpgRuns $busy)); return }
    if (Test-Path $StopFile) { Set-Status 'stop.request: not started'; return }

    Set-Status 'UPGRADE RUNNING: do not interrupt'
    Unblock-File -LiteralPath $Installer -ErrorAction SilentlyContinue
    $setupLog = Join-Path $EvidenceDir 'setup_upgrade.log'
    $t0 = Get-Date
    $p = Start-Process -FilePath $Installer -ArgumentList @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', "/LOG=$setupLog") -Wait -PassThru
    $t1 = Get-Date
    Log ("installer exit {0} in {1} s" -f $p.ExitCode, [int]($t1 - $t0).TotalSeconds)
    $setupText = $(if (Test-Path $setupLog) { Get-Content -LiteralPath $setupLog -Raw } else { '' })
    Check 'post' 'installer exit 0' ($p.ExitCode -eq 0) "exit $($p.ExitCode)"
    Check 'post' "setup log: 'aam.exe install exit code: 0'" ($setupText -match 'aam\.exe install exit code: 0') ''
    $rep = Get-ChildItem -LiteralPath $DataRoot -Filter 'upgrade-report-*.txt' -ErrorAction SilentlyContinue | Where-Object { $_.LastWriteTime -ge $t0.AddMinutes(-1) } | Sort-Object LastWriteTime | Select-Object -Last 1
    if ($rep) { Copy-Item $rep.FullName $EvidenceDir -Force; Log ("upgrade report:`n" + (Get-Content -LiteralPath $rep.FullName -Raw)) }
    Set-Status 'post-checks'
    Invoke-PostChecks 'post' $t1 $NewAamSha256 $pre $true
    Save-Evidence (Join-Path $EvidenceDir 'post')
}

# ------------------------------------------------------------------ entry
if (-not $Worker) {
    if ($Rollback) { Show-RollbackPlan } else { Show-UpgradePlan }
    if (-not $Confirm) {
        if ($Rollback) { 'Dry run: nothing done. Add -Confirm to roll back.'; exit 0 }
        New-Item -ItemType Directory -Force $EvidenceDir | Out-Null
        Invoke-PreChecks
        $f = @($Results | Where-Object { $_.State -eq 'FAIL' })
        if ($f.Count -gt 0) { "NO-GO ($($f.Count)):"; $f | ForEach-Object { "  - $($_.Check): $($_.Detail)" } } else { 'GO on the read-only pre-checks. Add -Confirm to upgrade.' }
        "(dry-run notes in $EvidenceDir)"
        exit 0
    }
    if ((Test-UpgNightWindow (Get-Date)) -and -not $AllowNightWindow) { 'Refused: inside the night window 22:30-06:00 (owner override: -AllowNightWindow).'; exit 1 }
    New-Item -ItemType Directory -Force $EvidenceDir | Out-Null
    $wargs = @('-Python', $Python, '-EvidenceDir', $EvidenceDir, '-Confirm', '-Worker')
    if ($Installer) { $wargs += @('-Installer', $Installer) }
    if ($InstallerSha256) { $wargs += @('-InstallerSha256', $InstallerSha256) }
    if ($NewAamSha256) { $wargs += @('-NewAamSha256', $NewAamSha256) }
    if ($MorningCheckDone) { $wargs += '-MorningCheckDone' }
    if ($AcceptOpenIncidents) { $wargs += '-AcceptOpenIncidents' }
    if ($PostRun) { $wargs += '-PostRun' }
    if ($AnyTime) { $wargs += '-AnyTime' }
    if ($ReplacePrev) { $wargs += '-ReplacePrev' }
    if ($Rollback) { $wargs += '-Rollback' }
    $console = Join-Path $EvidenceDir 'worker_console.log'
    $procId = Start-UpgDetached -ScriptPath $PSCommandPath -ScriptArgs $wargs -WorkDir $EvidenceDir -ConsoleLog $console
    "started worker (cmd.exe pid $procId); following $StatusFile (Ctrl+C stops only the following, not the worker)"
    $lastText = ''
    for ($i = 0; $i -lt 360; $i++) {
        Start-Sleep -Seconds 10
        $alive = [bool](Get-Process -Id $procId -ErrorAction SilentlyContinue)
        if (Test-Path $StatusFile) {
            $txt = (Get-Content -LiteralPath $StatusFile -Raw).Trim()
            if ($txt -ne $lastText) { $txt; $lastText = $txt }
            if ($txt -match 'DONE|NO-GO|stop\.request|ERROR') { break }
        }
        if (-not $alive) {
            "The worker has ended without a final status. Its console output ($console):"
            if (Test-Path $console) { Get-Content -LiteralPath $console -Tail 40 }
            break
        }
    }
    if (Test-Path $ResultsFile) { ''; Get-Content -LiteralPath $ResultsFile }
    exit 0
}

if (-not $Confirm) { 'Refused: -Worker needs -Confirm.'; exit 1 }
New-Item -ItemType Directory -Force $EvidenceDir | Out-Null
try {
    if ($Rollback) { Invoke-RollbackWork } else { Invoke-UpgradeWork }
    if (-not (Test-Path $StatusFile) -or -not ((Get-Content -LiteralPath $StatusFile -Raw) -match 'NO-GO|stop\.request')) {
        $f = @($Results | Where-Object { $_.State -eq 'FAIL' })
        $what = $(if ($Rollback) { 'rollback' } else { 'upgrade' })
        if ($f.Count -gt 0) {
            if (-not $Rollback) { Log (Show-RollbackCommands) }
            Set-Status ("DONE $what with $($f.Count) FAIL: " + (($f | ForEach-Object { "$($_.Group) $($_.Check)" }) -join '; ') + $(if (-not $Rollback) { " -> ROLL BACK: see $LogFile" } else { '' }))
        } else {
            Set-Status "DONE ${what}: all checks PASS"
        }
    }
} catch {
    Log "ERROR: $($_.Exception.Message)"
    if (-not $Rollback) { Log (Show-RollbackCommands) }
    Set-Status "ERROR: $($_.Exception.Message) (see $LogFile)"
}
