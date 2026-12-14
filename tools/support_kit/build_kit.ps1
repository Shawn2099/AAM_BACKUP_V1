# Builds the AAM Support Kit: dist\AAM_Support_Kit_<version>\ (and a .zip).
#   .\tools\support_kit\build_kit.ps1 -Version 2.1.2 [-SetupExe <exe>] [-GcloudZip <zip>] [-NoZip] [-TestGcloudDir <dir>]
# The kit holds: the installer, AAMCloudSetup.exe, the gcloud folder (Google's own command line tool, P309), the NAS
# folder (the NAS files), START HERE.html, the hand-over documents as offline HTML, two double-click launchers,
# CLEAN UP.cmd, 0 - CHECK THIS KIT.cmd, GCLOUD_FILES.txt (SHA256 of every gcloud file) and SHA256SUMS.txt.
# gcloud: the Windows x86_64 zip with bundled Python, pinned by version and SHA256 in tools\cloudsetup\gcloud.pin.
# The build downloads it once into tools\support_kit\gcloud_cache\ (not in git), checks the SHA256 every time and
# unpacks it into the kit's gcloud folder. -GcloudZip <zip> uses a copy you already have (the SHA256 must match).
# -TestGcloudDir <dir> uses a small FAKE gcloud (tools\support_kit\make_fake_gcloud.ps1) for the kit tests: such a kit
# is a TEST KIT (START HERE says so, it holds "TEST KIT - NOT FOR A CLIENT.txt" and 0 - CHECK THIS KIT.cmd says NOT
# READY). A real build never takes a folder: only the pinned zip.
# Needs: the installer already built (tools\build.ps1 -Version <v> -Installer), Go, and the internet once (gcloud).
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$SetupExe = "",
    [string]$OutRoot = "",
    [string]$GcloudZip = "",
    [string]$TestGcloudDir = "",
    [switch]$NoZip
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent (Split-Path -Parent $here)
if (-not $OutRoot) { $OutRoot = Join-Path $root "dist" }
if (-not $SetupExe) { $SetupExe = Join-Path $root "dist\AAMBackupSetup-$Version.exe" }
. (Join-Path $here "md2html.ps1")
Add-Type -AssemblyName System.IO.Compression.FileSystem

if (-not (Test-Path $SetupExe)) {
    throw "Installer not found: $SetupExe`nBuild it first: tools\build.ps1 -Version $Version -Installer"
}
# The gcloud pin (one source with AAMCloudSetup.exe, which has the same file built in)
$pin = @{}
foreach ($l in Get-Content (Join-Path $root "tools\cloudsetup\gcloud.pin")) { if ($l -match '^([a-z0-9]+)=(.+)$') { $pin[$Matches[1]] = $Matches[2].Trim() } }
foreach ($k in 'version', 'url', 'sha256', 'bytes') { if (-not $pin[$k]) { throw "tools\cloudsetup\gcloud.pin has no $k" } }
$testKit = [bool]$TestGcloudDir
if ($testKit -and $GcloudZip) { throw "Give -GcloudZip or -TestGcloudDir, not both." }

function Get-Sha256Hex([string]$path) {
    $sha = [Security.Cryptography.SHA256]::Create()
    $fs = [IO.File]::OpenRead($path)
    try { return ([BitConverter]::ToString($sha.ComputeHash($fs))).Replace('-', '').ToLower() } finally { $fs.Dispose(); $sha.Dispose() }
}

