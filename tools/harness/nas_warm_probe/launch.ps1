# Uploaded-script launcher for the warm-up probe: the probe script is first copied to the box with scp
# (e.g. scp exp.ps1 innoviztawinserver2016:C:/zz_warm_exp.ps1), then this file is run through tools/harness/box_ps.sh.
# It registers and starts a one-shot SYSTEM task zz_warm_exp (removed by cleanup.ps1).
New-Item -ItemType Directory C:\zz_warm -Force | Out-Null
Move-Item C:\zz_warm_exp.ps1 C:\zz_warm\exp.ps1 -Force
Remove-Item C:\zz_warm\exp.log -ErrorAction SilentlyContinue
$a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument '-NoProfile -ExecutionPolicy Bypass -File C:\zz_warm\exp.ps1'
Register-ScheduledTask -TaskName zz_warm_exp -Action $a -User SYSTEM -RunLevel Highest -Force | Out-Null
Start-ScheduledTask -TaskName zz_warm_exp; "started"

