# 03_install_features.ps1 - install the roles (AD DS and DNS, with their management tools) and run the forest
# prerequisite test (Test-ADDSForestInstallation, which makes no change). No restart is needed for this step.
# Default is a DRY RUN. With -Execute it installs Windows features (from the local image; no Windows Update needed).
param([switch]$Execute, [switch]$OtherTestsFinished, [string]$Latest = '17:30')
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun '03_install_features'
Assert-Elevated
$s = Assert-PrecheckFresh
Write-DcLog 'plan: Install-WindowsFeature AD-Domain-Services, DNS -IncludeManagementTools; then Test-ADDSForestInstallation (no change)'
if (-not $Execute) { Write-DcLog 'DRY RUN: nothing was changed. Add -Execute to apply.'; exit 0 }
Assert-NotLate $Latest
Assert-Quiet
if (-not $OtherTestsFinished) { throw 'Add -OtherTestsFinished once the agent running the other tests has confirmed it is done.' }
if ((Get-CimInstance Win32_NetworkAdapterConfiguration -Filter 'IPEnabled=true' | Where-Object { $_.DefaultIPGateway }).DHCPEnabled) { throw 'The address is still DHCP. Run 02_static_ip.ps1 -Execute first.' }

$r = Install-WindowsFeature -Name AD-Domain-Services, DNS -IncludeManagementTools
Write-DcLog "Install-WindowsFeature: success=$($r.Success) restart needed=$($r.RestartNeeded) exit=$($r.ExitCode)"
if (-not $r.Success) { throw 'Feature install failed.' }
if ([string]$r.RestartNeeded -eq 'Yes') { throw 'Windows says a restart is needed before the promotion. Stop: owner decision (it would be a second restart).' }

Import-Module ADDSDeployment
# The prerequisite test needs a safe-mode password; a throw-away one is used and never stored or printed.
$tmp = ConvertTo-SecureString (New-RandomPassword) -AsPlainText -Force
$out = Join-Path $script:EvidDir 'prereq_test.txt'
try {
    $t = Test-ADDSForestInstallation -DomainName $script:DomainName -DomainNetbiosName $script:NetbiosName `
        -ForestMode WinThreshold -DomainMode WinThreshold -InstallDns:$true -CreateDnsDelegation:$false `
        -DatabasePath 'C:\Windows\NTDS' -LogPath 'C:\Windows\NTDS' -SysvolPath 'C:\Windows\SYSVOL' `
        -SafeModeAdministratorPassword $tmp -NoRebootOnCompletion:$true -Force:$true *>&1 | Out-String
    Set-Content -LiteralPath $out -Value $t -Encoding UTF8
    Write-DcLog ('prerequisite test output saved: ' + $out)
    Write-Host $t
    if ($t -match '(?im)^\s*Status\s*:\s*Error' -or $t -match '(?i)verification of prerequisites for domain controller promotion failed') { Write-DcLog 'PREREQUISITE TEST FAILED. Read the output. Do not promote.'; exit 1 }
} catch {
    Set-Content -LiteralPath $out -Value ($_ | Out-String) -Encoding UTF8
    Write-DcLog ('PREREQUISITE TEST FAILED: ' + $_.Exception.Message); exit 1
}
Write-DcLog 'FEATURES INSTALLED, PREREQUISITES PASSED (warnings about DNS delegation are expected: the parent zone is public DNS)'
$s2 = @{}; $s.PSObject.Properties | ForEach-Object { $s2[$_.Name] = $_.Value }
$s2.features_done = (Get-Date).ToString('s'); Save-DcState $s2
exit 0
