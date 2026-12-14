# Writes a manifest (relative path, size, SHA-256, LastWriteTime UTC) of the ACTIVE FY folder.
# Run ON THE BOX as SYSTEM at 21:40 by task AAMTrialManifest. Output: C:\v2trial\manifests\source_<yyyy-MM-dd><Suffix>.csv
# -Suffix '_manual' for hand runs, so the scheduled 21:40 file stays the real one.
param(
    [string]$Root = 'E:\v2trial_source',
    [string]$OutDir = 'C:\v2trial\manifests',
    [string]$Suffix = ''
)
$ErrorActionPreference = 'Stop'
try {
    New-Item -ItemType Directory -Force $OutDir | Out-Null
    $now = Get-Date
    $y = $now.Year; if ($now.Month -lt 4) { $y-- }
    $fy = 'FY{0:00}-{1:00}' -f ($y % 100), (($y + 1) % 100)
    $fyRoot = (Get-Item -LiteralPath (Join-Path $Root $fy)).FullName.TrimEnd('\')
    $out = Join-Path $OutDir ("source_{0}{1}.csv" -f $now.ToString('yyyy-MM-dd'), $Suffix)
    $rows = foreach ($f in (Get-ChildItem -LiteralPath $fyRoot -Recurse -File -Force)) {
        try { $h = (Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256).Hash } catch { $h = 'ERROR' }
        [pscustomobject]@{
            RelPath = $f.FullName.Substring($fyRoot.Length + 1)
            Size = $f.Length
            SHA256 = $h
            LastWriteUtc = $f.LastWriteTimeUtc.ToString('yyyy-MM-ddTHH:mm:ss.fffZ')
        }
    }
    $rows | Export-Csv -NoTypeInformation -Encoding UTF8 -LiteralPath $out
    "$($now.ToString('yyyy-MM-dd HH:mm:ss')) manifest $fy -> $out ($(@($rows).Count) files)" | Add-Content -Encoding UTF8 (Join-Path $OutDir 'manifest.log')
    "OK $out ($(@($rows).Count) files, FY $fy)"
} catch {
    "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) ERROR $($_.Exception.Message)" | Add-Content -Encoding UTF8 (Join-Path $OutDir 'manifest.log')
    exit 1
}
