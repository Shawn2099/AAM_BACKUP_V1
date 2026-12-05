# t21_lib.ps1 - shared helpers of the 2.1 trial-box test scripts (tools/trial21). Dot-sourced by every script.
# Read docs/TRIAL_2_1_PLAN.md first. Run ON THE TRIAL BOX, elevated, from Windows PowerShell 5.1 (Server 2016).
#
# Rules this library enforces:
#   - every script prints its plan and changes nothing unless -Confirm is given;
#   - C:\AAMBackup* (the older production-style tree) is never read or written; the real trial install
#     (C:\Program Files\AAM Backup, C:\ProgramData\AAM) is only READ, except the named copy-in/copy-out steps
#     of a test (secrets/config backup and restore), which are documented in the plan;
#   - deletes happen only below a folder whose name starts with _T21_ or under <TestRoot> (E:\aam_t21 by default);
#   - no 22:30-03:00 start unless the script is the night test (-Night);
#   - SMTP, admin, NAS and GCS secrets are never written to a file or a log (only typed to a prompt, held in memory,
#     and piped to aam.exe standard input);
#   - evidence goes to C:\aam_trial_evidence\t21_<test>_<time>\ and is never deleted.
# ASCII only (PowerShell 5.1 reads a file without a BOM as ANSI).
$ErrorActionPreference = 'Stop'

$script:T21 = @{
    Bin      = 'C:\Program Files\AAM Backup'
    Root     = 'C:\ProgramData\AAM'
    Service  = 'AamBackup'
    Source   = 'AamBackup'            # Windows Application log provider
    EvRoot   = 'C:\aam_trial_evidence'
    TestRoot = 'E:\aam_t21'
    Bucket   = 'aam-backup-demo-innovizta'   # trial bucket, prefix from config.toml (never the client's)
}
$script:T21.Aam = Join-Path $script:T21.Bin 'aam.exe'

