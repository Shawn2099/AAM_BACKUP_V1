# Test of "0 - CHECK THIS KIT.cmd" of a built AAM Support Kit. Build the kit for it with a FAKE gcloud:
#   .\tools\support_kit\make_fake_gcloud.ps1 -Out <dir>; .\tools\support_kit\build_kit.ps1 -Version <v> -TestGcloudDir <dir> -NoZip
# It copies the kit into a temp folder whose path has spaces and brackets and proves that the check:
#   - says NOT READY and names the TEST KIT (fake gcloud), and says KIT IS READY once the test marker is gone;
#   - catches a changed file (hash), a missing file, a lost SHA256SUMS.txt line, a changed AAMCloudSetup.exe (not started),
#     a missing or changed gcloud file and a missing gcloud folder (AAMCloudSetup.exe -check), leftover client files
#     (then CLEAN UP.cmd makes it READY again), an extra file, the "downloaded from the internet" mark, a start from a
#     network share, a ! in the kit path and a kit path that is too long.
#   .\tools\support_kit\check_kit_test.ps1 -Kit <kit folder>
param([Parameter(Mandatory = $true)][string]$Kit)
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent (Split-Path -Parent $here)
$fail = 0
function Check($name, $ok, $detail) { if ($ok) { "PASS  $name" } else { "FAIL  $name`n$detail"; $script:fail++ } }
$tmp = Join-Path $env:TEMP ("aam_checkkit_" + [guid]::NewGuid().ToString('N').Substring(0, 8))
$k = Join-Path $tmp "pen drive (E)\AAM Support Kit (copy)"
New-Item -ItemType Directory -Force (Split-Path $k) | Out-Null
Copy-Item -Recurse (Resolve-Path $Kit) $k
$checkName = "0 - CHECK THIS KIT.cmd"

