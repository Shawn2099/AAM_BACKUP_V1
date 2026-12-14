# 07_remake_cert.ps1 - make the dashboard certificate again so its SAN holds the new FQDN.
# The product makes a certificate only when none exists or it is unreadable, mismatched, wrong-type or expired
# (web/tls.go NeedsNewCert: the SAN is NOT checked), and doctor only warns about the SAN. So the way is: move
# tls\server.crt and tls\server.key aside, restart the service (EnsureCert makes a new pair with the computer
# name, the FQDN and the IPv4 addresses), check the SAN, and keep the old pair for rollback.
# Default is a DRY RUN. With -Execute it restarts the AamBackup service (the box must be quiet).
param([switch]$Execute, [switch]$Rollback)
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun '07_remake_cert'
Assert-Elevated
$s = Get-DcState
$fqdn = if ($s.fqdn) { [string]$s.fqdn } else { (Get-CimInstance Win32_ComputerSystem).DNSHostName + '.' + $script:DomainName }
$tls = Join-Path $script:DataRoot 'tls'
$crt = Join-Path $tls 'server.crt'; $key = Join-Path $tls 'server.key'
$keep = Join-Path $script:StateDir 'tls_before_dc'
function Get-San([string]$p) { $x = New-Object Security.Cryptography.X509Certificates.X509Certificate2($p); return ((($x.Extensions | Where-Object { $_.Oid.Value -eq '2.5.29.17' } | ForEach-Object { $_.Format($true) }) -join ' ') -replace '\s+', ' ') }
Write-DcLog "current SAN: $(Get-San $crt)"
if ($Rollback) {
    if (-not (Test-Path (Join-Path $keep 'server.crt'))) { throw 'No saved old pair.' }
    if (-not $Execute) { Write-DcLog 'DRY RUN: would put the old pair back and restart the service.'; exit 0 }
    Assert-Quiet
    Stop-Service $script:ServiceName; Copy-Item (Join-Path $keep 'server.crt') $crt -Force; Copy-Item (Join-Path $keep 'server.key') $key -Force
    Start-Service $script:ServiceName; Write-DcLog 'old certificate pair put back, service started'; exit 0
}
if ((Get-San $crt) -match [regex]::Escape($fqdn)) { Write-DcLog "The SAN already holds $fqdn. Nothing to do."; exit 0 }
Write-DcLog "plan: save the old pair to $keep, move server.crt and server.key away, restart $($script:ServiceName), expect a new SAN with $fqdn"
if (-not $Execute) { Write-DcLog 'DRY RUN: nothing was changed. Add -Execute to apply.'; exit 0 }
Assert-Quiet
New-Item -ItemType Directory -Force $keep | Out-Null
Copy-Item $crt (Join-Path $keep 'server.crt') -Force; Copy-Item $key (Join-Path $keep 'server.key') -Force
Stop-Service $script:ServiceName
$stamp = Get-Date -Format 'yyyyMMdd_HHmmss'
Rename-Item $crt ("server.crt.pre_dc_$stamp"); Rename-Item $key ("server.key.pre_dc_$stamp")
Start-Service $script:ServiceName
$dl = (Get-Date).AddMinutes(3)
while (-not (Test-Path $crt) -and (Get-Date) -lt $dl) { Start-Sleep -Seconds 3 }
$ok = $false
if (Test-Path $crt) {
    $san = Get-San $crt
    Write-DcLog "new SAN: $san"
    $ok = ($san -match [regex]::Escape($fqdn)) -and ((Get-Service $script:ServiceName).Status -eq 'Running')
}
$dl2 = (Get-Date).AddMinutes(2)
while (-not (Get-NetTCPConnection -State Listen -LocalPort 8443 -ErrorAction SilentlyContinue) -and (Get-Date) -lt $dl2) { Start-Sleep -Seconds 3 }
if (-not (Get-NetTCPConnection -State Listen -LocalPort 8443 -ErrorAction SilentlyContinue)) { $ok = $false; Write-DcLog 'FAIL: port 8443 is not listening' }
if (-not $ok) { Write-DcLog 'CERT REMAKE FAILED: run 07_remake_cert.ps1 -Rollback -Execute'; exit 1 }
Write-DcLog 'CERT REMADE: the SAN holds the FQDN and the dashboard listens on 8443. The browser will ask to trust the new self-signed certificate once.'
exit 0
