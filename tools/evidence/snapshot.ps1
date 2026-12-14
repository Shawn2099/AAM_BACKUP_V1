<#
Fact snapshot of the source folder, the NAS folder and optionally a cloud folder. READ-ONLY on all roots.
No verdicts. PS 5.1 safe. Run before and after each trial test, into the test's evidence folder.

  .\snapshot.ps1 -Src D:\Data -Nas \\nas\share\AAM -Cloud E:\cloud_copy -Out C:\evidence\test1\after

Writes in -Out: src.csv, nas.csv, [nas_versions.csv], [cloud.csv] (relpath,size,mtime_utc,sha256),
summary.json (file count and bytes per place and top-level folder, diff counts) and diff.txt (500 lines per section).
Top-level folder _versions inside -Nas is listed as nas_versions and left out of nas.
#>
param(
    [Parameter(Mandatory = $true)][string]$Src,
    [Parameter(Mandatory = $true)][string]$Nas,
    [string]$Cloud = "",
    [Parameter(Mandatory = $true)][string]$Out,
    [string]$Day = ""
)
$ErrorActionPreference = "Continue"
$cap = 500
if (-not (Test-Path -LiteralPath $Out)) { New-Item -ItemType Directory -Path $Out | Out-Null }
$errLog = Join-Path $Out "snapshot_errors.log"

function Get-Top([string]$rel) {
    $i = $rel.IndexOf('/')
    if ($i -gt 0) { return $rel.Substring(0, $i) }
    return "(root)"
}

