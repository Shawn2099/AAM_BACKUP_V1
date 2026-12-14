# Test of "0 - CHECK THIS KIT.cmd" of a built AAM Support Kit. Build the kit for it with a FAKE gcloud:
#   .\tools\support_kit\make_fake_gcloud.ps1 -Out <dir>; .\tools\support_kit\build_kit.ps1 -Version <v> -TestGcloudDir <dir> -NoZip
# It copies the kit into a temp folder whose path has spaces, brackets and & and proves that the check:
#   - says NOT READY and names the TEST KIT (fake gcloud zip, test build of AAMCloudSetup.exe); it stays NOT READY when
#     only the marker is gone (the fake zip is not the pinned one); only with the test override of the pinned SHA256
#     (AAM_TEST_GCLOUD_SHA256, which only a test build reads) does it say KIT IS READY;
#   - catches a changed file (hash), a missing file, a lost SHA256SUMS.txt line, a changed AAMCloudSetup.exe (not started),
#     a changed or missing gcloud zip and an extra file in the gcloud folder (AAMCloudSetup.exe -check), leftover client
#     files (then CLEAN UP.cmd makes it READY again), an extra file, the "downloaded from the internet" mark, a start from
#     a network share, a ! in the kit path and a kit path that is too long;
#   - shows whether the Google tools are prepared on this PC (only a note: a missing or broken copy is prepared again).
# The prepared Google tools of this test go to a temp folder (LOCALAPPDATA and the fall-back folder are redirected).
#   .\tools\support_kit\check_kit_test.ps1 -Kit <kit folder>
param([Parameter(Mandatory = $true)][string]$Kit)
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent (Split-Path -Parent $here)
$fail = 0
function Check($name, $ok, $detail) { if ($ok) { "PASS  $name" } else { "FAIL  $name`n$detail"; $script:fail++ } }
$tmp = Join-Path $env:TEMP ("aam_checkkit_" + [guid]::NewGuid().ToString('N').Substring(0, 8))
$k = Join-Path $tmp "pen drive (E) & Co\AAM Support Kit (copy)"  # spaces, brackets and & (cmd runs text after an unquoted & as a command)
New-Item -ItemType Directory -Force (Split-Path $k) | Out-Null
Copy-Item -Recurse (Resolve-Path $Kit) $k
$checkName = "0 - CHECK THIS KIT.cmd"
$pin = @{}
foreach ($l in Get-Content (Join-Path $root "tools\cloudsetup\gcloud.pin")) { if ($l -match '^([a-z0-9]+)=(.+)$') { $pin[$Matches[1]] = $Matches[2].Trim() } }
$zipRel = "gcloud\" + [IO.Path]::GetFileName(([Uri]$pin['url']).AbsolutePath)
$old = @{ LOCALAPPDATA = $env:LOCALAPPDATA; SHA = $env:AAM_TEST_GCLOUD_SHA256; FB = $env:AAM_TEST_TOOLS_FALLBACK; TMP = $env:TMP; TEMP = $env:TEMP }
$env:LOCALAPPDATA = Join-Path $tmp "lad"
$env:AAM_TEST_TOOLS_FALLBACK = Join-Path $tmp "fb"
$env:AAM_TEST_GCLOUD_SHA256 = ""

