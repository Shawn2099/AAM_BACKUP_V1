# NAS stand-in warm-up probe 1 (2026-12-04). Runs as SYSTEM on the trial box (see launch.ps1).
# Makes a throwaway user zz_w_u, share zz_w_share on F:\zz_warm and TEST-NET-1 addresses 192.0.2.70..74 on the
# Loopback Pseudo-Interface, then: A) checks whether firewall rules close TCP 445 on such an address (they do not);
# B..F) times SMB logins by the address with and without a \\127.0.0.1 connect, and after remove/re-add.
# Log: C:\zz_warm\exp.log. Clean up afterwards with cleanup.ps1. Results: docs/experiments/2026-12-04_l00c_trialbox.md.
# runs as SYSTEM; experiment on fresh loopback IPs
$ErrorActionPreference='Continue'; $ProgressPreference='SilentlyContinue'
$log='C:\zz_warm\exp.log'; function L($m){ "$((Get-Date).ToString('HH:mm:ss.fff')) $m" | Add-Content $log }
$idx=(Get-NetIPInterface -AddressFamily IPv4 | ? InterfaceAlias -like 'Loopback*').ifIndex | Select -First 1
$pw = -join ((48..57)+(65..90)+(97..122) | Get-Random -Count 24 | % {[char]$_}) ; $pw = $pw + 'a1B'
$sp = ConvertTo-SecureString $pw -AsPlainText -Force
New-LocalUser -Name zz_w_u -Password $sp -PasswordNeverExpires | Out-Null
New-Item -ItemType Directory F:\zz_warm -Force | Out-Null
icacls F:\zz_warm /grant 'zz_w_u:(OI)(CI)M' | Out-Null
New-SmbShare -Name zz_w_share -Path F:\zz_warm -FullAccess zz_w_u | Out-Null
function Tcp($ip){ $c=New-Object Net.Sockets.TcpClient; $r=$c.BeginConnect($ip,445,$null,$null); $ok=$r.AsyncWaitHandle.WaitOne(2000) -and $c.Connected; $c.Close(); $ok }
function Use($unc){ $o = cmd /c "net use $unc $pw /user:zz_w_u 2>&1"; $rc=$LASTEXITCODE; cmd /c "net use $unc /delete /y" 2>&1 | Out-Null; $e=($o | Select-String 'System error \d+').Matches.Value; "rc=$rc $e" }
function AddIP($ip){ New-NetIPAddress -InterfaceIndex $idx -IPAddress $ip -PrefixLength 32 -PolicyStore ActiveStore -SkipAsSource $true | Out-Null }
L "start idx=$idx"
# A: firewall
AddIP 192.0.2.70; Start-Sleep 3; L "A tcp .70 no rule: $(Tcp '192.0.2.70')"
New-NetFirewallRule -Name zz_w_in -DisplayName zz_w_in -Direction Inbound -Action Block -Protocol TCP -LocalAddress 192.0.2.70 -LocalPort 445 | Out-Null
Start-Sleep 2; L "A tcp .70 inbound block: $(Tcp '192.0.2.70')"
New-NetFirewallRule -Name zz_w_out -DisplayName zz_w_out -Direction Outbound -Action Block -Protocol TCP -RemoteAddress 192.0.2.70 -RemotePort 445 | Out-Null
Start-Sleep 2; L "A tcp .70 in+out block: $(Tcp '192.0.2.70')"
Remove-NetFirewallRule -Name zz_w_in,zz_w_out
# B: control, fresh .72, IP form for 40 s
AddIP 192.0.2.72; $t0=Get-Date
for($i=0;$i -lt 5;$i++){ L "B .72 +$([int]((Get-Date)-$t0).TotalSeconds)s $(Use '\\192.0.2.72\zz_w_share')"; Start-Sleep 8 }
# C: local connect, then .72 until ok
L "C local 127.0.0.1 $(Use '\\127.0.0.1\zz_w_share')"; $t1=Get-Date
for($i=0;$i -lt 30;$i++){ $r=Use '\\192.0.2.72\zz_w_share'; L "C .72 +$([int]((Get-Date)-$t1).TotalSeconds)s $r"; if($r -like 'rc=0*'){break}; Start-Sleep 5 }
# D: fresh .73 added after a local connect happened
AddIP 192.0.2.73; $t2=Get-Date
for($i=0;$i -lt 12;$i++){ $r=Use '\\192.0.2.73\zz_w_share'; L "D .73 +$([int]((Get-Date)-$t2).TotalSeconds)s $r"; if($r -like 'rc=0*'){break}; Start-Sleep 5 }
# E: local connect BEFORE adding fresh .74, then add and try immediately
L "E local $(Use '\\127.0.0.1\zz_w_share')"; AddIP 192.0.2.74; $t3=Get-Date
for($i=0;$i -lt 12;$i++){ $r=Use '\\192.0.2.74\zz_w_share'; L "E .74 +$([int]((Get-Date)-$t3).TotalSeconds)s $r"; if($r -like 'rc=0*'){break}; Start-Sleep 5 }
# F: remove .72 and re-add: warm persists?
Remove-NetIPAddress -IPAddress 192.0.2.72 -Confirm:$false; Start-Sleep 5; AddIP 192.0.2.72; $t4=Get-Date
for($i=0;$i -lt 6;$i++){ $r=Use '\\192.0.2.72\zz_w_share'; L "F .72 re-added +$([int]((Get-Date)-$t4).TotalSeconds)s $r"; if($r -like 'rc=0*'){break}; Start-Sleep 5 }
L "end"

