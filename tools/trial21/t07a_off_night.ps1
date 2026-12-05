# t07a_off_night.ps1 - one planned OFF night: the service (and the watchdog task) stay stopped through one night window.
# OWNER APPROVAL REQUIRED (P238): this skips one real night of backups on the trial box. Pass -OwnerApproved to act.
# Purpose: row 2 (the client's normal pattern): the scheduler records MISSED for the night; no backup runs in daytime
# after the restart; one off night sends NO mail (2+ nights = one AAM-SYS-03 critical mail from the watchdog morning
# check); the next night catches up and runs normally.
# Why the watchdog task is disabled too: a live watchdog would restart the stopped service (that is proof 15, a
# different test). A powered-off server has neither. Script re-enables it in the Start action; a SYSTEM safety task
# re-enables it and starts the service at 08:30 even if you forget.
# Preconditions: last night SUCCESS on both targets; no RUNNING row; the day before was not a test day that left faults.
# Time: Stop between 17:00 and 22:00 (before the quiet window); Start next day 06:30-08:00 (outside the window,
#   after the 06:00 budget end, so no run is cut).
# Actions: Stop | Start | Observe (each -Confirm -OwnerApproved for Stop).
param([Parameter(Mandatory)][ValidateSet('Stop', 'Start', 'Observe')][string]$Action, [switch]$OwnerApproved, [switch]$Confirm)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
New-T21Evidence -Test "offnight_$($Action.ToLower())" | Out-Null
$task = Get-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog' -ErrorAction SilentlyContinue
$safety = 'T21_offnight_safety'
switch ($Action) {
  'Stop' {
    if (-not (Show-T21Plan 'Begin the off night' @('Snapshot.', 'Disable the \AAM\Watchdog task.', 'Register a SYSTEM safety task at 08:30 tomorrow: enable watchdog, start service.', 'Stop-Service only (start type unchanged, so a reboot would start it).', 'Leave the box alone until the Start action.') ($Confirm -and $OwnerApproved))) { return }
    if ((Get-Date).Hour -lt 17 -or (Test-T21Quiet)) { throw 'Start the off night between 17:00 and 22:00.' }
    if (Test-T21RunActive) { throw 'A run is active.' }
    Save-T21Snapshot -Label 'before_off' -Doctor | Out-Null
    if ($task) { Disable-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog' | Out-Null }
    $when = (Get-Date).Date.AddDays(1).AddHours(8).AddMinutes(30)
    $cmd = '-NoProfile -Command "Enable-ScheduledTask -TaskPath ''\AAM\'' -TaskName ''Watchdog''; Start-Service AamBackup"'
    $a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $cmd
    $t = New-ScheduledTaskTrigger -Once -At $when
    Register-ScheduledTask -TaskName $safety -Action $a -Trigger $t -User 'SYSTEM' -RunLevel Highest -Force | Out-Null
    Stop-Service $T21.Service -Force; Wait-T21Svc 'Stopped' 120 | Out-Null
    Write-T21Log "service $(Get-T21Svc); watchdog disabled; safety task at $when. Next: -Action Start about 07:00."
  }
  'Start' {
    if (-not (Show-T21Plan 'End the off night' @('Enable watchdog, start the service, remove the safety task.', 'Snapshot at once, at 10 minutes, at 60 minutes.') $Confirm)) { return }
    if ($task) { Enable-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog' | Out-Null }
    Start-Service $T21.Service; Wait-T21Svc 'Running' 120 | Out-Null
    Unregister-ScheduledTask -TaskName $safety -Confirm:$false -ErrorAction SilentlyContinue
    Save-T21Snapshot -Label 'started' -Doctor | Out-Null
    Write-Host 'OBSERVE: MISSED rows for last night (nas and cloud); NO backup starts in daytime; no mail (1 off night); dashboard says last run was on an earlier night. Then run -Action Observe at 10 and 60 minutes and again after the NEXT night.'
  }
  'Observe' {
    if (-not (Show-T21Plan 'Observe' @('Snapshot.') $Confirm)) { return }
    Save-T21Snapshot -Label 'observe' -Doctor | Out-Null
    Write-Host 'PASS: MISSED row recorded; no mail for one off night; the next night runs SUCCESS on both targets (also check the morning after that); weekly check caught up if due.'
  }
}
