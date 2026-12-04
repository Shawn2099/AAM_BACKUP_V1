# trial_ctl.ps1 - start, watch, stop and resume a trial (restore or adopt). Never deletes anything.
#   .\trial_ctl.ps1 -Trial restore -Action start  [-Suffix _a] [-ScriptArgs '-RealCloud -RealBucket name']
#   .\trial_ctl.ps1 -Trial restore -Action status [-Suffix _a]
#   .\trial_ctl.ps1 -Trial restore -Action stop   [-Suffix _a] [-Reason 'text']
#   .\trial_ctl.ps1 -Trial restore -Action resume [-Suffix _a]   (after a stop or a failed step: removes stop.request, starts again)
# start and resume launch the trial detached (Win32_Process Create), so it survives a closed session or logoff.
# Run elevated. Read docs/experiments/TRIAL_RESTORE_ADOPT_README.md.
param(
    [Parameter(Mandatory)][ValidateSet('restore', 'adopt')][string]$Trial,
    [Parameter(Mandatory)][ValidateSet('start', 'status', 'stop', 'resume')][string]$Action,
    [string]$Suffix = '', [string]$LabTop = 'C:\aam_lab', [string]$ScriptArgs = '', [string]$Reason = 'stop requested by owner'
)
$ErrorActionPreference = 'Stop'
$folder = "aam_lab_trial_$Trial$Suffix"
$launcher = [IO.Path]::Combine($LabTop, $folder, 'launcher')
$status = Join-Path $launcher "${Trial}_status.txt"
$stopf = Join-Path $launcher 'stop.request'
$pidf = Join-Path $launcher 'launcher.pid'
$script = Join-Path $PSScriptRoot "trial_$Trial.ps1"

function Get-RunningPid {
    if (-not (Test-Path $pidf)) { return $null }
    $p = [int](Get-Content $pidf -ErrorAction SilentlyContinue | Select-Object -First 1)
    $proc = Get-Process -Id $p -ErrorAction SilentlyContinue
    if ($proc -and $proc.ProcessName -like 'powershell*') { return $p }
    return $null
}

function Start-Detached {
    New-Item -ItemType Directory -Force $launcher | Out-Null
    $rp = Get-RunningPid
    if ($rp) { throw "trial $Trial$Suffix is already running (pid $rp). Use -Action status." }
    $cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "' + $script + '"'
    if ($Suffix) { $cmd += ' -Suffix ' + $Suffix }
    if ($ScriptArgs) { $cmd += ' ' + $ScriptArgs }
    $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = $PSScriptRoot }
    if ($r.ReturnValue -ne 0) { throw "Win32_Process Create failed: $($r.ReturnValue)" }
    Write-Host "started detached, process id $($r.ProcessId)"
    Write-Host "command: $cmd"
    Write-Host "watch:   Get-Content '$status' -Wait -Tail 20"
}

switch ($Action) {
    'start' {
        if (Test-Path $stopf) { throw "stop.request exists at $stopf. Use -Action resume (it removes it) or delete it by hand." }
        Start-Detached
    }
    'resume' {
        if (Test-Path $stopf) { Remove-Item -LiteralPath $stopf -Force }   # a control flag, not evidence
        Start-Detached
    }
    'stop' {
        New-Item -ItemType Directory -Force $launcher | Out-Null
        Set-Content -Path $stopf -Value $Reason
        Write-Host "stop.request written. The trial stops before its next step (a command that is running is not interrupted)."
    }
    'status' {
        $rp = Get-RunningPid
        if ($rp) { Write-Host "RUNNING, pid $rp" } else { Write-Host 'not running' }
        if (Test-Path $stopf) { Write-Host "stop.request present: $((Get-Content $stopf -Raw).Trim())" }
        if (Test-Path $status) { Write-Host '--- last 25 status lines ---'; Get-Content $status -Tail 25 } else { Write-Host "no status file yet: $status" }
        $st = Join-Path $launcher 'state.txt'
        if (Test-Path $st) { Write-Host '--- finished steps ---'; Get-Content $st }
    }
}
