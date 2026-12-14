# second queue: E1 variants b c d fa fd e2a e2d (first queue ran variant a only because of an argument-binding slip)
while(-not (Test-Path C:\aam_lab\out\master.done)){ Start-Sleep 20 }
Remove-Item C:\aam_lab\out\e1b.done -ea 0
cmd /c "powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File C:\aam_lab\scripts\e1_run.ps1 b,c,d,fa,fd,e2a,e2d > C:\aam_lab\out\e1b.txt 2>&1"
'done' | Set-Content C:\aam_lab\out\e1b.done
'all' | Set-Content C:\aam_lab\out\master2.done
