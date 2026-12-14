# Shared helpers for the night-7 upgrade scripts (upgrade_rehearsal.ps1, upgrade_real_night7.ps1).
# Dot-source it: . (Join-Path $PSScriptRoot 'upgrade_common.ps1'). Windows PowerShell 5.1. It defines functions
# only and changes nothing by itself. Nothing here deletes a file (owner rule: never delete logs or evidence on
# the trial box); scratch database copies go into new folders.

$script:UpgRealBin = 'C:\Program Files\AAM Backup'
$script:UpgRealRoot = 'C:\ProgramData\AAM'
$script:UpgRealService = 'AamBackup'

function Format-UpgArg([string]$a) {
    if ($a -eq '') { return '""' }
    if ($a -match '[\s"]') { return '"' + ($a -replace '(\\*)"', '$1$1\"' -replace '(\\+)$', '$1$1') + '"' }
    return $a
}

# Invoke-UpgExe runs a program, optionally with standard input and extra environment variables, and returns
# @{Exit; Out} (stdout and stderr together). Exit -1 means it did not finish within TimeoutSec (it is killed).
function Invoke-UpgExe {
    param([string]$File, [string[]]$ArgList = @(), [string]$StdIn = '', [hashtable]$EnvAdd = @{}, [int]$TimeoutSec = 900)
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $File
    $psi.Arguments = (($ArgList | ForEach-Object { Format-UpgArg $_ }) -join ' ')
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.RedirectStandardInput = ($StdIn -ne '')
    $psi.CreateNoWindow = $true
    foreach ($k in $EnvAdd.Keys) { $psi.EnvironmentVariables[$k] = [string]$EnvAdd[$k] }
    try {
        $p = [System.Diagnostics.Process]::Start($psi)
    } catch {
        return [pscustomobject]@{ Exit = -2; Out = "could not start ${File}: $($_.Exception.Message)" }
    }
    $o = $p.StandardOutput.ReadToEndAsync()
    $e = $p.StandardError.ReadToEndAsync()
    if ($StdIn -ne '') { $p.StandardInput.Write($StdIn); $p.StandardInput.Close() }
    if (-not $p.WaitForExit($TimeoutSec * 1000)) {
        try { $p.Kill() } catch { }
        return [pscustomobject]@{ Exit = -1; Out = "TIMEOUT after $TimeoutSec s" }
    }
    $p.WaitForExit()
    return [pscustomobject]@{ Exit = $p.ExitCode; Out = ($o.Result + $e.Result) }
}

function Get-UpgHash([string]$Path) {
    if ([string]::IsNullOrEmpty($Path)) { return 'absent' }
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { return 'absent' }
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash
}

# Copy-UpgDb copies <home>\aam.db with -wal and -shm into a NEW folder under $Into and returns that folder.
function Copy-UpgDb([string]$DataRoot, [string]$Into) {
    $n = Join-Path $Into ('dbcopy_' + (Get-Date -Format 'yyyyMMdd_HHmmss_fff'))
    New-Item -ItemType Directory -Force $n | Out-Null
    Copy-Item -Path (Join-Path $DataRoot 'aam.db*') -Destination $n -ErrorAction Stop
    return $n
}

# Get-UpgDbRows runs upgrade_db_query.py on a fresh copy of the database. It returns an array of row objects,
# or $null when the database could not be read (callers treat $null as "not known", which is NO-GO).
function Get-UpgDbRows {
    param([string]$DataRoot, [string]$Into, [string]$Python, [string]$Query, [string[]]$Extra = @())
    $py = Join-Path $PSScriptRoot 'upgrade_db_query.py'
    # A copy of a live WAL database can be torn (copied mid-checkpoint): try up to three fresh copies.
    $r = $null
    for ($try = 1; $try -le 3; $try++) {
        $copy = $null
        try { $copy = Copy-UpgDb $DataRoot $Into } catch { $copy = $null }
        if ($copy) {
            $r = Invoke-UpgExe -File $Python -ArgList (@('-I', $py, $copy, $Query) + $Extra) -TimeoutSec 120
            if ($r.Exit -eq 0) { break }
        }
        $r = $null
        Start-Sleep -Seconds 2
    }
    if ($null -eq $r) { return $null }
    $lines = @($r.Out -split "`r?`n" | Where-Object { $_ -ne '' })
    if ($lines.Count -lt 1) { return $null }
    $head = $lines[0] -split "`t"
    $rows = @()
    for ($i = 1; $i -lt $lines.Count; $i++) {
        $f = $lines[$i] -split "`t"
        $o = [ordered]@{}
        for ($j = 0; $j -lt $head.Count; $j++) { $o[$head[$j]] = $(if ($j -lt $f.Count) { $f[$j] } else { '' }) }
        $rows += [pscustomobject]$o
    }
    return , $rows
}

