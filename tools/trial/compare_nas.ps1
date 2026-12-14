# Daily proof that the NAS copy of the active FY folder matches the source manifest (run on the DEV PC).
# Copies C:\v2trial\manifests\source_<date><Suffix>.csv from the box, hashes the NAS FY mirror (never _versions),
# writes C:\aam_trial_evidence\nas_compare\compare_<date>.txt. Last line is PASS or FAIL.
# Same-size-same-time edits logged by the churn that day are an explained difference, reported separately.
# Default -Date is yesterday (the 21:40 manifest of the night that the 21:46 NAS backup copied).
param(
    [string]$Date = (Get-Date).AddDays(-1).ToString('yyyy-MM-dd'),
    [string]$Suffix = '',
    [string]$NasRoot = 'C:\AAM_NAS\v2trial',
    [string]$BoxHost = 'innoviztawinserver2016',
    [string]$OutDir = 'C:\aam_trial_evidence\nas_compare'
)
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force $OutDir | Out-Null
$work = Join-Path $env:TEMP "aam_compare_$Date$Suffix"
New-Item -ItemType Directory -Force $work | Out-Null
$report = Join-Path $OutDir "compare_$Date$Suffix.txt"
$lines = New-Object System.Collections.Generic.List[string]
function Rep([string]$m) { $lines.Add($m) }
try {
    $man = Join-Path $work "source_$Date$Suffix.csv"
    $clog = Join-Path $work 'random_churn.log'
    & scp -q "${BoxHost}:C:/v2trial/manifests/source_$Date$Suffix.csv" $man
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path $man)) { throw "could not fetch manifest source_$Date$Suffix.csv from the box" }
    $ErrorActionPreference = "Continue"; & scp -q "${BoxHost}:C:/v2trial/random_churn.log" $clog 2>$null; $ErrorActionPreference = "Stop"
    $src = @(Import-Csv -LiteralPath $man -Encoding UTF8)
    if ($src.Count -eq 0) { throw 'manifest is empty' }

    # FY folder name from the manifest date
    $d = [datetime]::ParseExact($Date, 'yyyy-MM-dd', $null)
    $y = $d.Year; if ($d.Month -lt 4) { $y-- }
    $fy = 'FY{0:00}-{1:00}' -f ($y % 100), (($y + 1) % 100)
    $nasFy = Join-Path $NasRoot $fy
    if (-not (Test-Path -LiteralPath $nasFy)) { throw "NAS folder missing: $nasFy" }
    $nasFull = (Get-Item -LiteralPath $nasFy).FullName.TrimEnd('\')

    $nas = @{}
    foreach ($f in (Get-ChildItem -LiteralPath $nasFull -Recurse -File -Force)) {
        $rel = $f.FullName.Substring($nasFull.Length + 1)
        if ($rel -match '^_versions\\') { continue }
        $nas[$rel.ToLowerInvariant()] = [pscustomobject]@{ Rel = $rel; Size = $f.Length; Path = $f.FullName }
    }
    $srcMap = @{}
    $excluded = @()
    foreach ($s in $src) {
        $leaf = Split-Path $s.RelPath -Leaf
        # AAM never backs these up by design (rclone OfficeTempExcludes)
        if ($leaf -like '~$*' -or $leaf -like '~WRL*.tmp' -or $leaf -ieq 'Thumbs.db' -or $leaf -ieq 'desktop.ini') { $excluded += $s.RelPath; continue }
        $srcMap[$s.RelPath.ToLowerInvariant()] = $s
    }

    # same-size-same-time edits logged that day (explained differences)
    $explained = @{}
    if (Test-Path $clog) {
        foreach ($l in (Get-Content -Encoding UTF8 -LiteralPath $clog)) {
            if ($l.StartsWith($Date) -and $l -match 'SAME-SIZE-SAME-TIME-EDIT \| (.+?) \| \d+') {
                $full = $Matches[1]
                $ix = $full.IndexOf("\$fy\", [StringComparison]::OrdinalIgnoreCase)
                if ($ix -ge 0) { $explained[$full.Substring($ix + $fy.Length + 2).ToLowerInvariant()] = $full }
            }
        }
    }

    $onlySrc = @(); $onlyNas = @(); $diff = @(); $expl = @(); $match = 0
    foreach ($k in $srcMap.Keys) {
        $s = $srcMap[$k]
        if (-not $nas.ContainsKey($k)) { $onlySrc += $s.RelPath; continue }
        $n = $nas[$k]
        $h = if ([long]$s.Size -ne $n.Size) { 'size' } else { (Get-FileHash -LiteralPath $n.Path -Algorithm SHA256).Hash }
        if ($h -eq $s.SHA256) { $match++ }
        elseif ($explained.ContainsKey($k)) { $expl += "$($s.RelPath) (source $($s.SHA256.Substring(0,12)) vs NAS $($h.Substring(0, [Math]::Min(12,$h.Length))))" }
        else { $diff += "$($s.RelPath) (source $($s.SHA256.Substring(0,12)) vs NAS $($h.Substring(0, [Math]::Min(12,$h.Length))))" }
    }
    foreach ($k in $nas.Keys) { if (-not $srcMap.ContainsKey($k)) { $onlyNas += $nas[$k].Rel } }

    Rep "NAS compare $Date$Suffix  FY=$fy  run=$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))"
    Rep "manifest=$man"
    Rep "source files: $($src.Count) (of which $($excluded.Count) excluded by design: ~$*, ~WRL*.tmp, Thumbs.db, desktop.ini)"; $excluded | Sort-Object | % { Rep "  X  $_" }
    Rep "NAS files (excl _versions): $($nas.Count)"
    Rep "identical: $match"
    Rep "only in source: $($onlySrc.Count)"; $onlySrc | Sort-Object | % { Rep "  S  $_" }
    Rep "only on NAS: $($onlyNas.Count)"; $onlyNas | Sort-Object | % { Rep "  N  $_" }
    Rep "different hash: $($diff.Count)"; $diff | Sort-Object | % { Rep "  D  $_" }
    Rep "explained same-size-same-time edits (not FAIL): $($expl.Count)"; $expl | Sort-Object | % { Rep "  E  $_" }
    $ok = ($onlySrc.Count -eq 0 -and $onlyNas.Count -eq 0 -and $diff.Count -eq 0)
    Rep $(if ($ok) { 'PASS' } else { 'FAIL' })
} catch {
    Rep "ERROR $($_.Exception.Message)"
    Rep 'FAIL'
} finally {
    $lines | Set-Content -Encoding UTF8 -LiteralPath $report
    $lines | % { Write-Host $_ }
}
if ($lines[$lines.Count - 1] -ne 'PASS') { exit 1 }
