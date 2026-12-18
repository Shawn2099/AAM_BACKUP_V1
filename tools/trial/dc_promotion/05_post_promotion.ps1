# 05_post_promotion.ps1 - run on the box AFTER the restart, elevated (log in as INNOVIZTA\Administrator or Administrator).
# Waits for the directory services, sets the DNS forwarders (the old DNS servers), points the DNS client at the box
# itself, limits the DNS server to the LAN address, sets an external time source for the PDC emulator, and records
# the health of the new domain (dcdiag, nltest, SRV records, name resolution for the dev PC).
# Default is a DRY RUN. With -Execute it changes DNS and time settings of the box.
# -AddNasHostRecord adds an A record for the dev PC (only when its name does not resolve; a DHCP address can move).
param([switch]$Execute, [switch]$AddNasHostRecord)
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun '05_post_promotion'
Assert-Elevated
$s = Get-DcState
$ip = $s.nic.ip; $fwd = @($s.nic.dns); $alias = $s.nic.alias
Write-DcLog "plan: forwarders $($fwd -join ','); DNS client of '$alias' -> $ip; DNS server listens on $ip only; time source time.windows.com for the PDC emulator"
if (-not $Execute) { Write-DcLog 'DRY RUN: nothing was changed. Add -Execute to apply.'; exit 0 }

