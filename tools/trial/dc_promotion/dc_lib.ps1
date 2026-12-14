# dc_lib.ps1 - shared helpers of the domain-controller promotion runbook of the trial box (P294).
# Dot-sourced by 01..08. Windows PowerShell 5.1, ASCII only. Read docs/DC_PROMOTION_PLAN_2026-12-14.md first.
# Rules: every script that changes something does nothing unless -Execute is given (default is a dry run that
# prints what it would do); nothing deletes evidence; secrets (the DSRM password) are never printed or logged.
$ErrorActionPreference = 'Stop'

$script:Aam      = 'C:\Program Files\AAM Backup\aam.exe'
$script:DataRoot = 'C:\ProgramData\AAM'
$script:Python   = 'C:\Program Files\Python312\python.exe'
$script:StageDir = 'C:\v2trial_stage'
$script:StateDir = 'C:\v2trial_stage\dc_promotion'
$script:StateFile = 'C:\v2trial_stage\dc_promotion\state.json'
$script:SecretsDir = 'C:\v2trial_stage\fresh_secrets'
$script:DsrmFile = 'C:\v2trial_stage\fresh_secrets\dsrm_password.dpapi'
$script:DomainName = 'ad.innoviztatechnologies.com'
$script:NetbiosName = 'INNOVIZTA'
$script:ServiceName = 'AamBackup'
$script:EvidDir = $null

# Existing helpers (Invoke-UpgExe, Get-UpgDbRows, Get-UpgDoctorFails, Test-UpgElevated, Invoke-AamRun). Staged flat
# next to this file by run_remote.sh; in the repo they are one and two folders up.
foreach ($c in @($PSScriptRoot, (Join-Path $PSScriptRoot '..'), (Join-Path $PSScriptRoot '..\final_tests'))) {
    if ((Test-Path (Join-Path $c 'upgrade_common.ps1')) -and -not (Get-Command Invoke-UpgExe -ErrorAction SilentlyContinue)) { . (Join-Path $c 'upgrade_common.ps1') }
}
foreach ($c in @($PSScriptRoot)) {   # ft_lib needs upgrade_common.ps1 in its own folder: only the flat staged layout works
    if ((Test-Path (Join-Path $c 'ft_lib.ps1')) -and (Test-Path (Join-Path $c 'upgrade_common.ps1')) -and -not (Get-Command Invoke-AamRun -ErrorAction SilentlyContinue)) { . (Join-Path $c 'ft_lib.ps1') }
}
# ft_lib and this file share one script scope, so Invoke-AamRun writes its evidence into $script:EvidDir (set by Initialize-DcRun).

