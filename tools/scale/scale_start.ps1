# Starts scale_launcher.ps1 detached AS SYSTEM through a one-shot scheduled task, so the lab program runs under
# the same identity as the production service (LocalSystem) and survives the ssh session. Run ON THE BOX:
#   powershell -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_SCALE\scale_start.ps1 [-LauncherArgs '-Name SCALESMK -Root ...']
# Why SYSTEM: a launcher started from an ssh session (Win32_Process.Create) runs under the ssh key logon, which has
# no stored credentials; the smoke run's NAS audit then failed its SMB login with Win32 error 1312 ("logon session
# does not exist") while the service identity is what production uses.
# The task is named AamLab_<Name>_launcher, runs once, has no trigger after that, and is left in place (disabled
# state is not needed: it has a single past trigger). Re-running this script re-registers it.
param(
    [string]$Kit = 'C:\aam_labkit_SCALE',
    [string]$Name = 'SCALE',
    [string]$LauncherArgs = ''
)
$ErrorActionPreference = 'Stop'
$task = "AamLab_${Name}_launcher"
$running = Get-CimInstance Win32_Process -Filter "Name='powershell.exe'" | Where-Object { $_.CommandLine -match "scale_launcher\.ps1.*-Name $Name(\s|$)" }
if ($running) { "a launcher for $Name is already running (pid $($running.ProcessId -join ','))"; exit 1 }
$arg = "-NoProfile -ExecutionPolicy Bypass -File `"$Kit\scale_launcher.ps1`" -Name $Name $LauncherArgs"
$action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $arg -WorkingDirectory $Kit
$trigger = New-ScheduledTaskTrigger -Once -At (Get-Date).AddSeconds(5)
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit (New-TimeSpan -Hours 14) -MultipleInstances IgnoreNew -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
$principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
Register-ScheduledTask -TaskName $task -Action $action -Trigger $trigger -Settings $settings -Principal $principal -Force | Out-Null
Start-ScheduledTask -TaskName $task
"started task $task as SYSTEM: powershell.exe $arg"
