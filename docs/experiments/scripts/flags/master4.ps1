while(-not (Test-Path C:\aam_lab\out\e3b.done)){ Start-Sleep 20 }
cmd /c "powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File C:\aam_lab\scripts\e4b.ps1 > C:\aam_lab\out\e4b.txt 2>&1"
'done' | Set-Content C:\aam_lab\out\e4b.done