# The pinned gcloud zip: the cache, a given copy, or a download. Its SHA256 is checked on every build.
function Get-GcloudZip {
    $cache = Join-Path $here "gcloud_cache"
    New-Item -ItemType Directory -Force -Path $cache | Out-Null
    $name = [IO.Path]::GetFileName(([Uri]$pin['url']).AbsolutePath)
    $zip = Join-Path $cache $name
    if ($GcloudZip) {
        if ((Get-Sha256Hex $GcloudZip) -ne $pin['sha256']) { throw "$GcloudZip is not the pinned gcloud $($pin['version']) (SHA256 differs)." }
        Copy-Item -LiteralPath $GcloudZip -Destination $zip -Force
    }
    if ((Test-Path -LiteralPath $zip) -and (Get-Sha256Hex $zip) -ne $pin['sha256']) {
        Write-Warning "The cached gcloud zip has a wrong SHA256: downloading it again."
        Remove-Item -LiteralPath $zip -Force
    }
    if (-not (Test-Path -LiteralPath $zip)) {
        "Downloading gcloud $($pin['version']) ($([math]::Round([int64]$pin['bytes'] / 1MB)) MB) once: $($pin['url'])"
        $part = "$zip.part"
        if (Test-Path -LiteralPath $part) { Remove-Item -LiteralPath $part -Force }
        [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
        Invoke-WebRequest -UseBasicParsing -Uri $pin['url'] -OutFile $part
        $got = Get-Sha256Hex $part
        if ($got -ne $pin['sha256']) { Remove-Item -LiteralPath $part -Force; throw "The downloaded gcloud zip has SHA256 $got, the pin says $($pin['sha256']). Not used." }
        Move-Item -LiteralPath $part -Destination $zip
    }
    if ((Get-Item -LiteralPath $zip).Length -ne [int64]$pin['bytes']) { throw "The gcloud zip has the right SHA256 but not the pinned size: check gcloud.pin." }
    return $zip
}

$kit = Join-Path $OutRoot "AAM_Support_Kit_$Version"
$full = [IO.Path]::GetFullPath($kit)
if (-not $full.StartsWith([IO.Path]::GetFullPath($OutRoot), [StringComparison]::OrdinalIgnoreCase)) { throw "Bad kit folder $full" }
if (Test-Path $kit) { Remove-Item -Recurse -Force $kit }
New-Item -ItemType Directory -Force -Path $kit, (Join-Path $kit "NAS"), (Join-Path $kit "Docs") | Out-Null

# 1 installer
$setupName = "AAMBackupSetup-$Version.exe"
Copy-Item $SetupExe (Join-Path $kit $setupName)

# 2 Cloud Setup (no sign-in ID built in: it signs in through gcloud)
& (Join-Path $root "tools\cloudsetup\build.ps1") -OutDir $kit
if (-not (Test-Path (Join-Path $kit "AAMCloudSetup.exe"))) { throw "AAMCloudSetup.exe was not built" }

# 2b gcloud: unpacked flat into the gcloud folder (no google-cloud-sdk folder in between)
$gdir = Join-Path $kit "gcloud"
if ($testKit) {
    if (-not (Test-Path -LiteralPath (Join-Path $TestGcloudDir "lib\gcloud.py"))) { throw "$TestGcloudDir is not a (fake) gcloud folder: make one with tools\support_kit\make_fake_gcloud.ps1" }
    Write-Warning "TEST KIT: the gcloud folder is a FAKE ($TestGcloudDir). Never take this kit to a client."
    Copy-Item -Recurse -LiteralPath $TestGcloudDir -Destination $gdir
    [IO.File]::WriteAllText((Join-Path $kit "TEST KIT - NOT FOR A CLIENT.txt"), "This kit was built with a FAKE gcloud for tests (build_kit.ps1 -TestGcloudDir). AAM Cloud Setup cannot work with it. Never take this kit to a client.`r`n", [Text.Encoding]::ASCII)
} else {
    $zip = Get-GcloudZip
    $stage = Join-Path $OutRoot ("gcloud_unpack_" + [guid]::NewGuid().ToString('N').Substring(0, 8))
    try {
        "Unpacking gcloud $($pin['version']) ..."
        [IO.Compression.ZipFile]::ExtractToDirectory($zip, $stage)
        $top = @(Get-ChildItem -LiteralPath $stage)
        if ($top.Count -ne 1 -or $top[0].Name -ne 'google-cloud-sdk') { throw "The gcloud zip does not have the one folder google-cloud-sdk at the top." }
        Move-Item -LiteralPath $top[0].FullName -Destination $gdir
    } finally { if (Test-Path -LiteralPath $stage) { Remove-Item -Recurse -Force -LiteralPath $stage } }
    $v = (Get-Content -LiteralPath (Join-Path $gdir "VERSION") -TotalCount 1).Trim()
    if ($v -ne $pin['version']) { throw "The gcloud folder says version $v, the pin says $($pin['version'])." }
}
# GCLOUD_FILES.txt: the SHA256 of every gcloud file. SHA256SUMS.txt has the hash of this list (not 34,000 lines), and
# AAMCloudSetup.exe -check (in 0 - CHECK THIS KIT.cmd) checks every gcloud file against it.
"Hashing the gcloud files ..."
$gfull = [IO.Path]::GetFullPath($gdir)
$gfiles = @(Get-ChildItem -LiteralPath $gdir -Recurse -File -Force | Sort-Object FullName)
$gbytes = [int64]0
$gsb = New-Object Text.StringBuilder
[void]$gsb.Append("# The files of the gcloud folder and their SHA256. Made by build_kit.ps1. AAMCloudSetup.exe -check uses it.`n")
[void]$gsb.Append("version $(if ($testKit) { 'FAKE-' })$((Get-Content -LiteralPath (Join-Path $gdir 'VERSION') -TotalCount 1).Trim())`n")
[void]$gsb.Append("files $($gfiles.Count)`n")
$lines = New-Object Text.StringBuilder
foreach ($f in $gfiles) {
    $gbytes += $f.Length
    [void]$lines.Append((Get-Sha256Hex $f.FullName) + "  " + $f.FullName.Substring($gfull.Length + 1) + "`n")
}
[void]$gsb.Append("bytes $gbytes`n").Append($lines.ToString())
[IO.File]::WriteAllText((Join-Path $kit "GCLOUD_FILES.txt"), $gsb.ToString(), (New-Object Text.UTF8Encoding($false)))
$gnote = @"
The folder "gcloud" holds the Google Cloud CLI (gcloud) version $($pin['version']) for Windows x86_64 with bundled Python,
unchanged, from $($pin['url'])
(SHA256 $($pin['sha256'])).
AAM Cloud Setup uses it to sign in to Google and to make the cloud storage. It is Google's program, not ours.
Copyright Google LLC. Licence: Apache License 2.0 (see gcloud\LICENSE; parts have their own licence files in the folder).
"@
[IO.File]::WriteAllText((Join-Path $kit "gcloud - licence note.txt"), ($gnote -replace "`r?`n", "`r`n") + "`r`n", [Text.Encoding]::ASCII)
"gcloud: $($gfiles.Count) files, $([math]::Round($gbytes / 1MB)) MB"

# 2c the gate: AAMCloudSetup.exe -check (the same check as 0 - CHECK THIS KIT.cmd): gcloud found, the pinned version,
# every file against GCLOUD_FILES.txt, and gcloud starts (gcloud version, no sign-in, no change outside a temp folder).
$chk = & (Join-Path $kit "AAMCloudSetup.exe") -check
$chkRC = $LASTEXITCODE
$chk | ForEach-Object { "  $_" }
if ($chkRC -ne 0 -and -not $testKit) {
    Remove-Item -Recurse -Force $kit
    throw "AAMCloudSetup.exe -check FAILED (above). The kit was NOT built."
}
# The site problem card must be what the sources make (one source for every error text).
$cardOut = & (Join-Path $here "make_problem_card.ps1") -CloudSetupExe (Join-Path $kit "AAMCloudSetup.exe") -Check
if ($LASTEXITCODE -ne 0) { Remove-Item -Recurse -Force $kit; throw ($cardOut -join "`n") }

# 3 NAS folder: an EXPLICIT list of files (never a wildcard copy). A log or a values file of an earlier test or client
# in the source folder must never get into a kit, so the build also fails when one is there.
$nasSrc = Join-Path $root "v2\installer\tools\nas"
$nasFiles = @(
    "NAS - Windows 10 and 11.cmd",
    "NAS - Windows 7 and 8.cmd",
    "NAS - Windows Server 2008 and 2008 R2.cmd",
    "NAS - Windows Server 2012 to 2022.cmd",
    "nas_common.cmd",
    "nas_net.vbs",
    "README - Which file do I run.txt"
)
foreach ($f in $nasFiles) {
    if (-not (Test-Path -LiteralPath (Join-Path $nasSrc $f))) { throw "The NAS file is missing in ${nasSrc}: $f" }
}
$strayNas = @(Get-ChildItem -LiteralPath $nasSrc -Recurse -File | Where-Object { $_.Name -like "*.log" -or $_.Name -like "*values.txt" -or $_.Name -like "*-aam-setup-summary.txt" })
if ($strayNas.Count) { throw "Stray file(s) in ${nasSrc}: $($strayNas.FullName -join ', '). Delete them (a log or a values file holds the names of a client) and build again." }
foreach ($f in $nasFiles) { Copy-Item -LiteralPath (Join-Path $nasSrc $f) -Destination (Join-Path $kit "NAS") }

# 4 launchers (plain batch files)
$l1 = "@echo off`r`ntitle AAM Cloud Setup`r`ncd /d `"%~dp0`"`r`nAAMCloudSetup.exe`r`necho.`r`npause`r`n"
[IO.File]::WriteAllText((Join-Path $kit "1 - Run AAM Cloud Setup.cmd"), $l1, [Text.Encoding]::ASCII)
$l3 = "@echo off`r`ntitle Install AAM Backup`r`ncd /d `"%~dp0`"`r`nstart `"`" /wait `"$setupName`"`r`n"
[IO.File]::WriteAllText((Join-Path $kit "3 - Install AAM Backup.cmd"), $l3, [Text.Encoding]::ASCII)

# 4b CLEAN UP.cmd: after the install it deletes the per-client files (the values files, the key file, the setup summary,
# the NAS log, the Cloud Setup log and people list) from the kit folder and its NAS folder, and clears the clipboard, after asking Y/N. It names exactly those
# files, always with the full path of its own folder, and checks each delete. It refuses to run from a network share or a
# mapped network drive (like the NAS files). It never touches the folder "AAM Keys (keep safe)" on the pen drive, which
# is outside the kit folder. Test: tools\support_kit\cleanup_test.ps1.
$cl = @(
    '@echo off',
    'setlocal',
    'title Clean up the AAM Support Kit',
    'set "KIT=%~dp0"',
    'if "%KIT:~0,2%"=="\\" goto :network',
    'net use "%~d0" >nul 2>&1',
    'if not errorlevel 1 goto :network',
    'pushd "%~dp0" || goto :nofolder',
    'echo This deletes these files from this kit folder and from its NAS folder:',
    'echo   AAM NAS values.txt, AAM Cloud values.txt, the key file (*-aam-key*.json),',
    'echo   the setup summary (*-aam-setup-summary.txt), NAS Prepare.log,',
    'echo   AAM Cloud people.txt, AAM Cloud Setup.log',
    'echo Kit folder: %~dp0',
    'echo It also clears the clipboard.',
    'echo Do it after the install. Do the same in the kit folder on the pen drive if you copied the kit there.',
    'echo It does not touch the folder "AAM Keys (keep safe)" on the pen drive (outside the kit folder).',
    'echo Keep the backup copy of the key file only in that folder.',
    'echo.',
    'set "ANS="',
    'set /p "ANS=Delete these files now? (Y/N): "',
    'if /i not "%ANS%"=="Y" goto :no',
    'set /a N=0',
    'set /a BAD=0',
    'for %%f in ("AAM NAS values.txt" "AAM Cloud values.txt" "NAS Prepare.log" "AAM Cloud people.txt" "AAM Cloud Setup.log" "*-aam-key*.json" "*-aam-setup-summary.txt" "NAS\AAM NAS values.txt" "NAS\NAS Prepare.log" "NAS\*-aam-key*.json" "NAS\*-aam-setup-summary.txt") do (',
    '    for %%g in ("%~dp0%%~f") do (',
    '        if exist "%%~g" (',
    '            del /f /q "%%~g" >nul 2>&1',
    '            if exist "%%~g" (',
    '                echo NOT deleted: %%~g',
    '                set /a BAD+=1',
    '            ) else (',
    '                echo Deleted: %%~g',
    '                set /a N+=1',
    '            )',
    '        )',
    '    )',
    ')',
    'if %N%==0 if %BAD%==0 echo Nothing was found. No file was deleted.',
    'cmd /c "echo off | clip"',
    'echo The clipboard is cleared.',
    'popd',
    'if not %BAD%==0 goto :failed',
    'echo Done.',
    'pause',
    'exit /b 0',
    ':failed',
    'echo %BAD% file(s) could not be deleted. Close the programs that use them, then run CLEAN UP.cmd again.',
    'pause',
    'exit /b 2',
    ':no',
    'echo Nothing was deleted.',
    'pause',
    'exit /b 1',
    ':network',
    'echo This file runs from a network share or a network drive. Nothing was deleted.',
    'echo Run CLEAN UP.cmd in the kit folder on this PC''s disk or on the pen drive.',
    'pause',
    'exit /b 3',
    ':nofolder',
    'echo The kit folder %~dp0 cannot be opened. Nothing was deleted.',
    'pause',
    'exit /b 1'
) -join "`r`n"
[IO.File]::WriteAllText((Join-Path $kit "CLEAN UP.cmd"), $cl + "`r`n", [Text.Encoding]::ASCII)

# 5 documents as offline HTML
$css = Get-Content -Raw -Path (Join-Path $here "kit.css")
foreach ($md in Get-ChildItem (Join-Path $root "docs\handover") -Filter *.md) {
    $text = Get-Content -Raw -Encoding UTF8 -Path $md.FullName
    $title = [IO.Path]::GetFileNameWithoutExtension($md.Name).Replace('_', ' ')
    $htmlDoc = ConvertTo-AamHtml -Markdown $text -Title $title -HomeLink "../START HERE.html" -Css $css
    [IO.File]::WriteAllText((Join-Path $kit ("Docs\" + [IO.Path]::GetFileNameWithoutExtension($md.Name) + ".html")), $htmlDoc, (New-Object Text.UTF8Encoding($false)))
}

# 6 START HERE.html (the Cloud Setup problem table comes from the program itself, so there is one list)
$rows = & (Join-Path $kit "AAMCloudSetup.exe") -problems -html
if ($LASTEXITCODE -ne 0 -or -not $rows) { throw "AAMCloudSetup.exe -problems failed" }
# The field-name table is the table of docs\handover\FIELD_NAMES.md (one source), as HTML rows.
$fnLines = Get-Content -Encoding UTF8 -Path (Join-Path $root "docs\handover\FIELD_NAMES.md") | Where-Object { $_ -match '^\|' }
$fnRows = New-Object Collections.Generic.List[string]
$first = $true
foreach ($l in $fnLines) {
    $cells = $l.Trim().Trim('|').Split('|') | ForEach-Object { [Net.WebUtility]::HtmlEncode($_.Trim()).Replace('&#39;', "'") }
    if ($cells[0] -match '^-+$') { continue }
    $tag = if ($first) { 'th' } else { 'td' }
    $fnRows.Add("<tr>" + (($cells | ForEach-Object { "<$tag>$_</$tag>" }) -join '') + "</tr>")
    $first = $false
}
if ($fnRows.Count -lt 15) { throw "FIELD_NAMES.md has no field table" }
$fieldTable = "<table>`n" + ($fnRows -join "`n") + "`n</table>"
$tpl = Get-Content -Raw -Encoding UTF8 -Path (Join-Path $here "START_HERE.template.html")
$testBanner = ''
if ($testKit) { $testBanner = '<p class="note" style="background:#fde2e2;border-left-color:#c62828;font-size:20px"><strong>TEST KIT: the gcloud folder in this kit is a fake for tests. AAM Cloud Setup cannot sign in to Google. Never take this kit to a client.</strong></p>' }
$start = $tpl.Replace('{{TESTKIT}}', $testBanner).Replace('{{CSS}}', $css).Replace('{{VERSION}}', $Version).Replace('{{DATE}}', (Get-Date -Format 'yyyy-MM-dd')).Replace('{{FIELD_TABLE}}', $fieldTable).Replace('{{CLOUD_PROBLEMS}}', ($rows -join "`n"))
if ($start -match '\{\{[A-Z_]+\}\}') { throw "START HERE.html still has a placeholder: $($Matches[0])" }
[IO.File]::WriteAllText((Join-Path $kit "START HERE.html"), $start, (New-Object Text.UTF8Encoding($false)))

# 7 safety: no JSON (a key file), no log and no values file may be in the kit. gcloud has its own JSON files: there only
# a key file name is refused.
$own = @(Get-ChildItem $kit -Recurse -File -Force | Where-Object { -not $_.FullName.StartsWith($gfull + '\', [StringComparison]::OrdinalIgnoreCase) })
$bad = @($own | Where-Object { $_.Extension -eq '.json' }) + @(Get-ChildItem -LiteralPath $gdir -Recurse -File -Force -Filter "*-aam-key*.json")
if ($bad) { throw "A JSON file is in the kit: $($bad.FullName -join ', ')" }
$stray = Get-ChildItem $kit -Recurse -File -Force | Where-Object { $_.Name -like "*.log" -or $_.Name -like "*values.txt" -or $_.Name -like "*-aam-setup-summary.txt" -or $_.Name -like "AAM Cloud people.txt" }
if ($stray) { throw "A log or a values file is in the kit: $($stray.FullName -join ', ')" }

# 7b 0 - CHECK THIS KIT.cmd (from CHECK_THIS_KIT.template.cmd): the list of every file of the kit is put into it, so that
# it finds a missing file even when SHA256SUMS.txt lost a line. It is written before SHA256SUMS.txt, so its own hash is in it.
$checkName = "0 - CHECK THIS KIT.cmd"
$marker = "TEST KIT - NOT FOR A CLIENT.txt"
$rels = @($own | ForEach-Object { $_.FullName.Substring($full.Length + 1) } | Where-Object { $_ -ne $marker }) + @($checkName, "SHA256SUMS.txt") | Sort-Object
foreach ($r in $rels) { if ($r -match '[!%^&"]') { throw "A kit file name has a character that a batch file cannot use: $r" } }
$need = ($rels | ForEach-Object { 'call :need "' + $_ + '"' }) -join "`r`n"
$ck = Get-Content -Raw -Path (Join-Path $here "CHECK_THIS_KIT.template.cmd")
$ck = ($ck -replace "`r`n", "`n" -replace "`n", "`r`n").Replace('{{NEED}}', $need).Replace('{{NFILES}}', [string]$rels.Count).Replace('{{NSUMS}}', [string]($rels.Count - 1)).Replace('{{VERSION}}', $Version).Replace('{{SETUP}}', $setupName).Replace('{{GFILES}}', [string]$gfiles.Count).Replace('{{GVERSION}}', $pin['version'])
if ($ck -match '\{\{[A-Z]+\}\}') { throw "0 - CHECK THIS KIT.cmd still has a placeholder: $($Matches[0])" }
if ($ck -match '[^\x00-\x7F]') { throw "CHECK_THIS_KIT.template.cmd must be ASCII only" }
[IO.File]::WriteAllText((Join-Path $kit $checkName), $ck, [Text.Encoding]::ASCII)

# 8 SHA256SUMS.txt
$sb = New-Object Text.StringBuilder
# The gcloud files are not listed here: GCLOUD_FILES.txt (listed here) has their SHA256. The TEST KIT marker is not
# listed either, so that 0 - CHECK THIS KIT.cmd names it on its own.
$own = @(Get-ChildItem $kit -Recurse -File -Force | Where-Object { -not $_.FullName.StartsWith($gfull + '\', [StringComparison]::OrdinalIgnoreCase) })
foreach ($f in ($own | Where-Object { $_.Name -ne $marker } | Sort-Object FullName)) {
    $rel = $f.FullName.Substring($full.Length + 1).Replace('\', '/')
    [void]$sb.Append((Get-FileHash $f.FullName -Algorithm SHA256).Hash.ToLower() + " *" + $rel + "`n")
}
[IO.File]::WriteAllText((Join-Path $kit "SHA256SUMS.txt"), $sb.ToString(), (New-Object Text.UTF8Encoding($false)))

if (-not $NoZip) {
    $zip = "$kit.zip"
    if (Test-Path $zip) { Remove-Item -Force $zip }
    [IO.Compression.ZipFile]::CreateFromDirectory($kit, $zip, [IO.Compression.CompressionLevel]::Optimal, $true)
    "Zip: $zip"
}
"Kit: $kit"
if ($testKit) { "TEST KIT (fake gcloud): 0 - CHECK THIS KIT.cmd says NOT READY. Never take it to a client." }
$own | ForEach-Object { "  " + $_.FullName.Substring($full.Length + 1) }
"  gcloud\ ($($gfiles.Count) files, $([math]::Round($gbytes / 1MB)) MB)"
$kb = (Get-ChildItem $kit -Recurse -File -Force | Measure-Object Length -Sum).Sum
"Kit size: $([math]::Round($kb / 1MB)) MB" + $(if (-not $NoZip) { ", zip $([math]::Round((Get-Item $zip).Length / 1MB)) MB" })
