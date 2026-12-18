# 10_run_now.ps1 - Run Backup Now for NAS, then cloud, and print the finished rows in full (observe only; P296).
# Needs ft_lib.ps1 and upgrade_common.ps1 next to it (run_remote.sh stages them). Changes nothing but starting the two normal runs.
param([int]$MaxMinutes = 30)
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun '10_run_now'
Assert-Elevated
foreach ($t in @('nas', 'cloud')) {
    Assert-Quiet
    $res = Invoke-AamRun -Target $t -Tag ("dc_now_" + $t) -MaxMinutes $MaxMinutes
    Write-DcLog ("== $t exit=$($res.Exit) rowid=$($res.RowId) seconds=$($res.RunSeconds) queue_wait=$($res.QueueWaitSeconds)")
    if ($res.Row) { ($res.Row | Format-List | Out-String) -split "`r?`n" | Where-Object { $_.Trim() } | ForEach-Object { Write-DcLog $_ } } else { Write-DcLog ("no row: " + $res.Out) }
    if ($res.RunSummary) { Write-DcLog ("run.jsonl last line: " + $res.RunSummary) }
}