# returns a hashtable relpath -> object(size,mtime,sha), or $null when the root cannot be read
function Read-Place([string]$name, [string]$root, [string[]]$skipTop) {
    if (-not (Test-Path -LiteralPath $root)) { Add-Content -Path $errLog -Value "$name : root not found: $root"; return $null }
    $rootFull = (Get-Item -LiteralPath $root).FullName.TrimEnd('\')
    $map = @{}
    $files = Get-ChildItem -LiteralPath $rootFull -Recurse -File -Force -ErrorAction SilentlyContinue
    foreach ($f in $files) {
        $rel = $f.FullName.Substring($rootFull.Length).TrimStart('\').Replace('\', '/')
        if ($f.Name -eq ".AAM_TARGET_MOUNTED") { continue }
        $skip = $false
        foreach ($s in $skipTop) { if ($rel.ToLower().StartsWith($s.ToLower() + "/")) { $skip = $true } }
        if ($skip) { continue }
        $sha = ""
        try { $sha = (Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256 -ErrorAction Stop).Hash.ToLower() }
        catch { Add-Content -Path $errLog -Value "$name : cannot read $rel : $($_.Exception.Message)" }
        $map[$rel] = New-Object psobject -Property @{ Size = $f.Length; MTime = $f.LastWriteTimeUtc.ToString("yyyy-MM-ddTHH:mm:ssZ"); Sha = $sha }
    }
    return $map
}

function Write-Csv([string]$name, $map) {
    $lines = New-Object System.Collections.ArrayList
    [void]$lines.Add("relpath,size,mtime_utc,sha256")
    foreach ($k in ($map.Keys | Sort-Object { $_ } -CaseSensitive)) {
        $v = $map[$k]
        $q = '"' + $k.Replace('"', '""') + '"'
        [void]$lines.Add("$q,$($v.Size),$($v.MTime),$($v.Sha)")
    }
    Set-Content -Path (Join-Path $Out "$name.csv") -Value $lines -Encoding UTF8
}

function Get-Info($map) {
    $info = @{ files = 0; bytes = [int64]0; folders = @{} }
    if ($null -eq $map) { $info.status = "skipped_or_unreadable"; return $info }
    foreach ($k in $map.Keys) {
        $t = Get-Top $k
        $info.files++
        $info.bytes += $map[$k].Size
        if (-not $info.folders.ContainsKey($t)) { $info.folders[$t] = @{ files = 0; bytes = [int64]0 } }
        $info.folders[$t].files++
        $info.folders[$t].bytes += $map[$k].Size
    }
    return $info
}

function Compare-Place($srcMap, $tgtMap) {
    $srcTops = @{}
    foreach ($k in $srcMap.Keys) { $srcTops[(Get-Top $k)] = $true }
    $missing = New-Object System.Collections.ArrayList
    $differ = New-Object System.Collections.ArrayList
    $extra = New-Object System.Collections.ArrayList
    $extraTop = @{}
    foreach ($k in $tgtMap.Keys) {
        $t = Get-Top $k
        if (-not $srcTops.ContainsKey($t)) {
            if (-not $extraTop.ContainsKey($t)) { $extraTop[$t] = @{ files = 0; bytes = [int64]0 } }
            $extraTop[$t].files++
            $extraTop[$t].bytes += $tgtMap[$k].Size
        }
        elseif (-not $srcMap.ContainsKey($k)) { [void]$extra.Add($k) }
        elseif ($srcMap[$k].Sha -ne $tgtMap[$k].Sha) { [void]$differ.Add($k) }
    }
    foreach ($k in $srcMap.Keys) { if (-not $tgtMap.ContainsKey($k)) { [void]$missing.Add($k) } }
    return @{ missing = @($missing | Sort-Object); differ = @($differ | Sort-Object); extra = @($extra | Sort-Object); extraTop = $extraTop }
}

function Add-Section($sb, [string]$title, $items) {
    $items = @($items | Where-Object { $null -ne $_ })
    $n = $items.Count
    [void]$sb.AppendLine("== $title ($n) ==")
    $i = 0
    foreach ($it in $items) {
        if ($i -ge $cap) { [void]$sb.AppendLine("... $($n - $cap) more"); break }
        [void]$sb.AppendLine([string]$it)
        $i++
    }
    [void]$sb.AppendLine("")
}

$srcMap = Read-Place "src" $Src @()
$nasMap = Read-Place "nas" $Nas @("_versions")
$verRoot = Join-Path $Nas "_versions"
$verMap = $null
if (Test-Path -LiteralPath $verRoot) { $verMap = Read-Place "nas_versions" $verRoot @() }
$cloudMap = $null
if ($Cloud -ne "") { $cloudMap = Read-Place "cloud" $Cloud @() }

if ($null -ne $srcMap) { Write-Csv "src" $srcMap }
if ($null -ne $nasMap) { Write-Csv "nas" $nasMap }
if ($null -ne $verMap) { Write-Csv "nas_versions" $verMap }
if ($null -ne $cloudMap) { Write-Csv "cloud" $cloudMap }

$summary = @{
    day = $Day; at = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    places = @{ src = (Get-Info $srcMap); nas = (Get-Info $nasMap); nas_versions = (Get-Info $verMap); cloud = (Get-Info $cloudMap) }
    diff = @{}; extra_top_folders = @{}
}
$sb = New-Object System.Text.StringBuilder
if ($null -ne $srcMap) {
    foreach ($pair in @(@("nas", $nasMap), @("cloud", $cloudMap))) {
        $name = $pair[0]; $m = $pair[1]
        if ($null -eq $m) { continue }
        $d = Compare-Place $srcMap $m
        $summary.diff["missing_on_$name"] = @($d.missing).Count
        $summary.diff["differ_on_$name"] = @($d.differ).Count
        $summary.diff["extra_on_$name"] = @($d.extra).Count
        if ($d.extraTop.Count -gt 0) { $summary.extra_top_folders[$name] = $d.extraTop }
        Add-Section $sb "missing_on_$name" $d.missing
        Add-Section $sb "differ_on_$name" $d.differ
        Add-Section $sb "extra_on_$name" $d.extra
        $tops = @(); foreach ($k in $d.extraTop.Keys) { $tops += "$k ($($d.extraTop[$k].files) files, $($d.extraTop[$k].bytes) bytes)" }
        Add-Section $sb "extra_top_folders_on_$name" ($tops | Sort-Object)
    }
}
Set-Content -Path (Join-Path $Out "diff.txt") -Value $sb.ToString() -Encoding UTF8
($summary | ConvertTo-Json -Depth 6) | Set-Content -Path (Join-Path $Out "summary.json") -Encoding UTF8
"snapshot written to $Out"
