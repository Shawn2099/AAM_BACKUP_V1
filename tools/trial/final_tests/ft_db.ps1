param([string]$Sql, [string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300')
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Initialize-Evidence $Evid
Invoke-DbQuery $Sql
