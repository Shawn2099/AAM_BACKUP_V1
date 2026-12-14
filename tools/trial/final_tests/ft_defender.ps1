# Test 2 of the 2.1.1 final tests: backups with Windows Defender real-time protection on.
# Batch A (baseline): the box's normal Defender setup (rclone.exe is a process exclusion there).
# Batch B (client-like): the rclone.exe process exclusion removed for the test, put back at the end (always, try/finally).
# Each batch: 3 runs of the box's own C:\v2trial\random_churn.ps1 (different seeds) plus 50 generated files
# (docx, xlsx, pdf, zip, exe-like; harmless random content), then Run Backup Now for the NAS, then the cloud.
param([string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300')
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Add-Type -AssemblyName System.IO.Compression, System.IO.Compression.FileSystem
Initialize-Evidence $Evid
$dd = Join-Path $Evid 'defender'; New-Item -ItemType Directory -Force $dd | Out-Null
$FyRoot = 'E:\v2trial_source\FY26-27'
$res = [ordered]@{}

function New-ZipFile([string]$path, [hashtable]$entries) {
    $fs = [IO.File]::Create($path); $z = New-Object IO.Compression.ZipArchive($fs, [IO.Compression.ZipArchiveMode]::Create)
    foreach ($k in $entries.Keys) { $e = $z.CreateEntry($k); $s = $e.Open(); $b = $entries[$k]; $s.Write($b, 0, $b.Length); $s.Close() }
    $z.Dispose(); $fs.Close()
}
function New-TestBatch([string]$dir, [int]$seed) {
    New-Item -ItemType Directory -Force $dir | Out-Null
    $r = New-Object System.Random($seed)
    $txt = { param($n) $b = New-Object byte[] $n; for ($i = 0; $i -lt $n; $i++) { $b[$i] = [byte](32 + $r.Next(0, 90)) }; ,$b }
    $rnd = { param($n) $b = New-Object byte[] $n; $r.NextBytes($b); ,$b }
    for ($i = 1; $i -le 50; $i++) {
        switch ($i % 5) {
            0 { New-ZipFile (Join-Path $dir ("Report_{0:D2}.docx" -f $i)) @{ '[Content_Types].xml' = [Text.Encoding]::UTF8.GetBytes('<Types/>'); 'word/document.xml' = (& $txt $r.Next(20000, 150000)) } }
            1 { New-ZipFile (Join-Path $dir ("Ledger_{0:D2}.xlsx" -f $i)) @{ '[Content_Types].xml' = [Text.Encoding]::UTF8.GetBytes('<Types/>'); 'xl/workbook.xml' = (& $txt $r.Next(20000, 150000)) } }
            2 { $b = [Text.Encoding]::ASCII.GetBytes("%PDF-1.4`n1 0 obj<</Type/Catalog>>endobj`nstream`n") + (& $txt $r.Next(50000, 400000)) + [Text.Encoding]::ASCII.GetBytes("`nendstream`n%%EOF`n"); [IO.File]::WriteAllBytes((Join-Path $dir ("Statement_{0:D2}.pdf" -f $i)), $b) }
            3 { New-ZipFile (Join-Path $dir ("Archive_{0:D2}.zip" -f $i)) @{ 'a.bin' = (& $rnd $r.Next(100000, 1000000)); 'b.txt' = (& $txt 20000) } }
            4 { $b = [Text.Encoding]::ASCII.GetBytes('MZ') + (& $rnd $r.Next(50000, 600000)); $ext = if ($i % 2) { 'exe' } else { 'dll' }; [IO.File]::WriteAllBytes((Join-Path $dir ("Tool_{0:D2}.{1}" -f $i, $ext)), $b) }
        }
    }
}
function Get-DefenderEvents([datetime]$since) {
    $ev = @(Get-WinEvent -FilterHashtable @{ LogName = 'Microsoft-Windows-Windows Defender/Operational'; StartTime = $since } -ErrorAction SilentlyContinue)
    $by = $ev | Group-Object Id | Sort-Object Name | ForEach-Object { '{0}x id {1}' -f $_.Count, $_.Name }
    $hits = @($ev | Where-Object { $_.Message -match 'aam\.exe|rclone\.exe|\\AAM' } | ForEach-Object { '{0} id {1}: {2}' -f $_.TimeCreated.ToString('s'), $_.Id, ($_.Message -replace "\s+", ' ').Substring(0, [Math]::Min(300, $_.Message.Length)) })
    $thr = @(Get-MpThreatDetection -ErrorAction SilentlyContinue | Where-Object { $_.InitialDetectionTime -ge $since })
    return [pscustomobject]@{ Total = $ev.Count; ById = $by; Hits = $hits; Threats = $thr.Count }
}

# state before
Get-MpComputerStatus | Out-String | Set-Content (Join-Path $dd 'MpComputerStatus_before.txt') -Encoding UTF8
Get-MpPreference | Out-String | Set-Content (Join-Path $dd 'MpPreference_before.txt') -Encoding UTF8
$exclBefore = @((Get-MpPreference).ExclusionProcess)
Write-Log "ExclusionProcess before: $($exclBefore -join ', ')" 'defender_log.txt'
Format-UpgRuns (Get-Runs 4) | Set-Content (Join-Path $dd 'runs_before.txt') -Encoding UTF8

$batches = @(@{ n = 'A2_baseline'; excl = $true; seeds = @(111, 112, 113); gen = 5011 }, @{ n = 'B2_clientlike'; excl = $false; seeds = @(211, 212, 213); gen = 5012 })
try {
    foreach ($b in $batches) {
        if ($b.excl) { if ($exclBefore -notcontains 'rclone.exe') { Add-MpPreference -ExclusionProcess 'rclone.exe' } }
        else { Remove-MpPreference -ExclusionProcess 'rclone.exe'; Start-Sleep 2 }
        Write-Log "batch $($b.n): ExclusionProcess now: $(((Get-MpPreference).ExclusionProcess) -join ', '); realtime on: $((Get-MpComputerStatus).RealTimeProtectionEnabled)" 'defender_log.txt'
        $t0 = Get-Date
        foreach ($s in $b.seeds) { $o = & powershell -NoProfile -ExecutionPolicy Bypass -File C:\v2trial\random_churn.ps1 -Seed $s 2>&1; Add-Content (Join-Path $dd "churn_$($b.n).txt") "seed $s exit $LASTEXITCODE $o" }
        Get-Content C:\v2trial\random_churn.log | Where-Object { $_ -match "seed=($($b.seeds -join '|'))\b" } | Set-Content (Join-Path $dd "churn_log_$($b.n).txt") -Encoding UTF8
        $tg = Get-Date
        New-TestBatch (Join-Path $FyRoot "DefenderTest_$($b.n)") $b.gen
        $made = Get-TreeSize (Join-Path $FyRoot "DefenderTest_$($b.n)")
        Write-Log "batch $($b.n): generated $($made.Files) files $([math]::Round($made.Bytes/1MB,1)) MB in $([math]::Round(((Get-Date)-$tg).TotalSeconds,1)) s (Defender scans each write)" 'defender_log.txt'
        $bres = [ordered]@{ generated_files = $made.Files; generated_mb = [math]::Round($made.Bytes / 1MB, 1); excl = $b.excl }
        foreach ($tgt in @('nas', 'cloud')) {
            $r = Invoke-AamRun -Target $tgt -Tag "$($b.n)_$tgt"
            Write-Log "batch $($b.n) $tgt : exit $($r.Exit) in $($r.Seconds) s" 'defender_log.txt'
            $bres[$tgt] = [pscustomobject]@{ exit = $r.Exit; row = $r.RowId; status = $r.Row.status; run_seconds = $r.RunSeconds; queue_wait_s = $r.QueueWaitSeconds; peak = $r.Peak; summary = $r.RunSummary }
        }
        $runs = Get-Runs 3
        Format-UpgRuns $runs | Add-Content (Join-Path $dd 'runs_after.txt') -Encoding UTF8
        $de = Get-DefenderEvents $t0
        Set-Content (Join-Path $dd "defender_events_$($b.n).txt") -Value (@("total events since $($t0.ToString('s')): $($de.Total); threat detections: $($de.Threats)") + $de.ById + @('--- events naming aam.exe / rclone.exe / AAM paths:') + $de.Hits) -Encoding UTF8
        $bres.defender_events = $de.Total; $bres.defender_hits_aam_rclone = $de.Hits.Count; $bres.threat_detections = $de.Threats
        $res[$b.n] = $bres
    }
}
finally {
    $now = @((Get-MpPreference).ExclusionProcess)
    if ($exclBefore -contains 'rclone.exe' -and $now -notcontains 'rclone.exe') { Add-MpPreference -ExclusionProcess 'rclone.exe' }
    Write-Log "ExclusionProcess restored: $(((Get-MpPreference).ExclusionProcess) -join ', ')" 'defender_log.txt'
}
Get-MpComputerStatus | Out-String | Set-Content (Join-Path $dd 'MpComputerStatus_after.txt') -Encoding UTF8
$res | ConvertTo-Json -Depth 6 | Set-Content (Join-Path $dd 'defender_result.json') -Encoding UTF8
$res | ConvertTo-Json -Depth 6
