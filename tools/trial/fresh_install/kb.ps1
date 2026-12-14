Get-CimInstance Win32_Process -Filter "Name='brave.exe'" | ? { $_.CommandLine -like '*brave_prof_*' } | % { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue; "killed $($_.ProcessId)" } | select -First 3
Start-Sleep 2
@(Get-NetTCPConnection -LocalPort 9333 -ErrorAction SilentlyContinue).Count
