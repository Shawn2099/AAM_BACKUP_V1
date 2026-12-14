# Runs `aam doctor` as SYSTEM (the service's account) through a one-shot scheduled task, for the client's server.
# Run ON THE SERVER, in an elevated PowerShell:  .\doctor_as_system.ps1
# Output: %ProgramData%\AAM\doctor_system_<time>.txt (kept; it holds no secrets). The task is removed at the end.
# Based on tools\trial\doctor_as_system.ps1 (trial box); this copy writes under %ProgramData%\AAM and cleans up.
$ErrorActionPreference = 'Stop'
$dir = Join-Path $env:ProgramData 'AAM'
New-Item -ItemType Directory -Force $dir | Out-Null
$out = Join-Path $dir ("doctor_system_{0}.txt" -f (Get-Date -Format yyyyMMdd_HHmmss))
$name = 'AAMDoctorOnce'
$cmd = "& 'C:\Program Files\AAM Backup\aam.exe' doctor *> '$out'"
try {
    $a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument "-NoProfile -ExecutionPolicy Bypass -Command `"$cmd`""
    $p = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
    Register-ScheduledTask -TaskName $name -TaskPath '\' -Action $a -Principal $p -Force | Out-Null
    Start-ScheduledTask -TaskName $name
    # Wait up to 2 minutes for the task to finish and the file to have content.
    for ($i = 0; $i -lt 60; $i++) {
        Start-Sleep 2
        if ((Get-ScheduledTask -TaskName $name).State -eq 'Ready' -and (Test-Path $out) -and (Get-Item $out).Length -gt 200) { break }
    }
    "output: $out"
    if (Test-Path $out) { Get-Content $out } else { Write-Warning 'No output file: the task did not finish in 2 minutes.' }
} finally {
    Unregister-ScheduledTask -TaskName $name -TaskPath '\' -Confirm:$false -ErrorAction SilentlyContinue
}
