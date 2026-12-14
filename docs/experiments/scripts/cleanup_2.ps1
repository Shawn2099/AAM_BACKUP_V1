foreach($r in 'E:\aam_lab','F:\aam_lab','C:\aam_lab'){
  if(Test-Path $r){
    $links = cmd /c "dir /s /b /a:l $r 2>nul"
    "links under ${r}: $(@($links).Count) $links"
    foreach($l in $links){ if($l){ cmd /c "rmdir `"$l`"" } }
    cmd /c "icacls $r /reset /t /c /q >nul 2>&1"
    cmd /c "rmdir /s /q \\?\$r"
  }
  "$r exists=$(Test-Path $r)"
}
"T: U: volumes: $(Test-Path T:\) $(Test-Path U:\)"
foreach($s in 'T$','U$'){ if(Get-SmbShare $s -ea 0){ "stale auto share $s left by the VHD volume"; net share $s /delete } }
Get-SmbShare | ft Name,Path -auto | Out-String
"shadows: $(@(Get-WmiObject Win32_ShadowCopy).Count)"
vssadmin list shadowstorage | Select-Object -Skip 3
"tasks aam_lab*: $(@(Get-ScheduledTask | ?{$_.TaskName -like 'aam_lab*'}).Count)"
Get-Service AamBackup,VSS | ft Name,Status,StartType -auto | Out-String
gci E:\,F:\,C:\ -Force | ?{$_.Name -like 'aam_lab*'} | select -expand FullName
gci C:\Users\Administrator -Filter aam_lab* -Force | select -expand FullName
Get-Volume | ?{$_.DriveLetter} | ft DriveLetter,SizeRemaining -auto | Out-String
Get-Date
