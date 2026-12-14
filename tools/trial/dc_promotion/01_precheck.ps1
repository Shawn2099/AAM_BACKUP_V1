# 01_precheck.ps1 - READ-ONLY. Records the state of the trial box, plans the static address from the current DHCP
# lease, and REFUSES (exit 1) when a backup run is active, a test is running, or it is too late in the day.
# It writes C:\v2trial_stage\dc_promotion\state.json (the other steps read it) and an evidence file. It changes
# nothing on the box except those two files.
# Run on the box, elevated:  powershell -NoProfile -ExecutionPolicy Bypass -File 01_precheck.ps1
param([string]$Latest = '17:30')
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun '01_precheck'
Assert-Elevated
$R = New-Object System.Collections.ArrayList
$state = @{}

# --- time of day
$late = $false
try { Assert-NotLate $Latest; Add-Result $R 'time_of_day' 'PASS' ("now " + (Get-Date -Format 'HH:mm') + ", start limit $Latest") }
catch { $late = $true; Add-Result $R 'time_of_day' 'FAIL' $_.Exception.Message }

# --- box facts
$os = Get-CimInstance Win32_OperatingSystem
$cs = Get-CimInstance Win32_ComputerSystem
$state.os = "$($os.Caption) $($os.Version)"
$state.computer_name = $cs.Name
$state.dns_hostname = $cs.DNSHostName
$state.domain_role = [int]$cs.DomainRole
$state.workgroup = $cs.Workgroup
Add-Result $R 'os' $(if ($os.BuildNumber -eq '14393') { 'PASS' } else { 'WARN' }) "$($os.Caption) build $($os.BuildNumber)"
Add-Result $R 'not_a_dc_yet' $(if ($cs.DomainRole -eq 2) { 'PASS' } else { 'FAIL' }) "DomainRole=$($cs.DomainRole) PartOfDomain=$($cs.PartOfDomain) Workgroup=$($cs.Workgroup)"
$nbLen = $cs.Name.Length; $dnsLen = ([string]$cs.DNSHostName).Length
Add-Result $R 'computer_name' $(if ($dnsLen -gt 15) { 'WARN' } else { 'PASS' }) ("NetBIOS name '$($cs.Name)', DNS host name '$($cs.DNSHostName)' ($dnsLen chars). A DNS name over 15 characters may fail the forest prerequisite test (03). FQDN after promotion: $($cs.DNSHostName).$($script:DomainName)")

# --- network: plan the static address from the current lease
$nic = Get-DcNic
$ip = [string]$nic.IPAddress[0]; $mask = [string]$nic.IPSubnet[0]; $gw = [string]$nic.DefaultIPGateway[0]
$dns = @($nic.DNSServerSearchOrder)
$state.nic = @{ index = [int]$nic.InterfaceIndex; description = $nic.Description; mac = $nic.MACAddress; dhcp = [bool]$nic.DHCPEnabled
    dhcp_server = $nic.DHCPServer; lease_obtained = [string]$nic.DHCPLeaseObtained; lease_expires = [string]$nic.DHCPLeaseExpires
    ip = $ip; mask = $mask; prefix = (Convert-MaskToPrefix $mask); gateway = $gw; dns = $dns }
$na = Get-NetAdapter -InterfaceIndex $nic.InterfaceIndex
$state.nic.alias = $na.Name
Add-Result $R 'nic' 'PASS' ("$($na.Name) [$($nic.Description)] DHCP=$($nic.DHCPEnabled) ip=$ip/$($state.nic.prefix) gw=$gw dns=$($dns -join ',') lease until $($nic.DHCPLeaseExpires)")
Add-Result $R 'static_plan' 'INFO' "static address planned: $ip mask $mask gateway $gw; DNS forwarders (from the current DNS servers): $($dns -join ', ')"
if ($dns.Count -eq 0) { Add-Result $R 'forwarders' 'FAIL' 'no DNS servers on the adapter, so no forwarders can be planned' } else { Add-Result $R 'forwarders' 'PASS' ($dns -join ',') }
$others = @(Get-NetAdapter | Where-Object { $_.Name -ne $na.Name -and $_.Status -eq 'Up' } | ForEach-Object { $_.Name })
$state.other_up_adapters = $others
if ($others.Count -gt 0) { Add-Result $R 'other_adapters' 'WARN' ("also up: " + ($others -join ', ') + " (a DC registers every adapter address in DNS; 02 turns registration off for them)") }

