# 08_rollback.ps1 - undo the promotion. NOT part of the normal run. Use it only as the plan says (section Rollback).
#   -RestoreIp -Execute          put the network settings back from ip_backup.json (DHCP, the old DNS servers). Safe
#                                before the promotion (steps 02 or 03 failed) and after a demotion.
#   -DemoteDc -ConfirmDemote DEMOTE-INNOVIZTA -Execute
#                                demote the only domain controller (Uninstall-ADDSDomainController
#                                -LastDomainControllerInDomain -DemoteOperationMasterRole). The box RESTARTS (the second
#                                restart) and becomes a workgroup server. The OLD LOCAL ACCOUNTS ARE NOT COMING BACK
#                                (promotion deleted them); the Administrator gets a NEW generated local password,
#                                stored machine-DPAPI at C:\v2trial_stage\fresh_secrets\local_admin_after_demote.dpapi.
# After the demotion: run this script with -RestoreIp, then 06_post_checks.ps1 (domain checks will say not a DC).
param([switch]$Execute, [switch]$RestoreIp, [switch]$DemoteDc, [string]$ConfirmDemote = '')
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun '08_rollback'
Assert-Elevated
if (-not ($RestoreIp -or $DemoteDc)) { Write-DcLog 'Say what to undo: -RestoreIp or -DemoteDc.'; exit 2 }
if ($RestoreIp) {
    $b = Get-Content -LiteralPath (Join-Path $script:StateDir 'ip_backup.json') -Raw | ConvertFrom-Json
    Write-DcLog "restore: adapter '$($b.alias)' DHCP=$($b.dhcp) ip $($b.ip) gateway $($b.gateway) dns $(@($b.dns) -join ',')"
    if (-not $Execute) { Write-DcLog 'DRY RUN: nothing was changed.' }
    elseif ($b.dhcp) {
        netsh interface ip set address name="$($b.alias)" source=dhcp | Out-Null
        netsh interface ip set dnsservers name="$($b.alias)" source=dhcp | Out-Null
        ipconfig /renew | Out-Null
        Write-DcLog 'back on DHCP (the router gives the same address back while its lease table has it). DNS servers come from DHCP: if they are not 8.8.8.8,8.8.4.4, set them by hand.'
    } else { Write-DcLog 'The old settings were static; nothing to restore.' }
}
if ($DemoteDc) {
    if ((Get-CimInstance Win32_ComputerSystem).DomainRole -ne 5) { throw 'This box is not a primary domain controller (DomainRole is not 5). Refused.' }
    Write-DcLog 'plan: Uninstall-ADDSDomainController -LastDomainControllerInDomain -RemoveApplicationPartitions -DemoteOperationMasterRole -IgnoreLastDnsServerForZone; restart follows'
    if (-not $Execute -or $ConfirmDemote -ne 'DEMOTE-INNOVIZTA') { Write-DcLog 'DRY RUN: nothing was changed. Needs -Execute -ConfirmDemote DEMOTE-INNOVIZTA.'; exit 0 }
    Assert-Quiet
    Import-Module ADDSDeployment
    $pw = New-RandomPassword 28
    Protect-Machine $pw (Join-Path $script:SecretsDir 'local_admin_after_demote.dpapi')
    $sec = ConvertTo-SecureString $pw -AsPlainText -Force
    Write-DcLog 'demoting now; the box restarts'
    Uninstall-ADDSDomainController -LastDomainControllerInDomain -RemoveApplicationPartitions -DemoteOperationMasterRole -IgnoreLastDnsServerForZone `
        -LocalAdministratorPassword $sec -Force:$true *>&1 | ForEach-Object { Write-DcLog (([string]$_) -replace '\s+', ' ') }
}
exit 0
