"--- tasks before"; Get-ScheduledTask | ?{$_.TaskName -like 'aam_lab*'} | %{ "$($_.TaskName) $($_.State)"; Stop-ScheduledTask $_.TaskName; Unregister-ScheduledTask $_.TaskName -Confirm:$false }
Get-CimInstance Win32_Process | ?{ $_.ProcessId -ne $PID -and ( $_.ExecutablePath -like 'C:\aam_lab\*' -or $_.CommandLine -match 'aam_lab\scripts\(?!clean)' -or ($_.Name -eq 'PING.EXE' -and $_.CommandLine -match '-n (120|600) 127') ) } | %{ "stopping $($_.Name) $($_.ProcessId)"; Stop-Process -Id $_.ProcessId -Force -ea 0 }
Start-Sleep 3
"--- shadows"; @(Get-WmiObject Win32_ShadowCopy).Count; vssadmin list shadows | Select-Object -Skip 3; vssadmin list shadowstorage | Select-Object -Skip 3
"--- vhd"; Test-Path T:\,U:\; gci C:\aam_lab\vhd -ea 0 | select -expand Name
if(Get-SmbShare aam_lab$ -ea 0){ Remove-SmbShare aam_lab$ -Force }
"--- reparse points in lab folders (removed with rmdir)"
foreach($r in 'C:\aam_lab','E:\aam_lab','F:\aam_lab'){ if(Test-Path $r){ Get-ChildItem $r -Force | ?{$_.Attributes -band [IO.FileAttributes]::ReparsePoint} | %{ $_.FullName; cmd /c "rmdir `"$($_.FullName)`"" } } }
foreach($r in 'E:\aam_lab','F:\aam_lab','C:\aam_lab'){ if(Test-Path $r){ cmd /c "icacls $r /reset /t /c /q >nul 2>&1"; cmd /c "rmdir /s /q \?\$r" } ; "$r exists=$(Test-Path $r)" }
"--- end state"
"tasks aam_lab*: $(@(Get-ScheduledTask | ?{$_.TaskName -like 'aam_lab*'}).Count)"
Get-SmbShare | ft Name,Path -auto | Out-String
Get-CimInstance Win32_Service -Filter "Name='AamBackup' or Name='VSS'" | ft Name,State,StartMode,ProcessId -auto | Out-String
Get-CimInstance Win32_Process | ?{$_.Name -match 'rclone|diskshadow|aam'} | ft Name,ProcessId,CreationDate -auto | Out-String
gci E:\,F:\ -Force | select -expand FullName
Get-Volume | ?{$_.DriveLetter} | ft DriveLetter,SizeRemaining -auto | Out-String
Get-Date
