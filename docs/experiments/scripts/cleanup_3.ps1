$empty="$env:USERPROFILE\aam_lab_empty"
New-Item -ItemType Directory -Force $empty | Out-Null
foreach($r in 'E:\aam_lab','F:\aam_lab'){
  if(Test-Path $r){ robocopy $empty $r /MIR /XJ /R:1 /W:1 /NFL /NDL /NJH /NJS /NP | Out-Null; "robocopy exit=$LASTEXITCODE"; cmd /c "rmdir /s /q $r" }
  "$r exists=$(Test-Path $r)"
}
Remove-Item $empty -Force -ea 0
gci E:\,F:\ -Force | select -expand FullName
gci C:\,C:\Users\Administrator -Force -Filter aam_lab* | select -expand FullName
Get-Volume | ?{$_.DriveLetter} | ft DriveLetter,SizeRemaining -auto | Out-String
Get-Service AamBackup | ft Name,Status -auto | Out-String
