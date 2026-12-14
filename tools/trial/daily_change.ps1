# Daily office-hours churn for the 14-night trial (run ON THE BOX by the scheduled task AAMTrialChurn, 11:00 and 16:00).
# Each run: adds 2 small files, edits (appends to) 2 existing files, renames one earlier churn file, deletes the
# oldest churn files when more than 8 remain. Growth is about 3 MB per run, well under 200 MB over 14 days.
# It only touches <Root>\FY26-27\Daily Work, plus appends to two named workbooks. Log: C:\v2trial\churn.log
param(
    [string]$Root = 'E:\v2trial_source',
    [string]$Log = 'C:\v2trial\churn.log'
)
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force (Split-Path $Log) | Out-Null
function L($m) { "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) $m" | Add-Content -Encoding UTF8 $Log }
try {
    $area = Join-Path $Root 'FY26-27\Daily Work'
    New-Item -ItemType Directory -Force $area | Out-Null
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    $stamp = (Get-Date).ToString('yyyyMMdd_HHmm')
    $r = New-Object Random
    # add
    1..2 | % {
        $b = New-Object byte[] ($r.Next(100, 1500) * 1KB)
        $rng.GetBytes($b)
        $p = Join-Path $area "Work_${stamp}_$_.pdf"
        [IO.File]::WriteAllBytes($p, $b)
        L "add $p ($($b.Length) bytes)"
    }
    # edit: append to two named files (created on first use)
    foreach ($n in 'Ledger Working.xlsx', 'Client Notes.docx') {
        $p = Join-Path $area $n
        $b = New-Object byte[] (30KB)
        $rng.GetBytes($b)
        $fs = [IO.File]::Open($p, 'Append', 'Write')
        try { $fs.Write($b, 0, $b.Length) } finally { $fs.Dispose() }
        L "edit $p (+$($b.Length) bytes)"
    }
    # rename: the second-oldest Work_ file gets a new name (once; renamed files carry 'final')
    $works = @(Get-ChildItem $area -Filter 'Work_*.pdf' | ? Name -notlike '*final*' | Sort-Object LastWriteTime)
    if ($works.Count -ge 3) {
        $t = $works[1]
        $new = $t.Name -replace '\.pdf$', '_final.pdf'
        Rename-Item -LiteralPath $t.FullName -NewName $new
        L "rename $($t.Name) -> $new"
    }
    # delete: oldest churn files beyond 8
    $all = @(Get-ChildItem $area -Filter 'Work_*.pdf' | Sort-Object LastWriteTime)
    if ($all.Count -gt 8) {
        $all | Select-Object -First ($all.Count - 8) | % { Remove-Item -LiteralPath $_.FullName; L "delete $($_.FullName)" }
    }
    L 'done'
} catch { L "ERROR $($_.Exception.Message)"; exit 1 }
