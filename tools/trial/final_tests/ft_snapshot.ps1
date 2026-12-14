param([string]$Evid = "C:\aam_trial_evidence\final_tests_20261214_1300")
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Initialize-Evidence $Evid
Write-Log 'snapshot'
Format-UpgRuns (Get-Runs 12) | Out-File (Join-Path $Evid 'runs_snapshot.txt') -Encoding utf8
Format-UpgRuns (Get-Runs 12)
'incidents:'; (Get-Incidents | Out-String)
