# Test 3, step 3: delete the scale data (ScaleTest) and the Defender test folders from the source, then Run Backup Now for the NAS
# and the cloud, and record exactly what the product does with a large deletion (DEL-01): run rows, incidents, mails (notifications
# table), `aam status`, the dashboard pages. Nothing is closed or approved here.
param([string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300', [string]$Tag = 'scale_del')
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Initialize-Evidence $Evid
$sd = Join-Path $Evid 'scale'; New-Item -ItemType Directory -Force $sd | Out-Null
$fy = 'E:\v2trial_source\FY26-27'
$before = Get-TreeSize $fy
Write-Log "source before delete: $($before.Files) files $([math]::Round($before.Bytes/1MB,1)) MB" 'scale_log.txt'
foreach ($d in @("$fy\ScaleTest") + @(Get-ChildItem $fy -Directory -Filter 'DefenderTest_*' | % FullName)) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    [IO.Directory]::Delete('\\?\' + $d, $true)
    Write-Log "deleted $d in $([int]$sw.Elapsed.TotalSeconds) s" 'scale_log.txt'
}
$after = Get-TreeSize $fy
Write-Log "source after delete: $($after.Files) files $([math]::Round($after.Bytes/1MB,1)) MB" 'scale_log.txt'
$nBefore = Invoke-DbQuery 'select count(*) as n from notifications'
$out = [ordered]@{ source_before = $before; source_after = $after }
foreach ($t in @('nas', 'cloud')) {
    $r = Invoke-AamRun -Target $t -Tag "${Tag}_$t" -MaxMinutes 200
    Write-Log "$Tag $t : row $($r.RowId) status $($r.Row.status) reason '$($r.Row.status_reason)' run $($r.RunSeconds) s" 'scale_log.txt'
    Write-Log "  summary: $($r.RunSummary)" 'scale_log.txt'
    $out[$t] = [pscustomobject]@{ row = $r.RowId; status = $r.Row.status; reason = $r.Row.status_reason; run_seconds = $r.RunSeconds; peak = $r.Peak; summary = $r.RunSummary }
}
Invoke-DbQuery 'select id,job,target,status,status_reason,fault_code,files_transferred,files_deleted,planned_deletes,dest_files,errors,decision_id from runs order by id desc limit 6' | Set-Content "$sd\${Tag}_runs.tsv" -Encoding UTF8
Invoke-DbQuery 'select "key",class,kind,critical,fault_code,target,fy,opened_at,first_mailed_at,sends,closed_at,close_note,detail_json from incidents' | Set-Content "$sd\${Tag}_incidents.tsv" -Encoding UTF8
Invoke-DbQuery 'select id,incident_key,kind,audience,subject,outcome,error,smtp_code,run_id,created_at from notifications order by id desc limit 15' | Set-Content "$sd\${Tag}_notifications.tsv" -Encoding UTF8
Invoke-DbQuery 'select id,decision_id from runs where id in (select max(id) from runs)' | Out-Null
(Invoke-UpgExe -File $script:Aam -ArgList @('status')).Out | Set-Content "$sd\${Tag}_aam_status.txt" -Encoding UTF8
Get-Content "$sd\${Tag}_aam_status.txt"; Get-Content "$sd\${Tag}_incidents.tsv"; Get-Content "$sd\${Tag}_notifications.tsv" | Select-Object -First 8
