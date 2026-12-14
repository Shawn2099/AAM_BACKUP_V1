# 04_promote.ps1 - promote the trial box to the first domain controller of a NEW forest ad.innoviztatechnologies.com
# (NetBIOS INNOVIZTA), with DNS. THE BOX RESTARTS BY ITSELF AT THE END (the one allowed restart).
# Default is a DRY RUN. With -Execute it relaunches itself detached (so the ssh drop at the restart does not matter),
# writes everything to C:\aam_trial_evidence\dc_promotion_<date>\04_promote*.log and restart_marker.txt.
# The DSRM password is generated here, stored machine-DPAPI in C:\v2trial_stage\fresh_secrets\dsrm_password.dpapi
# and never printed or logged. Forwarders are set after the restart by 05 (the forest cmdlet has no such parameter).
# Expected duration: 10 to 20 minutes to the restart, then 10 to 25 minutes until the box answers ssh again.
param([switch]$Execute, [switch]$OtherTestsFinished, [switch]$Child, [string]$Latest = '17:30')
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun $(if ($Child) { '04_promote_child' } else { '04_promote' })
Assert-Elevated
$s = Assert-PrecheckFresh 60
Write-DcLog "plan: Install-ADDSForest -DomainName $($script:DomainName) -DomainNetbiosName $($script:NetbiosName) -InstallDns, forest and domain mode WinThreshold (Server 2016), AD database, logs and SYSVOL under C:\Windows (never on the source drive E:)"
Write-DcLog "plan: DSRM password generated and stored at $($script:DsrmFile) (machine DPAPI), never printed"
Write-DcLog "plan: the box restarts by itself at the end. Expected back in 10 to 25 minutes."
if (-not $Execute) { Write-DcLog 'DRY RUN: nothing was changed. Add -Execute -OtherTestsFinished to apply.'; exit 0 }
Assert-NotLate $Latest
Assert-Quiet
if (-not $OtherTestsFinished) { throw 'Add -OtherTestsFinished once the agent running the other tests has confirmed it is done.' }
if ((Get-CimInstance Win32_ComputerSystem).DomainRole -ne 2) { throw 'This box is not a standalone server (DomainRole is not 2). Refused.' }
if (-not (Get-WindowsFeature AD-Domain-Services).Installed) { throw 'AD-Domain-Services is not installed. Run 03_install_features.ps1 -Execute first.' }
if ((Get-CimInstance Win32_NetworkAdapterConfiguration -Filter 'IPEnabled=true' | Where-Object { $_.DefaultIPGateway }).DHCPEnabled) { throw 'The address is still DHCP. Run 02_static_ip.ps1 -Execute first.' }

if (-not $Child) {
    $self = $MyInvocation.MyCommand.Path
    $a = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', ('"' + $self + '"'), '-Execute', '-OtherTestsFinished', '-Child', '-Latest', $Latest)
    # Start-Process children die with the ssh session (its job object): the first attempt left no child log. WMI creates the process outside that job.
    $cmd = 'powershell.exe ' + ($a -join ' ')
    $cr = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd }
    if ($cr.ReturnValue -ne 0) { throw ('Could not launch the detached child (Win32_Process.Create returned ' + $cr.ReturnValue + ').') }
    $p = [pscustomobject]@{ Id = $cr.ProcessId }
    Write-DcLog "launched detached (pid $($p.Id)). Watch: Get-Content '$($script:LogFile -replace '04_promote\.log','04_promote_child.log')' -Wait. Expect the ssh session to drop at the restart."
    exit 0
}

# ---- child: the real work
Import-Module ADDSDeployment
if (-not (Test-Path $script:DsrmFile)) {
    $pw = New-RandomPassword 28
    Protect-Machine $pw $script:DsrmFile
    Write-DcLog "DSRM password stored: $($script:DsrmFile)"
} else { Write-DcLog "DSRM password file already exists, reused: $($script:DsrmFile)" }
$sec = ConvertTo-SecureString (Unprotect-Machine $script:DsrmFile) -AsPlainText -Force
Set-Content -LiteralPath (Join-Path $script:StateDir 'restart_marker.txt') -Value ("promotion started " + (Get-Date -Format 's') + "; restart expected before " + (Get-Date).AddMinutes(25).ToString('HH:mm')) -Encoding UTF8
Write-DcLog 'Install-ADDSForest starting (the restart follows when it ends)'
try {
    Install-ADDSForest -DomainName $script:DomainName -DomainNetbiosName $script:NetbiosName `
        -ForestMode WinThreshold -DomainMode WinThreshold -InstallDns:$true -CreateDnsDelegation:$false `
        -DatabasePath 'C:\Windows\NTDS' -LogPath 'C:\Windows\NTDS' -SysvolPath 'C:\Windows\SYSVOL' `
        -SafeModeAdministratorPassword $sec -NoRebootOnCompletion:$false -Force:$true *>&1 |
        ForEach-Object { Write-DcLog (([string]$_) -replace '\s+', ' ') }
    Write-DcLog 'Install-ADDSForest returned (the box restarts now)'
} catch {
    Write-DcLog ('PROMOTION FAILED: ' + $_.Exception.Message + ' (no restart happens; see C:\Windows\debug\dcpromo.log and the logs in this folder)')
    exit 1
}
