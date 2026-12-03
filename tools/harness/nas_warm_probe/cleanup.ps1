# Removes everything exp.ps1 / exp2.ps1 made on the trial box. Run elevated on the box (or through
# tools/harness/box_ps.sh). Touches only zz_* names and 192.0.2.70..79.
$ProgressPreference = 'SilentlyContinue'
Unregister-ScheduledTask -TaskName zz_warm_exp -Confirm:$false -ErrorAction SilentlyContinue
cmd /c "net use * /delete /y" 2>&1 | Out-Null
Remove-SmbShare -Name zz_w_share -Force -ErrorAction SilentlyContinue
70..79 | % { Get-NetIPAddress -IPAddress "192.0.2.$_" -ErrorAction SilentlyContinue | Remove-NetIPAddress -Confirm:$false }
Remove-NetFirewallRule -Name zz_w_in, zz_w_out -ErrorAction SilentlyContinue
Remove-LocalUser -Name zz_w_u -ErrorAction SilentlyContinue
Remove-Item F:\zz_warm, C:\zz_warm -Recurse -Force -ErrorAction SilentlyContinue
"left: users $(@(Get-LocalUser zz_* -ErrorAction SilentlyContinue).Count), shares $(@(Get-SmbShare zz_* -ErrorAction SilentlyContinue).Count), ips $(@(Get-NetIPAddress -IPAddress 192.0.2.* -ErrorAction SilentlyContinue).Count), tasks $(@(Get-ScheduledTask zz_* -ErrorAction SilentlyContinue).Count), folders $((Test-Path F:\zz_warm) -or (Test-Path C:\zz_warm))"
