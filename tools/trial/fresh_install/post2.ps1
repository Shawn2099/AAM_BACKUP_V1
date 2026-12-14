$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim(); $aam='C:\Program Files\AAM Backup\aam.exe'
& $aam version *> "$ev\run2\post\version_final.txt"; Get-Content "$ev\run2\post\version_final.txt"
& $aam doctor *> "$ev\run2\post\doctor_final.txt"; Get-Content "$ev\run2\post\doctor_final.txt" | ? { $_ -notmatch '^PASS' } | % { $_.Substring(0,[Math]::Min(260,$_.Length)) }
(Get-Content "$ev\run2\post\doctor_final.txt" | ? { $_ -match '^FAIL' }).Count
(Get-CimInstance Win32_Service -Filter "Name='AamBackup'") | select StartName,StartMode,DelayedAutostart,State | Out-String
schtasks /Query /TN '\AAM\Watchdog' /FO LIST | Select-String 'TaskName|Status|Run As'
Select-String -Path C:\ProgramData\AAM\config.toml -Pattern 'schedule|bucket|prefix|^path|username|window'
Get-ChildItem 'C:\Program Files\AAM Backup' | % Name