function Run($dir) {
    $o = cmd /c "call `"$dir\$checkName`" /nopause" 2>&1
    return @{ Code = $LASTEXITCODE; Text = ($o -join "`n") }
}
function Set-SumLine($kitDir, $rel) {
    $sums = Join-Path $kitDir "SHA256SUMS.txt"
    $h = (Get-FileHash (Join-Path $kitDir $rel) -Algorithm SHA256).Hash.ToLower()
    $lines = ([IO.File]::ReadAllText($sums)).TrimEnd("`n").Split("`n") | ForEach-Object { if ($_.EndsWith(" *" + $rel.Replace('\', '/'))) { "$h *" + $rel.Replace('\', '/') } else { $_ } }
    [IO.File]::WriteAllText($sums, (($lines -join "`n") + "`n"))
}
$ready = "KIT IS READY"
try {
    # 1. the test kit as built: NOT READY (the marker, and -check refuses the FAKE list of gcloud files)
    $marker = "TEST KIT - NOT FOR A CLIENT.txt"
    if (-not (Test-Path -LiteralPath "$k\$marker")) { throw "Build the kit for this test with -TestGcloudDir (a fake gcloud)." }
    $r = Run $k
    Check "Test kit: NOT READY, names the TEST KIT and the FAKE gcloud list" ($r.Code -eq 1 -and $r.Text -match 'This is a TEST KIT' -and $r.Text -match 'version FAKE-' -and $r.Text -notmatch $ready -and $r.Text -match '\[OK\] Every file matches SHA256SUMS.txt' -and $r.Text -match '\[OK\] The gcloud folder has all') $r.Text

    # 2. made to look like a real kit (marker gone, the list says the pinned version, its SHA256SUMS line rewritten):
    # READY. Only this deliberate change of three things turns a test kit into READY.
    Remove-Item -LiteralPath "$k\$marker"
    $r = Run $k
    Check "Marker gone, FAKE list kept: still NOT READY" ($r.Code -eq 1 -and $r.Text -match '\[FAILED\] Cloud Setup check') $r.Text
    $gl = "$k\GCLOUD_FILES.txt"
    [IO.File]::WriteAllText($gl, ([IO.File]::ReadAllText($gl) -replace '(?m)^version FAKE-', 'version '))
    Set-SumLine $k "GCLOUD_FILES.txt"
    $r = Run $k
    Check "Looks like a real kit: KIT IS READY (exit 0)" ($r.Code -eq 0 -and $r.Text -match $ready -and $r.Text.Contains('Cloud Setup check: OK')) $r.Text

    # 3. a changed file
    $f = "$k\Docs\FIELD_NAMES.html"
    $orig = [IO.File]::ReadAllBytes($f)
    $b = [byte[]]$orig.Clone(); $b[100] = $b[100] -bxor 1; [IO.File]::WriteAllBytes($f, $b)
    $r = Run $k
    Check "Changed file: [CHANGED] names it, NOT READY" ($r.Code -eq 1 -and $r.Text.Contains('[CHANGED] Docs\FIELD_NAMES.html') -and $r.Text -match 'missing or changed') $r.Text
    [IO.File]::WriteAllBytes($f, $orig)

    # 4. a missing file
    Move-Item "$k\NAS\nas_net.vbs" "$tmp\nas_net.vbs"
    $r = Run $k
    Check "Missing file: [MISSING] names it, NOT READY" ($r.Code -eq 1 -and $r.Text.Contains('[MISSING] NAS\nas_net.vbs') -and $r.Text -match 'missing or changed') $r.Text
    Move-Item "$tmp\nas_net.vbs" "$k\NAS\nas_net.vbs"

    # 5. a lost line in SHA256SUMS.txt
    $sums = "$k\SHA256SUMS.txt"; $sumsOrig = [IO.File]::ReadAllText($sums)
    [IO.File]::WriteAllText($sums, (($sumsOrig.TrimEnd("`n").Split("`n") | Where-Object { $_ -notmatch 'README.html$' }) -join "`n") + "`n")
    $r = Run $k
    Check "Lost SHA256SUMS.txt line: NOT READY" ($r.Code -eq 1 -and $r.Text -match '\[CHANGED\] SHA256SUMS.txt has') $r.Text
    [IO.File]::WriteAllText($sums, $sumsOrig)

    # 6. a changed AAMCloudSetup.exe is not started
    $exeOrig = [IO.File]::ReadAllBytes("$k\AAMCloudSetup.exe")
    [IO.File]::WriteAllBytes("$k\AAMCloudSetup.exe", $exeOrig + [byte[]](0))
    $r = Run $k
    Check "Changed AAMCloudSetup.exe: [CHANGED] and not started" ($r.Code -eq 1 -and $r.Text.Contains('[CHANGED] AAMCloudSetup.exe') -and $r.Text -match 'is changed, so it is not started') $r.Text
    [IO.File]::WriteAllBytes("$k\AAMCloudSetup.exe", $exeOrig)

    # 7. leftover client files, then CLEAN UP.cmd
    foreach ($p in @("AAM Cloud values.txt", "sole-aam-key.json", "AAM Cloud people.txt", "AAM Cloud Setup.log", "NAS\AAM NAS values.txt", "NAS\NAS Prepare.log")) { [IO.File]::WriteAllText("$k\$p", "x") }
    $r = Run $k
    Check "Leftover client files: [LEFTOVER] each, fix says CLEAN UP.cmd" ($r.Code -eq 1 -and ([regex]::Matches($r.Text, '\[LEFTOVER\]')).Count -eq 6 -and $r.Text -match 'run CLEAN UP.cmd' -and $r.Text -notmatch '\[EXTRA\]') $r.Text
    $null = cmd /c "echo Y| call `"$k\CLEAN UP.cmd`"" 2>&1
    $r = Run $k
    Check "After CLEAN UP.cmd: KIT IS READY again" ($r.Code -eq 0 -and $r.Text -match $ready) $r.Text

    # 8. an extra file that CLEAN UP does not delete
    [IO.File]::WriteAllText("$k\old.json", "{}")
    $r = Run $k
    Check "Extra file: [EXTRA], delete by hand" ($r.Code -eq 1 -and $r.Text.Contains('[EXTRA]') -and $r.Text -match 'Delete them by hand') $r.Text
    Remove-Item "$k\old.json"

    # 9. gcloud: a changed file, a missing file, no gcloud folder (AAMCloudSetup.exe -check and the file count)
    $g = "$k\gcloud\lib\gcloud.py"
    $gOrig = [IO.File]::ReadAllBytes($g)
    [IO.File]::WriteAllBytes($g, $gOrig + [byte[]](35))
    $r = Run $k
    Check "Changed gcloud file: Cloud Setup check FAILED, names it" ($r.Code -eq 1 -and $r.Text -match 'changed or unreadable: gcloud\\lib\\gcloud.py' -and $r.Text -match '\[FAILED\] Cloud Setup check' -and $r.Text -match 'gcloud folder is not complete') $r.Text
    [IO.File]::WriteAllBytes($g, $gOrig)
    Move-Item "$k\gcloud\VERSION" "$tmp\VERSION"
    $r = Run $k
    Check "Missing gcloud file: count and Cloud Setup check FAILED" ($r.Code -eq 1 -and $r.Text -match '\[FAILED\] The gcloud folder has' -and $r.Text -match '\[FAILED\] Cloud Setup check') $r.Text
    Move-Item "$tmp\VERSION" "$k\gcloud\VERSION"
    Rename-Item "$k\gcloud" "gcloud.away"
    $r = Run $k
    Check "No gcloud folder: NOT READY, says it is not next to AAMCloudSetup.exe" ($r.Code -eq 1 -and $r.Text -match 'gcloud: NOT FOUND' -and $r.Text -match 'The gcloud folder has 0 files') $r.Text
    Rename-Item "$k\gcloud.away" "gcloud"
    $r = Run $k
    Check "gcloud back: KIT IS READY" ($r.Code -eq 0 -and $r.Text -match $ready) $r.Text

    # 10. Mark of the Web
    Set-Content -Path "$k\AAMCloudSetup.exe" -Stream Zone.Identifier -Value "[ZoneTransfer]`r`nZoneId=3"
    $r = Run $k
    Check "Zone.Identifier: [MARKED] and the Unblock fix" ($r.Code -eq 1 -and $r.Text.Contains('[MARKED] AAMCloudSetup.exe') -and $r.Text -match 'tick Unblock') $r.Text
    Remove-Item -Path "$k\AAMCloudSetup.exe" -Stream Zone.Identifier
    $r = Run $k
    Check "Mark removed: KIT IS READY" ($r.Code -eq 0 -and $r.Text -match $ready) $r.Text

    # 11. network share
    $unc = "\\localhost\" + $k.Substring(0, 1) + '$' + $k.Substring(2)
    if (Test-Path -LiteralPath "$unc\$checkName") {
        $r = Run $unc
        Check "Network share: NOT READY with the copy-to-local-disk fix" ($r.Code -eq 1 -and $r.Text -match 'network share or a mapped network drive') $r.Text
    } else { "SKIP  UNC start: the admin share cannot be read as this user" }

    # 12. a ! in the path (the check stops before it reads any other file: only the check file is copied)
    $bang = Join-Path $tmp "kit!bang"
    New-Item -ItemType Directory -Force $bang | Out-Null
    Copy-Item -LiteralPath "$k\$checkName" -Destination $bang
    $r = Run $bang
    Check "A ! in the path: stops at once with the fix" ($r.Code -eq 1 -and $r.Text -match 'has a ! in it' -and $r.Text -notmatch $ready) $r.Text

    # 13. a kit path longer than 100 characters (gcloud has deep folders)
    $long = Join-Path $tmp ("long" + ("x" * (100 - $tmp.Length)) + "\kit")
    New-Item -ItemType Directory -Force $long | Out-Null
    Copy-Item -LiteralPath "$k\$checkName", "$k\SHA256SUMS.txt" -Destination $long
    $r = Run $long
    Check "A long kit path: NOT READY with the short-path fix" ($r.Code -eq 1 -and $r.Text -match 'longer than 100 characters' -and $r.Text -match 'short path') $r.Text
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
if ($fail) { "FAILED: $fail"; exit 1 } else { "All CHECK THIS KIT checks passed."; exit 0 }
