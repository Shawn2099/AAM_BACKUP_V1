# Registers the random-churn tasks on the trial box (run ON THE BOX, elevated), both as SYSTEM:
#   AAMTrialChurn    -> C:\v2trial\random_churn.ps1 at 10:30, 13:30, 16:30, 19:30 daily (each with random delay up to 30 min)
#   AAMTrialManifest -> C:\v2trial\source_manifest.ps1 at 21:40 daily
# Copy random_churn.ps1 and source_manifest.ps1 to C:\v2trial first. The old fixed churn (daily_change.ps1,
# register_churn_task.ps1) stays in the repo; re-run register_churn_task.ps1 to go back to it.
$ErrorActionPreference = 'Stop'
$p = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
$s = New-ScheduledTaskSettingsSet -StartWhenAvailable -ExecutionTimeLimit (New-TimeSpan -Hours 1)

$a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument '-NoProfile -ExecutionPolicy Bypass -File C:\v2trial\random_churn.ps1'
$t = foreach ($at in '10:30', '13:30', '16:30', '19:30') { New-ScheduledTaskTrigger -Daily -At $at -RandomDelay (New-TimeSpan -Minutes 30) }
Register-ScheduledTask -TaskName 'AAMTrialChurn' -TaskPath '\' -Action $a -Trigger $t -Principal $p -Settings $s -Force | Out-Null

$a2 = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument '-NoProfile -ExecutionPolicy Bypass -File C:\v2trial\source_manifest.ps1'
$t2 = New-ScheduledTaskTrigger -Daily -At '21:40'
Register-ScheduledTask -TaskName 'AAMTrialManifest' -TaskPath '\' -Action $a2 -Trigger $t2 -Principal $p -Settings $s -Force | Out-Null

Get-ScheduledTask -TaskName AAMTrialChurn, AAMTrialManifest | Get-ScheduledTaskInfo | Select-Object TaskName, NextRunTime
