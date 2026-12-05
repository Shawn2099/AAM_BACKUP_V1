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
    if ($full -match '^(?i)[A-Z]:\\AAMBackup') { throw "Refused: $full is under an AAMBackup production path." }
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
    & $script:T21.Aam status 2>&1 | Out-String | Set-Content (Join-Path $d 'aam_status.txt')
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
        & $py -I $dump (Join-Path $d 'db') 2>&1 | Out-String | Set-Content (Join-Path $d 'db_dump.txt')
    }
    if ($Doctor) { & $script:T21.Aam doctor 2>&1 | Out-String | Set-Content (Join-Path $d 'doctor.txt') }
    Write-T21Log "snapshot '$Label' saved to $d"
    return $d
}

# True when aam status or the database copy shows a RUNNING row (best effort, text match).
function Test-T21RunActive {
    $s = (& $script:T21.Aam status 2>&1 | Out-String)
    return ($s -match 'RUNNING' -or (Test-Path (Join-Path $script:T21.Root 'run\backup.lock')))
}

# Runs aam.exe with a secret typed to a prompt, held in memory, passed on standard input only.
function Invoke-T21SetSecret {
    param([Parameter(Mandatory)][string]$Name, [Parameter(Mandatory)][securestring]$Value)
    $bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($Value)
    try {
        $plain = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($bstr)
        $plain | & $script:T21.Aam set-secret $Name
    } finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr); $plain = $null }
}

function Get-T21Hash { param([string]$P) if (Test-Path -LiteralPath $P) { (Get-FileHash -LiteralPath $P -Algorithm SHA256).Hash } else { 'absent' } }