function Run($dir) {
    $o = cmd /c "call `"$dir\$checkName`" /nopause" 2>&1
    return @{ Code = $LASTEXITCODE; Text = ($o -join "`n") }
}
$ready = "KIT IS READY"
try {
    # 1. the test kit as built: NOT READY (the marker, and -check refuses the fake zip: it is not the pinned one)
    $marker = "TEST KIT - NOT FOR A CLIENT.txt"
    if (-not (Test-Path -LiteralPath "$k\$marker")) { throw "Build the kit for this test with -TestGcloudDir (a fake gcloud)." }
    $r = Run $k
    Check "Test kit: NOT READY, names the TEST KIT, the test build and the fake zip" ($r.Code -eq 1 -and $r.Text -match 'This is a TEST KIT' -and $r.Text -match 'TEST build of AAMCloudSetup.exe' -and $r.Text -match 'gcloud zip: FAILED' -and $r.Text -match 'the pinned gcloud' -and $r.Text -notmatch $ready -and $r.Text -match '\[OK\] Every file matches SHA256SUMS.txt' -and $r.Text -match '\[OK\] All \d+ files of the kit are there') $r.Text

    # 2. marker gone: still NOT READY (the fake zip). Only the test override of the pinned SHA256 (read by a test build
    # only) makes it READY.
    Remove-Item -LiteralPath "$k\$marker"
    $r = Run $k
    Check "Marker gone, fake zip: still NOT READY" ($r.Code -eq 1 -and $r.Text -match '\[FAILED\] Cloud Setup check') $r.Text
    $env:AAM_TEST_GCLOUD_SHA256 = (Get-FileHash -LiteralPath "$k\$zipRel" -Algorithm SHA256).Hash.ToLower()
    $r = Run $k
    Check "With the test pin: KIT IS READY (exit 0), Google tools not prepared yet (a note)" ($r.Code -eq 0 -and $r.Text -match $ready -and $r.Text.Contains('Cloud Setup check: OK') -and $r.Text -match 'not prepared yet' -and $r.Text -match "gcloud zip is Google's gcloud") $r.Text

    Check "The kit path with & is shown whole (not run as a command)" ($r.Text.Contains("  $k\") -and $r.Text -notmatch 'is not recognized as an internal or external command') $r.Text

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
    # 5b. one changed letter in a file name in SHA256SUMS.txt (P312: that line was skipped, so the file was never checked)
    [IO.File]::WriteAllText($sums, $sumsOrig.Replace('Docs/README.html', 'Docs/README.htmk'))
    $r = Run $k
    Check "A changed name in SHA256SUMS.txt: NOT READY, names it" ($r.Code -eq 1 -and $r.Text.Contains('[CHANGED] SHA256SUMS.txt names Docs\README.htmk, which is not in the kit folder.') -and $r.Text -notmatch $ready) $r.Text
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
    Check "Leftover client files: [LEFTOVER] each, fix says CLEAN UP.cmd" ($r.Code -eq 1 -and ([regex]::Matches($r.Text, '\[LEFTOVER\]')).Count -eq 6 -and $r.Text.Contains("[LEFTOVER] $k\AAM Cloud values.txt") -and $r.Text -notmatch 'is not recognized as an internal' -and $r.Text -match 'run CLEAN UP.cmd' -and $r.Text -notmatch '\[EXTRA\]') $r.Text
    $null = cmd /c "echo Y| call `"$k\CLEAN UP.cmd`"" 2>&1
    $r = Run $k
    Check "After CLEAN UP.cmd: KIT IS READY again" ($r.Code -eq 0 -and $r.Text -match $ready) $r.Text

    # 8. an extra file that CLEAN UP does not delete
    [IO.File]::WriteAllText("$k\old.json", "{}")
    $r = Run $k
    Check "Extra file: [EXTRA], delete by hand" ($r.Code -eq 1 -and $r.Text.Contains('[EXTRA]') -and $r.Text -match 'Delete them by hand') $r.Text
    Remove-Item "$k\old.json"

    # 9. the gcloud zip: changed, missing, an extra file next to it
    $z = "$k\$zipRel"
    $zOrig = [IO.File]::ReadAllBytes($z)
    $zb = [byte[]]$zOrig.Clone(); $zb[$zb.Length / 2] = $zb[$zb.Length / 2] -bxor 1; [IO.File]::WriteAllBytes($z, $zb)
    $r = Run $k
    Check "Changed gcloud zip: [CHANGED] and Cloud Setup check FAILED" ($r.Code -eq 1 -and $r.Text.Contains("[CHANGED] $zipRel") -and $r.Text -match 'gcloud zip: FAILED' -and $r.Text -match '\[FAILED\] Cloud Setup check' -and $r.Text -match 'gcloud zip is missing or changed') $r.Text
    [IO.File]::WriteAllBytes($z, $zOrig)
    Move-Item -LiteralPath $z -Destination "$tmp\g.zip"
    $r = Run $k
    Check "Missing gcloud zip: [MISSING] and Cloud Setup check FAILED (is not there)" ($r.Code -eq 1 -and $r.Text.Contains("[MISSING] $zipRel") -and $r.Text -match 'is not there' -and $r.Text -match '\[FAILED\] Cloud Setup check') $r.Text
    Move-Item -LiteralPath "$tmp\g.zip" -Destination $z
    [IO.File]::WriteAllText("$k\gcloud\VERSION", "595.0.0")
    $r = Run $k
    Check "Extra file in the gcloud folder (a half unpack by hand): [EXTRA]" ($r.Code -eq 1 -and $r.Text -match '\[EXTRA\] The gcloud folder has 2 files') $r.Text
    Remove-Item -LiteralPath "$k\gcloud\VERSION"
    $r = Run $k
    Check "gcloud zip back: KIT IS READY" ($r.Code -eq 0 -and $r.Text -match $ready) $r.Text

    # 9b. the Google tools on this PC: prepared (note), broken (note, still READY), removed by CLEAN UP.cmd
    $o = & "$k\AAMCloudSetup.exe" -prepare-google-tools 2>&1
    Check "-prepare-google-tools from the kit folder: OK in %LOCALAPPDATA%\AAMCloudSetup" ($LASTEXITCODE -eq 0 -and ($o -join ' ') -match 'Google tools: OK in .*\\lad\\AAMCloudSetup\\gcloud-') ($o -join "`n")
    $r = Run $k
    Check "Prepared: the check says so, READY" ($r.Code -eq 0 -and $r.Text -match 'prepared and complete in' -and $r.Text -match $ready) $r.Text
    $gv = Get-ChildItem -LiteralPath "$env:LOCALAPPDATA\AAMCloudSetup" -Directory -Filter "gcloud-*" | Select-Object -First 1
    Remove-Item -LiteralPath (Join-Path $gv.FullName "LICENSE")
    $r = Run $k
    Check "Broken prepared copy: only a note, still READY" ($r.Code -eq 0 -and $r.Text -match 'is not complete' -and $r.Text -match 'prepares the tools again' -and $r.Text -match $ready) $r.Text
    $null = cmd /c "echo Y| call `"$k\CLEAN UP.cmd`"" 2>&1
    Check "CLEAN UP.cmd removes the prepared Google tools" (-not (Test-Path -LiteralPath "$env:LOCALAPPDATA\AAMCloudSetup")) ""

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

    # 13. a kit path longer than 150 characters (and one of 140 is accepted)
    $long = Join-Path $tmp ("long" + ("x" * (150 - $tmp.Length)) + "\kit")
    New-Item -ItemType Directory -Force $long | Out-Null
    Copy-Item -LiteralPath "$k\$checkName", "$k\SHA256SUMS.txt" -Destination $long
    $r = Run $long
    Check "A long kit path: NOT READY with the short-path fix" ($r.Code -eq 1 -and $r.Text -match 'longer than 150 characters' -and $r.Text -match 'short path') $r.Text
    $mid = Join-Path $tmp ("mid" + ("x" * (130 - $tmp.Length)) + "\kit")
    New-Item -ItemType Directory -Force $mid | Out-Null
    Copy-Item -LiteralPath "$k\$checkName", "$k\SHA256SUMS.txt" -Destination $mid
    $r = Run $mid
    Check "A kit path of about 135 characters: no path failure" ($r.Text -notmatch 'longer than 150 characters') $r.Text

    # 14. ^ and % in the kit path, started the way Explorer starts it (cmd /c ""<file>" ", no call: call itself doubles
    # ^). Before P312 a ^ made every SHA256 check pass without checking (the file "did not exist") and the Cloud Setup
    # check failed; a % hid the free space of the kit drive.
    $odd = Join-Path $tmp "odd a^b 50% off (x)\kit"
    New-Item -ItemType Directory -Force (Split-Path $odd) | Out-Null
    Copy-Item -Recurse -LiteralPath $k -Destination $odd
    function RunDirect($dir) {
        $psi = New-Object Diagnostics.ProcessStartInfo "cmd.exe", ("/d /c `"`"" + $dir + "\" + $checkName + "`" /nopause`"")
        $psi.UseShellExecute = $false; $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true
        $p = [Diagnostics.Process]::Start($psi); $so = $p.StandardOutput.ReadToEnd(); $se = $p.StandardError.ReadToEnd(); $p.WaitForExit()
        return @{ Code = $p.ExitCode; Text = ($so + $se) }
    }
    $r = RunDirect $odd
    Check "A kit path with ^ and %: KIT IS READY, free space of the kit drive read" ($r.Code -eq 0 -and $r.Text -match $ready -and $r.Text -match 'Cloud Setup check: OK' -and $r.Text -notmatch 'could not be read' -and $r.Text -notmatch 'cannot find the path') $r.Text
    $f = "$odd\Docs\FIELD_NAMES.html"; $b = [IO.File]::ReadAllBytes($f); $b[100] = $b[100] -bxor 1; [IO.File]::WriteAllBytes($f, $b)
    [IO.File]::WriteAllText("$odd\NAS\AAM NAS values.txt", "x")
    $r = RunDirect $odd
    Check "A kit path with ^ and %: a changed file and a leftover are still found" ($r.Code -eq 1 -and $r.Text.Contains('[CHANGED] Docs\FIELD_NAMES.html') -and $r.Text.Contains("[LEFTOVER] $odd\NAS\AAM NAS values.txt")) $r.Text
} finally {
    $env:LOCALAPPDATA = $old.LOCALAPPDATA; $env:AAM_TEST_GCLOUD_SHA256 = $old.SHA; $env:AAM_TEST_TOOLS_FALLBACK = $old.FB; $env:TMP = $old.TMP; $env:TEMP = $old.TEMP
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
if ($fail) { "FAILED: $fail"; exit 1 } else { "All CHECK THIS KIT checks passed."; exit 0 }