function Initialize-DcRun {
    param([string]$Name)
    New-Item -ItemType Directory -Force $script:StateDir | Out-Null
    $d = 'C:\aam_trial_evidence\dc_promotion_' + (Get-Date -Format 'yyyyMMdd')
    New-Item -ItemType Directory -Force $d | Out-Null
    $script:EvidDir = $d
    $script:LogFile = Join-Path $d ($Name + '.log')
    Write-DcLog "start $Name as $([Environment]::UserName) on $env:COMPUTERNAME"
}
function Write-DcLog {
    param([string]$Msg)
    $line = '{0} {1}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $Msg
    Write-Host $line
    if ($script:LogFile) { Add-Content -LiteralPath $script:LogFile -Value $line -Encoding UTF8 }
}
function Assert-Elevated {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $p = New-Object Security.Principal.WindowsPrincipal($id)
    if (-not $p.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Run elevated (administrator).' }
}
function Save-DcState([hashtable]$S) {
    New-Item -ItemType Directory -Force $script:StateDir | Out-Null
    ($S | ConvertTo-Json -Depth 6) | Set-Content -LiteralPath $script:StateFile -Encoding UTF8
}
function Get-DcState {
    if (-not (Test-Path $script:StateFile)) { return $null }
    return (Get-Content -LiteralPath $script:StateFile -Raw | ConvertFrom-Json)
}
function Convert-MaskToPrefix([string]$Mask) {
    $bits = 0
    foreach ($o in $Mask.Split('.')) { $b = [int]$o; while ($b -gt 0) { $bits += ($b -band 1); $b = $b -shr 1 } }
    return $bits
}
# The latest local time a step may start (default 18:30; the whole test must be done and clean before 21:00).
function Assert-NotLate([string]$Latest) {
    $t = [datetime]::ParseExact($Latest, 'HH:mm', [Globalization.CultureInfo]::InvariantCulture)
    $limit = (Get-Date).Date.Add($t.TimeOfDay)
    if ((Get-Date) -gt $limit) { throw ("It is after $Latest. Do not start this step today (the box must be clean before 21:00 IST). Refused.") }
}
# What is running that must not be disturbed. Returns an array of plain-text reasons; empty = quiet.
function Get-DcBusyReasons {
    $why = New-Object System.Collections.ArrayList
    # 1. Backup rows RUNNING or QUEUED (database copy, read only).
    $into = Join-Path $script:StateDir 'dbcopy'
    $rows = $null
    try { $rows = Get-UpgDbRows -DataRoot $script:DataRoot -Into $into -Python $script:Python -Query 'busy' } catch { $rows = $null }
    if ($null -eq $rows) { [void]$why.Add('the database could not be read, so a running backup cannot be ruled out') }
    else { foreach ($r in @($rows)) { [void]$why.Add("backup row $($r.id) $($r.job)/$($r.target) is $($r.status)") } }
    # 2. rclone, or a CLI aam.exe (not the service process).
    $svcPid = 0
    $svc = Get-CimInstance Win32_Service -Filter "Name='$($script:ServiceName)'" -ErrorAction SilentlyContinue
    if ($svc) { $svcPid = [int]$svc.ProcessId }
    foreach ($p in @(Get-CimInstance Win32_Process -Filter "Name='rclone.exe'" -ErrorAction SilentlyContinue)) { [void]$why.Add("rclone.exe is running (pid $($p.ProcessId))") }
    foreach ($p in @(Get-CimInstance Win32_Process -Filter "Name='aam.exe'" -ErrorAction SilentlyContinue)) {
        if ([string]$p.CommandLine -match 'aam\.exe"?\s+watchdog\b') { continue }   # the 10-minute Watchdog task: a short health check, not a backup
        if ([int]$p.ProcessId -ne $svcPid) { [void]$why.Add("aam.exe is running outside the service (pid $($p.ProcessId): $($p.CommandLine))") }
    }
    # 3. Another test: its scripts (restore, Defender, scale, churn, lab) or a Defender scan.
    foreach ($p in @(Get-CimInstance Win32_Process -Filter "Name='powershell.exe' or Name='python.exe' or Name='MpCmdRun.exe' or Name='robocopy.exe'" -ErrorAction SilentlyContinue)) {
        if ([int]$p.ProcessId -eq $PID) { continue }
        $cl = [string]$p.CommandLine
        if ($p.Name -eq 'MpCmdRun.exe' -and $cl -match '-Scan') { [void]$why.Add("a Defender scan is running (pid $($p.ProcessId))"); continue }
        if ($p.Name -eq 'MpCmdRun.exe') { continue }   # Defender cloud-protection helper (SpyNetServiceDss): not a test, not a scan
        if ($p.Name -eq 'robocopy.exe') { [void]$why.Add("robocopy is running (pid $($p.ProcessId))"); continue }
        if ($cl -match '0[1-8]_(precheck|static_ip|install_features|promote|post_promotion|post_checks|remake_cert|rollback)\.ps1') { continue }
        if ($cl -match 'ft_|final_tests|aam_scale|scale|defender|restore|upgrade_|churn') {
            [void]$why.Add("a test script is running (pid $($p.ProcessId)): " + $cl.Substring(0, [Math]::Min(160, $cl.Length)))
        }
    }
    # 4. Scheduled tasks of the trial or the lab that are Running now.
    foreach ($t in @(Get-ScheduledTask -ErrorAction SilentlyContinue | Where-Object { $_.State -eq 'Running' -and ($_.TaskName -like 'AAM*' -or $_.TaskName -like 'AamLab*' -or $_.TaskPath -like '*AAM*') })) {
        [void]$why.Add("scheduled task $($t.TaskPath)$($t.TaskName) is running")
    }
    # 5. Maintenance flag of the product.
    if (Test-Path (Join-Path $script:DataRoot 'run\maintenance.flag')) { [void]$why.Add('run\maintenance.flag exists') }
    return @($why)
}
function Assert-Quiet {
    $w = @(Get-DcBusyReasons)
    if ($w.Count -gt 0) { foreach ($x in $w) { Write-DcLog "BUSY: $x" }; throw 'The box is not quiet. Refused. Wait and run the pre-check again.' }
    Write-DcLog 'quiet: no backup row RUNNING or QUEUED, no rclone, no test script, no Defender scan'
}
# The pre-check result must be fresh (default 45 min) and OK before any step that changes something.
function Assert-PrecheckFresh([int]$MaxMinutes = 45) {
    $s = Get-DcState
    if ($null -eq $s -or -not $s.precheck_ok) { throw 'No successful pre-check on record. Run 01_precheck.ps1 first.' }
    $age = ((Get-Date) - [datetime]$s.precheck_time).TotalMinutes
    if ($age -gt $MaxMinutes) { throw ("The pre-check is $([int]$age) minutes old (limit $MaxMinutes). Run 01_precheck.ps1 again.") }
    return $s
}
function Protect-Machine([string]$Plain, [string]$Path) {
    Add-Type -AssemblyName System.Security
    $b = [Text.Encoding]::UTF8.GetBytes($Plain)
    $e = [Security.Cryptography.ProtectedData]::Protect($b, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
    [IO.File]::WriteAllBytes($Path, $e)
}
function Unprotect-Machine([string]$Path) {
    Add-Type -AssemblyName System.Security
    $e = [IO.File]::ReadAllBytes($Path)
    $b = [Security.Cryptography.ProtectedData]::Unprotect($e, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
    return [Text.Encoding]::UTF8.GetString($b)
}
# A random password that meets domain complexity: letters of both cases, digits, two symbols; never printed.
function New-RandomPassword([int]$Length = 28) {
    $rng = New-Object Security.Cryptography.RNGCryptoServiceProvider
    $sets = @('ABCDEFGHJKLMNPQRSTUVWXYZ', 'abcdefghijkmnopqrstuvwxyz', '23456789', '#%+=?')
    $all = ($sets -join '')
    $pick = {
        param([string]$chars)
        $b = New-Object byte[] 4; $rng.GetBytes($b)
        return $chars[[int]([BitConverter]::ToUInt32($b, 0) % $chars.Length)]
    }
    $out = New-Object System.Collections.ArrayList
    foreach ($s in $sets) { [void]$out.Add((& $pick $s)) }
    while ($out.Count -lt $Length) { [void]$out.Add((& $pick $all)) }
    # Fisher-Yates shuffle
    for ($i = $out.Count - 1; $i -gt 0; $i--) {
        $b = New-Object byte[] 4; $rng.GetBytes($b)
        $j = [int]([BitConverter]::ToUInt32($b, 0) % ($i + 1))
        $t = $out[$i]; $out[$i] = $out[$j]; $out[$j] = $t
    }
    return (-join $out)
}
function Get-DcNic {
    $c = @(Get-CimInstance Win32_NetworkAdapterConfiguration -Filter 'IPEnabled=true' | Where-Object { $_.IPAddress -and $_.DefaultIPGateway })
    if ($c.Count -ne 1) { throw "Expected exactly one adapter with an IPv4 address and a default gateway, found $($c.Count)." }
    return $c[0]
}
function Add-Result {
    param([System.Collections.ArrayList]$List, [string]$Id, [string]$State, [string]$Detail)
    [void]$List.Add([pscustomobject]@{ Id = $Id; State = $State; Detail = $Detail })
    Write-DcLog ('{0,-5} {1,-28} {2}' -f $State, $Id, $Detail)
}
