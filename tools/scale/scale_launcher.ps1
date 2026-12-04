# AAM Backup v2 scale test launcher (P210). Runs ON THE TRIAL BOX, detached, and survives the ssh session:
#   $cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_SCALE\scale_launcher.ps1'
#   Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = 'C:\aam_labkit_SCALE' }
# Smoke run (a few hundred files, its own names and folders):
#   ... scale_launcher.ps1 -Name SCALESMK -Root E:\aam_scale\smoke -DestRoot F:\aam_scale\smoke -Files 400 -NasIP 192.0.2.91 -Port 18990
#
# What it does, one step at a time, each recorded in <Root>\launcher\status.txt (start, end, exit, real minutes)
# and steps.jsonl; a finished step leaves steps\<name>.done, so a new start resumes after the last finished step:
#   setup        loopback NAS address, lab NAS user and share, lab file, fake bucket key, `aam install` of the LAB
#                build under lab names (AamLab_<Name>), then the lab service and watchdog task are stopped and
#                DISABLED (all runs are foreground `aam run`, so nothing can fire at night), config check
#   generate     tools/scale/scalegen.py gen (resumable)
#   nas_first, cloud_first          first full copy
#   nas_nochange, cloud_nochange    second night, nothing changed
#   churn        scalegen.py churn (about 1% changed, 0.2% added, 0.05% deleted, 3 client folders renamed)
#   nas_churn, cloud_churn          night with about 1% changed
#   listing      standalone rclone lsf of source, NAS folder and bucket folder (local paths)
#   audit_nas, audit_cloud          weekly full check (`aam run weekly_audit`)
#   collect      scale_collect.py, then copies of trace, run_logs, logs, db and launcher files into evidence
# Each step has a latest start (box time); a step that cannot start in time is DEFERRED and the launcher stops
# cleanly (resume tomorrow, daytime). <Root>\stop.request stops it at the next safe point. At -HardStop a
# running `aam run` is killed by its process id (last resort; recorded). DONE is written when every step is done.
#
# Never touches: the AamBackup service, C:\Program Files\AAM Backup, C:\ProgramData\AAM, C:\AAMBackup*,
# *_pre_v1_20261204, E:\v2trial_source, C:\v2trial, C:\aam_trial_evidence, the L20 lane (C:\aam_sim\L20,
# C:\aam_labkit_L20, E:\aam_sim\L20, F:\aam_sim\L20, AamLab_L20*). No passwords are written to any file kept:
# the lab NAS and SMTP passwords go to the product by `set-secret --file` (file removed at once).
param(
    [string]$Name = 'SCALE',
    [string]$Kit = 'C:\aam_labkit_SCALE',
    [string]$Root = 'E:\aam_scale',
    [string]$DestRoot = 'F:\aam_scale',
    [int]$Files = 434000,
    [int]$Seed = 210,
    [string]$NasIP = '192.0.2.90',
    [int]$Port = 18980,
    [string]$HardStop = '21:50',
    [int]$AffinityMask = 5,        # logical CPUs 0 and 2 = two physical cores of the i7-7700 (client has 2 cores)
    [string]$Python = 'C:\Program Files\Python312\python.exe',
    # P250 (owner, 2026-12-04): run the remaining steps straight through the night. -NoLimits lifts the hard stop,
    # every per-step latest start and the sampler stop for this run only; -Priority sets the launcher and every
    # process it starts (aam, rclone, python; children inherit) so the real 23:00 night is not starved.
    [switch]$NoLimits,
    [ValidateSet('Normal', 'BelowNormal', 'Idle')] [string]$Priority = 'Normal'
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

# ---------- names and folders ----------
$Lab = Join-Path $Root 'aam_lab'                     # "aam_lab" path segment: the product's lab rule for home
$Home_ = Join-Path $Lab 'home'
$LabFile = Join-Path $Lab 'lab.toml'
$Offset = Join-Path $Lab 'clock_offset.txt'
$Secrets = Join-Path $Root 'secrets'
$Source = Join-Path $Root 'source'
$Launcher = Join-Path $Root 'launcher'
$StepsDir = Join-Path $Launcher 'steps'
$Evidence = Join-Path $Root 'evidence'
$Status = Join-Path $Launcher 'status.txt'
$StepsLog = Join-Path $Launcher 'steps.jsonl'
$StopFile = Join-Path $Root 'stop.request'
$DoneFile = Join-Path $Launcher 'DONE'
$DestLab = Join-Path $DestRoot 'aam_lab'
$NasDir = Join-Path $DestLab 'nas'
$CloudRoot = Join-Path $DestLab 'cloud'
$Bin = Join-Path $Kit "bin_$Name"
$Exe = Join-Path $Bin 'aam.exe'
$Rclone = Join-Path $Bin 'rclone.exe'
$Service = "AamLab_$Name"
$Task = "AamLabWatchdog_$Name"
$Share = "AamLab_${Name}_nas"
$NasUser = "AamLab${Name}nas"
if ($NasUser.Length -gt 20) { throw "NAS user name $NasUser is longer than 20 characters" }

foreach ($p in @($Root, $DestRoot, $Kit)) {
    $l = $p.ToLower()
    if ($l -notmatch 'aam_scale' -and $l -notmatch 'aam_labkit_scale') { throw "refused: $p is not an aam_scale folder" }
}
New-Item -ItemType Directory -Force $Launcher, $StepsDir, $Evidence | Out-Null

function Stamp { (Get-Date).ToString('yyyy-MM-dd HH:mm:ss') }
function Status([string]$m) { Add-Content -Path $Status -Value "$(Stamp) $m" -Encoding UTF8 }
function Minutes([string]$hhmm) { $h, $m = $hhmm.Split(':'); [int]$h * 60 + [int]$m }
function NowMin { $n = Get-Date; $n.Hour * 60 + $n.Minute }

# ---------- one launcher at a time ----------
$pidFile = Join-Path $Launcher 'launcher.pid'
if (Test-Path $pidFile) {
    $old = (Get-Content $pidFile -ErrorAction SilentlyContinue | Select-Object -First 1)
    if ($old -and (Get-CimInstance Win32_Process -Filter "ProcessId=$old" -ErrorAction SilentlyContinue | Where-Object { $_.CommandLine -like '*scale_launcher*' })) {
        Status "launcher pid ${PID}: another launcher (pid $old) is running; exit"
        exit 1
    }
}
Set-Content -Path $pidFile -Value $PID -Encoding ASCII
try { (Get-Process -Id $PID).PriorityClass = $Priority } catch { }
Status "launcher pid ${PID}: name $Name, files $Files, root $Root, dest $DestRoot, kit $Kit, hard stop $(if ($NoLimits) {'NONE (-NoLimits)'} else {$HardStop}), affinity $AffinityMask, priority $Priority, latest-start limits $(if ($NoLimits) {'LIFTED (-NoLimits)'} else {'on'})"

# ---------- sampler (detached, its own process) ----------
$samplerPid = Join-Path $Launcher 'sampler.pid'
$sp = if (Test-Path $samplerPid) { Get-Content $samplerPid | Select-Object -First 1 } else { '' }
if (-not ($sp -and (Get-CimInstance Win32_Process -Filter "ProcessId=$sp" -ErrorAction SilentlyContinue))) {
    $scmd = "powershell.exe -NoProfile -ExecutionPolicy Bypass -File `"$Kit\scale_sampler.ps1`" -Bin `"$Bin`" -Out `"$Evidence\samples_$Name.csv`" -LauncherPid $PID -PidFile `"$samplerPid`" -StopAt $(if ($NoLimits) {'never'} else {'22:05'})"
    $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $scmd; CurrentDirectory = $Kit }
    Status "sampler started pid $($r.ProcessId) (exit code of create $($r.ReturnValue))"
}

# ---------- L20 courtesy check ----------
$launchedAt = Get-Date
function L20Check {
    $ov = 'C:\aam_sim\L20\results\overseer.log'
    if (-not (Test-Path $ov)) { return }
    $bad = Get-Content $ov -Tail 40 -ErrorAction SilentlyContinue | Where-Object { $_ -match 'HARD|stall' } | Where-Object {
        $t = $null; if ($_ -match '^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d)') { $t = [datetime]::ParseExact($Matches[1], 'yyyy-MM-dd HH:mm:ss', $null) }; $t -and $t -gt $launchedAt }
    if ($bad) {
        Status "L20 overseer shows HARD/stall lines since this launcher started; backing off 5 min: $($bad | Select-Object -Last 1)"
        Start-Sleep -Seconds 300
    }
}

# ---------- helpers ----------
function Q([string]$s) { '"' + ($s -replace '\\', '\\' -replace '"', '\"') + '"' }

function RandomPassword {
    $chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789'.ToCharArray()
    $b = New-Object byte[] 24; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
    'Aa9-' + (-join ($b | ForEach-Object { $chars[$_ % $chars.Length] }))
}

function Aam([string[]]$aamArgs, [string]$outFile, [string]$stdin = $null) {
    $env:AAM_LAB_FILE = $LabFile
    $ErrorActionPreference = 'Continue'   # the product logs to stderr; in PS 5.1 that must not throw
    $all = @('--lab-file', $LabFile) + $aamArgs
    if ($stdin) {
        $o = $stdin | & $Exe @all 2>&1
    } else {
        $o = & $Exe @all 2>&1
    }
    $code = $LASTEXITCODE
    $o | Out-File -FilePath $outFile -Append -Encoding UTF8
    return $code
}

function EnsureLoopbackIP {
    if (-not (Get-NetIPAddress -IPAddress $NasIP -ErrorAction SilentlyContinue)) {
        $idx = (Get-NetIPInterface -AddressFamily IPv4 | Where-Object { $_.InterfaceAlias -like 'Loopback Pseudo-Interface*' } | Select-Object -First 1).InterfaceIndex
        New-NetIPAddress -InterfaceIndex $idx -IPAddress $NasIP -PrefixLength 32 -PolicyStore ActiveStore -SkipAsSource $true | Out-Null
        Status "loopback NAS address $NasIP added (active store only)"
    }
}

function ConfigCheck {
    $cfg = Join-Path $Home_ 'config.toml'
    $lines = @()
    if (Test-Path $cfg) { $lines = Get-Content $cfg | Where-Object { $_ -match '^\s*(path|username|schedule|max_hours|mode)\s*=' } }
    Status "CONFIG CHECK config.toml: $(($lines | ForEach-Object { $_.Trim() }) -join ' ; ')"
    $lf = Get-Content $LabFile | Where-Object { $_ -match 'cloud_root|nas_local_ok|home' }
    Status "CONFIG CHECK lab file: $(($lf | ForEach-Object { $_.Trim() }) -join ' ; ')"
    $sh = Get-SmbShare -Name $Share -ErrorAction SilentlyContinue
    $ipOk = [bool](Get-NetIPAddress -IPAddress $NasIP -ErrorAction SilentlyContinue)
    $cfgText = ($lines -join ' ')   # TOML literal strings: single backslashes
    $okNas = $cfgText.Contains("\\$NasIP\$Share\main") -and $sh -and ($sh.Path -like "$DestRoot*") -and $ipOk
    $okCloud = ($lf -join ' ') -match [regex]::Escape(($CloudRoot -replace '\\', '\\'))
    Status "CONFIG CHECK NAS: nas.path is \\$NasIP\$Share\main; $NasIP on this box's loopback: $ipOk; share $Share -> $($sh.Path) (local folder on this box): $(if ($okNas) {'OK'} else {'NOT OK'})"
    Status "CONFIG CHECK cloud: cloud_root $CloudRoot (local folder on this box, rclone local backend): $(if ($okCloud) {'OK'} else {'NOT OK'})"
    if (-not ($okNas -and $okCloud)) { throw 'config check failed: NAS or cloud is not the local stand-in' }
}

function StepSetup($out) {
    if (-not (Test-Path $Exe)) {
        New-Item -ItemType Directory -Force $Bin | Out-Null
        Copy-Item (Join-Path $Kit 'aam.exe'), (Join-Path $Kit 'rclone.exe'), (Join-Path $Kit 'aamsim-nasoff.exe') $Bin -Force
    }
    New-Item -ItemType Directory -Force $Home_, $Secrets, (Join-Path $Source 'FY26-27'), (Join-Path $NasDir 'main'), $CloudRoot | Out-Null
    & icacls.exe $Secrets /inheritance:r /grant:r '*S-1-5-32-544:(OI)(CI)F' /grant:r '*S-1-5-18:(OI)(CI)F' | Out-Null
    EnsureLoopbackIP
    $nasPw = RandomPassword; $smtpPw = RandomPassword; $adminPw = RandomPassword
    $sec = ConvertTo-SecureString $nasPw -AsPlainText -Force
    if (Get-LocalUser -Name $NasUser -ErrorAction SilentlyContinue) { Set-LocalUser -Name $NasUser -Password $sec }
    else { New-LocalUser -Name $NasUser -Password $sec -PasswordNeverExpires -AccountNeverExpires -UserMayNotChangePassword -Description 'AAM scale test lab NAS stand-in user' | Out-Null }
    & icacls.exe $NasDir /grant "${NasUser}:(OI)(CI)M" | Out-Null
    if (-not (Get-SmbShare -Name $Share -ErrorAction SilentlyContinue)) {
        New-SmbShare -Name $Share -Path $NasDir -FullAccess $NasUser -Description 'AAM scale test NAS stand-in' | Out-Null
    }
    Set-Content -Path $Offset -Value '0' -Encoding ASCII
    $labLines = @(
        '# AAM scale test lab file (P210). Written by tools/scale/scale_launcher.ps1.',
        "lane = $(Q $Name)", "service_name = $(Q $Service)", "task_name = $(Q $Task)", "home = $(Q $Home_)",
        "dashboard_port = $Port", "clock_offset_file = $(Q $Offset)", 'nettime_url = ""', 'nettime_ca = ""',
        'nas_local_ok = true', "shutdown_exe = $(Q (Join-Path $Bin 'aamsim-nasoff.exe'))", "wake_addr = `"127.0.0.1:$($Port + 2)`"",
        "cloud_root = $(Q $CloudRoot)", 'mail_ca = ""')
    [IO.File]::WriteAllLines($LabFile, $labLines)
    $key = [ordered]@{ type = 'service_account'; project_id = 'aamsim-lab-not-real'; private_key_id = "aamsim-fake-$($Name.ToLower())"
        private_key = "-----BEGIN PRIVATE KEY-----`nAAMSIM-LAB-FAKE-KEY-NOT-A-REAL-KEY`n-----END PRIVATE KEY-----`n"
        client_email = "aamsim-$($Name.ToLower())@lab.invalid"; client_id = '0'; note = 'AAMSIM LAB STAND-IN for the bucket stand-in only. AAMSIM-LAB-FAKE-KEY-NOT-A-REAL-KEY' }
    $keyFile = Join-Path $Secrets 'cloud_key.json'
    [IO.File]::WriteAllText($keyFile, ($key | ConvertTo-Json))
    $code = Aam @('version') $out; if ($code) { throw "lab build check failed: exit $code" }
    foreach ($s in @(@('gcs_key_json', $keyFile, $null), @('smtp_password', (Join-Path $Secrets 'set_smtp.txt'), $smtpPw), @('nas_password', (Join-Path $Secrets 'set_nas.txt'), $nasPw))) {
        if ($s[2]) { [IO.File]::WriteAllText($s[1], $s[2]) }
        $code = Aam @('set-secret', $s[0], '--file', $s[1]) $out
        if ($s[2]) { Remove-Item $s[1] -Force }
        if ($code) { throw "set-secret $($s[0]) failed: exit $code" }
    }
    $answers = [ordered]@{
        firm_name = "AAM Lab $Name"; source_mode = 'fy'; source_path = $Source; cloud_bucket = "aamsim-lab-$($Name.ToLower())"
        cloud_schedule = 'daily 14:30'; cloud_max_hours = 12
        smtp_host = '127.0.0.1'; smtp_port = ($Port + 1); smtp_username = 'aam-scale@lab.local'; sender = 'aam-scale@lab.local'
        alerts = @('office@lab.local'); admin_password = $adminPw; dashboard_listen = "0.0.0.0:$Port"
        nas_path = "\\$NasIP\$Share\main"; nas_username = "$env:COMPUTERNAME\$NasUser"; nas_schedule = 'daily 14:00'; nas_max_hours = 12
        nas_retention_days = 90; nas_shutdown_after_backup = $false }
    $ans = Join-Path $Secrets 'answers.json'
    [IO.File]::WriteAllText($ans, ($answers | ConvertTo-Json))
    $installArgs = @('install', '--quiet')
    if (-not (Test-Path (Join-Path $Home_ 'config.toml'))) { $installArgs += @('--answers', $ans) }
    $code = Aam $installArgs $out
    if (Test-Path $ans) { Remove-Item $ans -Force }
    Status "aam install exit $code"
    # Whatever install did, the lab service and its watchdog must not run by themselves.
    Set-Service -Name $Service -StartupType Disabled -ErrorAction SilentlyContinue
    for ($i = 0; $i -lt 12; $i++) {
        Stop-Service -Name $Service -Force -ErrorAction SilentlyContinue
        if ((Get-Service -Name $Service -ErrorAction SilentlyContinue).Status -eq 'Stopped') { break }
        Start-Sleep -Seconds 5
    }
    Get-ScheduledTask -TaskName $Task -ErrorAction SilentlyContinue | Disable-ScheduledTask | Out-Null
    $svc = Get-Service -Name $Service -ErrorAction SilentlyContinue
    $tk = Get-ScheduledTask -TaskName $Task -ErrorAction SilentlyContinue
    Status "lab service $Service : $($svc.Status) / $($svc.StartType); watchdog task $Task : $($tk.State)"
    if ($code) { throw "aam install failed: exit $code (see $out)" }
    $code = Aam @('set-password', 'admin') $out ("$adminPw`n$adminPw")
    Status "set-password admin exit $code"
    ConfigCheck
    return 0
}