function Assert-T21Elevated {
    $p = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
    if (-not $p.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Run from an elevated PowerShell.' }
}

# Refuse any path that touches the older production-style tree.
function Assert-T21NotProd {
    param([Parameter(Mandatory)][string]$Path)
    $full = [IO.Path]::GetFullPath($Path)
    if ($full -match '^(?i)[A-Z]:\\AAMBackup' -or $full -match '(?i)\\AAMBackup(\\|$)') { throw "Refused: $full is under an AAMBackup production path." }
    return $full
}

# A delete is allowed only below a _T21_ folder or below the test root.
function Remove-T21Item {
    param([Parameter(Mandatory)][string]$Path, [switch]$Recurse)
    $full = Assert-T21NotProd $Path
    $root = [IO.Path]::GetFullPath($script:T21.TestRoot).TrimEnd('\') + '\'
    $ok = ($full -like '*\_T21_*') -or ($full.StartsWith($root, [StringComparison]::OrdinalIgnoreCase))
    if (-not $ok) { throw "Refused delete: $full is not below a _T21_ folder or $($script:T21.TestRoot)." }
    if ($full -match '^(?i)C:\\(Program Files|ProgramData|Windows)\\?$' -or $full.Length -lt 8) { throw "Refused delete: $full" }
    if (Test-Path -LiteralPath $full) { if ($Recurse) { Remove-Item -LiteralPath $full -Recurse -Force } else { Remove-Item -LiteralPath $full -Force } }
}

function Test-T21Quiet {
    param([datetime]$At = (Get-Date))
    $m = $At.Hour * 60 + $At.Minute
    return ($m -ge (22 * 60 + 30)) -or ($m -lt (3 * 60))
}
function Assert-T21NotQuiet {
    param([switch]$Night)
    if ((Test-T21Quiet) -and -not $Night) { throw 'Refused: inside the box quiet window 22:30-03:00. Start this step outside it.' }
}

# Reads a few keys of config.toml, read-only, with plain regexes (no TOML library on the box).
function Get-T21Cfg {
    $cfgPath = Join-Path $script:T21.Root 'config.toml'
    $t = Get-Content -LiteralPath $cfgPath -Raw
    function V($sec, $key) {
        $m = [regex]::Match($t, "(?ms)^\[$([regex]::Escape($sec))\]\s*(.*?)(?=^\[|\z)")
        if (-not $m.Success) { return '' }
        $k = [regex]::Match($m.Groups[1].Value, "(?m)^\s*$key\s*=\s*(?:'([^']*)'|`"([^`"]*)`"|(\S+))")
        if (-not $k.Success) { return '' }
        foreach ($i in 1, 2, 3) { if ($k.Groups[$i].Success) { return $k.Groups[$i].Value } }
        return ''
    }
    $listen = V 'dashboard' 'listen'; if (-not $listen) { $listen = '0.0.0.0:8443' }
    return @{
        SourcePath = (V 'source' 'path'); SourceMode = (V 'source' 'mode')
        NasPath = (V 'nas' 'path'); NasUser = (V 'nas' 'username')
        Bucket = (V 'cloud' 'bucket'); Prefix = (V 'cloud' 'prefix')
        Listen = $listen; ListenPort = [int](($listen -split ':')[-1])
        SmtpHost = (V 'notifications' 'smtp_host'); Raw = $t
    }
}

function New-T21Evidence {
    param([Parameter(Mandatory)][string]$Test)
    $d = Join-Path $script:T21.EvRoot ("t21_{0}_{1}" -f $Test, (Get-Date -Format 'yyyyMMdd_HHmmss'))
    New-Item -ItemType Directory -Force $d | Out-Null
    $global:T21Ev = $d
    return $d
}
function Write-T21Log {
    param([string]$Msg)
    $l = "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) $Msg"
    Write-Host $l
    if ($global:T21Ev) { Add-Content -LiteralPath (Join-Path $global:T21Ev 'steps.log') -Value $l -Encoding UTF8 }
}

# Print the plan; stop unless -Confirm.
function Show-T21Plan {
    param([string]$Title, [string[]]$Steps, [bool]$Confirmed)
    Write-Host "== $Title"
    $i = 1; foreach ($s in $Steps) { Write-Host ("  {0}. {1}" -f $i, $s); $i++ }
    if (-not $Confirmed) { Write-Host '== PLAN ONLY. Nothing was changed. Add -Confirm to act.'; return $false }
    return $true
}

function Get-T21Svc {
    $s = Get-Service -Name $script:T21.Service -ErrorAction SilentlyContinue
    if ($s) { return [string]$s.Status } else { return 'absent' }
}
function Wait-T21Svc {
    param([string]$State = 'Running', [int]$Seconds = 120)
    $end = (Get-Date).AddSeconds($Seconds)
    while ((Get-Date) -lt $end) { if ((Get-T21Svc) -eq $State) { return $true }; Start-Sleep 3 }
    return ((Get-T21Svc) -eq $State)
}

# One snapshot of everything an observer needs: service, aam status, Event Log, disk, dashboard, doctor (optional),
# and a copy of the database (the same read-only copy the other trial scripts use).
function Save-T21Snapshot {
    param([Parameter(Mandatory)][string]$Label, [switch]$Doctor)
    $d = Join-Path $global:T21Ev ("snap_{0}_{1}" -f (Get-Date -Format 'HHmmss'), $Label)
    New-Item -ItemType Directory -Force $d | Out-Null
    $ErrorActionPreference = 'Continue'
    "service=$(Get-T21Svc)  time=$((Get-Date).ToString('s'))" | Set-Content (Join-Path $d 'service.txt')
    (Invoke-T21Aam @('status')).Out | Set-Content (Join-Path $d 'aam_status.txt')
    try {
        Get-WinEvent -FilterHashtable @{ LogName = 'Application'; ProviderName = $script:T21.Source } -MaxEvents 60 -ErrorAction Stop |
            Select-Object TimeCreated, Id, LevelDisplayName, @{n = 'Message'; e = { ($_.Message -replace "\s+", ' ') } } |
            Format-List | Out-String -Width 400 | Set-Content (Join-Path $d 'eventlog.txt')
    } catch { "no events: $($_.Exception.Message)" | Set-Content (Join-Path $d 'eventlog.txt') }
    Get-PSDrive -PSProvider FileSystem | Select-Object Name, @{n = 'FreeGB'; e = { [math]::Round($_.Free / 1GB, 1) } } |
        Format-Table | Out-String | Set-Content (Join-Path $d 'disks.txt')
    $cfg = Get-T21Cfg
    try {
        $c = New-Object Net.Sockets.TcpClient; $c.Connect('127.0.0.1', $cfg.ListenPort); $c.Close(); "dashboard port $($cfg.ListenPort): accepts connections" | Set-Content (Join-Path $d 'dashboard.txt')
    } catch { "dashboard port $($cfg.ListenPort): NO connection ($($_.Exception.Message))" | Set-Content (Join-Path $d 'dashboard.txt') }
    $dump = 'C:\v2trial\lab_db_dump.py'
    $py = 'C:\Program Files\Python312\python.exe'
    if ((Test-Path $dump) -and (Test-Path $py)) {
        New-Item -ItemType Directory -Force (Join-Path $d 'db') | Out-Null
        Copy-Item (Join-Path $script:T21.Root 'aam.db*') (Join-Path $d 'db') -ErrorAction SilentlyContinue
        (Invoke-T21Native -Exe $py -ArgList @('-I', $dump, (Join-Path $d 'db'))).Out | Set-Content (Join-Path $d 'db_dump.txt')
    }
    if ($Doctor) { (Invoke-T21Aam @('doctor')).Out | Set-Content (Join-Path $d 'doctor.txt') }
    Write-T21Log "snapshot '$Label' saved to $d"
    return $d
}

# Runs a native program the PS 5.1 safe way: ErrorActionPreference Continue (stderr lines are not errors), stderr merged
# into the output, exit code returned. Never throws for a non-zero exit. -StdIn is piped in memory (secrets).
function Invoke-T21Native {
    param([Parameter(Mandatory)][string]$Exe, [string[]]$ArgList = @(), [string]$StdIn)
    $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    try {
        if ($PSBoundParameters.ContainsKey('StdIn')) { $o = $StdIn | & $Exe @ArgList 2>&1 } else { $o = & $Exe @ArgList 2>&1 }
        $code = $LASTEXITCODE
    } finally { $ErrorActionPreference = $old }
    return [pscustomobject]@{ Exit = $code; Out = (($o | ForEach-Object { "$_" }) -join [Environment]::NewLine) }
}
function Invoke-T21Aam { param([string[]]$ArgList) return (Invoke-T21Native -Exe $script:T21.Aam -ArgList $ArgList) }

# True when the newest run row of a target is RUNNING or QUEUED, read ONLY from the run-row text of `aam status`
# ("  last run: RUNNING (manual), scheduled ..."; cmd_status.go writeDestinations). run\backup.lock is NOT used: the
# service holds that file for its whole life. If aam status itself fails, this THROWS (never assume "idle").
function Test-T21RunActive {
    $r = Invoke-T21Aam @('status')
    if ($r.Exit -ne 0 -or $r.Out -notmatch '(?m)^\s*last run:') { throw "aam status failed or has no run rows (exit $($r.Exit)): $($r.Out)" }
    return ($r.Out -match '(?m)^\s*last run:\s*(RUNNING|QUEUED)\b')
}
# Queue a manual run; returns $true when aam accepted it.
function Start-T21Run {
    param([Parameter(Mandatory)][string]$Target)
    $r = Invoke-T21Aam @('run', 'backup', '--target', $Target)
    Write-T21Log "aam run backup --target $Target exit $($r.Exit): $($r.Out)"
    return ($r.Exit -eq 0)
}
# Wait for a queued run: first for it to appear (up to $AppearSeconds), then to end (up to $MaxMinutes).
function Wait-T21RunEnd {
    param([int]$AppearSeconds = 180, [int]$MaxMinutes = 20)
    $end = (Get-Date).AddSeconds($AppearSeconds); $seen = $false
    while ((Get-Date) -lt $end -and -not $seen) { Start-Sleep 5; $seen = Test-T21RunActive }
    if (-not $seen) { Write-T21Log 'WARN: no RUNNING/QUEUED row appeared (run finished very fast, or was refused: read aam status)'; return $false }
    $end = (Get-Date).AddMinutes($MaxMinutes)
    while ((Get-Date) -lt $end) { if (-not (Test-T21RunActive)) { return $true }; Start-Sleep 20 }
    Write-T21Log "WARN: run still active after $MaxMinutes min"; return $false
}

# Runs aam.exe with a secret typed to a prompt, held in memory, passed on standard input only.
function Invoke-T21SetSecret {
    param([Parameter(Mandatory)][string]$Name, [Parameter(Mandatory)][securestring]$Value)
    $bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($Value)
    try {
        $plain = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($bstr)
        $r = Invoke-T21Native -Exe $script:T21.Aam -ArgList @('set-secret', $Name) -StdIn $plain
        if ($r.Exit -ne 0) { throw "set-secret $Name failed (exit $($r.Exit))" }
    } finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr); $plain = $null }
}

# Service control that never leaves a half state silently.
function Stop-T21Svc { Stop-Service $script:T21.Service -Force -ErrorAction Stop; if (-not (Wait-T21Svc 'Stopped' 150)) { throw 'service did not stop' } }
function Start-T21Svc { Start-Service $script:T21.Service -ErrorAction Stop; if (-not (Wait-T21Svc 'Running' 150)) { throw 'service did not start' } }

# Per-test backup folder (one folder per test, so tests never pick up each other's copies).
function Get-T21Backup { param([Parameter(Mandatory)][string]$Test)
    $d = Join-Path (Join-Path $script:T21.Root 'trial21_backup') $Test
    New-Item -ItemType Directory -Force $d | Out-Null
    [void](Invoke-T21Native -Exe 'icacls.exe' -ArgList @((Join-Path $script:T21.Root 'trial21_backup'), '/inheritance:r', '/grant', '*S-1-5-32-544:(OI)(CI)F', '*S-1-5-18:(OI)(CI)F'))
    return $d
}

function Get-T21Hash { param([string]$P) if (Test-Path -LiteralPath $P) { (Get-FileHash -LiteralPath $P -Algorithm SHA256).Hash } else { 'absent' } }

# ------------------------------------------------------------------ detached start (owner rule) ------------------
# Everything run on the trial box runs DETACHED: it survives the end of the ssh session, writes to a log file and can
# be read later. Every tNN script calls Invoke-T21AutoDetach right after dot-sourcing this library: when the script is
# about to act (-Confirm) it relaunches itself through WMI (Win32_Process Create, -EncodedCommand), prints the log path
# and returns. The plan-only run (no -Confirm) stays in the foreground: it changes nothing. -Foreground forces the
# foreground (needed for t02 -Retype, which prompts). The child gets -Detached and does the work.
# The log ends with a line "T21-DONE ok" or "T21-DONE FAILED: <error>". Read it with t21_status.ps1.
function Start-T21Detached {
    param([Parameter(Mandatory)][string]$Path, [string]$ArgText = '')
    New-Item -ItemType Directory -Force $script:T21.EvRoot | Out-Null
    $name = [IO.Path]::GetFileNameWithoutExtension($Path)
    $log = Join-Path $script:T21.EvRoot ("t21_detached_{0}_{1}.log" -f $name, (Get-Date -Format 'yyyyMMdd_HHmmss'))
    $argShow = $ArgText.Replace("'", "''")
    $inner = "Add-Content -Encoding UTF8 -LiteralPath '$log' ('T21-START ' + (Get-Date -Format s) + ' pid ' + `$PID + ' $name $argShow'); " +
        "try { & '$Path' $ArgText *>&1 | ForEach-Object { [string]`$_ } | Out-File -Append -Encoding UTF8 -LiteralPath '$log'; Add-Content -Encoding UTF8 -LiteralPath '$log' 'T21-DONE ok' } " +
        "catch { Add-Content -Encoding UTF8 -LiteralPath '$log' ('T21-DONE FAILED: ' + `$_) }"
    $enc = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($inner))
    $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = "powershell.exe -NoProfile -ExecutionPolicy Bypass -EncodedCommand $enc"; CurrentDirectory = (Split-Path $Path) }
    if ($r.ReturnValue -ne 0) { throw "Detached start failed: Win32_Process Create returned $($r.ReturnValue)" }
    Write-Host "started DETACHED, process id $($r.ProcessId)"
    Write-Host "log:    $log"
    Write-Host "watch:  Get-Content '$log' -Wait -Tail 30        status: t21_status.ps1"
    return $log
}
# Returns $true when it started the detached child (the caller then returns).
function Invoke-T21AutoDetach {
    param([Parameter(Mandatory)]$Invocation, [Parameter(Mandatory)][System.Collections.IDictionary]$Bound, [bool]$Want = $true)
    if (-not $Want) { return $false }
    if (@($Bound.Keys) -contains "Foreground" -or @($Bound.Keys) -contains "Detached") { return $false }
    $argText = ''
    foreach ($k in $Bound.Keys) {
        $v = $Bound[$k]
        if ($v -is [switch]) { if ($v.IsPresent) { $argText += " -$k" } }
        else { $argText += " -$k '" + ([string]$v).Replace("'", "''") + "'" }
    }
    [void](Start-T21Detached -Path $Invocation.MyCommand.Path -ArgText ($argText + ' -Detached'))
    return $true
}

