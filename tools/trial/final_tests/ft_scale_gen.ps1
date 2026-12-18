# Test 3, step 1: generate the scale data set under E:\v2trial_source\FY26-27\ScaleTest (harmless random content):
#   20 files of 50 MB, 20,000 small files in 200 folders (ASCII, Malayalam and Hindi names), and 5 chains of nested
#   folders whose full paths are over 260 characters (made with the \\?\ prefix). Writes a manifest of what it made.
param([string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300', [int]$Small = 20000, [int]$BigCount = 20, [int]$BigMB = 50)
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Initialize-Evidence $Evid
$sd = Join-Path $Evid 'scale'; New-Item -ItemType Directory -Force $sd | Out-Null
$base = 'E:\v2trial_source\FY26-27\ScaleTest'
$ml = -join ([char[]](0x0D07, 0x0D7B, 0x0D35, 0x0D4B, 0x0D2F, 0x0D4D, 0x0D38, 0x0D4D))   # Malayalam: invoice word
$hi = -join ([char[]](0x091A, 0x093E, 0x0932, 0x093E, 0x0928))                           # Hindi: challan
$ml2 = -join ([char[]](0x0D36, 0x0D3E, 0x0D16))                                          # Malayalam: branch
$r = New-Object System.Random(777)
$sw = [Diagnostics.Stopwatch]::StartNew()
function ToLongPath([string]$p) { '\\?\' + $p }
[IO.Directory]::CreateDirectory((ToLongPath $base)) | Out-Null
# big files
[IO.Directory]::CreateDirectory((ToLongPath "$base\Big")) | Out-Null
$buf = New-Object byte[] (1MB)
for ($i = 1; $i -le $BigCount; $i++) {
    $fs = [IO.File]::Create((ToLongPath ("$base\Big\Big_{0:D2}.bin" -f $i)))
    for ($m = 0; $m -lt $BigMB; $m++) { $r.NextBytes($buf); $fs.Write($buf, 0, $buf.Length) }
    $fs.Close()
}
Write-Log "big files done $([int]$sw.Elapsed.TotalSeconds) s" 'scale_gen.txt'
# small files
$perDir = [int]($Small / 200); $n = 0
for ($d = 1; $d -le 200; $d++) {
    $dn = switch ($d % 3) { 0 { "Client_{0:D3}" -f $d } 1 { "$ml {0:D3}" -f $d } 2 { "$hi {0:D3}" -f $d } }
    $dir = "$base\Small\$dn"
    [IO.Directory]::CreateDirectory((ToLongPath $dir)) | Out-Null
    for ($k = 1; $k -le $perDir; $k++) {
        $n++
        $name = switch ($k % 4) { 0 { "Entry_{0:D5}.txt" -f $n } 1 { "$ml {0:D5}.txt" -f $n } 2 { "$hi {0:D5}.csv" -f $n } 3 { "Doc {0:D5} $ml2.docx" -f $n } }
        $len = $r.Next(500, 3000)
        $b = New-Object byte[] $len; $r.NextBytes($b)
        [IO.File]::WriteAllBytes((ToLongPath "$dir\$name"), $b)
    }
}
Write-Log "small files done: $n, $([int]$sw.Elapsed.TotalSeconds) s" 'scale_gen.txt'
# deep paths: 5 chains, each chain path over 260 characters
$deepMax = 0
for ($c = 1; $c -le 5; $c++) {
    $p = "$base\Deep\Chain_$c"
    for ($lv = 1; $lv -le 8; $lv++) { $p += "\Level_{0}_{1}_{2}_long_folder_name_to_make_the_path_deep" -f $lv, $ml2, $c }
    [IO.Directory]::CreateDirectory((ToLongPath $p)) | Out-Null
    for ($k = 1; $k -le 20; $k++) { $b = New-Object byte[] ($r.Next(500, 3000)); $r.NextBytes($b); [IO.File]::WriteAllBytes((ToLongPath "$p\Deep_file_$k $hi.dat"), $b) }
    if ($p.Length -gt $deepMax) { $deepMax = $p.Length }
}
$t = Get-TreeSize $base
$info = "scale data: $($t.Files) files, $([math]::Round($t.Bytes/1MB,1)) MB; longest folder path $deepMax chars (+ file name); generated in $([int]$sw.Elapsed.TotalSeconds) s"
Write-Log $info 'scale_gen.txt'
# manifest: relative path, size (hashes are taken in the compare step)
Get-ChildItem -LiteralPath (ToLongPath $base) -Recurse -File | ForEach-Object { '{0}|{1}' -f $_.FullName.Substring(4 + $base.Length), $_.Length } | Sort-Object | Set-Content (Join-Path $sd 'scale_manifest.txt') -Encoding UTF8
$info
