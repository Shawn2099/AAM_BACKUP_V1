# Run a script in the interactive session (session 1) as Administrator, elevated, through a one-shot scheduled task.
# Usage: launch_task.ps1 <script on box> [wait seconds]
param([string]$Script, [int]$WaitSec = 120, [string]$Name = 'AamFreshInstallDriver')
$act = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument "-NoProfile -ExecutionPolicy Bypass -File `"$Script`""
$pr  = New-ScheduledTaskPrincipal -UserId "$env:COMPUTERNAME\Administrator" -LogonType Interactive -RunLevel Highest
$set = New-ScheduledTaskSettingsSet -ExecutionTimeLimit (New-TimeSpan -Hours 2) -AllowStartIfOnBatteries
Unregister-ScheduledTask -TaskName $Name -Confirm:$false -ErrorAction SilentlyContinue
Register-ScheduledTask -TaskName $Name -Action $act -Principal $pr -Settings $set | Out-Null
Start-ScheduledTask -TaskName $Name
$sw = [Diagnostics.Stopwatch]::StartNew()
while ($sw.Elapsed.TotalSeconds -lt $WaitSec) {
  Start-Sleep 3
  if ((Get-ScheduledTask -TaskName $Name).State -ne 'Running') { break }
}
"task state: " + (Get-ScheduledTask -TaskName $Name).State + "; last result: " + (Get-ScheduledTaskInfo -TaskName $Name).LastTaskResult
