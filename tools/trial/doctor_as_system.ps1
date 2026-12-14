# Runs `aam doctor` as SYSTEM (the service's account) through a one-shot scheduled task and keeps the output in
# C:\aam_trial_evidence\doctor_system_<time>.txt. Run ON THE BOX, elevated. Nothing is deleted; the task
# AAMTrialDoctor stays registered (no trigger) so the check can be repeated with: Start-ScheduledTask AAMTrialDoctor
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force C:\aam_trial_evidence | Out-Null
$out = "C:\aam_trial_evidence\doctor_system_$(Get-Date -Format yyyyMMdd_HHmmss).txt"
$cmd = "& 'C:\Program Files\AAM Backup\aam.exe' doctor *> '$out'"
$a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument "-NoProfile -ExecutionPolicy Bypass -Command `"$cmd`""
$p = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
Register-ScheduledTask -TaskName 'AAMTrialDoctor' -TaskPath '\' -Action $a -Principal $p -Force | Out-Null
Start-ScheduledTask -TaskName AAMTrialDoctor
for ($i = 0; $i -lt 30; $i++) { Start-Sleep 2; if ((Get-ScheduledTask AAMTrialDoctor).State -eq 'Ready' -and (Test-Path $out) -and (Get-Item $out).Length -gt 200) { break } }
"output: $out"
Get-Content $out
