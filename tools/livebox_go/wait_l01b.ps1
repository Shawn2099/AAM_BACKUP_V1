# Waits for lane L02's launcher (pid 3036) to exit, then launches L01b once. Detached; no agent needed.
$log = 'C:\Users\Public\wait_l01b.log'
"$(Get-Date -Format s) waiting for L02 launcher pid 3036" | Add-Content $log
while (Get-Process -Id 3036 -ErrorAction SilentlyContinue) { Start-Sleep 120 }
"$(Get-Date -Format s) L02 launcher gone; last status:" | Add-Content $log
Get-Content 'C:\aam_sim\L02\launcher\L02_three_day_outage_status.txt' -Tail 2 | Add-Content $log
if (Test-Path 'C:\aam_sim\L01b\stop.request') { "$(Get-Date -Format s) L01b stop.request present; not launching" | Add-Content $log; exit }
if (Test-Path 'C:\aam_sim\L01b\launcher') { "$(Get-Date -Format s) L01b already started; not launching" | Add-Content $log; exit }
& powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\Users\Public\launch203.ps1 -Lanes L01b *>> $log
"$(Get-Date -Format s) launch203 L01b returned" | Add-Content $log