$R = New-Object System.Collections.ArrayList
$cs = Get-CimInstance Win32_ComputerSystem
Add-Result $R 'domain_role' $(if ($cs.DomainRole -eq 5) { 'PASS' } else { 'FAIL' }) "DomainRole=$($cs.DomainRole) (5 = primary domain controller) domain=$($cs.Domain)"
# wait for the services (the first boot of a new DC can take 10+ minutes)
$deadline = (Get-Date).AddMinutes(25)
foreach ($n in @('NTDS', 'DNS', 'Netlogon', 'ADWS', 'KDC')) {
    while ((Get-Service $n -ErrorAction SilentlyContinue).Status -ne 'Running' -and (Get-Date) -lt $deadline) { Start-Sleep -Seconds 10 }
    Add-Result $R "service_$n" $(if ((Get-Service $n -ErrorAction SilentlyContinue).Status -eq 'Running') { 'PASS' } else { 'FAIL' }) "$((Get-Service $n -ErrorAction SilentlyContinue).Status)"
}
Import-Module DnsServer, ActiveDirectory
# DNS server: forwarders, listen address
Set-DnsServerForwarder -IPAddress $fwd -UseRootHint $true
Add-Result $R 'forwarders' 'PASS' ((Get-DnsServerForwarder).IPAddress -join ',')
try { $dl = (dnscmd /ResetListenAddresses $ip | Out-String); if ($LASTEXITCODE -ne 0) { throw $dl }; Restart-Service DNS -Force; Start-Sleep -Seconds 10; Add-Result $R "dns_listen" "PASS" "listens on $ip (dnscmd; Set-DnsServerSetting has no -ListenAddresses on Server 2016)" } catch { Add-Result $R 'dns_listen' 'WARN' $_.Exception.Message }
# DNS client of this box: itself
Set-DnsClientServerAddress -InterfaceAlias $alias -ServerAddresses $ip
Add-Result $R 'dns_client' 'PASS' ((Get-DnsClientServerAddress -InterfaceAlias $alias -AddressFamily IPv4).ServerAddresses -join ',')
Clear-DnsClientCache
ipconfig /registerdns | Out-Null
Set-DnsClient -InterfaceAlias $alias -RegisterThisConnectionsAddress $true   # 02 of the first run set register=none, which stops Netlogon registering its SRV records
try { nltest /dsregdns | Out-Null; Restart-Service Netlogon -Force; Start-Sleep -Seconds 45 } catch { }
# time: the first DC is the PDC emulator and must have a real source, or its clock free-runs (the product never changes the clock, P188)
w32tm /config /manualpeerlist:"time.windows.com,0x8" /syncfromflags:manual /reliable:yes /update | Out-Null
Restart-Service w32time
Start-Sleep -Seconds 5
w32tm /resync /rediscover 2>&1 | Out-Null
$w = (w32tm /query /status 2>&1 | Out-String)
Add-Result $R 'time_source' 'INFO' (([regex]::Match($w, 'Source:\s*(.+)')).Groups[1].Value.Trim())
# health
$dom = Get-ADDomain; $for = Get-ADForest
Add-Result $R 'ad_domain' 'PASS' "$($dom.DNSRoot) netbios $($dom.NetBIOSName) PDC $($dom.PDCEmulator)"
$fqdn = (Get-CimInstance Win32_ComputerSystem).DNSHostName + '.' + $cs.Domain
Add-Result $R 'fqdn' 'INFO' $fqdn
$s2 = @{}; $s.PSObject.Properties | ForEach-Object { $s2[$_.Name] = $_.Value }; $s2.fqdn = $fqdn; Save-DcState $s2
foreach ($q in @($fqdn, "_ldap._tcp.dc._msdcs.$($script:DomainName)")) {
    try { $t = if ($q -like '_ldap*') { 'SRV' } else { 'A' }; $a = Resolve-DnsName $q -Type $t -Server $ip -ErrorAction Stop; Add-Result $R "dns_$q" 'PASS' (($a | ForEach-Object { if ($_.IPAddress) { $_.IPAddress } else { $_.NameTarget } }) -join ',') }
    catch { Add-Result $R "dns_$q" 'FAIL' $_.Exception.Message }
}
$dc = (& dcdiag /q 2>&1 | Out-String)
Set-Content -LiteralPath (Join-Path $script:EvidDir 'dcdiag_q.txt') -Value $dc -Encoding UTF8
Add-Result $R 'dcdiag_q' $(if ($dc.Trim().Length -eq 0) { 'PASS' } else { 'WARN' }) $(if ($dc.Trim().Length -eq 0) { 'no errors (dcdiag /q prints only failures)' } else { 'output in dcdiag_q.txt; right after the first boot some tests fail until replication/DNS settle: run again in 10 minutes' })
# name resolution the product needs
foreach ($n in @('smtp.gmail.com', 'storage.googleapis.com', 'DESKTOP-N7II2M6')) {
    try { $a = @(Resolve-DnsName $n -ErrorAction Stop | Where-Object { $_.IPAddress -and $_.IPAddress -notmatch ':' } | ForEach-Object { $_.IPAddress }); Add-Result $R "resolve_$n" 'PASS' ($a -join ',') }
    catch {
        if ($n -eq 'DESKTOP-N7II2M6' -and $AddNasHostRecord) {
            $old = [string]$s.'resolve_DESKTOP-N7II2M6'
            if ($old -notmatch '^\d+\.\d+\.\d+\.\d+$') { $old = ($old -split ',')[0] }
            Add-DnsServerResourceRecordA -ZoneName $script:DomainName -Name 'DESKTOP-N7II2M6' -IPv4Address $old
            Add-Result $R "resolve_$n" 'WARN' "did not resolve; added A record DESKTOP-N7II2M6.$($script:DomainName) -> $old (it can go stale if the dev PC address changes)"
        } else { Add-Result $R "resolve_$n" 'FAIL' ($_.Exception.Message + ' (re-run with -AddNasHostRecord if the NAS host name is the only failure)') }
    }
}
$nas = Test-NetConnection DESKTOP-N7II2M6 -Port 445 -WarningAction SilentlyContinue
Add-Result $R 'nas_port_445' $(if ($nas.TcpTestSucceeded) { 'PASS' } else { 'FAIL' }) "reachable=$($nas.TcpTestSucceeded)"
$R | Export-Csv -LiteralPath (Join-Path $script:EvidDir ('post_promotion_' + (Get-Date -Format 'HHmmss') + '.csv')) -NoTypeInformation -Encoding UTF8
$f = @($R | Where-Object { $_.State -eq 'FAIL' })
if ($f.Count -gt 0) { Write-DcLog ('POST-PROMOTION: ' + $f.Count + ' FAIL: ' + (($f | ForEach-Object { $_.Id }) -join ', ')); exit 1 }
Write-DcLog 'POST-PROMOTION OK'
exit 0
