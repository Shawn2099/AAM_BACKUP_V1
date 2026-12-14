# Run Backup Now (CLI) for the listed destinations in turn, waiting for each row; prints the row, run time and the run.jsonl summary.
param([string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300', [string]$Tag = 'run', [string[]]$Targets = @('nas', 'cloud'), [string]$Job = 'backup')
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Initialize-Evidence $Evid
foreach ($t in $Targets) {
    $r = Invoke-AamRun -Target $t -Tag "${Tag}_$t" -Job $Job -MaxMinutes 200
    Write-Log "$Tag $t : row $($r.RowId) status $($r.Row.status) reason '$($r.Row.status_reason)' run $($r.RunSeconds) s wait $($r.QueueWaitSeconds) s" 'run_log.txt'
    Write-Log "  summary: $($r.RunSummary)" 'run_log.txt'
}
