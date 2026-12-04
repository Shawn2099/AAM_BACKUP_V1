# trial_lib.ps1 - shared helpers of the restore trial and the hand-first-upload-then-adopt trial.
# Dot-sourced by trial_restore.ps1, trial_adopt.ps1, trial_ctl.ps1, trial_cleanup.ps1 and trial_selftest.ps1.
# Read docs/experiments/TRIAL_RESTORE_ADOPT_README.md first.
#
# Rules this library enforces (owner rules of 2026-12-04/05):
#   - lab names only: service AamLab_<short>, task AamLab_<short>_wd, folders under an aam_lab folder named
#     aam_lab_trial_*, lab file + lab build (testseams) with AAM_LAB_FILE and --lab-file, never the real install;
#   - nothing is ever deleted here: no purge, no Remove-Item of data, logs or evidence;
#   - secrets (NAS password, GCS key) live in memory only, go to the lab program by standard input, and are never
#     printed or written to a file (the answers file has only a throw-away dashboard password and is shredded by aam);
#   - every long run is detached, has a status file, a stop.request and resume (state.txt, one DONE line per step);
#   - the box is quiet from 22:30 to 03:00: no new step starts inside that window.
# ASCII only (Windows PowerShell 5.1 reads a file without a BOM as ANSI).
$ErrorActionPreference = 'Stop'

function Pj { param([string]$a, [string]$b) [IO.Path]::Combine($a, $b) }

# ---------------------------------------------------------------- context ----------------------------------------
# $global:TC is the trial context (a hashtable). New-TrialContext fills it; every other function reads it.
function New-TrialContext {
    param(
        [Parameter(Mandatory)][ValidateSet('restore', 'adopt')][string]$Name,
        [string]$Suffix = '', [string]$Kit = 'C:\aam_labkit_TRIAL',
        [string]$LabTop = 'C:\aam_lab', [string]$DataTop = 'E:\aam_lab', [string]$CloudTop = 'F:\aam_lab',
        [string]$NasHost = 'DESKTOP-N7II2M6', [string]$NasShare = 'aam_nas', [string]$NasUser = 'aambackup',
        [string]$NasSecretDpapi = 'C:\ProgramData\AAM_pre_v1_20261204\secrets.dpapi',
        [switch]$DryRun, [switch]$NoQuietCheck
    )
    $folder = "aam_lab_trial_$Name$Suffix"
    $base = Pj $LabTop $folder
    $launcher = Pj $base 'launcher'
    $tc = @{
        Name = $Name; Suffix = $Suffix; Folder = $folder; Kit = $Kit
        LabTop = $LabTop; DataTop = $DataTop; CloudTop = $CloudTop
        Base = $base; Launcher = $launcher; StepsDir = (Pj $launcher 'steps'); Evidence = (Pj $base 'evidence')
        DataBase = (Pj $DataTop $folder); CloudBase = (Pj $CloudTop $folder)
        Status = (Pj $launcher "${Name}_status.txt"); Log = (Pj $launcher "${Name}_trial.log")
        State = (Pj $launcher 'state.txt'); Facts = (Pj $launcher 'facts.txt')
        StopFile = (Pj $launcher 'stop.request'); PidFile = (Pj $launcher 'launcher.pid')
        NasHost = $NasHost; NasShare = $NasShare; NasUser = $NasUser; NasSecretDpapi = $NasSecretDpapi
        NasPw = $null; DryRun = [bool]$DryRun; NoQuietCheck = [bool]$NoQuietCheck
        Instances = @{}; StepNo = 0; StopLogged = $false
    }
    $tc.ShareUnc = '\\' + $NasHost + '\' + $NasShare
    $tc.EvidenceNas = $tc.ShareUnc + '\' + $folder + '_evidence'
    New-Item -ItemType Directory -Force $launcher, $tc.StepsDir, $tc.Evidence | Out-Null
    $global:TC = $tc
    $first = Get-Fact 'trial_first_start'
    if ($first) { $tc.StartedAt = [datetime]::Parse($first) } else { $tc.StartedAt = Get-Date; Set-Fact 'trial_first_start' ($tc.StartedAt.ToString('s')) }
    return $tc
}

function Write-Log {
    param([string]$Msg)
    $l = "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) $Msg"
    try { Add-Content -Path $global:TC.Log -Value $l -Encoding UTF8 } catch { }
}
# Status lines are the owner's view: one line per step, per command and per piece of evidence.
function Write-Status {
    param([string]$Msg)
    $l = "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) $Msg"
    Add-Content -Path $global:TC.Status -Value $l -Encoding UTF8
    Add-Content -Path $global:TC.Log -Value $l -Encoding UTF8
    Write-Host $l
}

function Write-TextFile {
    # UTF-8 without a BOM: a BOM breaks the lab file's first line (the lab loader reads "key = value" lines).
    param([string]$Path, [string]$Text)
    $dir = Split-Path -Parent $Path
    if ($dir -and -not (Test-Path $dir)) { New-Item -ItemType Directory -Force $dir | Out-Null }
    [IO.File]::WriteAllText($Path, $Text, (New-Object Text.UTF8Encoding($false)))
}

# ---------------------------------------------------------------- stop, quiet window, steps ----------------------
function Test-QuietWindow {
    # The box is quiet 22:30 to 03:00 (the real install's night). Pure: takes the time.
    param([datetime]$When)
    $t = $When.TimeOfDay
    return ($t -ge [TimeSpan]::new(22, 30, 0)) -or ($t -lt [TimeSpan]::new(3, 0, 0))
}

function Get-StopReason {
    if (Test-Path $global:TC.StopFile) {
        $r = ''
        try { $r = (Get-Content $global:TC.StopFile -Raw -ErrorAction Stop).Trim() } catch { }
        if (-not $r) { $r = '(no reason given)' }
        return $r
    }
    return $null
}

function Test-StopRequested {
    $r = Get-StopReason
    return ($null -ne $r)
}

function Wait-OutOfQuietWindow {
    param([string]$Where)
    if ($global:TC.NoQuietCheck -or $global:TC.DryRun) { return }
    $said = $false
    while (Test-QuietWindow (Get-Date)) {
        if (Test-StopRequested) { throw 'STOPREQUEST' }
        if (-not $said) { Write-Status "HOLD: quiet window 22:30-03:00 on the box, '$Where' waits until 03:00 (stop.request still works)"; $said = $true }
        Start-Sleep -Seconds 30
    }
    if ($said) { Write-Status "HOLD released before '$Where'" }
}

