# Steps 3 and 4: silent uninstall with the product's own uninstaller, checks, then move ProgramData aside.
$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim()
$p = Start-Process 'C:\Program Files\AAM Backup\unins000.exe' -ArgumentList '/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',"/LOG=$ev\old_install\uninstall.log" -PassThru -Wait
"uninstaller exit: $($p.ExitCode)"
Start-Sleep 5
"service: " + (Get-Service AamBackup -ErrorAction SilentlyContinue | % Status)
"sc query: " + ((sc.exe query AamBackup) -join ' ')
schtasks.exe /Query /FO LIST 2>$null | Select-String -Pattern 'AAM' | % { "task line: $_" }
"listen 8443: " + @(Get-NetTCPConnection -LocalPort 8443 -State Listen -ErrorAction SilentlyContinue).Count
"program folder exists: " + (Test-Path 'C:\Program Files\AAM Backup')
if (Test-Path 'C:\Program Files\AAM Backup') { Get-ChildItem 'C:\Program Files\AAM Backup' -Force | % Name }
"programdata exists: " + (Test-Path 'C:\ProgramData\AAM')
"processes: " + ((Get-Process aam,rclone -ErrorAction SilentlyContinue | % Name) -join ',')