function Format-UpgRuns($rows) {
    if ($null -eq $rows) { return '  (database not readable)' }
    if ($rows.Count -eq 0) { return '  (none)' }
    return (($rows | ForEach-Object {
                '  id={0} job={1} target={2} fy={3} trigger={4} reason={5} status={6} status_reason={7} scheduled_for={8} started={9} ended={10} app_version={11}' -f `
                    $_.id, $_.job, $_.target, $_.fy, $_.trigger, $_.reason, $_.status, $_.status_reason, $_.scheduled_for, $_.started_at, $_.ended_at, $_.app_version
            }) -join "`n")
}

# Get-UpgDoctorFails returns the names of the FAIL rows in a doctor output ("FAIL  <name>  <detail>").
function Get-UpgDoctorFails([string]$Text) {
    $names = @()
    foreach ($ln in ($Text -split "`r?`n")) {
        if ($ln -match '^\s*FAIL\s+(\S+)') { $names += $Matches[1] }
    }
    return , $names
}

# Test-UpgNightWindow is true between 22:30 and 06:00 box time (the real install's quiet window, P238).
function Test-UpgNightWindow([datetime]$t) {
    $m = $t.Hour * 60 + $t.Minute
    return ($m -ge (22 * 60 + 30)) -or ($m -lt (6 * 60))
}

# Get-UpgRealPrint is a fingerprint of the real install: binary and config hashes, .prev presence, the
# service's state and process id. The rehearsal compares it before and after; any change is an alarm.
function Get-UpgRealPrint {
    $svc = Get-CimInstance Win32_Service -Filter "Name='$script:UpgRealService'" -ErrorAction SilentlyContinue
    $svcText = 'absent'
    if ($svc) { $svcText = "$($svc.State) pid=$($svc.ProcessId) start=$($svc.StartMode) account=$($svc.StartName)" }
    return [ordered]@{
        'aam.exe'         = Get-UpgHash (Join-Path $script:UpgRealBin 'aam.exe')
        'rclone.exe'      = Get-UpgHash (Join-Path $script:UpgRealBin 'rclone.exe')
        'aam.exe.prev'    = Get-UpgHash (Join-Path $script:UpgRealBin 'aam.exe.prev')
        'config.toml'     = Get-UpgHash (Join-Path $script:UpgRealRoot 'config.toml')
        'maintenance.flag' = $(if (Test-Path (Join-Path $script:UpgRealRoot 'run\maintenance.flag')) { 'present' } else { 'absent' })
        'service'         = $svcText
    }
}

function Format-UpgPrint($p) { return (($p.Keys | ForEach-Object { "$_=$($p[$_])" }) -join '; ') }

# Get-UpgRcloneProcs lists rclone.exe processes started from a given folder. It returns the array as ONE object
# (", @(...)"): a function that returns @(x) unrolls a single process into a bare CimInstance, whose .Count is
# $null in Windows PowerShell 5.1, so "(Get-UpgRcloneProcs ...).Count -gt 0" was false for exactly one rclone
# (the S5 root cause, 2026-12-14; and a fail-open for the "backup running" no-go of the real-install script).
function Get-UpgRcloneProcs([string]$BinDir) {
    $want = (Join-Path $BinDir 'rclone.exe').ToLowerInvariant()
    $p = @(Get-CimInstance Win32_Process -Filter "Name='rclone.exe'" -ErrorAction SilentlyContinue |
            Where-Object { $_.ExecutablePath -and $_.ExecutablePath.ToLowerInvariant() -eq $want })
    return , $p
}

function Write-UpgUtf8([string]$Path, [string]$Text) {
    [System.IO.File]::WriteAllText($Path, $Text, (New-Object System.Text.UTF8Encoding($false)))
}

# Start-UpgDetached starts this PowerShell script again as a separate process (Win32_Process.Create), so it
# survives the end of an ssh session (Start-Process inside ssh is killed when ssh ends; deploy doc note 8).
# Everything the worker prints, including a failure before its own logging starts, is appended to ConsoleLog
# (as tools/harness/box_lane.ps1 does). It returns the process id of the cmd.exe that holds the worker.
function Start-UpgDetached([string]$ScriptPath, [string[]]$ScriptArgs, [string]$WorkDir, [string]$ConsoleLog) {
    $ps = 'powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File ' + (Format-UpgArg $ScriptPath) + ' ' +
        (($ScriptArgs | ForEach-Object { Format-UpgArg $_ }) -join ' ')
    $cmd = 'cmd.exe /c "' + $ps + ' >> "' + $ConsoleLog + '" 2>&1"'
    $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = $WorkDir }
    if ($r.ReturnValue -ne 0) { throw "Win32_Process.Create failed, code $($r.ReturnValue)" }
    return $r.ProcessId
}

function Test-UpgElevated {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    return (New-Object Security.Principal.WindowsPrincipal($id)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}
