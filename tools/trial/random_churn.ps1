# Random daily file churn for the AAM trial (run ON THE BOX as SYSTEM; PowerShell 5.1).
# Each run does a random mix of add / replace / append / rename / move / delete in the ACTIVE financial-year
# folder only (Indian FY, April-March, from today's date). Closed FY folders are never touched.
# Log: C:\v2trial\random_churn.log (one line per action, one SUMMARY line per run).
# Replay a run: -Seed <n> (same decisions given the same starting tree). See RANDOM_CHURN_README.md.
param(
    [string]$Root = 'E:\v2trial_source',
    [string]$Log = 'C:\v2trial\random_churn.log',
    [string]$State = 'C:\v2trial\random_churn_state.json',
    [int]$Seed = -1,
    [int]$DailyDeleteLimit = 14,
    [int]$MinFiles = 200,
    [int]$MaxFiles = 900,
    [long]$MaxBytes = 100MB,
    [long]$PreferDeleteBytes = 85MB,
    [long]$DailyAddLimit = 12MB
)
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force (Split-Path $Log) | Out-Null
if ($Seed -lt 0) { $Seed = Get-Random -Maximum 2147483647 }
$R = New-Object System.Random($Seed)
$now = Get-Date
$today = $now.ToString('yyyy-MM-dd')
function L([string]$m) { "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) seed=$Seed $m" | Add-Content -Encoding UTF8 -LiteralPath $Log }
function A([string]$act, [string]$path, $bytes) { L "$act | $path | $bytes" }
function RInt([int]$lo, [int]$hi) { $R.Next($lo, $hi + 1) }          # inclusive both ends
function Chance([double]$p) { $R.NextDouble() -lt $p }
function Pick($arr) { $arr[$R.Next(0, @($arr).Count)] }
function RBytes([long]$n) { $b = New-Object byte[] $n; $R.NextBytes($b); ,$b }
function U([int[]]$cp) { -join ($cp | % { [char]$_ }) }