function Get-DoneSteps {
    $s = @{}
    if (Test-Path $global:TC.State) {
        foreach ($l in (Get-Content $global:TC.State)) {
            $p = $l -split '\|'
            if ($p.Count -ge 2 -and $p[0] -eq 'DONE') { $s[$p[1]] = $true }
        }
    }
    return $s
}
function Set-StepDone { param([string]$Name) Add-Content -Path $global:TC.State -Value ("DONE|$Name|" + (Get-Date).ToString('s')) -Encoding UTF8 }

function Get-Fact {
    param([string]$Key)
    if (Test-Path $global:TC.Facts) {
        foreach ($l in (Get-Content $global:TC.Facts)) {
            $i = $l.IndexOf('=')
            if ($i -gt 0 -and $l.Substring(0, $i) -eq $Key) { $v = $l.Substring($i + 1) }
        }
    }
    return $v
}
function Set-Fact { param([string]$Key, [string]$Value) Add-Content -Path $global:TC.Facts -Value "$Key=$Value" -Encoding UTF8 }

# Invoke-Step runs one named step once. A step that is already DONE (state.txt) is skipped on resume. A step that
# throws is FAILED: the script stops, nothing is cleaned up, the status file says why. The block returns a short
# evidence string that goes into the status line.
function Invoke-Step {
    param([Parameter(Mandatory)][string]$Name, [Parameter(Mandatory)][scriptblock]$Do)
    $global:TC.StepNo++
    $label = ('{0:D2}_{1}' -f $global:TC.StepNo, $Name)
    $done = Get-DoneSteps
    if ($done.ContainsKey($Name)) { Write-Status "STEP $label SKIP (done in an earlier start)"; return }
    if (Test-StopRequested) { throw 'STOPREQUEST' }
    Wait-OutOfQuietWindow $Name
    $global:TC.CurStep = $label
    Write-Status "STEP $label START"
    $t0 = Get-Date
    try {
        $ev = & $Do
        if ($ev -is [array]) { $ev = ($ev | ForEach-Object { "$_" }) -join ' | ' }
    } catch {
        if ($_.Exception.Message -eq 'STOPREQUEST') { throw }
        Write-Status ("STEP $label FAIL: " + $_.Exception.Message)
        Write-Log ($_ | Out-String)
        throw 'STEPFAILED'
    }
    $sec = [int]((Get-Date) - $t0).TotalSeconds
    Write-Status "STEP $label OK (${sec}s): $ev"
    Set-StepDone $Name
}

# Assert-That fails the step when a check is false. In a dry run nothing real ran, so the check is only named.
function Assert-That {
    param([bool]$Cond, [string]$Msg)
    if ($global:TC.DryRun) { Write-Log "DRYRUN check (not evaluated): $Msg"; return }
    if (-not $Cond) { throw "CHECK FAILED: $Msg" }
}

# Run-Trial wraps the whole sequence: pid file, start line, stop handling, end line. $Body does the Invoke-Step calls.
function Invoke-TrialMain {
    param([scriptblock]$Body, [string]$What)
    $tc = $global:TC
    "$PID" | Set-Content $tc.PidFile
    Write-Status "START $What pid $PID dry=$($tc.DryRun) kit=$($tc.Kit) base=$($tc.Base)"
    try {
        & $Body | Out-Null
        Write-Status "DONE ${What}: every step OK. Nothing was deleted. Evidence: $($tc.Base)\evidence"
        return 0
    } catch {
        $m = $_.Exception.Message
        if ($m -eq 'STOPREQUEST') {
            Write-Status "STOPPED by stop.request ($(Get-StopReason)) before the next step. State is kept; remove stop.request and start again to resume. Nothing was deleted."
            return 2
        }
        if ($m -eq 'STEPFAILED') {
            Write-Status "STOPPED on a failed step ($($tc.CurStep)). Nothing was deleted or undone. Read the FAIL line above and the steps\ folder, fix the cause, start again (the failed step runs again; finished steps are skipped)."
            return 1
        }
        Write-Status "STOPPED on an error outside a step: $m"
        Write-Log ($_ | Out-String)
        return 1
    }
}

# ---------------------------------------------------------------- processes -------------------------------------
function Join-Args {
    param([string[]]$ArgList)
    $out = foreach ($a in $ArgList) {
        $s = [string]$a
        if ($s -eq '') { '""' }
        elseif ($s -match '[\s"]') { '"' + (($s -replace '(\\*)"', '$1$1\"') -replace '(\\+)$', '$1$1') + '"' }
        else { $s }
    }
    return ($out -join ' ')
}

# Invoke-Proc starts one program, feeds Stdin (UTF-8, no BOM) when given, collects stdout and stderr, and waits.
# It never kills the program on a timeout (a backup killed half way is evidence of nothing): it throws instead.
# Stdin and environment values are never logged.
function Invoke-Proc {
    param(
        [Parameter(Mandatory)][string]$Exe, [string[]]$ArgList = @(), [string]$Stdin = $null,
        [hashtable]$Env = @{}, [int]$TimeoutSec = 900, [string]$OutFile = '', [string]$Label = ''
    )
    $line = (Split-Path $Exe -Leaf) + ' ' + (Join-Args $ArgList)
    if ($global:TC.DryRun) {
        Write-Log "DRYRUN exec: $line"
        return [pscustomobject]@{ Exit = 0; Out = ''; Err = ''; Line = $line }
    }
    Write-Log "exec: $line"
    $psi = New-Object Diagnostics.ProcessStartInfo
    $psi.FileName = $Exe
    $psi.Arguments = (Join-Args $ArgList)
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardInput = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = [Text.Encoding]::UTF8
    $psi.StandardErrorEncoding = [Text.Encoding]::UTF8
    foreach ($k in $Env.Keys) { $psi.EnvironmentVariables[$k] = [string]$Env[$k] }
    $p = New-Object Diagnostics.Process
    $p.StartInfo = $psi
    [void]$p.Start()
    $tOut = $p.StandardOutput.ReadToEndAsync()
    $tErr = $p.StandardError.ReadToEndAsync()
    if ($null -ne $Stdin) {
        $b = (New-Object Text.UTF8Encoding($false)).GetBytes($Stdin)
        $p.StandardInput.BaseStream.Write($b, 0, $b.Length)
        $p.StandardInput.BaseStream.Flush()
    }
    $p.StandardInput.Close()
    $t0 = Get-Date
    while (-not $p.WaitForExit(2000)) {
        if ((Test-StopRequested) -and -not $global:TC.StopLogged) {
            $global:TC.StopLogged = $true
            Write-Status "stop.request seen while '$Label' runs (pid $($p.Id)): it is not interrupted; the script stops after this command"
        }
        if (((Get-Date) - $t0).TotalSeconds -gt $TimeoutSec) {
            Write-Status "TIMEOUT: '$Label' ($line) still running after ${TimeoutSec}s, pid $($p.Id). It is NOT killed. Look at it, then resume."
            throw "timeout after ${TimeoutSec}s: $Label"
        }
    }
    $p.WaitForExit()
    $o = $tOut.Result; $e = $tErr.Result
    if ($OutFile) {
        Write-TextFile $OutFile ("# " + $line + "`r`n# exit " + $p.ExitCode + "`r`n" + $o + "`r`n--- stderr ---`r`n" + $e)
    }
    return [pscustomobject]@{ Exit = $p.ExitCode; Out = $o; Err = $e; Line = $line }
}

