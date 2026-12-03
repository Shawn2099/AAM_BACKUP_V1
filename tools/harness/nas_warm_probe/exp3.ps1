# NAS stand-in warm-up probe 3 (2026-12-04): how long does a warmed stand-in address stay warm?
# Needs exp.ps1's user zz_w_u and share zz_w_share. Runs as SYSTEM (launch2.ps1 pattern, task zz_warm_exp).
# - .77/.78/.79: warmed (retry the address until a login works), then removed; re-added after 3, 8 and 15
#   minutes and tried once.
# - .81: warmed and kept present; tried again after 15 minutes (does a present, warm address stay warm?).
# - .80: can a user-mode socket bind <address>:445 while the SMB server holds 0.0.0.0:445?
# Log: C:\zz_warm\exp3.log. Clean up with cleanup.ps1.
$ErrorActionPreference = 'Continue'; $ProgressPreference = 'SilentlyContinue'
$log = 'C:\zz_warm\exp3.log'; function L($m) { "$((Get-Date).ToString('HH:mm:ss.fff')) $m" | Add-Content $log }
$idx = (Get-NetIPInterface -AddressFamily IPv4 | ? InterfaceAlias -like 'Loopback*').ifIndex | Select -First 1
$pw = (-join ((48..57) + (65..90) + (97..122) | Get-Random -Count 24 | % { [char]$_ })) + 'a1B'
Set-LocalUser -Name zz_w_u -Password (ConvertTo-SecureString $pw -AsPlainText -Force)
function Use($unc) { $o = cmd /c "net use $unc $pw /user:zz_w_u 2>&1"; $rc = $LASTEXITCODE; cmd /c "net use $unc /delete /y" 2>&1 | Out-Null; $e = ($o | Select-String 'System error \d+').Matches.Value; "rc=$rc $e" }
function AddIP($ip) { New-NetIPAddress -InterfaceIndex $idx -IPAddress $ip -PrefixLength 32 -PolicyStore ActiveStore -SkipAsSource $true | Out-Null }
function DelIP($ip) { Remove-NetIPAddress -IPAddress $ip -Confirm:$false }
L 'start'
# bind test
AddIP 192.0.2.80; Start-Sleep 2
try { $l = New-Object Net.Sockets.TcpListener ([Net.IPAddress]::Parse('192.0.2.80')), 445; $l.Start(); L 'bind .80:445 OK'; $l.Stop() } catch { L "bind .80:445 failed: $($_.Exception.InnerException.Message) $($_.Exception.Message)" }
DelIP 192.0.2.80
$ips = '192.0.2.77', '192.0.2.78', '192.0.2.79', '192.0.2.81'
foreach ($ip in $ips) { AddIP $ip }
$t0 = Get-Date; $warm = @{}
while ($warm.Count -lt $ips.Count -and ((Get-Date) - $t0).TotalSeconds -lt 400) {
    foreach ($ip in $ips) { if (-not $warm[$ip]) { $r = Use "\\$ip\zz_w_share"; if ($r -like 'rc=0*') { $warm[$ip] = 1; L "warm $ip after $([int]((Get-Date)-$t0).TotalSeconds)s" } } }
    Start-Sleep 5
}
L "warmed: $($warm.Keys -join ',')"
foreach ($ip in '192.0.2.77', '192.0.2.78', '192.0.2.79') { DelIP $ip }
$t1 = Get-Date; L 'removed .77 .78 .79'
$plan = @(@{ip = '192.0.2.77'; m = 3 }, @{ip = '192.0.2.78'; m = 8 }, @{ip = '192.0.2.79'; m = 15 })
foreach ($p in $plan) {
    while (((Get-Date) - $t1).TotalMinutes -lt $p.m) { Start-Sleep 5 }
    AddIP $p.ip; L "re-added $($p.ip) after $($p.m) min: $(Use "\\$($p.ip)\zz_w_share")"
}
L ".81 kept present 15 min: $(Use '\\192.0.2.81\zz_w_share')"
L 'end'
