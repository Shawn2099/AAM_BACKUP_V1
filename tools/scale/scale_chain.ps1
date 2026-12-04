# Chains a new scale launcher after a running one, without anyone watching (survives the ssh session). Run ON
# THE BOX, detached (Invoke-CimMethod Win32_Process Create). It waits for -WaitPid to exit (the old launcher,
# which a stop.request stops at its next step boundary), moves the stop.request aside (kept, renamed), and starts
# the launcher again as SYSTEM with scale_start.ps1. With -MorningAt it also registers a second one-shot task
# (AamLab_<Name>_launcher_am) that starts the launcher at that time (for example the next morning, daytime only),
# so a launcher that stopped DEFERRED in the evening resumes by itself.
param(
    [string]$Kit = 'C:\aam_labkit_SCALE',
    [string]$Name = 'SCALE',
    [string]$Root = 'E:\aam_scale',
    [int]$WaitPid = 0,
    [string]$MorningAt = ''           # 'yyyy-MM-dd HH:mm' box time, or empty
)
$ErrorActionPreference = 'Stop'
$status = Join-Path $Root 'launcher\status.txt'
function Status([string]$m) { Add-Content -Path $status -Value "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) (chain) $m" -Encoding UTF8 }
if ($WaitPid -gt 0) {
    Status "waiting for launcher pid $WaitPid to exit"
    while (Get-CimInstance Win32_Process -Filter "ProcessId=$WaitPid" -ErrorAction SilentlyContinue) { Start-Sleep -Seconds 20 }
    Status "launcher pid $WaitPid has exited"
}
$stop = Join-Path $Root 'stop.request'
if (Test-Path $stop) {
    $keep = "$stop.handled_$((Get-Date).ToString('yyyyMMdd_HHmmss'))"
    Move-Item $stop $keep
    Status "stop.request moved to $keep"
}
if ((Get-Date).Hour -lt 21) {
    $o = & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Kit 'scale_start.ps1') -Kit $Kit -Name $Name 2>&1
    Status "start: $($o -join ' ')"
} else {
    Status 'not started now: after 21:00 box time'
}
if ($MorningAt) {
    $at = [datetime]::ParseExact($MorningAt, 'yyyy-MM-dd HH:mm', $null)
    $task = "AamLab_${Name}_launcher_am"
    $arg = "-NoProfile -ExecutionPolicy Bypass -File `"$Kit\scale_launcher.ps1`" -Name $Name"
    $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $arg -WorkingDirectory $Kit
    $trigger = New-ScheduledTaskTrigger -Once -At $at
    $settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit (New-TimeSpan -Hours 14) -MultipleInstances IgnoreNew -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
    $principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
    Register-ScheduledTask -TaskName $task -Action $action -Trigger $trigger -Settings $settings -Principal $principal -Force | Out-Null
    Status "registered one-shot task $task as SYSTEM at $MorningAt (resumes after the last finished step; the launcher refuses to run twice)"
}