function KeepDisabled {
    $svc = Get-Service -Name $Service -ErrorAction SilentlyContinue
    if ($svc -and ($svc.Status -ne 'Stopped' -or $svc.StartType -ne 'Disabled')) {
        Stop-Service -Name $Service -Force -ErrorAction SilentlyContinue
        Set-Service -Name $Service -StartupType Disabled -ErrorAction SilentlyContinue
        Status "lab service was $($svc.Status)/$($svc.StartType): stopped and disabled again"
    }
    $tk = Get-ScheduledTask -TaskName $Task -ErrorAction SilentlyContinue
    if ($tk -and $tk.State -ne 'Disabled') { $tk | Disable-ScheduledTask | Out-Null; Status "watchdog task was $($tk.State): disabled again" }
}

# Runs a program, pins it to $AffinityMask (children inherit), kills it by pid at the hard stop.
function RunTimed([string]$file, [string]$argLine, [string]$out, [bool]$pin) {
    $env:AAM_LAB_FILE = $LabFile
    $p = Start-Process -FilePath $file -ArgumentList $argLine -RedirectStandardOutput $out -RedirectStandardError "$out.err" -PassThru -NoNewWindow
    $null = $p.Handle   # keeps the exit code readable after exit
    if ($Priority -ne 'Normal') { try { $p.PriorityClass = $Priority } catch { Status "priority not set: $_" } }
    if ($pin) { try { $p.ProcessorAffinity = [IntPtr]$AffinityMask } catch { Status "affinity not set: $_" } }
    Status "  pid $($p.Id): $file $argLine"
    while (-not $p.WaitForExit(30000)) {
        if (-not $NoLimits -and (NowMin) -ge (Minutes $HardStop)) {
            Status "  HARD STOP $HardStop reached: killing pid $($p.Id) and its children (taskkill /T /F /PID)"
            & taskkill.exe /T /F /PID $p.Id | Out-Null
            $p.WaitForExit(60000) | Out-Null
            return 99
        }
    }
    return $p.ExitCode
}

