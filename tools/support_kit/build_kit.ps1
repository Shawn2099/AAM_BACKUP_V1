# Builds the AAM Support Kit: dist\AAM_Support_Kit_<version>\ (and a .zip).
#   .\tools\support_kit\build_kit.ps1 -Version 2.1.1 [-OAuthClient <oauth_client.json>] [-SetupExe <exe>] [-NoZip]
# The kit holds: the installer, AAMCloudSetup.exe (OAuth client built in), the NAS folder (the 4 NAS files), START HERE.html,
# the hand-over documents as offline HTML, three double-click launchers and SHA256SUMS.txt.
# Needs: the installer already built (tools\build.ps1 -Version <v> -Installer), Go, and the OAuth client JSON
# (default tools\cloudsetup\oauth_client.json, not in git). Everything works offline once built.
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$OAuthClient = "",
    [string]$SetupExe = "",
    [string]$OutRoot = "",
    [switch]$NoZip
)
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent (Split-Path -Parent $here)
if (-not $OutRoot) { $OutRoot = Join-Path $root "dist" }
if (-not $SetupExe) { $SetupExe = Join-Path $root "dist\AAMBackupSetup-$Version.exe" }
. (Join-Path $here "md2html.ps1")

if (-not (Test-Path $SetupExe)) {
    throw "Installer not found: $SetupExe`nBuild it first: tools\build.ps1 -Version $Version -Installer"
}
$kit = Join-Path $OutRoot "AAM_Support_Kit_$Version"
$full = [IO.Path]::GetFullPath($kit)
if (-not $full.StartsWith([IO.Path]::GetFullPath($OutRoot), [StringComparison]::OrdinalIgnoreCase)) { throw "Bad kit folder $full" }
if (Test-Path $kit) { Remove-Item -Recurse -Force $kit }
New-Item -ItemType Directory -Force -Path $kit, (Join-Path $kit "NAS"), (Join-Path $kit "Docs") | Out-Null

# 1 installer
$setupName = "AAMBackupSetup-$Version.exe"
Copy-Item $SetupExe (Join-Path $kit $setupName)

# 2 Cloud Setup, with the OAuth client built in (fails with a clear message when the JSON is missing)
$cs = Join-Path $root "tools\cloudsetup\build.ps1"
if ($OAuthClient) { & $cs -OAuthClient $OAuthClient -OutDir $kit } else { & $cs -OutDir $kit }
if (-not (Test-Path (Join-Path $kit "AAMCloudSetup.exe"))) { throw "AAMCloudSetup.exe was not built" }

# 3 NAS folder: the whole v2\installer\tools\nas folder as it is (one .cmd per Windows family, nas_common.cmd, the README)
$nasSrc = Join-Path $root "v2\installer\tools\nas"
if (-not (Test-Path $nasSrc) -or -not (Get-ChildItem $nasSrc -Filter "NAS - *.cmd")) {
    throw "The NAS files were not found in $nasSrc (NAS - <Windows>.cmd, nas_common.cmd, README). The kit needs them."
}
Copy-Item (Join-Path $nasSrc "*") (Join-Path $kit "NAS") -Recurse

# 4 launchers (plain batch files)
$l1 = "@echo off`r`ntitle AAM Cloud Setup`r`ncd /d `"%~dp0`"`r`nAAMCloudSetup.exe`r`necho.`r`npause`r`n"
[IO.File]::WriteAllText((Join-Path $kit "1 - Run AAM Cloud Setup.cmd"), $l1, [Text.Encoding]::ASCII)
$l3 = "@echo off`r`ntitle Install AAM Backup`r`ncd /d `"%~dp0`"`r`nstart `"`" /wait `"$setupName`"`r`n"
[IO.File]::WriteAllText((Join-Path $kit "3 - Install AAM Backup.cmd"), $l3, [Text.Encoding]::ASCII)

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
$start = $tpl.Replace('{{CSS}}', $css).Replace('{{VERSION}}', $Version).Replace('{{DATE}}', (Get-Date -Format 'yyyy-MM-dd')).Replace('{{FIELD_TABLE}}', $fieldTable).Replace('{{CLOUD_PROBLEMS}}', ($rows -join "`n"))
if ($start -match '\{\{[A-Z_]+\}\}') { throw "START HERE.html still has a placeholder: $($Matches[0])" }
[IO.File]::WriteAllText((Join-Path $kit "START HERE.html"), $start, (New-Object Text.UTF8Encoding($false)))

# 7 safety: no JSON (key or OAuth client) may be in the kit
$bad = Get-ChildItem $kit -Recurse -File -Include *.json
if ($bad) { throw "A JSON file is in the kit: $($bad.FullName -join ', ')" }

# 8 SHA256SUMS.txt
$sb = New-Object Text.StringBuilder
foreach ($f in (Get-ChildItem $kit -Recurse -File | Sort-Object FullName)) {
    $rel = $f.FullName.Substring($full.Length + 1).Replace('\', '/')
    [void]$sb.Append((Get-FileHash $f.FullName -Algorithm SHA256).Hash.ToLower() + " *" + $rel + "`n")
}
[IO.File]::WriteAllText((Join-Path $kit "SHA256SUMS.txt"), $sb.ToString(), (New-Object Text.UTF8Encoding($false)))

if (-not $NoZip) {
    $zip = "$kit.zip"
    if (Test-Path $zip) { Remove-Item -Force $zip }
    Compress-Archive -Path $kit -DestinationPath $zip
    "Zip: $zip"
}
"Kit: $kit"
Get-ChildItem $kit -Recurse -File | ForEach-Object { "  " + $_.FullName.Substring($full.Length + 1) }
