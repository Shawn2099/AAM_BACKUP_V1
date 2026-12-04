# Post-install verification on the trial box (run ON THE BOX, elevated). Prints no secrets.
$ErrorActionPreference = 'Continue'
"== sc qc"; sc.exe qc AamBackup
"== sc qfailure"; sc.exe qfailure AamBackup
"== sc query"; sc.exe query AamBackup
"== service owner"; (Get-CimInstance Win32_Service -Filter "Name='AamBackup'") | Select Name,State,StartMode,StartName,PathName,DelayedAutoStart | Format-List | Out-String
"== tasks"; Get-ScheduledTask | ? { $_.TaskPath -like '*AAM*' } | % { $i = $_ | Get-ScheduledTaskInfo; "{0}{1} state={2} user={3} next={4} last={5} result={6}" -f $_.TaskPath,$_.TaskName,$_.State,$_.Principal.UserId,$i.NextRunTime,$i.LastRunTime,$i.LastTaskResult }
"== firewall"; Get-NetFirewallRule | ? { $_.DisplayName -like '*AAM*' } | % { $pf = $_ | Get-NetFirewallPortFilter; "{0} enabled={1} dir={2} action={3} proto={4} port={5}" -f $_.DisplayName,$_.Enabled,$_.Direction,$_.Action,$pf.Protocol,$pf.LocalPort }
"== listening 8443"; Get-NetTCPConnection -LocalPort 8443 -State Listen -ErrorAction SilentlyContinue | Select LocalAddress,LocalPort,OwningProcess | Format-Table -Auto | Out-String
"== install dir"; Get-ChildItem 'C:\Program Files\AAM Backup' -Force | Select Name,Length | Format-Table -Auto | Out-String
"== ProgramData\AAM"; Get-ChildItem C:\ProgramData\AAM -Recurse -Force -ErrorAction SilentlyContinue | Select FullName,Length | Format-Table -Auto -Wrap | Out-String -Width 200
"== ProgramData\AAM ACL"; icacls C:\ProgramData\AAM
"== config.toml"; Get-Content C:\ProgramData\AAM\config.toml
"== config.toml secret scan (hits listed by key only)"
$c = Get-Content C:\ProgramData\AAM\config.toml -Raw
foreach ($k in 'private_key','BEGIN ','password','aamdemo','app_password') { "{0}: {1}" -f $k, ($c -match [regex]::Escape($k)) }
