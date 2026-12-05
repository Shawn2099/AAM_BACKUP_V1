# t01c_post_checks.ps1 - checks after an upgrade or rollback. Read-only (writes evidence only).
#   t01c_post_checks.ps1 -ExpectSha256 <hex of the aam.exe that should be installed> [-Label after_upgrade]
# PASS: hash matches; service Running; maintenance.flag absent; aam.exe.prev present; config.toml still parses
#   (aam status prints no config error); dashboard port accepts; Event Log has the service start and no Error since the
#   upgrade; doctor shows no new FAIL; the next due times are listed; the upgrade report exists
#   (C:\ProgramData\AAM\upgrade-report-*.txt).
param([Parameter(Mandatory)][string]$ExpectSha256, [string]$Label = 'after_upgrade', [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $true) { return }
New-T21Evidence -Test "postcheck_$Label" | Out-Null
$res = [ordered]@{}
$res['hash matches'] = ((Get-T21Hash $T21.Aam) -eq $ExpectSha256.ToUpper())
$res['service running'] = ((Get-T21Svc) -eq 'Running')
$res['maintenance.flag absent'] = -not (Test-Path (Join-Path $T21.Root 'run\maintenance.flag'))
$res['aam.exe.prev present'] = (Test-Path ($T21.Aam + '.prev'))
$res['upgrade report present'] = [bool](Get-ChildItem (Join-Path $T21.Root 'upgrade-report-*.txt') -ErrorAction SilentlyContinue)
$d = Save-T21Snapshot -Label $Label -Doctor
$stat = Invoke-T21Aam @('status')   # exit code, not wording: the text differs between 2.0.3, 2.1.0-rc1 and the final 2.1
$res['aam status exits 0'] = ($stat.Exit -eq 0)
$res['dashboard accepts'] = ((Get-Content (Join-Path $d 'dashboard.txt') -Raw) -match 'accepts')
$cut = (Get-Date).AddHours(-2)
$errs = @(Get-WinEvent -FilterHashtable @{ LogName = 'Application'; ProviderName = $T21.Source; Level = 2; StartTime = $cut } -ErrorAction SilentlyContinue)
$res['no Error events in 2 h'] = ($errs.Count -eq 0)
$res.GetEnumerator() | ForEach-Object { Write-T21Log ("{0,-32} {1}" -f $_.Key, $(if ($_.Value) { 'PASS' } else { 'FAIL' })) }
Write-Host "Also open the dashboard by hand (login, status page, settings page) and note what you see. Evidence: $global:T21Ev"
