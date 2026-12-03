# NAS stand-in warm-up probe 2 (2026-12-04), follow-up to exp.ps1; needs exp.ps1's user and share to exist.
# -Mode a: re-tests cold addresses after time, tests a local connect made AFTER a fresh address exists (.75), and a
# control (.76); removes .72. -Mode b (run 20+ minutes later): re-adds .72 and checks the first login.
# Log: C:\zz_warm\exp2.log. Run as SYSTEM via launch2.ps1 (replace MODE).
param([string]$Mode='a')
$ErrorActionPreference='Continue'; $ProgressPreference='SilentlyContinue'
$log='C:\zz_warm\exp2.log'; function L($m){ "$((Get-Date).ToString('HH:mm:ss.fff')) $m" | Add-Content $log }
$idx=(Get-NetIPInterface -AddressFamily IPv4 | ? InterfaceAlias -like 'Loopback*').ifIndex | Select -First 1
$pw = (-join ((48..57)+(65..90)+(97..122) | Get-Random -Count 24 | % {[char]$_})) + 'a1B'
Set-LocalUser -Name zz_w_u -Password (ConvertTo-SecureString $pw -AsPlainText -Force)
function Use($unc){ $o = cmd /c "net use $unc $pw /user:zz_w_u 2>&1"; $rc=$LASTEXITCODE; cmd /c "net use $unc /delete /y" 2>&1 | Out-Null; $e=($o | Select-String 'System error \d+').Matches.Value; "rc=$rc $e" }
function AddIP($ip){ New-NetIPAddress -InterfaceIndex $idx -IPAddress $ip -PrefixLength 32 -PolicyStore ActiveStore -SkipAsSource $true | Out-Null }
if ($Mode -eq 'a') {
  L "mode a"
  L "1 .73 $(Use '\\192.0.2.73\zz_w_share')"; L "1 .74 $(Use '\\192.0.2.74\zz_w_share')"
  Remove-NetIPAddress -IPAddress 192.0.2.72 -Confirm:$false; L "3 .72 removed"
  # 2: fresh .75, confirm 86 twice, then local connect, then IP form
  AddIP 192.0.2.75; $t0=Get-Date
  L "2 .75 +0 $(Use '\\192.0.2.75\zz_w_share')"; Start-Sleep 3; L "2 .75 +3 $(Use '\\192.0.2.75\zz_w_share')"
  L "2 local $(Use '\\127.0.0.1\zz_w_share')"; $t1=Get-Date
  for($i=0;$i -lt 60;$i++){ $r=Use '\\192.0.2.75\zz_w_share'; L "2 .75 after-local +$([int]((Get-Date)-$t1).TotalSeconds)s $r"; if($r -like 'rc=0*'){break}; Start-Sleep 5 }
  # 2b: control: fresh .76 without any local connect, how long
  AddIP 192.0.2.76; $t2=Get-Date
  for($i=0;$i -lt 60;$i++){ $r=Use '\\192.0.2.76\zz_w_share'; L "2b .76 nolocal +$([int]((Get-Date)-$t2).TotalSeconds)s $r"; if($r -like 'rc=0*'){break}; Start-Sleep 5 }
  L "end a"
} else {
  L "mode b"
  AddIP 192.0.2.72; L "3 .72 re-added: $(Use '\\192.0.2.72\zz_w_share')"
  L "end b"
}

