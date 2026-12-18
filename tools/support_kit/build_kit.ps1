# Builds the AAM Support Kit: dist\AAM_Support_Kit_<version>\ (and a .zip).
#   .\tools\support_kit\build_kit.ps1 -Version 2.1.2 [-SetupExe <exe>] [-GcloudZip <zip>] [-NoZip] [-TestGcloudDir <dir>]
# The kit holds: the installer, AAMCloudSetup.exe, the gcloud folder with ONE file, Google's gcloud zip (P309, P310), the
# NAS folder (the NAS files), START HERE.html, the hand-over documents as offline HTML, two double-click launchers,
# CLEAN UP.cmd, 0 - CHECK THIS KIT.cmd and SHA256SUMS.txt.
# gcloud: the Windows x86_64 zip with bundled Python, pinned by version and SHA256 in tools\cloudsetup\gcloud.pin (also
# built into AAMCloudSetup.exe). The build downloads it once into tools\support_kit\gcloud_cache\ (not in git), checks
# the SHA256 every time and copies it UNCHANGED into the kit's gcloud folder. AAM Cloud Setup unpacks it on the PC the
# first time (P310). Before the build ends, it prepares it once in a temp folder with the kit's own AAMCloudSetup.exe
# (-prepare-google-tools: the same code as on site), runs -check and gcloud version, and deletes that copy again.
# -GcloudZip <zip> uses a copy you already have (the SHA256 must match).
# -TestGcloudDir <dir> uses a small FAKE gcloud folder (tools\support_kit\make_fake_gcloud.ps1), zipped by the build, for
# the kit tests: such a kit is a TEST KIT (START HERE says so, it holds "TEST KIT - NOT FOR A CLIENT.txt", its
# AAMCloudSetup.exe is a test build and 0 - CHECK THIS KIT.cmd says NOT READY: the fake zip is not the pinned one).
# A real build never takes a folder: only the pinned zip.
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
# The documents of the kit quote screen texts. On site there is no AI and no search: a quoted text that the programs
# do not show is a dead end. So no kit is built while the documents and the sources differ (doc_texts_test.ps1).
$docOut = & powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $here "doc_texts_test.ps1") 2>&1
if ($LASTEXITCODE -ne 0) {
    $docOut | Where-Object { "$_" -match '^(FAIL|    )' } | ForEach-Object { "$_" }
    throw "doc_texts_test.ps1 FAILED (above): the kit documents do not match the programs. The kit was NOT built."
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

# 2 Cloud Setup (no sign-in ID built in: it signs in through gcloud). A TEST kit gets a test build (build tag testseams):
# only it lets the kit tests replace the pinned SHA256 with the one of the fake zip (AAM_TEST_GCLOUD_SHA256).
if ($testKit) { & (Join-Path $root "tools\cloudsetup\build.ps1") -OutDir $kit -Tags testseams } else { & (Join-Path $root "tools\cloudsetup\build.ps1") -OutDir $kit }
if (-not (Test-Path (Join-Path $kit "AAMCloudSetup.exe"))) { throw "AAMCloudSetup.exe was not built" }

# 2b gcloud: the pinned zip, unchanged, as the one file of the kit's gcloud folder (P310)
$gdir = Join-Path $kit "gcloud"
New-Item -ItemType Directory -Force -Path $gdir | Out-Null
$zipName = [IO.Path]::GetFileName(([Uri]$pin['url']).AbsolutePath)
$kitZip = Join-Path $gdir $zipName
$testSha = ""
if ($testKit) {
    if (-not (Test-Path -LiteralPath (Join-Path $TestGcloudDir "lib\gcloud.py"))) { throw "$TestGcloudDir is not a (fake) gcloud folder: make one with tools\support_kit\make_fake_gcloud.ps1" }
    Write-Warning "TEST KIT: the gcloud zip is a FAKE (made from $TestGcloudDir). Never take this kit to a client."
    # The same shape as Google's zip: one folder google-cloud-sdk at the top, names with / (ZipFile.CreateFromDirectory
    # of Windows PowerShell writes \, which AAMCloudSetup.exe refuses, as it should).
    Add-Type -AssemblyName System.IO.Compression
    $tfull = [IO.Path]::GetFullPath($TestGcloudDir).TrimEnd('\')
    $zs = [IO.File]::Open($kitZip, [IO.FileMode]::CreateNew)
    $za = New-Object IO.Compression.ZipArchive($zs, [IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($f in (Get-ChildItem -LiteralPath $tfull -Recurse -File -Force | Sort-Object FullName)) {
            $name = "google-cloud-sdk/" + $f.FullName.Substring($tfull.Length + 1).Replace('\', '/')
            $null = [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($za, $f.FullName, $name)
        }
    } finally { $za.Dispose(); $zs.Dispose() }
    $testSha = Get-Sha256Hex $kitZip
    [IO.File]::WriteAllText((Join-Path $kit "TEST KIT - NOT FOR A CLIENT.txt"), "This kit was built with a FAKE gcloud zip for tests (build_kit.ps1 -TestGcloudDir) and a test build of AAMCloudSetup.exe. AAM Cloud Setup cannot work with it. Never take this kit to a client.`r`n", [Text.Encoding]::ASCII)
} else {
    $zip = Get-GcloudZip
    Copy-Item -LiteralPath $zip -Destination $kitZip
    if ((Get-Sha256Hex $kitZip) -ne $pin['sha256']) { throw "The copy of the gcloud zip in the kit has a wrong SHA256." }
}
$gnote = @"
The folder "gcloud" holds the Google Cloud CLI (gcloud) version $($pin['version']) for Windows x86_64 with bundled Python,
the zip unchanged, from $($pin['url'])
(SHA256 $($pin['sha256'])).
AAM Cloud Setup checks it and unpacks it the first time on a PC, into %LOCALAPPDATA%\AAMCloudSetup (or C:\AAMgcloud).
CLEAN UP.cmd deletes that unpacked copy again. Do not unpack the zip yourself.
It is Google's program, not ours. Copyright Google LLC. Licence: Apache License 2.0 (the file LICENSE in the zip;
parts have their own licence files in it).
"@
[IO.File]::WriteAllText((Join-Path $kit "gcloud - licence note.txt"), ($gnote -replace "`r?`n", "`r`n") + "`r`n", [Text.Encoding]::ASCII)
"gcloud: $zipName ($([math]::Round((Get-Item -LiteralPath $kitZip).Length / 1MB)) MB)"

# 2c the gate, with the kit's own AAMCloudSetup.exe and the same code as on site: -check (the zip against the pin built
# into the exe), then -prepare-google-tools into a temp folder (unpack, marker, gcloud version), -check of that copy
# and gcloud version on it, then the copy is removed again (-remove-google-tools). A TEST kit runs the same gate with
# its fake zip (the test build takes the fake SHA256 only from AAM_TEST_GCLOUD_SHA256, set here for the gate only).
$exeK = Join-Path $kit "AAMCloudSetup.exe"
$gateDir = Join-Path $env:TEMP ("aamk-" + [guid]::NewGuid().ToString('N').Substring(0, 6))
$oldSha = $env:AAM_TEST_GCLOUD_SHA256
if ($testKit) { $env:AAM_TEST_GCLOUD_SHA256 = $testSha }
function Invoke-Gate([string]$what, [string[]]$a) {
    $o = & $exeK @a 2>&1
    $rc = $LASTEXITCODE
    $o | ForEach-Object { Write-Host "  $_" }
    if ($rc -ne 0) { throw "AAMCloudSetup.exe $what FAILED (above). The kit was NOT built." }
    return ($o -join "`n")
}
try {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $null = Invoke-Gate "-check" @('-check')
    $null = Invoke-Gate "-prepare-google-tools" @('-prepare-google-tools', '-tools-dir', $gateDir)
    Write-Host "  (prepared in $([math]::Round($sw.Elapsed.TotalSeconds)) s)"
    $c = Invoke-Gate "-check of the prepared copy" @('-check', '-tools-dir', $gateDir)
    if ($c -notmatch 'prepared and complete in') { throw "AAMCloudSetup.exe -check does not see the prepared copy as complete. The kit was NOT built." }
    $c = Invoke-Gate "gcloud version on the prepared copy" @('-check', '-gcloud', (Join-Path $gateDir "gcloud-$($pin['version'])"))
    if ($c -notmatch "gcloud version says $([regex]::Escape($pin['version']))") { throw "gcloud version on the prepared copy is not $($pin['version']). The kit was NOT built." }
    $null = Invoke-Gate "-remove-google-tools" @('-remove-google-tools', '-tools-dir', $gateDir)
    if (Test-Path -LiteralPath $gateDir) { throw "-remove-google-tools left $gateDir" }
} catch {
    Remove-Item -Recurse -Force $kit -ErrorAction SilentlyContinue
    throw
} finally {
    $env:AAM_TEST_GCLOUD_SHA256 = $oldSha
    if (Test-Path -LiteralPath $gateDir) { Remove-Item -Recurse -Force -LiteralPath $gateDir -ErrorAction SilentlyContinue }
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
# Full quoted paths (%~dp0 inside quotes): a kit folder with spaces, &, ( or ) in its name must work. A path is never
# echoed unquoted (cmd would run the part after & as a command). Test: tools\support_kit\check_kit_test.ps1.
$l1 = "@echo off`r`ntitle AAM Cloud Setup`r`ncd /d `"%~dp0`"`r`n`"%~dp0AAMCloudSetup.exe`"`r`necho.`r`npause`r`n"
[IO.File]::WriteAllText((Join-Path $kit "1 - Run AAM Cloud Setup.cmd"), $l1, [Text.Encoding]::ASCII)
$l3 = "@echo off`r`ntitle Install AAM Backup`r`ncd /d `"%~dp0`"`r`nstart `"`" /wait `"%~dp0$setupName`"`r`n"
[IO.File]::WriteAllText((Join-Path $kit "3 - Install AAM Backup.cmd"), $l3, [Text.Encoding]::ASCII)

# 4b CLEAN UP.cmd: after the install it deletes the per-client files (the values files, the key file, the setup summary,
# the NAS log, the Cloud Setup log and people list) from the kit folder and its NAS folder, clears the clipboard and
# cancels and deletes a sign-in that a Cloud Setup window closed with X left in %TEMP% (AAMCloudSetup.exe -clean-sign-ins;
# without the exe it deletes %TEMP%\aam-gcloud-*), and
# removes the Google tools that AAM Cloud Setup prepared on this PC (AAMCloudSetup.exe -remove-google-tools: it refuses
# while a Cloud Setup window still uses them), after asking Y/N. It names exactly those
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
    'for %%k in ("%~dp0") do echo Kit folder: %%~k',
    'echo It also clears the clipboard, cancels and deletes a Google sign-in that an AAM Cloud Setup window left',
    'echo   (closed with X), and removes the Google tools that AAM Cloud Setup prepared on this PC',
    'echo   (in %LOCALAPPDATA%\AAMCloudSetup or %SystemDrive%\AAMgcloud). Cloud Setup prepares them again next time.',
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
    'if exist "%~dp0AAMCloudSetup.exe" goto :tools',
    'for /d %%d in ("%TEMP%\aam-gcloud-*") do rd /s /q "%%~d"',
    'if exist "%LOCALAPPDATA%\AAMCloudSetup\" rd /s /q "%LOCALAPPDATA%\AAMCloudSetup"',
    'if exist "%SystemDrive%\AAMgcloud\" rd /s /q "%SystemDrive%\AAMgcloud"',
    'goto :toolsdone',
    ':tools',
    '"%~dp0AAMCloudSetup.exe" -clean-sign-ins',
    'if errorlevel 1 set /a BAD+=1',
    '"%~dp0AAMCloudSetup.exe" -remove-google-tools',
    'if errorlevel 1 set /a BAD+=1',
    ':toolsdone',
    'popd',
    'if not %BAD%==0 goto :failed',
    'echo Done.',
    'pause',
    'exit /b 0',
    ':failed',
    'echo %BAD% file(s) or folder(s) could not be deleted. Close the programs that use them (also AAM Cloud Setup), then run CLEAN UP.cmd again.',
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
    'for %%k in ("%~dp0") do echo The kit folder %%~k cannot be opened. Nothing was deleted.',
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

# 7 safety: no JSON (a key file), no log and no values file may be in the kit.
$own = @(Get-ChildItem $kit -Recurse -File -Force)
$bad = @($own | Where-Object { $_.Extension -eq '.json' })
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
$ck = ($ck -replace "`r`n", "`n" -replace "`n", "`r`n").Replace('{{NEED}}', $need).Replace('{{NFILES}}', [string]$rels.Count).Replace('{{NSUMS}}', [string]($rels.Count - 1)).Replace('{{VERSION}}', $Version).Replace('{{SETUP}}', $setupName).Replace('{{GVERSION}}', $pin['version'])
if ($ck -match '\{\{[A-Z]+\}\}') { throw "0 - CHECK THIS KIT.cmd still has a placeholder: $($Matches[0])" }
if ($ck -match '[^\x00-\x7F]') { throw "CHECK_THIS_KIT.template.cmd must be ASCII only" }
[IO.File]::WriteAllText((Join-Path $kit $checkName), $ck, [Text.Encoding]::ASCII)

# 8 SHA256SUMS.txt
$sb = New-Object Text.StringBuilder
# Every file of the kit, the gcloud zip too. The TEST KIT marker is not listed, so that 0 - CHECK THIS KIT.cmd names it
# on its own.
$own = @(Get-ChildItem $kit -Recurse -File -Force)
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
"Files: $($own.Count)"
$kb = (Get-ChildItem $kit -Recurse -File -Force | Measure-Object Length -Sum).Sum
"Kit size: $([math]::Round($kb / 1MB)) MB" + $(if (-not $NoZip) { ", zip $([math]::Round((Get-Item $zip).Length / 1MB)) MB" })
