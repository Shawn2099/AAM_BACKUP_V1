# 02_static_ip.ps1 - turn the current DHCP lease into a static address (same IP, mask, gateway and DNS servers), and
# stop the non-LAN adapters (Tailscale) from registering their addresses in the future DNS zone.
# Default is a DRY RUN. With -Execute it changes the network settings of the box.
# Safety: it saves the old settings first (ip_backup.json, used by 08_rollback.ps1 -RestoreIp), tests the gateway and
# name resolution afterwards, and goes back to DHCP by itself when a test fails.
param([switch]$Execute, [switch]$OtherTestsFinished, [string]$Latest = '17:30')
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun '02_static_ip'
Assert-Elevated
$s = Assert-PrecheckFresh
$n = $s.nic
$alias = $n.alias
$dns = @($n.dns)
Write-DcLog "plan: adapter '$alias' static $($n.ip) mask $($n.mask) (/$($n.prefix)) gateway $($n.gateway) dns $($dns -join ',') (DHCP now: $($n.dhcp))"
foreach ($o in @($s.other_up_adapters)) { Write-DcLog "plan: '$o' DNS registration off (Set-DnsClient -RegisterThisConnectionsAddress `$false)" }
if (-not $n.dhcp) { Write-DcLog 'The adapter is already static. Nothing to do for the address.' }
if (-not $Execute) { Write-DcLog 'DRY RUN: nothing was changed. Add -Execute to apply.'; exit 0 }
Assert-NotLate $Latest
Assert-Quiet
if (-not $OtherTestsFinished) { throw 'Add -OtherTestsFinished once the agent running the other tests has confirmed it is done.' }

$backup = Join-Path $script:StateDir 'ip_backup.json'
if (-not (Test-Path $backup)) {
    @{ alias = $alias; dhcp = $n.dhcp; ip = $n.ip; mask = $n.mask; prefix = $n.prefix; gateway = $n.gateway; dns = $dns; saved = (Get-Date).ToString('s') } |
        ConvertTo-Json | Set-Content -LiteralPath $backup -Encoding UTF8
    Write-DcLog "old network settings saved: $backup"
}
if ($n.dhcp) {
    # netsh keeps the same address, so the ssh session survives (it may stall for a second).
    netsh interface ip set address name="$alias" source=static address=$($n.ip) mask=$($n.mask) gateway=$($n.gateway) gwmetric=1 | Out-Null
    netsh interface ip set dnsservers name="$alias" source=static address=$($dns[0]) register=primary validate=no | Out-Null
    for ($i = 1; $i -lt $dns.Count; $i++) { netsh interface ip add dnsservers name="$alias" address=$($dns[$i]) index=$($i + 1) validate=no | Out-Null }
    Write-DcLog 'static address applied'
}
foreach ($o in @($s.other_up_adapters)) { Set-DnsClient -InterfaceAlias $o -RegisterThisConnectionsAddress $false; Write-DcLog "DNS registration off for '$o'" }

# --- verify, and go back to DHCP if it is not good
Start-Sleep -Seconds 5
$ok = $true
$cfg = Get-DcNic
if ($cfg.DHCPEnabled) { $ok = $false; Write-DcLog 'FAIL: DHCP still enabled' }
if ([string]$cfg.IPAddress[0] -ne $n.ip) { $ok = $false; Write-DcLog "FAIL: address is $($cfg.IPAddress[0])" }
if (-not (Test-Connection -ComputerName $n.gateway -Count 2 -Quiet)) { $ok = $false; Write-DcLog 'FAIL: gateway does not answer' }
try { Resolve-DnsName smtp.gmail.com -ErrorAction Stop | Out-Null } catch { $ok = $false; Write-DcLog 'FAIL: cannot resolve smtp.gmail.com' }
if (-not (Test-NetConnection DESKTOP-N7II2M6 -Port 445 -WarningAction SilentlyContinue).TcpTestSucceeded) { $ok = $false; Write-DcLog 'FAIL: NAS host port 445' }
if (-not $ok) {
    Write-DcLog 'going back to DHCP'
    netsh interface ip set address name="$alias" source=dhcp | Out-Null
    netsh interface ip set dnsservers name="$alias" source=dhcp | Out-Null
    exit 1
}
Write-DcLog ('STATIC IP OK. The router may still hand this address to another device: ask the owner to reserve it (MAC ' + $n.mac + ') or exclude it from the DHCP pool.')
ipconfig /all | Set-Content -LiteralPath (Join-Path $script:EvidDir 'after_static_ipconfig_all.txt') -Encoding UTF8
exit 0