# --- name resolution as it is now (the NAS host, mail, cloud)
foreach ($n in @('DESKTOP-N7II2M6', 'smtp.gmail.com', 'storage.googleapis.com')) {
    try { $a = @(Resolve-DnsName $n -ErrorAction Stop | Where-Object { $_.IPAddress -and $_.IPAddress -notmatch ':' } | ForEach-Object { $_.IPAddress }); $state["resolve_$n"] = ($a -join ','); Add-Result $R "resolve_$n" 'PASS' ($a -join ',') }
    catch { Add-Result $R "resolve_$n" $(if ($n -eq 'DESKTOP-N7II2M6') { 'FAIL' } else { 'FAIL' }) $_.Exception.Message }
}
$nasOk = Test-NetConnection -ComputerName 'DESKTOP-N7II2M6' -Port 445 -WarningAction SilentlyContinue
Add-Result $R 'nas_port_445' $(if ($nasOk.TcpTestSucceeded) { 'PASS' } else { 'FAIL' }) "DESKTOP-N7II2M6:445 reachable=$($nasOk.TcpTestSucceeded)"

# --- roles, accounts, disks, time, reboot
$feat = @(Get-WindowsFeature AD-Domain-Services, DNS | ForEach-Object { "$($_.Name)=$($_.InstallState)" })
Add-Result $R 'features' 'INFO' ($feat -join ' ')
$state.features = $feat
$lu = @(Get-LocalUser | ForEach-Object { "$($_.Name)(enabled=$($_.Enabled))" })
Add-Result $R 'local_accounts' 'WARN' ("these local accounts DISAPPEAR at promotion (only Administrator survives, as the domain Administrator): " + ($lu -join ', '))
$state.local_users = $lu
$adm = Get-LocalUser -Name Administrator
Add-Result $R 'administrator' $(if ($adm.Enabled -and $adm.PasswordRequired) { 'PASS' } else { 'FAIL' }) "enabled=$($adm.Enabled) password required=$($adm.PasswordRequired) (a blank local Administrator password stops the promotion)"
$vols = @(Get-Volume | Where-Object { $_.DriveLetter } | ForEach-Object { "$($_.DriveLetter): $([int]($_.Size/1GB))GB free $([int]($_.SizeRemaining/1GB))GB" })
Add-Result $R 'disks' 'INFO' ($vols -join '; ')
$c = Get-Volume -DriveLetter C
Add-Result $R 'c_free_space' $(if ($c.SizeRemaining -gt 10GB) { 'PASS' } else { 'FAIL' }) "C: free $([int]($c.SizeRemaining/1GB)) GB (AD database and SYSVOL go to C:\Windows)"
$rb1 = Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending'
$rb2 = Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired'
Add-Result $R 'pending_reboot' $(if ($rb1 -or $rb2) { 'FAIL' } else { 'PASS' }) "CBS RebootPending=$rb1 WindowsUpdate RebootRequired=$rb2 (PendingFileRenameOperations leftovers of installers are normal and ignored)"
$tz = (Get-TimeZone).Id
$w32 = (w32tm /query /status 2>&1 | Out-String)
$src = ([regex]::Match($w32, 'Source:\s*(.+)')).Groups[1].Value.Trim()
$state.time_source = $src
Add-Result $R 'time' $(if ($tz -eq 'India Standard Time' -and (Get-Service w32time).Status -eq 'Running') { 'PASS' } else { 'WARN' }) "zone $tz, W32Time $((Get-Service w32time).Status), source $src"