try {
    # --- active FY folder
    $y = $now.Year; if ($now.Month -lt 4) { $y-- }
    $fy = 'FY{0:00}-{1:00}' -f ($y % 100), (($y + 1) % 100)
    $fyRoot = Join-Path $Root $fy
    if (-not (Test-Path -LiteralPath $fyRoot)) { throw "active FY folder missing: $fyRoot" }
    $fyFull = (Get-Item -LiteralPath $fyRoot).FullName.TrimEnd('\')
    function InFy([string]$p) { $p.StartsWith($fyFull + '\', [StringComparison]::OrdinalIgnoreCase) }

    # --- daily state (deletes so far today, files created today by churn)
    $st = $null
    if (Test-Path -LiteralPath $State) { try { $st = Get-Content -Raw -LiteralPath $State | ConvertFrom-Json } catch { $st = $null } }
    if (-not $st -or $st.date -ne $today) { $st = [pscustomobject]@{ date = $today; deleted = 0; created = @(); added = 0 } }
    $created = New-Object System.Collections.ArrayList
    foreach ($c in @($st.created)) { if ($c) { [void]$created.Add([string]$c) } }
    $deletedToday = [int]$st.deleted
    $addedToday = [long]$st.added
    function SaveState {
        [pscustomobject]@{ date = $today; deleted = $deletedToday; added = $addedToday; created = @($created) } | ConvertTo-Json | Set-Content -Encoding UTF8 -LiteralPath $State
    }

    # --- name material
    $bases = 'Invoice', 'GST Return', 'Bank Statement', 'TDS Challan', 'Ledger', 'Payroll', 'Audit Notes', 'Balance Sheet',
        'Purchase Order', 'Vendor Agreement', 'Client Letter', 'Form 26AS', 'Reconciliation', 'Salary Register', 'Expense Report',
        'Stock Summary', 'Trial Balance', 'Depreciation Schedule', 'Cash Book', 'Sales Register', 'Notice Reply', 'Fixed Assets'
    $exts = @('.pdf', '.pdf', '.pdf', '.xlsx', '.xlsx', '.xlsx', '.docx', '.docx', '.txt', '.csv', '.jpg', '.jpg', '.zip', '.xls', '.doc', '.png', '.msg', '.dat')
    $newFolders = 'Client ABC\GST Returns', 'Audit 2026\Working Papers', 'Client XYZ\Bank Statements', 'Payroll Dec\Slips',
        'Tax Notices\Replies', 'Vendor Files\Agreements', 'Month End\Reconciliations', 'Board Meeting\Minutes'
    $mal = U 0x0D15, 0x0D23, 0x0D15, 0x0D4D, 0x0D15          # kanakku
    $hin = U 0x092C, 0x093F, 0x0932                          # bil
    function NewName {
        $kind = $R.NextDouble()
        $b = Pick $bases; $e = Pick $exts
        $mon = Pick @('Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec')
        if ($kind -lt 0.60) { return "$b $mon $(RInt 1 999)$e" }
        if ($kind -lt 0.72) { return "$b  -  Copy ($(RInt 2 5))$e" }                     # spaces
        if ($kind -lt 0.82) { return "$b v$(RInt 1 3).$(RInt 0 9) final$e" }               # dots
        if ($kind -lt 0.88) { return "$mal $b $(RInt 1 99)$e" }                          # Malayalam
        if ($kind -lt 0.93) { return "$hin $b $(RInt 1 99)$e" }                          # Hindi
        if ($kind -lt 0.97) {                                                           # long ~120 chars
            $s = "$b $mon"; while ($s.Length -lt 110) { $s += ' ' + (Pick $bases) }
            return $s.Substring(0, 110) + " $(RInt 10 99)$e"
        }
        return "report.final.v$(RInt 1 9).$(RInt 1 9)$e"
    }
    function UniquePath([string]$dir, [string]$name) {
        $p = Join-Path $dir $name
        $stem = [IO.Path]::GetFileNameWithoutExtension($name); $ext = [IO.Path]::GetExtension($name)
        $i = 1
        while (Test-Path -LiteralPath $p) { $p = Join-Path $dir ("$stem ($i)$ext"); $i++ }
        $p
    }
    function NewSize {
        $x = $R.NextDouble()
        if ($x -lt 0.03) { return [long](RInt 1 5) * 1MB }
        [long](RInt 1 500) * 1KB
    }
    function Append-Bytes([string]$p, [byte[]]$b) {
        $fs = [IO.File]::Open($p, 'Append', 'Write')
        try { $fs.Write($b, 0, $b.Length) } finally { $fs.Dispose() }
    }

    # --- inventory
    $files = @(Get-ChildItem -LiteralPath $fyRoot -Recurse -File -Force)
    $startCount = $files.Count
    $startBytes = ($files | Measure-Object Length -Sum).Sum
    $over = ($startCount -gt $MaxFiles) -or ($startBytes -gt $PreferDeleteBytes)
    $dirs = @(Get-ChildItem -LiteralPath $fyRoot -Recurse -Directory -Force | % FullName)
    $pool = New-Object System.Collections.ArrayList
    foreach ($f in ($files | Sort-Object { $R.Next() })) { [void]$pool.Add($f.FullName) }
    function Take {
        while ($pool.Count -gt 0) {
            $p = $pool[0]; $pool.RemoveAt(0)
            if (Test-Path -LiteralPath $p -PathType Leaf) { return $p }
        }
        return $null
    }
    $n = @{ add = 0; replace = 0; sameTime = 0; append = 0; rename = 0; move = 0; dirRename = 0; delete = 0; dirDelete = 0 }

    # --- 1. add 3-15 files
    $newDir = $null
    if (Chance 0.25) {
        $rel = Pick $newFolders
        $newDir = Join-Path $fyRoot $rel
        if (-not (Test-Path -LiteralPath $newDir)) { New-Item -ItemType Directory -Force -LiteralPath $newDir | Out-Null; A 'MKDIR' $newDir 0 }
    }
    $addN = RInt 3 15
    if ($over) { $addN = 3 }
    for ($i = 0; $i -lt $addN; $i++) {
        if ($newDir -and (Chance 0.6)) { $d = $newDir }
        elseif ($dirs.Count -gt 0 -and (Chance 0.9)) { $d = Pick $dirs }
        else { $d = $fyRoot }
        $sz = NewSize; if ($over -and $sz -gt 200KB) { $sz = 100KB }
        if ($addedToday + $sz -gt $DailyAddLimit) { $sz = [Math]::Min($sz, 50KB) }
        if ($addedToday + $sz -gt $DailyAddLimit) { A 'SKIP-ADD' 'daily add limit reached' 0; break }
        $p = UniquePath $d (NewName)
        [IO.File]::WriteAllBytes($p, (RBytes $sz))
        [void]$created.Add($p); $n.add++; $addedToday += $sz
        A 'ADD' $p $sz
    }

    # --- 2. replace 1-6 existing files (new content)
    $sameTimeDone = $false
    $repN = RInt 1 6
    for ($i = 0; $i -lt $repN; $i++) {
        $p = Take; if (-not $p) { break }
        $fi = Get-Item -LiteralPath $p
        if ($fi.Length -gt 30MB) { continue }
        $oldTime = $fi.LastWriteTimeUtc
        $mode = $R.NextDouble()
        if (-not $sameTimeDone -and $i -eq 0 -and (Chance (1.0 / 12.0)) -and $fi.Length -gt 0) {
            # same size AND same LastWriteTime: AAM may legitimately miss this one
            [IO.File]::WriteAllBytes($p, (RBytes $fi.Length))
            (Get-Item -LiteralPath $p).LastWriteTimeUtc = $oldTime
            $sameTimeDone = $true; $n.sameTime++
            A 'SAME-SIZE-SAME-TIME-EDIT' $p $fi.Length
        } elseif ($mode -lt 0.30 -and $fi.Length -gt 0) {
            [IO.File]::WriteAllBytes($p, (RBytes $fi.Length)); $n.replace++       # same size, new time
            A 'REPLACE-same-size' $p $fi.Length
        } elseif ($mode -lt 0.40) {
            $sz = [long](RInt 1 500) * 1KB
            [IO.File]::WriteAllBytes($p, (RBytes $sz))
            (Get-Item -LiteralPath $p).LastWriteTimeUtc = $oldTime; $n.replace++  # new size, old time
            A 'REPLACE-new-size-kept-mtime' $p $sz
        } else {
            $sz = [long](RInt 1 500) * 1KB
            [IO.File]::WriteAllBytes($p, (RBytes $sz)); $n.replace++
            A 'REPLACE-new-size' $p $sz
        }
    }

    # --- 3. append to 1-4 files
    $apN = RInt 1 4
    for ($i = 0; $i -lt $apN; $i++) {
        $p = Take; if (-not $p) { break }
        $sz = [long](RInt 1 100) * 1KB
        Append-Bytes $p (RBytes $sz); $n.append++
        A 'APPEND' $p $sz
    }

    # --- 4. rename 0-3 files
    $rnN = RInt 0 3
    for ($i = 0; $i -lt $rnN; $i++) {
        $p = Take; if (-not $p) { break }
        $fi = Get-Item -LiteralPath $p
        $suffix = Pick @(' (renamed)', ' - checked', ' rev2', ' final')
        $new = UniquePath $fi.DirectoryName ($fi.BaseName + $suffix + $fi.Extension)
        Rename-Item -LiteralPath $p -NewName (Split-Path $new -Leaf)
        $ix = $created.IndexOf($p); if ($ix -ge 0) { $created[$ix] = $new }
        $n.rename++; A 'RENAME' "$p -> $new" $fi.Length
    }

    # --- 5. move 0-2 files to another subfolder
    $mvN = RInt 0 2
    $allDirs = @($dirs) + @(Get-ChildItem -LiteralPath $fyRoot -Recurse -Directory -Force | % FullName) | Select-Object -Unique
    for ($i = 0; $i -lt $mvN; $i++) {
        $p = Take; if (-not $p) { break }
        $fi = Get-Item -LiteralPath $p
        $cands = @($allDirs | ? { $_ -ne $fi.DirectoryName })
        if ($cands.Count -eq 0) { break }
        $d = Pick $cands
        $dest = UniquePath $d $fi.Name
        Move-Item -LiteralPath $p -Destination $dest
        $ix = $created.IndexOf($p); if ($ix -ge 0) { $created[$ix] = $dest }
        $n.move++; A 'MOVE' "$p -> $dest" $fi.Length
    }

    # --- 6. deletes 0-5 (daily budget, floor of MinFiles, prefer churn-created files when over bounds)
    $cur = @(Get-ChildItem -LiteralPath $fyRoot -Recurse -File -Force).Count
    $budget = [Math]::Min($DailyDeleteLimit - $deletedToday, $cur - $MinFiles)
    $delN = RInt 0 5; if ($over) { $delN = [Math]::Max($delN, 3) }
    $delN = [Math]::Min($delN, [Math]::Max(0, $budget))
    for ($i = 0; $i -lt $delN; $i++) {
        $p = $null
        if ($over -or (Chance 0.4)) {
            $cc = @($created | ? { Test-Path -LiteralPath $_ -PathType Leaf })
            if ($cc.Count -gt 0) { $p = Pick $cc }
        }
        if (-not $p) { $p = Take }
        if (-not $p) { break }
        $len = (Get-Item -LiteralPath $p).Length
        Remove-Item -LiteralPath $p -Force
        $created.Remove($p); $deletedToday++; $n.delete++
        A 'DELETE' $p $len
    }
    # rare: delete an empty or small folder (1 run in 10)
    if (Chance 0.10) {
        $small = @(Get-ChildItem -LiteralPath $fyRoot -Recurse -Directory -Force | ? {
            @(Get-ChildItem -LiteralPath $_.FullName -Recurse -Directory -Force).Count -eq 0 -and
            @(Get-ChildItem -LiteralPath $_.FullName -File -Force).Count -le 3 })
        if ($small.Count -gt 0) {
            $d = Pick $small
            $fc = @(Get-ChildItem -LiteralPath $d.FullName -File -Force).Count
            $cur2 = @(Get-ChildItem -LiteralPath $fyRoot -Recurse -File -Force).Count
            if (($deletedToday + $fc) -le $DailyDeleteLimit -and ($cur2 - $fc) -ge $MinFiles) {
                Remove-Item -LiteralPath $d.FullName -Recurse -Force
                $deletedToday += $fc; $n.dirDelete++
                A 'RMDIR' $d.FullName $fc
            }
        }
    }

    # --- 7. rename a folder (about 1 run in 7)
    if (Chance (1.0 / 7.0)) {
        $cand = @(Get-ChildItem -LiteralPath $fyRoot -Directory -Force)
        if ($cand.Count -gt 0) {
            $d = Pick $cand
            $newName = $d.Name + ' - Reviewed'
            if (-not (Test-Path -LiteralPath (Join-Path $fyRoot $newName))) {
                Rename-Item -LiteralPath $d.FullName -NewName $newName
                $old = $d.FullName; $new = Join-Path $fyRoot $newName
                for ($k = 0; $k -lt $created.Count; $k++) {
                    if ($created[$k].StartsWith($old + '\', [StringComparison]::OrdinalIgnoreCase)) { $created[$k] = $new + $created[$k].Substring($old.Length) }
                }
                $n.dirRename++; A 'RENAME-DIR' "$old -> $new" 0
            }
        }
    }

    SaveState
    $fin = @(Get-ChildItem -LiteralPath $fyRoot -Recurse -File -Force)
    $finBytes = ($fin | Measure-Object Length -Sum).Sum
    L ("SUMMARY fy=$fy add=$($n.add) replace=$($n.replace) same-size-same-time=$($n.sameTime) append=$($n.append) " +
        "rename=$($n.rename) move=$($n.move) rename-dir=$($n.dirRename) delete=$($n.delete) rmdir=$($n.dirDelete) " +
        "deleted-today=$deletedToday added-today-bytes=$addedToday files=$startCount->$($fin.Count) bytes=$startBytes->$finBytes over-bounds=$over")
} catch {
    L "ERROR $($_.Exception.Message) at line $($_.InvocationInfo.ScriptLineNumber)"
    exit 1
}
