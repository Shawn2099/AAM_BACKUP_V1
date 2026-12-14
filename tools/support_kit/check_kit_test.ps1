# Test of "0 - CHECK THIS KIT.cmd" of a built AAM Support Kit (build_kit.ps1 -AllowDummy with a dummy client is enough).
# It copies the kit into a temp folder whose path has spaces and brackets and proves that the check:
#   - says NOT READY and names the DUMMY sign-in ID of a test kit;
#   - says KIT IS READY for a kit whose AAMCloudSetup.exe has a real-shaped client ID (built here from a fake JSON in
#     temp, SHA256SUMS.txt line rewritten) - the only way to see READY without our real client;
#   - catches a changed file (hash), a missing file, a lost SHA256SUMS.txt line, a changed AAMCloudSetup.exe (not started),
#     leftover client files (then CLEAN UP.cmd makes it READY again), an extra file, a missing sign-in ID (a -NoEmbed exe
#     with its SHA256SUMS line rewritten, so only the sign-in check can fire), the "downloaded from the internet" mark,
#     a start from a network share, and a ! in the kit path.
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
function Build-CloudSetup($outDir, $json, [switch]$NoEmbed) {
    $cs = Join-Path $root "tools\cloudsetup\build.ps1"
    if ($NoEmbed) { & $cs -NoEmbed -OutDir $outDir | Out-Null } else { & $cs -OAuthClient $json -OutDir $outDir | Out-Null }
    return (Join-Path $outDir "AAMCloudSetup.exe")
}
$ready = "KIT IS READY"
try {
    # 1. the dummy test kit as built
    $r = Run $k
    Check "Dummy kit: NOT READY, names the DUMMY sign-in ID" ($r.Code -eq 1 -and $r.Text -match 'Sign-in ID: DUMMY' -and $r.Text -notmatch $ready -and $r.Text -match '\[OK\] Every file matches SHA256SUMS.txt') $r.Text

    # 2. a real-shaped client ID: READY (the fake JSON lives only in temp)
    $json = Join-Path $tmp "fake_client.json"
    '{"installed":{"client_id":"123456789012-abcdefghk3j9.apps.googleusercontent.com","client_secret":"GOCSPX-fake"}}' | Set-Content -Encoding ascii $json
    $realExe = Build-CloudSetup (Join-Path $tmp "real") $json
    Remove-Item $json
    $noExe = Build-CloudSetup (Join-Path $tmp "noembed") "" -NoEmbed
    $dummyExe = Join-Path $tmp "dummy.exe"
    Copy-Item "$k\AAMCloudSetup.exe" $dummyExe
    Copy-Item $realExe "$k\AAMCloudSetup.exe" -Force
    Set-SumLine $k "AAMCloudSetup.exe"
    $r = Run $k
    Check "Real-shaped client ID: KIT IS READY (exit 0)" ($r.Code -eq 0 -and $r.Text -match $ready -and $r.Text.Contains('[OK] Sign-in ID: built in (client id ends ...k3j9)')) $r.Text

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
    foreach ($p in @("AAM Cloud values.txt", "sole-aam-key.json", "NAS\AAM NAS values.txt", "NAS\NAS Prepare.log")) { [IO.File]::WriteAllText("$k\$p", "x") }
    $r = Run $k
    Check "Leftover client files: [LEFTOVER] each, fix says CLEAN UP.cmd" ($r.Code -eq 1 -and ([regex]::Matches($r.Text, '\[LEFTOVER\]')).Count -eq 4 -and $r.Text -match 'run CLEAN UP.cmd' -and $r.Text -notmatch '\[EXTRA\]') $r.Text
    $null = cmd /c "echo Y| call `"$k\CLEAN UP.cmd`"" 2>&1
    $r = Run $k
    Check "After CLEAN UP.cmd: KIT IS READY again" ($r.Code -eq 0 -and $r.Text -match $ready) $r.Text

    # 8. an extra file that CLEAN UP does not delete
    [IO.File]::WriteAllText("$k\oauth_client.json", "{}")
    $r = Run $k
    Check "Extra file: [EXTRA], delete by hand" ($r.Code -eq 1 -and $r.Text.Contains('[EXTRA]') -and $r.Text -match 'Delete them by hand') $r.Text
    Remove-Item "$k\oauth_client.json"

    # 9. no sign-in ID (hash line rewritten, so only the sign-in check can fire)
    Copy-Item $noExe "$k\AAMCloudSetup.exe" -Force
    Set-SumLine $k "AAMCloudSetup.exe"
    $r = Run $k
    Check "Missing sign-in ID: NOT READY, says missing, no hash problem" ($r.Code -eq 1 -and $r.Text -match 'Sign-in ID: missing' -and $r.Text -notmatch '\[CHANGED\]' -and $r.Text -match 'no real Google sign-in ID') $r.Text
    Copy-Item $realExe "$k\AAMCloudSetup.exe" -Force
    Set-SumLine $k "AAMCloudSetup.exe"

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

    # 12. a ! in the path
    $bang = Join-Path $tmp "kit!bang"
    Copy-Item -Recurse $k $bang
    $r = Run $bang
    Check "A ! in the path: stops at once with the fix" ($r.Code -eq 1 -and $r.Text -match 'has a ! in it' -and $r.Text -notmatch $ready) $r.Text
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
if ($fail) { "FAILED: $fail"; exit 1 } else { "All CHECK THIS KIT checks passed."; exit 0 }