function StepAam([string[]]$a, $out) { RunTimed $Exe ("--lab-file $LabFile " + ($a -join ' ')) $out $true }

function StepGen($out) {
    RunTimed $Python ("-I `"$Kit\scalegen.py`" gen --root `"$Source`" --files $Files --seed $Seed --stop-file `"$StopFile`" --deadline 20:30") $out $false
}
function StepChurn($out, [int]$seed) {
    RunTimed $Python ("-I `"$Kit\scalegen.py`" churn --root `"$Source`" --seed $seed --pct 1.0") $out $false
}

# Disk calibration (advisor, 2026-12-04): the box has ONE spindle for the snapshot source and both stand-ins, so a
# hash pass is seek-bound there. Hash fixed subtrees (about 100 client folders, ~20,000 files each) on the source
# alone, on the NAS folder alone (local path), then a source and a NAS subtree at the same time, so the per-file
# hash cost can be split into "one disk" and "two readers on one disk". Different subtrees each time, so the
# cache does not help. rclone md5sum with --checkers 4 (the product's checkers).
function StepCalib($out) {
    $env:RCLONE_CONFIG = 'NUL'
    $clients = @(Get-ChildItem (Join-Path $Source 'FY26-27\Clients') -Directory | Sort-Object Name | Select-Object -ExpandProperty Name)
    function Sub($from) { $clients[$from..($from + 99)] }
    function Hash($root, $names, $tag) {
        $lst = Join-Path $Launcher "calib_$tag.files"
        [IO.File]::WriteAllLines($lst, ($names | ForEach-Object { "+ /$_/**" }) + '- **')
        $o = Join-Path $Launcher "calib_$tag.md5"
        return Start-Process -FilePath $Rclone -ArgumentList "md5sum --checkers 4 --filter-from `"$lst`" `"$root`"" -RedirectStandardOutput $o -RedirectStandardError "$o.err" -PassThru -NoNewWindow
    }
    function Count($tag) { $n = 0; foreach ($l in [IO.File]::ReadLines((Join-Path $Launcher "calib_$tag.md5"))) { $n++ }; $n }
    $srcRoot = Join-Path $Source 'FY26-27\Clients'; $nasRoot = Join-Path $NasDir 'main\FY26-27\Clients'
    # Each case: list of (root, first client index, tag) hashed at the same time.
    $cases = [ordered]@{
        source_alone = @(, @($srcRoot, 1000, 'src'))
        nas_alone    = @(, @($nasRoot, 1100, 'nas'))
        both         = @(@($srcRoot, 1200, 'src'), @($nasRoot, 1300, 'nas'))
    }
    foreach ($k in $cases.Keys) {
        $sw = [Diagnostics.Stopwatch]::StartNew()
        $ps = @(foreach ($x in $cases[$k]) { $p = Hash $x[0] (Sub $x[1]) "${k}_$($x[2])"; $null = $p.Handle; $p })
        foreach ($p in $ps) { $p.WaitForExit() }
        $sw.Stop()
        $files = 0; foreach ($x in $cases[$k]) { $files += Count "${k}_$($x[2])" }
        $sec = [math]::Round($sw.Elapsed.TotalSeconds, 1)
        Status "  calib ${k}: $files files hashed in $sec s = $([math]::Round($files / [math]::Max($sec, 0.1), 1)) files/s (rclone md5sum --checkers 4, $($cases[$k].Count) reader(s) at once)"
    }    Remove-Item Env:\RCLONE_CONFIG
    return 0
}

function StepCollect($out) {
    $code = RunTimed $Python ("-I `"$Kit\scale_collect.py`" `"$Home_`" `"$Launcher`" `"$Evidence\collect`" `"$Evidence\samples_$Name.csv`"") $out $false
    foreach ($d in @('trace', 'run_logs', 'logs', 'reports')) {
        $src = Join-Path $Home_ $d
        if (Test-Path $src) { & robocopy.exe $src (Join-Path $Evidence "home_$d") /E /R:1 /W:1 /NP /NFL /NDL | Out-Null }
    }
    $db = Join-Path $Evidence 'db'; New-Item -ItemType Directory -Force $db | Out-Null
    Get-ChildItem $Home_ -Filter 'aam.db*' | Copy-Item -Destination $db -Force
    Copy-Item (Join-Path $Home_ 'config.toml') $Evidence -Force -ErrorAction SilentlyContinue
    & robocopy.exe $Launcher (Join-Path $Evidence 'launcher') *.txt *.jsonl *.out *.err /R:1 /W:1 /NP /NFL /NDL | Out-Null
    return $code
}

# ---------- the steps ----------
$steps = @(
    # Order (revised 2026-12-04 12:55 from the measured 37 files/s hash rate on the one-spindle box): the
    # nights the two speed-ups depend on first; each audit straight after a backup of its destination.
    @{ n = 'setup';          latest = '20:00'; f = { param($o) StepSetup $o } },
    @{ n = 'generate';       latest = '17:00'; f = { param($o) StepGen $o } },
    @{ n = 'nas_first';      latest = '16:30'; f = { param($o) StepAam @('run', 'backup', '--target', 'nas') $o } },
    @{ n = 'nas_nochange';   latest = '20:30'; f = { param($o) StepAam @('run', 'backup', '--target', 'nas') $o } },
    @{ n = 'churn';          latest = '20:45'; f = { param($o) StepChurn $o ($Seed + 1) } },
    @{ n = 'nas_churn';      latest = '20:50'; f = { param($o) StepAam @('run', 'backup', '--target', 'nas') $o } },
    @{ n = 'calib';          latest = '21:10'; f = { param($o) StepCalib $o } },
    @{ n = 'audit_nas';      latest = '17:15'; f = { param($o) StepAam @('run', 'weekly_audit', '--target', 'nas') $o } },
    @{ n = 'cloud_first';    latest = '16:45'; f = { param($o) StepAam @('run', 'backup', '--target', 'cloud') $o } },
    @{ n = 'cloud_nochange'; latest = '20:45'; f = { param($o) StepAam @('run', 'backup', '--target', 'cloud') $o } },
    @{ n = 'churn2';         latest = '20:45'; f = { param($o) StepChurn $o ($Seed + 2) } },
    @{ n = 'cloud_churn';    latest = '21:00'; f = { param($o) StepAam @('run', 'backup', '--target', 'cloud') $o } },
    @{ n = 'audit_cloud';    latest = '17:15'; f = { param($o) StepAam @('run', 'weekly_audit', '--target', 'cloud') $o } },
    @{ n = 'listing';        latest = '21:20'; f = { param($o) StepListing $o } },
    @{ n = 'collect';        latest = '21:40'; f = { param($o) StepCollect $o } }
)
$exitCode = 0
foreach ($s in $steps) {
    $done = Join-Path $StepsDir "$($s.n).done"
    if (Test-Path $done) { continue }
    if (Test-Path $StopFile) { Status "STOP: $StopFile found before step $($s.n): $((Get-Content $StopFile -Raw).Trim())"; $exitCode = 2; break }
    if (-not $NoLimits -and (NowMin) -ge (Minutes $s.latest)) { Status "DEFERRED: step $($s.n) may not start after $($s.latest) box time; resume tomorrow (daytime)"; $exitCode = 3; break }
    if ($s.n -ne 'setup') { EnsureLoopbackIP; KeepDisabled }
    L20Check
    $out = Join-Path $Launcher "$($s.n).out"
    $t0 = Get-Date
    Status "step $($s.n) start"
    $code = 0; $note = ''
    try { $code = & $s.f $out; if ($code -is [array]) { $code = $code[-1] } }
    catch { $code = -1; $note = "$_"; Status "  error: $_" }
    $t1 = Get-Date
    $min = [math]::Round(($t1 - $t0).TotalMinutes, 2)
    Status "step $($s.n) end: exit $code, $min real min"
    $rec = [ordered]@{ name = $s.n; start = $t0.ToString('o'); end = $t1.ToString('o'); minutes = $min; exit = $code; note = $note }
    Add-Content -Path $StepsLog -Value ($rec | ConvertTo-Json -Compress) -Encoding UTF8
    if ($code -eq 99) { Status "step $($s.n) was cut at the hard stop; it is NOT marked done"; $exitCode = 3; break }
    if ($s.n -eq 'generate' -and $code -eq 3) { Status "step generate stopped early (stop file or deadline); resume later"; $exitCode = 3; break }
    $isBackup = $s.n -match '_(first|nochange|churn)$'
    if ((($s.n -in @('setup', 'generate', 'churn', 'churn2', 'calib')) -or $isBackup) -and $code -ne 0) {
        Status "step $($s.n) failed (exit $code): the launcher stops; fix and start it again"
        $exitCode = 1; break
    }
    Set-Content -Path $done -Value "exit $code at $(Stamp)" -Encoding ASCII
}
KeepDisabled
if ($exitCode -eq 0) {
    Set-Content -Path $DoneFile -Value "all steps done at $(Stamp)" -Encoding ASCII
    Status 'DONE'
} else {
    Status "launcher stopped (code $exitCode); start it again to resume after the last finished step"
}
Remove-Item $pidFile -Force -ErrorAction SilentlyContinue
exit $exitCode
