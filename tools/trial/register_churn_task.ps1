# Registers the scheduled task AAMTrialChurn on the trial box (run ON THE BOX, elevated): runs
# C:\v2trial\daily_change.ps1 at 11:00 and 16:00 every day as SYSTEM. Copy daily_change.ps1 to C:\v2trial first.
$ErrorActionPreference = 'Stop'
$a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument '-NoProfile -ExecutionPolicy Bypass -File C:\v2trial\daily_change.ps1'
$t = @((New-ScheduledTaskTrigger -Daily -At '11:00'), (New-ScheduledTaskTrigger -Daily -At '16:00'))
$p = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
Register-ScheduledTask -TaskName 'AAMTrialChurn' -TaskPath '\' -Action $a -Trigger $t -Principal $p -Force | Out-Null
Get-ScheduledTask -TaskName AAMTrialChurn | Get-ScheduledTaskInfo | Select NextRunTime