function Get-EvidencePath {
    # A new file name per attempt (a retried step must not overwrite the evidence of the failed attempt).
    param([string]$Name, [string]$Ext = 'txt')
    return (Pj $global:TC.Evidence ('{0}_{1}.{2}' -f $Name, (Get-Date).ToString('HHmmss'), $Ext))
}

function Get-OutFile {
    param([string]$Tag)
    return (Pj $global:TC.StepsDir ('{0:D2}_{1}_{2}.out' -f $global:TC.StepNo, $Tag, (Get-Date).ToString('HHmmss')))
}

# ---------------------------------------------------------------- secrets, NAS share ----------------------------
function Get-DpapiObject {
    # A whole-file DPAPI blob in machine scope (the old install's secrets.dpapi), read only. JSON inside.
    param([string]$Path)
    Add-Type -AssemblyName System.Security
    $blob = [IO.File]::ReadAllBytes($Path)
    $plain = [Security.Cryptography.ProtectedData]::Unprotect($blob, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
    try { return ([Text.Encoding]::UTF8.GetString($plain).TrimStart([char]0xFEFF) | ConvertFrom-Json) }
    finally { [Array]::Clear($plain, 0, $plain.Length) }
}

function Get-NasPassword {
    if ($global:TC.DryRun) { return 'dryrun-not-a-password' }
    if ($global:TC.NasPw) { return $global:TC.NasPw }
    $o = Get-DpapiObject $global:TC.NasSecretDpapi
    $pw = [string]$o.nas_password
    $o = $null
    if (-not $pw) { throw "no nas_password in $($global:TC.NasSecretDpapi)" }
    $global:TC.NasPw = $pw
    return $pw
}

if (-not ('TrialNetUse' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class TrialNetUse {
    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    public struct NETRESOURCE {
        public int dwScope; public int dwType; public int dwDisplayType; public int dwUsage;
        public string lpLocalName; public string lpRemoteName; public string lpComment; public string lpProvider;
    }
    [DllImport("mpr.dll", CharSet = CharSet.Unicode)]
    static extern int WNetAddConnection2(ref NETRESOURCE r, string pw, string user, int flags);
    [DllImport("mpr.dll", CharSet = CharSet.Unicode)]
    static extern int WNetCancelConnection2(string name, int flags, bool force);
    public static int Add(string remote, string user, string pw) {
        NETRESOURCE r = new NETRESOURCE(); r.dwType = 1; r.lpRemoteName = remote;
        return WNetAddConnection2(ref r, pw, user, 0);
    }
    public static int Cancel(string remote) { return WNetCancelConnection2(remote, 0, false); }
}
'@
}

# The share session of THIS process (the password never goes on a command line). Close it before the product runs
# (the product opens its own session with the same login and closes it at the end of a run).
function Connect-Share {
    if ($global:TC.DryRun) { Write-Log 'DRYRUN: would connect the share'; return }
    $pw = Get-NasPassword
    $rc = [TrialNetUse]::Add($global:TC.ShareUnc, $global:TC.NasUser, $pw)
    $pw = $null
    if ($rc -ne 0 -and $rc -ne 1219 -and $rc -ne 85) { throw "cannot connect $($global:TC.ShareUnc) as $($global:TC.NasUser): Win32 error $rc" }
    if ($rc -eq 1219) { Write-Status "NOTE: Win32 1219 on $($global:TC.ShareUnc): this logon session already has a connection to that host under other credentials; using it" }
}
function Disconnect-Share {
    if ($global:TC.DryRun) { return }
    $rc = [TrialNetUse]::Cancel($global:TC.ShareUnc)
    Write-Log "share disconnect rc=$rc"
}

function Enable-Tls12 { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 }

function New-RandomPassword {
    $b = New-Object byte[] 18
    $g = New-Object Security.Cryptography.RNGCryptoServiceProvider
    $g.GetBytes($b)
    return ('Lab' + ([Convert]::ToBase64String($b) -replace '[^A-Za-z0-9]', 'x') + '9')
}

function New-FakeGcsKey {
    # Same shape and marker as internal/sim/fakekey: accepted by `set-secret gcs_key_json` and the bucket stand-in,
    # useless to Google. One line, so it can go by standard input.
    param([string]$Short)
    $s = ($Short.ToLower() -replace '[^a-z0-9]', '-')
    $o = [ordered]@{
        type = 'service_account'; project_id = 'aamsim-lab-not-real'; private_key_id = "aamsim-fake-$s"
        private_key = "-----BEGIN PRIVATE KEY-----`nAAMSIM-LAB-FAKE-KEY-NOT-A-REAL-KEY`n-----END PRIVATE KEY-----`n"
        client_email = "aamsim-$s@lab.invalid"; client_id = '0'
        note = 'AAM TRIAL LAB STAND-IN for the bucket stand-in only. AAMSIM-LAB-FAKE-KEY-NOT-A-REAL-KEY'
    }
    return ($o | ConvertTo-Json -Compress)
}

# ---------------------------------------------------------------- lab instance ----------------------------------
function Test-LabPrefix {
    # The only prefixes the optional real-bucket step may use: aam-v2-test<lower case, digits, - and _> (rule: tests use only aam-v2-test* prefixes), never v2trial.
    param([string]$Prefix)
    return ($Prefix -match '^aam-v2-test[a-z0-9_-]*$') -and ($Prefix -notmatch '^v2trial')
}

function New-LabInstance {
    # Key: folder key inside the trial (std, real, main, wrong). Short: upper case id of service and task.
    param(
        [Parameter(Mandatory)][string]$Key, [Parameter(Mandatory)][string]$Short, [Parameter(Mandatory)][int]$Port,
        [string]$NasFolder = '', [switch]$RealCloud, [string]$RealBucket = '', [string]$CloudPrefix = ''
    )
    $tc = $global:TC
    $ibase = Pj $tc.Base $Key
    $i = @{
        Key = $Key; Short = $Short; Lane = "TRIAL_$($tc.Name.ToUpper())_$Key"
        Service = "AamLab_$Short"; Task = "AamLab_${Short}_wd"; Port = $Port
        Base = $ibase; Home = (Pj $ibase 'home'); Bin = (Pj $ibase 'bin'); LabFile = (Pj $ibase 'lab.toml')
        Offset = (Pj $ibase 'clock_offset.txt'); Secrets = (Pj $ibase 'secrets')
        Source = (Pj (Pj $tc.DataBase $Key) 'source'); Restored = (Pj (Pj $tc.DataBase $Key) 'restored')
        RealCloud = [bool]$RealCloud; Bucket = ''; Prefix = ''
        CloudRoot = ''; NasDir = $NasFolder; NasPath = ''
    }
    $i.Aam = Pj $i.Bin 'aam.exe'
    $i.Rclone = Pj $i.Bin 'rclone.exe'
    if ($RealCloud) {
        if (-not (Test-LabPrefix $CloudPrefix)) { throw "refusing real-bucket prefix '$CloudPrefix': it must match aam-v2-test[a-z0-9_-]* and not v2trial" }
        if (-not $RealBucket) { throw 'real bucket name missing' }
        $i.Bucket = $RealBucket; $i.Prefix = $CloudPrefix
    } else {
        $i.CloudRoot = Pj (Pj $tc.CloudBase $Key) 'cloud'
        $i.Bucket = "aamsim-lab-trial-$($Short.ToLower())"
    }
    if ($NasFolder) { $i.NasPath = $tc.ShareUnc + '\' + $NasFolder }
    Assert-LabNames $i
    $tc.Instances[$Key] = $i
    return $i
}

function Assert-LabNames {
    # Belt and braces on top of the lab loader's own checks: nothing that could be the real install.
    param($i)
    $bad = @()
    if ($i.Service -notlike 'AamLab_*') { $bad += "service $($i.Service)" }
    if ($i.Task -notlike 'AamLab_*') { $bad += "task $($i.Task)" }
    foreach ($p in @($i.Home, $i.Bin, $i.Source, $i.Restored, $i.CloudRoot)) {
        if (-not $p) { continue }
        $low = $p.ToLower()
        if ($low -match 'c:\\aambackup' -or $low -match 'programdata\\aam(\\|$)' -or $low -match 'program files\\aam') { $bad += "path $p" }
        if (($low -split '\\') -notcontains 'aam_lab') { $bad += "path $p has no aam_lab segment" }
    }
    if ($i.NasPath -and ($i.NasPath -match 'v2trial' -or $i.NasPath -notmatch 'aam_lab_trial_')) { $bad += "NAS path $($i.NasPath)" }
    if ($i.Prefix -and (-not (Test-LabPrefix $i.Prefix))) { $bad += "prefix $($i.Prefix)" }
    if ($i.Port -eq 8443 -or ($i.Port -ge 18400 -and $i.Port -le 18799)) { $bad += "port $($i.Port) (production or a lane's range)" }
    if ($bad.Count) { throw ('lab name check refused: ' + ($bad -join '; ')) }
}

function ConvertTo-LabQuoted {
    param([string]$s)
    return '"' + (($s -replace '\\', '\\') -replace '"', '\"') + '"'
}

function New-LabFileText {
    # The 13 keys of the lab settings contract, in the contract's order, flat TOML, doubled backslashes.
    param($i)
    $q = { param($s) ConvertTo-LabQuoted $s }
    $lines = @(
        '# AAM Backup lab settings for a trial (docs/HARNESS.md, "The lab settings contract").',
        "# Written by tools/trial for $($i.Lane). Read only by a lab build (tag testseams) through AAM_LAB_FILE.",
        ('lane = ' + (& $q $i.Lane)),
        ('service_name = ' + (& $q $i.Service)),
        ('task_name = ' + (& $q $i.Task)),
        ('home = ' + (& $q $i.Home)),
        ('dashboard_port = ' + $i.Port),
        ('clock_offset_file = ' + (& $q $i.Offset)),
        'nettime_url = ""', 'nettime_ca = ""', 'nas_local_ok = false', 'shutdown_exe = ""', 'wake_addr = ""',
        ('cloud_root = ' + (& $q $i.CloudRoot)),
        'mail_ca = ""'
    )
    return (($lines -join "`n") + "`n")
}

function New-AnswersJson {
    # setup.Answers keys only (an unknown key is refused). Both destinations are "manual": nothing is scheduled, so
    # no run starts by itself. Mail goes to a dead local port and an .invalid address: a lab never mails anyone.
    param($i, [string]$AdminPassword)
    $a = [ordered]@{
        firm_name = "AAM Lab $($i.Lane)"; source_mode = 'fy'; source_path = $i.Source
        cloud_bucket = $i.Bucket; cloud_schedule = 'manual'
        smtp_host = '127.0.0.1'; smtp_port = 1; smtp_username = 'trial-lab@lab.invalid'; sender = 'trial-lab@lab.invalid'
        alerts = @('trial-alerts@lab.invalid'); reports = @('trial-alerts@lab.invalid')
        dashboard_listen = ('127.0.0.1:' + $i.Port); admin_password = $AdminPassword
    }
    if ($i.Prefix) { $a['cloud_prefix'] = $i.Prefix }
    if ($i.NasPath) {
        $a['nas_path'] = $i.NasPath; $a['nas_username'] = $global:TC.NasUser; $a['nas_schedule'] = 'manual'
        $a['nas_shutdown_after_backup'] = $false
    }
    return ($a | ConvertTo-Json -Depth 4)
}

function Protect-Folder {
    # Administrators and SYSTEM only (well-known SIDs, so a localized Windows works too).
    param([string]$Dir)
    if ($global:TC.DryRun) { return }
    New-Item -ItemType Directory -Force $Dir | Out-Null
    & icacls.exe $Dir /inheritance:r /grant:r '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' | Out-Null
}

function Invoke-Aam {
    # Runs the lab aam.exe of an instance as `aam.exe --lab-file <file> <verb ...>` with AAM_LAB_FILE set too, so a
    # release build or a missing lab file can never act on the real install (a release build refuses --lab-file).
    param($i, [string[]]$ArgList, [string]$Stdin = $null, [int]$TimeoutSec = 900, [string]$Tag = 'aam', [switch]$NoEnv)
    $all = @('--lab-file', $i.LabFile) + $ArgList
    $env = @{}
    if (-not $NoEnv) { $env['AAM_LAB_FILE'] = $i.LabFile }
    return (Invoke-Proc -Exe $i.Aam -ArgList $all -Stdin $Stdin -Env $env -TimeoutSec $TimeoutSec -OutFile (Get-OutFile $Tag) -Label "aam $($ArgList -join ' ')")
}

function Install-LabInstance {
    # lab build check, folders, lab file, offset file, secrets by stdin, install, then stop the lab service and
    # disable the lab watchdog task so every run is a foreground run with an exit code.
    param($i, [string]$GcsKeyJson)
    $tc = $global:TC
    foreach ($d in @($i.Base, $i.Home, $i.Bin, $i.Source, $i.Restored)) { if (-not $tc.DryRun) { New-Item -ItemType Directory -Force $d | Out-Null } }
    if (-not $tc.DryRun) {
        foreach ($f in 'aam.exe', 'rclone.exe') {
            if (-not (Test-Path (Pj $tc.Kit $f))) { throw "kit file missing: $(Pj $tc.Kit $f)" }
            Copy-Item (Pj $tc.Kit $f) (Pj $i.Bin $f) -Force
        }
    }
    Write-TextFile $i.LabFile (New-LabFileText $i)
    Write-TextFile $i.Offset "0 0`n"
    Write-Status "lab file $($i.LabFile) (service $($i.Service), task $($i.Task), home $($i.Home), port $($i.Port), cloud_root '$($i.CloudRoot)')"

    $r = Invoke-Aam $i @('version') -Tag 'labcheck' -TimeoutSec 60 -NoEnv
    Assert-That ($r.Exit -eq 0) "lab build check: aam.exe --lab-file <file> version must exit 0 (a release build refuses it); got exit $($r.Exit): $($r.Err)"
    Write-Status "lab build check ok: $(($r.Out -split "`n")[0].Trim())"

    if (-not $i.RealCloud) { $GcsKeyJson = New-FakeGcsKey $i.Short }
    if (-not $GcsKeyJson) { throw 'no GCS key for this instance' }
    $r = Invoke-Aam $i @('set-secret', 'gcs_key_json') -Stdin ($GcsKeyJson + "`n") -Tag 'secret_gcs'
    Assert-That ($r.Exit -eq 0) "set-secret gcs_key_json exit $($r.Exit): $($r.Err)"
    $GcsKeyJson = $null
    if ($i.NasPath) {
        $r = Invoke-Aam $i @('set-secret', 'nas_password') -Stdin ((Get-NasPassword) + "`n") -Tag 'secret_nas'
        Assert-That ($r.Exit -eq 0) "set-secret nas_password exit $($r.Exit): $($r.Err)"
    }
    $r = Invoke-Aam $i @('set-secret', 'smtp_password') -Stdin "lab-not-a-password`n" -Tag 'secret_smtp'
    Assert-That ($r.Exit -eq 0) "set-secret smtp_password exit $($r.Exit): $($r.Err)"

    Protect-Folder $i.Secrets
    $ans = Pj $i.Secrets 'answers.json'
    Write-TextFile $ans (New-AnswersJson $i (New-RandomPassword))
    $rep = Pj $tc.StepsDir ("install_report_" + $i.Key + ".txt")
    $r = Invoke-Aam $i @('install', '--answers', $ans, '--quiet', '--report', $rep) -Tag 'install' -TimeoutSec 300
    Assert-That ($r.Exit -eq 0) "install exit $($r.Exit): $($r.Err) $($r.Out)"
    Write-Status "installed lab instance $($i.Service): report $rep"

    Stop-LabService $i
}

function Stop-LabService {
    param($i)
    if ($global:TC.DryRun) { Write-Log "DRYRUN: would stop $($i.Service) and disable $($i.Task)"; return }
    if ($i.Service -notlike 'AamLab_*') { throw "refusing to touch service $($i.Service)" }
    $svc = Get-Service -Name $i.Service -ErrorAction SilentlyContinue
    if ($svc -and $svc.Status -ne 'Stopped') {
        Stop-Service -Name $i.Service -Force
        $svc.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(120))
    }
    $t = Get-ScheduledTask -TaskName $i.Task -ErrorAction SilentlyContinue
    if ($t) { Disable-ScheduledTask -TaskName $i.Task -TaskPath $t.TaskPath | Out-Null }
    $svc = Get-Service -Name $i.Service -ErrorAction SilentlyContinue
    $ts = '-'; if ($t) { $ts = (Get-ScheduledTask -TaskName $i.Task).State }
    Write-Status "lab service $($i.Service) is $($svc.Status); lab task $($i.Task) is $ts (so aam run runs in the foreground)"
}

function Assert-ServiceStopped {
    # `aam run` queues and exits 0 when the service runs: that would look like a pass and prove nothing.
    param($i)
    if ($global:TC.DryRun) { return }
    $svc = Get-Service -Name $i.Service -ErrorAction SilentlyContinue
    Assert-That ($null -ne $svc -and $svc.Status -eq 'Stopped') "lab service $($i.Service) must be Stopped before a foreground run (it is $($svc.Status))"
}

# ---------------------------------------------------------------- foreground backup runs ------------------------
function Get-RunDirs {
    param($i)
    $root = Pj $i.Home 'run_logs'
    if (-not (Test-Path $root)) { return @() }
    return @(Get-ChildItem -Path $root -Directory -ErrorAction SilentlyContinue | ForEach-Object { Get-ChildItem -Path $_.FullName -Directory -ErrorAction SilentlyContinue } | ForEach-Object { $_.FullName })
}

# Parses the per-row lines of a foreground `aam run`: "FY26-27: Completed (12 files, 3456 bytes) - fault title".
function ConvertFrom-RunOutput {
    param([string]$Text)
    $rows = @()
    foreach ($l in ($Text -split "`r?`n")) {
        if ($l -match '^(?<scope>.+?): (?<label>.+?) \((?<files>\d+) files, (?<bytes>\d+) bytes\)(?: - (?<fault>.+))?\s*$') {
            $rows += [pscustomobject]@{ Scope = $Matches['scope']; Label = $Matches['label']; Files = [int64]$Matches['files']; Bytes = [int64]$Matches['bytes']; Fault = $Matches['fault'] }
        }
    }
    return , @($rows)
}

function Invoke-Backup {
    # One foreground `aam run backup --target <t>`. Returns exit, rows, the run folders it made.
    param($i, [string]$Target, [string]$Tag, [int]$TimeoutSec = 1800)
    Assert-ServiceStopped $i
    Disconnect-Share
    $before = @(Get-RunDirs $i)
    $r = Invoke-Aam $i @('run', 'backup', '--target', $Target) -Tag $Tag -TimeoutSec $TimeoutSec
    $rows = ConvertFrom-RunOutput $r.Out
    $new = @(Get-RunDirs $i | Where-Object { $before -notcontains $_ })
    if ($null -eq $rows) { $rows = @() }
    $sum = ($rows | ForEach-Object { "$($_.Scope): $($_.Label) ($($_.Files) files, $($_.Bytes) bytes)" + $(if ($_.Fault) { " - $($_.Fault)" } else { '' }) }) -join '; '
    Write-Status "run backup --target $Target ($Tag): exit $($r.Exit); $sum"
    return [pscustomobject]@{ Exit = $r.Exit; Out = $r.Out; Err = $r.Err; Rows = $rows; RunDirs = $new; Summary = $sum }
}

function Get-CopiedCount {
    # "Copied" lines in the transfer logs (step name "transfer": rclone.LogPath) of the given run folders.
    # Returns -1 when NO transfer log exists in any of them: that is "no evidence", not "zero copied".
    param([string[]]$RunDirs)
    $n = 0; $found = 0
    foreach ($d in $RunDirs) {
        $f = Pj $d 'transfer.rclone.jsonl'
        if (Test-Path $f) { $found++; $n += @(Select-String -Path $f -Pattern '"msg":"Copied').Count }
    }
    if ($found -eq 0) { return -1 }
    return $n
}

function Get-CopiedTxtState {
    # copied.txt of the run folders: 'absent' or 'empty (0 bytes)' or 'N lines'.
    param([string[]]$RunDirs)
    $parts = @()
    foreach ($d in $RunDirs) {
        $f = Pj $d 'copied.txt'
        if (-not (Test-Path $f)) { $parts += "$(Split-Path $d -Leaf): absent"; continue }
        $len = (Get-Item $f).Length
        if ($len -eq 0) { $parts += "$(Split-Path $d -Leaf): empty (0 bytes)" } else { $parts += "$(Split-Path $d -Leaf): $(@(Get-Content $f).Count) lines" }
    }
    return ($parts -join '; ')
}

function Save-Status {
    # `aam status` into the steps folder (evidence); returns its text.
    param($i, [string]$Tag)
    $r = Invoke-Aam $i @('status') -Tag $Tag -TimeoutSec 120
    return $r.Out
}

# ---------------------------------------------------------------- seeding, changing, comparing ------------------
function New-DeterministicBytes {
    param([int]$Seed, [int]$Length)
    $rnd = New-Object System.Random($Seed)
    $b = New-Object byte[] $Length
    if ($Length -gt 0) { $rnd.NextBytes($b) }
    return ,$b
}

function Get-SeedPlan {
    # The deterministic file list of a seeded year folder: relative path, size, seed. Pure (no I/O): the selftest
    # checks it. Names have spaces and one accented letter on purpose; there are no Office lock names, no
    # Thumbs.db and no desktop.ini (the product never backs those up, so a hash comparison would flag them).
    $plan = @()
    $e = [string][char]0xE9
    $dirs = @('Ledgers', 'GST', 'Payroll', 'Bills', 'Notes', 'Bank statements', 'Audit file\Working papers')
    $n = 0
    foreach ($d in $dirs) {
        for ($k = 1; $k -le 4; $k++) {
            $n++
            $plan += [pscustomobject]@{ Path = ("{0}\Document {1:D2} ({2}).dat" -f $d, $k, $d.Replace('\', '-')); Size = (1500 + ($n * 7919) % 90000); Seed = (1000 + $n) }
        }
    }
    $plan += [pscustomobject]@{ Path = 'Notes\caf' + $e + ' list.txt'; Size = 321; Seed = 2001 }
    $plan += [pscustomobject]@{ Path = 'Ledgers\Big ledger 2026.xlsx'; Size = 3500000; Seed = 2002 }
    $plan += [pscustomobject]@{ Path = 'Bank statements\All statements.pdf'; Size = 5200000; Seed = 2003 }
    $plan += [pscustomobject]@{ Path = 'Empty note.txt'; Size = 0; Seed = 2004 }
    $plan += [pscustomobject]@{ Path = 'Payroll\Wages Nov final v2.docx'; Size = 48213; Seed = 2005 }
    return $plan
}

function New-TrialSource {
    # Seeds <SourceRoot>\<FyName> from the plan. Modification times are fixed, 8 days old and different per file,
    # so a later "changed" file is a real change. Returns the number of files.
    param([string]$SourceRoot, [string]$FyName)
    $fyDir = Pj $SourceRoot $FyName
    $base = (Get-Date).AddDays(-8)
    $n = 0
    foreach ($f in (Get-SeedPlan)) {
        $full = Pj $fyDir $f.Path
        $dir = Split-Path -Parent $full
        if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Force $dir | Out-Null }
        [IO.File]::WriteAllBytes($full, (New-DeterministicBytes $f.Seed $f.Size))
        (Get-Item -LiteralPath $full).LastWriteTime = $base.AddMinutes(-7 * $n)
        $n++
    }
    return $n
}

function Get-FileSha256 {
    param([string]$Path)
    $sha = [Security.Cryptography.SHA256]::Create()
    $fs = [IO.File]::Open($Path, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite)
    try { return ([BitConverter]::ToString($sha.ComputeHash($fs)) -replace '-', '').ToLower() }
    finally { $fs.Dispose(); $sha.Dispose() }
}

function Get-TreeHashes {
    # relative path (lower case) -> @{Path;Sha;Size}. Files only. Long paths are not expected (lab data).
    param([string]$Root)
    $h = @{}
    $rootFull = (Resolve-Path -LiteralPath $Root).ProviderPath.TrimEnd('\')
    foreach ($f in (Get-ChildItem -LiteralPath $rootFull -Recurse -File -Force)) {
        $rel = $f.FullName.Substring($rootFull.Length + 1)
        $h[$rel.ToLower()] = [pscustomobject]@{ Path = $rel; Sha = (Get-FileSha256 $f.FullName); Size = $f.Length }
    }
    return $h
}

# Compare-Trees: SHA-256 of every file on both sides. Writes a report (one line per file) and returns the counts.
# Differences = changed + missing in Other + extra in Other. Exit evidence of the restore trial: Differences is 0.
function Compare-Trees {
    param([string]$Ref, [string]$Other, [string]$ReportPath, [string]$Title)
    if ($global:TC.DryRun) {
        Write-Log "DRYRUN: would compare $Ref with $Other"
        return [pscustomobject]@{ Same = 0; Different = 0; Missing = 0; Extra = 0; Differences = 0; RefCount = 0; OtherCount = 0; Report = $ReportPath }
    }
    $a = Get-TreeHashes $Ref
    $b = Get-TreeHashes $Other
    $lines = New-Object Collections.Generic.List[string]
    $same = 0; $diff = 0; $miss = 0; $extra = 0
    foreach ($k in ($a.Keys | Sort-Object)) {
        if (-not $b.ContainsKey($k)) { $miss++; $lines.Add("MISSING  $($a[$k].Path)  ref=$($a[$k].Sha)  other=-"); continue }
        if ($a[$k].Sha -eq $b[$k].Sha -and $a[$k].Size -eq $b[$k].Size) { $same++; $lines.Add("SAME     $($a[$k].Path)  $($a[$k].Sha)  $($a[$k].Size)") }
        else { $diff++; $lines.Add("DIFF     $($a[$k].Path)  ref=$($a[$k].Sha)  other=$($b[$k].Sha)") }
    }
    foreach ($k in ($b.Keys | Sort-Object)) { if (-not $a.ContainsKey($k)) { $extra++; $lines.Add("EXTRA    $($b[$k].Path)  other=$($b[$k].Sha)") } }
    $total = $diff + $miss + $extra
    $head = @(
        "SHA-256 comparison: $Title", "when: $((Get-Date).ToString('s'))", "reference: $Ref", "compared:  $Other",
        "files in reference: $($a.Count); files compared: $($b.Count)",
        "SAME $same; DIFFERENT $diff; MISSING $miss; EXTRA $extra; DIFFERENCES $total", ''
    )
    Write-TextFile $ReportPath (($head + $lines) -join "`r`n")
    return [pscustomobject]@{ Same = $same; Different = $diff; Missing = $miss; Extra = $extra; Differences = $total; RefCount = $a.Count; OtherCount = $b.Count; Report = $ReportPath }
}

function Invoke-SourceChange {
    # A small, recorded change to the seeded year: edit two files (one grown, one changed with the same size),
    # delete one, add one. Writes <SourceRoot>\..\changes.txt next to the source (hashes before and after) so a
    # later step can restore the OLD copy by hand and compare it with the hash recorded here.
    param([string]$SourceRoot, [string]$FyName, [string]$RecordPath)
    $fyDir = Pj $SourceRoot $FyName
    $grow = Pj $fyDir 'Ledgers\Document 01 (Ledgers).dat'
    $same = Pj $fyDir 'GST\Document 01 (GST).dat'
    $del = Pj $fyDir 'Bills\Document 02 (Bills).dat'
    $rec = New-Object Collections.Generic.List[string]
    foreach ($p in @($grow, $same, $del)) { if (-not (Test-Path -LiteralPath $p)) { throw "seeded file missing: $p" } }
    $oldGrow = Get-FileSha256 $grow; $oldSame = Get-FileSha256 $same; $oldDel = Get-FileSha256 $del
    $rel = { param($p) $p.Substring($fyDir.Length + 1) }
    $rec.Add("EDIT_GROW|$(& $rel $grow)|old=$oldGrow")
    $rec.Add("EDIT_SAMESIZE|$(& $rel $same)|old=$oldSame")
    $rec.Add("DELETE|$(& $rel $del)|old=$oldDel")
    $fs = [IO.File]::Open($grow, [IO.FileMode]::Append); $x = New-DeterministicBytes 9001 4096; $fs.Write($x, 0, $x.Length); $fs.Dispose()
    $bytes = [IO.File]::ReadAllBytes($same); $y = New-DeterministicBytes 9002 $bytes.Length; [IO.File]::WriteAllBytes($same, $y)
    Remove-Item -LiteralPath $del -Force   # a lab SOURCE file, part of the recorded change; never evidence
    $add = Pj $fyDir 'Notes\Added after first backup.txt'
    [IO.File]::WriteAllBytes($add, (New-DeterministicBytes 9003 777))
    $rec.Add("ADD|$(& $rel $add)|new=$(Get-FileSha256 $add)")
    $rec.Add("EDIT_GROW_NEW|$(& $rel $grow)|new=$(Get-FileSha256 $grow)")
    $rec.Add("EDIT_SAMESIZE_NEW|$(& $rel $same)|new=$(Get-FileSha256 $same)")
    Write-TextFile $RecordPath (($rec) -join "`r`n")
    return $rec
}

function Get-RecordedValue {
    param([string]$RecordPath, [string]$Kind, [string]$Field)
    foreach ($l in (Get-Content $RecordPath)) {
        $p = $l -split '\|'
        if ($p[0] -eq $Kind) {
            foreach ($q in $p) { if ($q.StartsWith($Field + '=')) { return $q.Substring($Field.Length + 1) } }
        }
    }
    return $null
}

# ---------------------------------------------------------------- hand rclone commands (RUNBOOK template) -------
# The same command line the RUNBOOK gives for the hand first upload (section 6). The product's own tree filter
# (marker, Office temp names, skip links, ignore case) and its transfer counts; no --backup-dir and no
# --track-renames (those belong to the product's sync).
function Get-HandUploadArgs {
    param([ValidateSet('nas', 'cloud')][string]$Kind, [string]$Src, [string]$Dest, [string]$LogFile)
    $a = @('copy', $Src, $Dest, '--skip-links', '--ignore-case', '--exclude', '/.AAM_TARGET_MOUNTED', '--exclude', '~$*', '--exclude', '~WRL*.tmp',
        '--exclude', 'Thumbs.db', '--exclude', 'desktop.ini', '--transfers', '4')
    if ($Kind -eq 'nas') { $a += @('--checkers', '4', '--create-empty-src-dirs') }
    else { $a += @('--checkers', '8', '--fast-list', '--gcs-no-check-bucket', '--gcs-storage-class', 'STANDARD', '--buffer-size', '64M') }
    $a += @('--retries', '3', '--low-level-retries', '10', '--log-file', $LogFile, '--log-level', 'INFO', '--stats', '60s')
    return $a
}

function Get-HandCheckArgs {
    param([string]$Src, [string]$Dest, [string]$Combined)
    return @('check', $Src, $Dest, '--one-way', '--skip-links', '--exclude', '/.AAM_TARGET_MOUNTED', '--exclude', '~$*', '--exclude', '~WRL*.tmp',
        '--exclude', 'Thumbs.db', '--exclude', 'desktop.ini', '--ignore-case', '--combined', $Combined)
}

function Get-StandInEnv {
    # The named remote aam_gcs as a local folder (the lab bucket stand-in).
    return @{ 'RCLONE_CONFIG_AAM_GCS_TYPE' = 'local' }
}

# ---------------------------------------------------------------- restore prompts -------------------------------
# `aam restore` takes no flags: it asks. The answers, in order (restore.go): with a NAS configured "1" cloud or "2"
# NAS; the year number (newest first); the destination folder; YES. A last empty line keeps EOF from reading as "q".
function New-RestoreAnswers {
    param([bool]$HasNas, [ValidateSet('nas', 'cloud')][string]$From, [int]$YearNumber, [string]$Dest)
    $l = @()
    if ($HasNas) { if ($From -eq 'nas') { $l += '2' } else { $l += '1' } }
    $l += [string]$YearNumber
    $l += $Dest
    $l += 'YES'
    $l += ''
    return (($l -join "`n") + "`n")
}

function Invoke-AamRestore {
    # Elevated, lab file, answers by stdin. Returns the result and the number from "Done. N files restored".
    param($i, [bool]$HasNas, [string]$From, [string]$Dest, [string]$Tag)
    $global:TC.RestoreStart = Get-Date
    $ans = New-RestoreAnswers -HasNas $HasNas -From $From -YearNumber 1 -Dest $Dest
    $r = Invoke-Aam $i @('restore') -Stdin $ans -Tag $Tag -TimeoutSec 1800
    $n = -1
    if ($r.Out -match 'Done\. (\d+) files restored to') { $n = [int]$Matches[1] }
    Write-Status "aam restore from $From to ${Dest}: exit $($r.Exit); files restored per its own message: $n"
    return [pscustomobject]@{ Exit = $r.Exit; Out = $r.Out; Files = $n }
}

# ---------------------------------------------------------------- preflight and evidence ------------------------
function Test-Elevated {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    return (New-Object Security.Principal.WindowsPrincipal($id)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Get-RealInstallFingerprint {
    # Read-only look at the real install, so the status file can show it was not changed by the trial.
    $o = @()
    $s = Get-Service -Name 'AamBackup' -ErrorAction SilentlyContinue
    if ($s) { $o += "service AamBackup $($s.Status) $($s.StartType)" } else { $o += 'service AamBackup absent' }
    foreach ($f in 'C:\Program Files\AAM Backup\aam.exe', 'C:\ProgramData\AAM\config.toml') {
        $it = Get-Item -LiteralPath $f -ErrorAction SilentlyContinue
        if ($it) { $o += "$f len=$($it.Length) mtime=$($it.LastWriteTimeUtc.ToString('s'))" } else { $o += "$f absent" }
    }
    return ($o -join ' ; ')
}

function Test-FreeSpace {
    param([string]$PathOnDrive, [long]$NeedBytes)
    if ($global:TC.DryRun) { return $true }
    $root = [IO.Path]::GetPathRoot($PathOnDrive)
    $d = New-Object IO.DriveInfo($root)
    return ($d.IsReady -and $d.AvailableFreeSpace -ge $NeedBytes)
}

function Test-PortFree {
    param([int]$Port)
    if ($global:TC.DryRun) { return $true }
    return -not (Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue)
}

function Test-Preflight {
    param([int[]]$Ports, [long]$DataNeed = 2GB, [long]$CloudNeed = 1GB)
    $tc = $global:TC
    $fp = Get-RealInstallFingerprint
    Set-Fact 'real_fingerprint_start' $fp
    Write-Status "real install fingerprint (read only) at start: $fp"
    if (-not $tc.DryRun) {
        Assert-That (Test-Elevated) 'this script must run elevated (administrator): the lab service, the install and aam restore need it'
        Assert-That ($PSVersionTable.PSVersion.Major -ge 5) 'Windows PowerShell 5.1 or newer'
        foreach ($f in 'aam.exe', 'rclone.exe') { Assert-That (Test-Path (Pj $tc.Kit $f)) "kit file $(Pj $tc.Kit $f) exists (build with tools\harness\build_labkit.ps1, see the README)" }
        $rv = (& (Pj $tc.Kit 'rclone.exe') version | Select-Object -First 1)
        Assert-That ($rv -match 'v1\.76\.0') "kit rclone is v1.76.0 (got: $rv)"
        Assert-That (Test-FreeSpace $tc.DataTop $DataNeed) "free space on the data drive of $($tc.DataTop) is at least $([int]($DataNeed/1MB)) MB"
        Assert-That (Test-FreeSpace $tc.CloudTop $CloudNeed) "free space on the drive of $($tc.CloudTop) is at least $([int]($CloudNeed/1MB)) MB"
        foreach ($p in $Ports) { Assert-That (Test-PortFree $p) "lab dashboard port $p is free" }
        Assert-That (-not (Get-Service -Name 'AamLab_TRIAL*' -ErrorAction SilentlyContinue | Where-Object { $_.Status -eq 'Running' })) 'no trial lab service is running from an earlier start'
    }
    Write-Status "preflight ok (quiet window now: $(Test-QuietWindow (Get-Date)); a step never starts 22:30-03:00)"
}

function Test-ShareFolderState {
    # For a first start: a lab NAS folder must not exist yet (never reuse or clean one). Returns true when absent.
    param([string]$Folder)
    if ($global:TC.DryRun) { return $true }
    Connect-Share
    try { return -not (Test-Path -LiteralPath ($global:TC.ShareUnc + '\' + $Folder)) } finally { Disconnect-Share }
}

function Copy-Evidence {
    # Copies (never moves) the trial's evidence to <share>\<folder>_evidence. Best effort: a share that is down is
    # retried at the next call. No secrets are in these folders: no secrets.dpapi, no answers file, no key.
    param([string]$Why)
    $tc = $global:TC
    if ($tc.DryRun) { Write-Log "DRYRUN: evidence copy ($Why)"; return }
    try {
        Disconnect-Share
        Connect-Share
        $dst = $tc.EvidenceNas
        New-Item -ItemType Directory -Force $dst | Out-Null
        & robocopy.exe $tc.Launcher (Pj $dst 'launcher') /E /R:1 /W:2 /NFL /NDL /NJH /NJS /NP | Out-Null
        & robocopy.exe $tc.Evidence (Pj $dst 'evidence') /E /R:1 /W:2 /NFL /NDL /NJH /NJS /NP | Out-Null
        foreach ($k in $tc.Instances.Keys) {
            $i = $tc.Instances[$k]
            foreach ($sub in 'logs', 'run_logs') {
                $src = Pj $i.Home $sub
                if (Test-Path $src) { & robocopy.exe $src (Pj $dst "$k\$sub") /E /R:1 /W:2 /NFL /NDL /NJH /NJS /NP | Out-Null }
            }
            foreach ($f in $i.LabFile) { Copy-Item -LiteralPath $f (Pj $dst "$k`_lab.toml") -Force -ErrorAction SilentlyContinue }
        }
        if (Test-Path 'C:\Restored') {
            Get-ChildItem 'C:\Restored' -Directory -Filter '*.restore-log' -ErrorAction SilentlyContinue | Where-Object { $_.LastWriteTime -ge $tc.StartedAt } | ForEach-Object {
                & robocopy.exe $_.FullName (Pj $dst ('restore-logs\' + $_.Name)) /E /R:1 /W:2 /NFL /NDL /NJH /NJS /NP | Out-Null
            }
        }
        Write-Status "evidence copied to $dst ($Why)"
    } catch {
        Write-Status "evidence copy to the share failed ($Why): $($_.Exception.Message). It is kept locally and tried again later"
    } finally { Disconnect-Share }
}
