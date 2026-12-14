# Step 1: pre-check. Refuses to go on when a backup run is active.
$ErrorActionPreference = 'Continue'
$aam = 'C:\Program Files\AAM Backup\aam.exe'
$stamp = Get-Date -Format 'yyyyMMdd_HHmm'
$ev = "C:\aam_trial_evidence\fresh_install_$stamp"
New-Item -ItemType Directory -Force "$ev\pre" | Out-Null
Set-Content C:\v2trial_stage\fresh_evidence_path.txt $ev
& $aam status  *> "$ev\pre\aam_status.txt"
& $aam version *> "$ev\pre\aam_version.txt"
& $aam doctor  *> "$ev\pre\aam_doctor.txt"
Get-Process rclone -ErrorAction SilentlyContinue | Select Id,StartTime,Path | Out-String | Set-Content "$ev\pre\rclone_procs.txt"
$ev
Get-Content "$ev\pre\aam_status.txt"
"--- rclone:"; Get-Content "$ev\pre\rclone_procs.txt"
"--- version:"; Get-Content "$ev\pre\aam_version.txt"
"--- doctor:"; Get-Content "$ev\pre\aam_doctor.txt"
