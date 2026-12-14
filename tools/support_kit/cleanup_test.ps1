# Test of CLEAN UP.cmd of a built AAM Support Kit (tools\support_kit\build_kit.ps1). It copies the kit into a temp
# folder whose path has spaces and brackets, plants the per-client files and files that must stay, answers Y, and checks:
# every per-client file is deleted, the count is right, the folder "AAM Keys (keep safe)" outside the kit and the kit's
# own files stay, an answer N deletes nothing, an empty kit says "Nothing was found", and a start from a network share
# (UNC) stops with exit 3 and deletes nothing. It also removes the Google tools that AAM Cloud Setup prepared on this PC
# (AAMCloudSetup.exe -remove-google-tools; LOCALAPPDATA and the fall-back folder are redirected to a temp folder here).
#   .\tools\support_kit\cleanup_test.ps1 -Kit dist\AAM_Support_Kit_<version>
param([Parameter(Mandatory = $true)][string]$Kit)
$ErrorActionPreference = 'Stop'
$fail = 0
function Check($name, $ok, $detail) { if ($ok) { "PASS  $name" } else { "FAIL  $name  $detail"; $script:fail++ } }
function W($p) { [IO.File]::WriteAllText($p, "x") }
$root = Join-Path $env:TEMP ("aam_cleanup_" + [guid]::NewGuid().ToString('N').Substring(0, 8))
$pen = Join-Path $root "pen drive (E)"
$k = Join-Path $pen "AAM Support Kit (copy)"
New-Item -ItemType Directory -Force $pen | Out-Null
Copy-Item -Recurse (Resolve-Path $Kit) $k
$keys = Join-Path $pen "AAM Keys (keep safe)"
New-Item -ItemType Directory -Force $keys | Out-Null
W "$keys\sole-aam-key.json"
$oldLad = $env:LOCALAPPDATA; $oldFb = $env:AAM_TEST_TOOLS_FALLBACK
$env:LOCALAPPDATA = Join-Path $root "lad"; $env:AAM_TEST_TOOLS_FALLBACK = Join-Path $root "fb"
$tools = Join-Path $env:LOCALAPPDATA "AAMCloudSetup\gcloud-595.0.0\lib"
New-Item -ItemType Directory -Force $tools | Out-Null
W "$tools\gcloud.py"
function Run($dir, $answer) {
    $o = cmd /c "echo $answer| `"$dir\CLEAN UP.cmd`"" 2>&1
    return @{ Code = $LASTEXITCODE; Text = ($o -join "`n") }
}
$client = @("AAM NAS values.txt", "AAM Cloud values.txt", "NAS Prepare.log", "sole-aam-key.json", "sole-aam-setup-summary.txt", "AAM Cloud people.txt", "AAM Cloud Setup.log",
    "NAS\AAM NAS values.txt", "NAS\NAS Prepare.log", "NAS\other-aam-key.json", "NAS\sole-aam-setup-summary.txt")
foreach ($f in $client) { W (Join-Path $k $f) }
W "$k\notes.txt"

$r = Run $k "N"
Check "N deletes nothing" ($r.Code -eq 1 -and ($client | Where-Object { -not (Test-Path -LiteralPath (Join-Path $k $_)) }).Count -eq 0 -and (Test-Path -LiteralPath "$tools\gcloud.py")) $r.Text

$r = Run $k "Y"
$left = @($client | Where-Object { Test-Path -LiteralPath (Join-Path $k $_) })
Check "Y deletes every per-client file" ($r.Code -eq 0 -and $left.Count -eq 0) ("left: " + ($left -join ', ') + "`n" + $r.Text)
Check "Each delete is named with the kit path" (([regex]::Matches($r.Text, 'Deleted: ')).Count -eq $client.Count -and $r.Text.Contains("Deleted: $k\AAM Cloud values.txt")) $r.Text
Check "Y removes the prepared Google tools" (-not (Test-Path -LiteralPath (Join-Path $env:LOCALAPPDATA "AAMCloudSetup")) -and $r.Text -match 'The Google tools are removed from') $r.Text
Check "The keys folder outside the kit stays" (Test-Path -LiteralPath "$keys\sole-aam-key.json") ""
Check "Other files of the kit stay" ((Test-Path -LiteralPath "$k\notes.txt") -and (Test-Path -LiteralPath "$k\START HERE.html") -and (Test-Path -LiteralPath "$k\NAS\nas_common.cmd") -and (@(Get-ChildItem -LiteralPath "$k\gcloud" -Filter *.zip).Count -eq 1)) ""

$r = Run $k "Y"
Check "A second run says Nothing was found" ($r.Code -eq 0 -and $r.Text.Contains("Nothing was found") -and $r.Text -match 'nothing to remove') $r.Text

$unc = "\\localhost\" + $k.Substring(0, 1) + '$' + $k.Substring(2)
if (Test-Path -LiteralPath "$unc\CLEAN UP.cmd") {
    W "$k\AAM Cloud values.txt"
    $r = Run $unc "Y"
    Check "A start from a network share stops (exit 3) and deletes nothing" ($r.Code -eq 3 -and (Test-Path -LiteralPath "$k\AAM Cloud values.txt")) $r.Text
} else { "SKIP  UNC start: the admin share cannot be read as this user" }

# A start from a mapped network drive (a free letter mapped to the admin share of this drive), removed after.
$used = @(Get-PSDrive -PSProvider FileSystem | ForEach-Object { $_.Name.ToUpper() })
$free = @('R', 'S', 'T', 'U', 'V', 'W', 'X', 'Y') | Where-Object { $used -notcontains $_ } | Select-Object -First 1
$mapped = $false
if ($free) { $null = & net use "${free}:" ("\\localhost\" + $k.Substring(0, 1) + '$') 2>&1; $mapped = ($LASTEXITCODE -eq 0) }
if ($mapped) {
    try {
        W "$k\AAM Cloud values.txt"
        $r = Run ("${free}:" + $k.Substring(2)) "Y"
        Check "A start from a mapped network drive stops (exit 3) and deletes nothing" ($r.Code -eq 3 -and (Test-Path -LiteralPath "$k\AAM Cloud values.txt")) $r.Text
    } finally { $null = & net use "${free}:" /delete /y 2>&1 }
} else { "SKIP  mapped drive: net use of the admin share failed or no free letter" }

$env:LOCALAPPDATA = $oldLad; $env:AAM_TEST_TOOLS_FALLBACK = $oldFb
Remove-Item -Recurse -Force $root -ErrorAction SilentlyContinue
if ($fail) { "FAILED: $fail"; exit 1 } else { "All CLEAN UP checks passed."; exit 0 }
