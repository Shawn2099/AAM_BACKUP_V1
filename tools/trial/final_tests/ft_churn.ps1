# Disable or enable the trial box random-churn task (AAMTrialChurn) around the final tests, so the test data is not
# changed by the churn. It touches only that one task and logs the state before and after.
param([ValidateSet('Disable', 'Enable', 'Show')][string]$Do = 'Show', [string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300')
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Initialize-Evidence $Evid
$t = Get-ScheduledTask -TaskName AAMTrialChurn
Write-Log "AAMTrialChurn before: $($t.State)" 'churn_task.txt'
if ($Do -eq 'Disable') { Disable-ScheduledTask -TaskName AAMTrialChurn | Out-Null }
if ($Do -eq 'Enable') { Enable-ScheduledTask -TaskName AAMTrialChurn | Out-Null }
Write-Log "AAMTrialChurn after $Do : $((Get-ScheduledTask -TaskName AAMTrialChurn).State); next: $((Get-ScheduledTaskInfo -TaskName AAMTrialChurn).NextRunTime)" 'churn_task.txt'
