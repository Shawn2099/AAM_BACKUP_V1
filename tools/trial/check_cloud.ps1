# Read-only check of the trial bucket prefix from the box (run ON THE BOX, elevated): counts, sizes, rclone check
# against the live source, and whether the bucket keeps old versions (rclone --gcs-versions lists noncurrent
# objects: the install probe object was written and deleted, so a noncurrent copy of it proves versioning is on).
# The key is read from the moved-aside old install's DPAPI file in memory and handed to rclone through the process
# environment only. Nothing is written to the bucket or the disk.
$ErrorActionPreference = 'Stop'
$rc = 'C:\Program Files\AAM Backup\rclone.exe'
Add-Type -AssemblyName System.Security
$b = [IO.File]::ReadAllBytes('C:\ProgramData\AAM_pre_v1_20261204\secrets.dpapi')
$pl = [Security.Cryptography.ProtectedData]::Unprotect($b, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
$s = [Text.Encoding]::UTF8.GetString($pl).TrimStart([char]0xFEFF) | ConvertFrom-Json
[Array]::Clear($pl, 0, $pl.Length)
$env:RCLONE_CONFIG_CHK_TYPE = 'google cloud storage'
$env:RCLONE_CONFIG_CHK_SERVICE_ACCOUNT_CREDENTIALS = [string]$s.gcs_key_json
$s = $null
$ErrorActionPreference = 'Continue'   # rclone writes NOTICE lines to stderr
$bk = 'aam-backup-demo-innovizta'
"== prefix top level"; & $rc lsf "CHK:$bk/v2trial" --max-depth 1
"== size of v2trial/FY26-27"; & $rc size "CHK:$bk/v2trial/FY26-27"
"== size of the whole v2trial prefix"; & $rc size "CHK:$bk/v2trial"
"== check source vs cloud (one way, as the program excludes Office temp files)"
cmd /c "`"$rc`" check E:\v2trial_source\FY26-27 CHK:$bk/v2trial/FY26-27 --one-way --exclude ~`$* 2>&1" | Select-Object -Last 6
# Versioning cannot be shown with rclone 1.76 (no gcs versions flag): see check_versioning.ps1.
