# Non-persistent (auto-release) snapshot with built-in diskshadow.exe; normal exit and killed process.
. C:\aam_lab\scripts\b_lib.ps1
Set-Location C:\aam_lab\out
$inside='C:\aam_lab\out\volatile_inside.txt'; $flag='C:\aam_lab\out\volatile_wait.flag'
# arrays so the files get CRLF line ends (diskshadow drops the last character of LF-only lines)
Set-Content C:\aam_lab\out\volatile_exec.cmd -Encoding ascii -Value @('@echo off',"vssadmin list shadows > $inside","if exist $flag ping -n 120 127.0.0.1 >nul")
Set-Content C:\aam_lab\out\volatile.dsh -Encoding ascii -Value @('set context volatile','add volume E: alias aam_lab_snap','create','exec C:\aam_lab\out\volatile_exec.cmd')
Remove-Item $flag,$inside -ea 0
"=== normal exit"
$t=Get-Date; diskshadow /s C:\aam_lab\out\volatile.dsh; "exit=$LASTEXITCODE secs=$(((Get-Date)-$t).TotalSeconds)"
"--- inside exec:"; Get-Content $inside
"--- after exit:"; Show-Vss
"=== diskshadow killed while the snapshot exists"
Set-Content $flag 1
$p=Start-Process diskshadow.exe -ArgumentList '/s C:\aam_lab\out\volatile.dsh' -PassThru -WindowStyle Hidden -RedirectStandardOutput C:\aam_lab\out\volatile_kill.txt
Start-Sleep 25
"held:"; Show-Vss
taskkill /pid $p.Id /f
Start-Sleep 5
"--- after kill:"; Show-Vss
Get-CimInstance Win32_Process -Filter "Name='PING.EXE'" | ?{$_.CommandLine -match '-n 120'} | %{ Stop-Process -Id $_.ProcessId -Force }
Remove-Item $flag -ea 0