# --- the product
$svc = Get-Service $script:ServiceName -ErrorAction SilentlyContinue
Add-Result $R 'service' $(if ($svc -and $svc.Status -eq 'Running') { 'PASS' } else { 'FAIL' }) "$($script:ServiceName) $($svc.Status)"
$wd = Get-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog' -ErrorAction SilentlyContinue
Add-Result $R 'watchdog_task' $(if ($wd -and $wd.State -ne 'Disabled') { 'PASS' } else { 'FAIL' }) "state $($wd.State)"
$ver = (& $script:Aam version 2>&1 | Out-String).Trim()
$state.aam_version = $ver
Add-Result $R 'aam_version' 'INFO' $ver
$cfgPath = Join-Path $script:DataRoot 'config.toml'
$cfg = Get-Content -LiteralPath $cfgPath -Raw
$srcPath = ([regex]::Match($cfg, "(?m)^\s*path\s*=\s*'([^']+)'")).Groups[1].Value
$state.source_path = $srcPath
Add-Result $R 'source' $(if ($srcPath -match '^[Ee]:\\' ) { 'PASS' } else { 'WARN' }) "source $srcPath (AD files will be on C:\Windows, outside it)"
$tlsCert = Join-Path $script:DataRoot 'tls\server.crt'
if (Test-Path $tlsCert) {
    $x = New-Object Security.Cryptography.X509Certificates.X509Certificate2($tlsCert)
    $san = ($x.Extensions | Where-Object { $_.Oid.Value -eq '2.5.29.17' } | ForEach-Object { $_.Format($true) }) -join ' '
    $state.cert_san = ($san -replace '\s+', ' ')
    Add-Result $R 'dashboard_cert' 'INFO' ("not after $($x.NotAfter.ToString('yyyy-MM-dd')); SAN: $($state.cert_san)")
}
$st = & $script:Aam status 2>&1 | Out-String
Set-Content -LiteralPath (Join-Path $script:EvidDir 'precheck_aam_status.txt') -Value $st -Encoding UTF8

# --- busy?
$busy = @(Get-DcBusyReasons)
if ($busy.Count -gt 0) { foreach ($b in $busy) { Add-Result $R 'busy' 'FAIL' $b } } else { Add-Result $R 'quiet' 'PASS' 'no backup row RUNNING or QUEUED, no rclone, no test script, no Defender scan, no AAM/lab task running' }
$nxt = @($st -split "`r?`n" | Where-Object { $_ -match '(?i)next' })
foreach ($n in $nxt) { Write-DcLog "status: $($n.Trim())" }
Add-Result $R 'manual_gate' 'INFO' 'ALSO ask the agent that runs the restore, Defender and scale tests to confirm it has finished: step 04 needs -OtherTestsFinished'

$fails = @($R | Where-Object { $_.State -eq 'FAIL' })
$state.precheck_ok = ($fails.Count -eq 0)
$state.precheck_time = (Get-Date).ToString('s')
$state.precheck_fails = @($fails | ForEach-Object { $_.Id })
Save-DcState $state
$R | Export-Csv -LiteralPath (Join-Path $script:EvidDir ('precheck_' + (Get-Date -Format 'HHmmss') + '.csv')) -NoTypeInformation -Encoding UTF8
ipconfig /all | Set-Content -LiteralPath (Join-Path $script:EvidDir 'precheck_ipconfig_all.txt') -Encoding UTF8
if ($fails.Count -gt 0) { Write-DcLog ("PRECHECK REFUSED: " + (($fails | ForEach-Object { $_.Id }) -join ', ')); exit 1 }
Write-DcLog 'PRECHECK OK (valid for 45 minutes)'
exit 0