# ------------------------------------------------------------------ run / upgrade verdict helpers ----------------
# True only when aam status shows a RUNNING row AND an rclone.exe of THIS install (under the AAM program folder) exists:
# not any rclone on the box.
function Test-T21Transferring {
    $r = Invoke-T21Aam @('status')
    if ($r.Exit -ne 0) { return $false }
    if ($r.Out -notmatch '(?m)^\s*last run:\s*RUNNING\b') { return $false }
    $mine = @(Get-Process rclone -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path -like ($script:T21.Bin + '\*') })
    return ($mine.Count -gt 0)
}
function Wait-T21Transferring {
    param([int]$Minutes = 6)
    $end = (Get-Date).AddMinutes($Minutes)
    while ((Get-Date) -lt $end) { if (Test-T21Transferring) { return $true }; Start-Sleep 5 }
    return $false
}

# upgrade_real_night7.ps1 ALWAYS exits 0 (NO-GO, ERROR, a dead worker, a 60-minute follow limit). The verdict is the
# last text of its status.txt: success only when it says "DONE ...: all checks PASS" and has no NO-GO / ERROR / FAIL.
function Get-T21UpgradeVerdict {
    param([Parameter(Mandatory)][string]$StatusFile, [int]$WaitMinutes = 25)
    $end = (Get-Date).AddMinutes($WaitMinutes); $txt = ''
    while ((Get-Date) -lt $end) {
        if (Test-Path -LiteralPath $StatusFile) {
            $txt = Get-Content -LiteralPath $StatusFile -Raw
            if ($txt -match 'DONE|NO-GO|ERROR|stop\.request') { break }
        }
        Start-Sleep 15
    }
    $ok = ($txt -match 'DONE [^\r\n]*all checks PASS') -and ($txt -notmatch 'NO-GO|ERROR|FAIL')
    return @{ Ok = $ok; Text = $txt }
}
