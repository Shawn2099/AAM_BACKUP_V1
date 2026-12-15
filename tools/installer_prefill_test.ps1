# Test of the installer's values-file pre-fill (P304). Builds the installer (or uses -SetupExe), copies it into temp
# kit folders with sample "AAM Cloud values.txt" / "AAM NAS values.txt" files, runs it with the hidden switch
# /DUMPPREFILL=<file> (it fills the boxes, writes them to the file and ends) and compares the result.
# Needs Inno Setup 6 and dist\aam.exe (tools\build.ps1 -Version x). It builds with /DPrefillTest=1 (no administrator question).
param([string]$SetupExe = "") # -SetupExe must be a PrefillTest build
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$tmp = Join-Path $env:TEMP ("aam_prefill_" + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Force $tmp | Out-Null
$fail = 0
function Check($name, $ok, $detail) { if ($ok) { "PASS  $name" } else { "FAIL  $name  $detail"; $script:fail++ } }

$cands = @("$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe", "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe", "$env:ProgramFiles\Inno Setup 6\ISCC.exe")
if (-not $SetupExe) {
    $iscc = $cands | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1
    if (-not $iscc) { throw "ISCC.exe not found" }
    & $iscc /Q "/DMyAppVersion=0.0.0" "/DPrefillTest=1" "/DDistDir=$root\dist" "/O$tmp" /FtestSetup (Join-Path $root "v2\installer\aam.iss")
    if ($LASTEXITCODE -ne 0) { throw "ISCC failed" }
    $SetupExe = Join-Path $tmp "testSetup.exe"
}
Check "Installer compiled" (Test-Path $SetupExe) ""

function Run-Case($name, [scriptblock]$prepare) {
    $dir = Join-Path $tmp $name
    New-Item -ItemType Directory -Force $dir, (Join-Path $dir "NAS") | Out-Null
    Copy-Item $SetupExe (Join-Path $dir "setup.exe")
    & $prepare $dir
    $dump = Join-Path $dir "dump.txt"
    $p = Start-Process -FilePath (Join-Path $dir "setup.exe") -ArgumentList "/DUMPPREFILL=`"$dump`"" -PassThru
    if (-not $p.WaitForExit(60000)) { $p.Kill(); throw "$name : setup did not end" }
    if (-not (Test-Path $dump)) { throw "$name : no dump file (exit $($p.ExitCode))" }
    $h = @{}
    foreach ($l in (Get-Content -Encoding UTF8 $dump)) { $i = $l.IndexOf('='); if ($i -gt 0) { $h[$l.Substring(0, $i)] = $l.Substring($i + 1) } }
    return @{ Dir = $dir; V = $h }
}
function W($path, $text) { [IO.File]::WriteAllText($path, $text, (New-Object Text.UTF8Encoding($false))) }
$key = '{"client_email":"a@b.iam.gserviceaccount.com","private_key":"x"}'

# A: the kit layout. Cloud values in the kit folder, key file there, NAS values in NAS\.
$a = Run-Case "A" {
    param($d)
    W "$d\AAM Cloud values.txt" ("AAM Cloud values`r`nFirm Name: Sole Copy & Co`r`nCloud Storage Name: sole-copy-abc123`r`nFolder In The Cloud Storage: main/c1`r`nCloud Key File: sole-aam-key.json`r`nEmail Service: Gmail`r`nEmail Server Name: smtp.gmail.com`r`nEmail Port: 587`r`nEmail Account: sender@gmail.com`r`nApp Password: (paste the app password. It is not saved here.)`r`nAlerts Go To: a@x.in, b@x.in`r`n")
    W "$d\sole-aam-key.json" $key
    W "$d\NAS\AAM NAS values.txt" ("AAM NAS values (made 14-12-2026 on PC1)`r`nNAS Path: \\PC1\aam_backup`r`nNAS User: PC1\aambackup`r`nNAS Password: (type the password you chose. It is not saved here.)`r`nNAS Turns On By Itself: Yes`r`nNAS MAC Address: 00:11:22:33:44:55`r`nNAS Broadcast Address: 192.168.1.255`r`nNAS IP Address: 192.168.1.20`r`nNAS Shuts Down After Backup: Yes`r`n")
}
$v = $a.V
Check "A firm" ($v['Firm Name'] -eq 'Sole Copy & Co') $v['Firm Name']
Check "A bucket" ($v['Cloud Storage Name'] -eq 'sole-copy-abc123') ""
Check "A prefix" ($v['Folder In The Cloud Storage'] -eq 'main/c1') ""
Check "A key file is {src}\name" ($v['Cloud Key File'] -eq (Join-Path $a.Dir 'sole-aam-key.json')) $v['Cloud Key File']
Check "A mail" ($v['Email Service'] -like 'Gmail*' -and $v['Email Server Name'] -eq 'smtp.gmail.com' -and $v['Email Port'] -eq '587' -and $v['Email Account'] -eq 'sender@gmail.com') ""
Check "A alerts" ($v['Alerts Go To'] -eq 'a@x.in, b@x.in') $v['Alerts Go To']
Check "A NAS" ($v['NAS Path'] -eq '\\PC1\aam_backup' -and $v['NAS User'] -eq 'PC1\aambackup' -and $v['NAS Shuts Down After Backup'] -eq 'Yes') ""
Check "A wake" ($v['NAS MAC Address'] -eq '00:11:22:33:44:55' -and $v['NAS Broadcast Address'] -eq '192.168.1.255') ""
Check "A filled-from names both files" ($v['Filled from'] -match 'AAM Cloud values.txt' -and $v['Filled from'] -match 'AAM NAS values.txt') $v['Filled from']
Check "A no password in the dump" (-not ((Get-Content (Join-Path $a.Dir 'dump.txt') -Raw) -match '(?i)password')) ""

# B: an odd file. Bad values are ignored, wake off keeps the wake boxes empty, unknown lines and a BOM do not matter.
$b = Run-Case "B" {
    param($d)
    $bom = [byte[]](0xEF, 0xBB, 0xBF)
    $t = [Text.Encoding]::UTF8.GetBytes("AAM Cloud values`r`n   Firm Name  :   Padded Firm  `r`nCloud Storage Name: BAD NAME`r`nnonsense line`r`n: no label`r`nFolder In The Cloud Storage: a/../b`r`nCloud Key File: missing.json`r`nEmail Account: not-an-address`r`nEmail Port: 99999`r`nSomething Else: 1`r`nNAS Path: \\only`r`n")
    [IO.File]::WriteAllBytes("$d\AAM Cloud values.txt", $bom + $t)
    W "$d\AAM NAS values.txt" ("title`r`nNAS Turns On By Itself: No`r`nNAS MAC Address: 00:11:22:33:44:55`r`nNAS Broadcast Address: 192.168.1.255`r`nNAS MAC Address: not found`r`n")
}
$v = $b.V
Check "B trimmed firm" ($v['Firm Name'] -eq 'Padded Firm') "[$($v['Firm Name'])]"
Check "B bad bucket, prefix, key, account, NAS path ignored" ($v['Cloud Storage Name'] -eq '' -and $v['Folder In The Cloud Storage'] -eq '' -and $v['Cloud Key File'] -eq '' -and $v['Email Account'] -eq '' -and $v['NAS Path'] -eq '') ""
Check "B wake off: wake boxes empty" ($v['NAS MAC Address'] -eq '' -and $v['NAS Broadcast Address'] -eq '') ""

# C: no values file; one key file is picked; two key files are not.
$c = Run-Case "C" { param($d) W "$d\only-aam-key.json" $key }
Check "C no files" ($c.V['Filled from'] -eq '' -and $c.V['Firm Name'] -eq '') ""
Check "C single key file picked" ($c.V['Cloud Key File'] -eq (Join-Path $c.Dir 'only-aam-key.json')) $c.V['Cloud Key File']
$d2 = Run-Case "D" { param($d) W "$d\a-aam-key.json" $key; W "$d\b-aam-key.json" $key }
Check "D two key files: none picked" ($d2.V['Cloud Key File'] -eq '') ""

# E: title lines are shown after each file name.
Check "A filled-from shows the NAS title line (made ... on PC1)" ($a.V['Filled from'] -match 'AAM NAS values \(made 14-12-2026 on PC1\)') $a.V['Filled from']
Check "A filled-from shows the Cloud title line" ($a.V['Filled from'] -match 'AAM Cloud values') $a.V['Filled from']

# F: two NAS files. The newer one by file time is used, and the note says so.
function Nas-Text($pc, $path) { "AAM NAS values (made 14-12-2026 on $pc)`r`nNAS Path: $path`r`nNAS User: $pc\aambackup`r`n" }
$f1 = Run-Case "F1" {
    param($d)
    W "$d\AAM NAS values.txt" (Nas-Text "OLDPC" '\\OLDPC\aam_backup')
    W "$d\NAS\AAM NAS values.txt" (Nas-Text "NEWPC" '\\NEWPC\aam_backup')
    (Get-Item "$d\AAM NAS values.txt").LastWriteTime = (Get-Date).AddDays(-5)
    (Get-Item "$d\NAS\AAM NAS values.txt").LastWriteTime = (Get-Date)
}
Check "F1 newer file in NAS folder is used" ($f1.V['NAS Path'] -eq '\\NEWPC\aam_backup' -and $f1.V['NAS User'] -eq 'NEWPC\aambackup') $f1.V['NAS Path']
Check "F1 note says which one" ($f1.V['Filled from'] -match 'newer of two' -and $f1.V['Filled from'] -match 'NEWPC' -and $f1.V['Filled from'] -notmatch 'OLDPC') $f1.V['Filled from']
$f2 = Run-Case "F2" {
    param($d)
    W "$d\AAM NAS values.txt" (Nas-Text "NEWPC" '\\NEWPC\aam_backup')
    W "$d\NAS\AAM NAS values.txt" (Nas-Text "OLDPC" '\\OLDPC\aam_backup')
    (Get-Item "$d\AAM NAS values.txt").LastWriteTime = (Get-Date)
    (Get-Item "$d\NAS\AAM NAS values.txt").LastWriteTime = (Get-Date).AddDays(-5)
}
Check "F2 newer file in the kit folder is used" ($f2.V['NAS Path'] -eq '\\NEWPC\aam_backup') $f2.V['NAS Path']
Check "F2 note says which one" ($f2.V['Filled from'] -match 'newer of two' -and $f2.V['Filled from'] -notmatch 'OLDPC') $f2.V['Filled from']
# P: P314 path cleaning. A NAS path with forward slashes and a closing slash, and a cloud folder with backslashes
# and slashes around it, are filled in their one valid form.
$p = Run-Case "P" { param($d) W "$d\NAS\AAM NAS values.txt" (Nas-Text "PC9" '//PC9/aam_backup/'); W "$d\AAM Cloud values.txt" "AAM Cloud values`r`nFolder In The Cloud Storage: \main\c1\`r`n" }
Check "P NAS path cleaned" ($p.V['NAS Path'] -eq '\\PC9\aam_backup') $p.V['NAS Path']
Check "P cloud folder cleaned" ($p.V['Folder In The Cloud Storage'] -eq 'main/c1') $p.V['Folder In The Cloud Storage']
$f3 = Run-Case "F3" { param($d) W "$d\NAS\AAM NAS values.txt" (Nas-Text "ONLY" '\\ONLY\aam_backup') }
Check "F3 one NAS file: used, no 'newer of two' note" ($f3.V['NAS Path'] -eq '\\ONLY\aam_backup' -and $f3.V['Filled from'] -notmatch 'newer of two') $f3.V['Filled from']

$f4 = Run-Case "F4" {
    param($d)
    W "$d\AAM NAS values.txt" (Nas-Text "ROOTPC" '\\ROOTPC\aam_backup')
    W "$d\NAS\AAM NAS values.txt" (Nas-Text "NASPC" '\\NASPC\aam_backup')
    $t = (Get-Date).AddMinutes(-3)
    (Get-Item "$d\AAM NAS values.txt").LastWriteTime = $t
    (Get-Item "$d\NAS\AAM NAS values.txt").LastWriteTime = $t
}
Check "F4 same file time: the NAS folder file is used, and the note does not say newer" ($f4.V['NAS Path'] -eq '\\NASPC\aam_backup' -and $f4.V['Filled from'] -notmatch 'newer' -and $f4.V['Filled from'] -match 'same time: AAM NAS values.txt from .*NAS was used') $f4.V['Filled from']

# H: Cloud Setup ran on another PC (P304). The installer finds the key by its file name next to itself.
$h1 = Run-Case "H1 other PC (2)" {
    param($d)
    W "$d\AAM Cloud values.txt" ("AAM Cloud values (made 14-12-2026 10:00 on SUPPORTPC)`r`nCloud Storage Name: sole-copy-abc123`r`nCloud Key File: C:\Users\support\Desktop\AAM_Support_Kit\sole-aam-key.json`r`n")
    W "$d\sole-aam-key.json" $key
}
Check "H1 a full path of the other PC: the key of that name next to setup is used" ($h1.V['Cloud Key File'] -eq (Join-Path $h1.Dir 'sole-aam-key.json')) $h1.V['Cloud Key File']
$h2 = Run-Case "H2" {
    param($d)
    W "$d\AAM Cloud values.txt" ("AAM Cloud values`r`nCloud Storage Name: sole-copy-abc123`r`nCloud Key File: old-name-aam-key.json`r`n")
    W "$d\renamed-aam-key.json" $key
}
Check "H2 the named key is not there, one *-aam-key.json is: it is used" ($h2.V['Cloud Key File'] -eq (Join-Path $h2.Dir 'renamed-aam-key.json')) $h2.V['Cloud Key File']
Check "H2 no cloud storage line when the name is filled" ($h2.V['Fill note'] -notmatch 'Cloud Storage Name: type it') $h2.V['Fill note']
Check "C only the key: the note says where the cloud storage name is" ($c.V['Fill note'] -match 'Found the key file only-aam-key.json' -and $c.V['Fill note'] -match 'Cloud Storage Name: type it. It is in AAM Cloud values.txt or in the Cloud Setup summary.') $c.V['Fill note']
Check "D no values files: the note starts as before" ($d2.V['Fill note'] -like 'No values files found: type the values by hand*') $d2.V['Fill note']

# U (P312): odd values files. UTF-16 (Notepad "Unicode", or "> file" in Windows PowerShell 5) is read; an empty or
# broken file does not look as if it filled the boxes; a non-ASCII firm name (Cloud Setup writes UTF-8 without BOM)
# stays as it is; the note says why the key box is empty (two key files, or the named key is not next to setup).
$cloudText = "AAM Cloud values (made 14-12-2026 10:00 on PC1)`r`nFirm Name: Sole Copy & Co`r`nCloud Storage Name: sole-copy-abc123`r`nCloud Key File: sole-aam-key.json`r`nEmail Account: sender@gmail.com`r`n"
$u1 = Run-Case "U1 utf16" { param($d) [IO.File]::WriteAllText("$d\AAM Cloud values.txt", $cloudText, [Text.Encoding]::Unicode); W "$d\sole-aam-key.json" $key }
Check "U1 UTF-16 LE values file is read" ($u1.V['Firm Name'] -eq 'Sole Copy & Co' -and $u1.V['Cloud Storage Name'] -eq 'sole-copy-abc123' -and $u1.V['Email Account'] -eq 'sender@gmail.com' -and $u1.V['Filled from'] -match 'made 14-12-2026 10:00 on PC1') ($u1.V | Out-String)
$u2 = Run-Case "U2 utf16be lf" { param($d) [IO.File]::WriteAllText("$d\AAM Cloud values.txt", ($cloudText -replace "`r`n", "`n"), [Text.Encoding]::BigEndianUnicode); W "$d\sole-aam-key.json" $key }
Check "U2 UTF-16 BE with LF line ends is read" ($u2.V['Firm Name'] -eq 'Sole Copy & Co' -and $u2.V['Cloud Storage Name'] -eq 'sole-copy-abc123') ($u2.V | Out-String)
$u3 = Run-Case "U3 empty" { param($d) W "$d\AAM Cloud values.txt" ""; [IO.File]::WriteAllBytes("$d\NAS\AAM NAS values.txt", [byte[]](0..255)) }
Check "U3 empty and broken files: the note says nothing could be used" (([regex]::Matches($u3.V['Fill note'], 'nothing in it could be used')).Count -eq 2) $u3.V['Fill note']
$u4 = Run-Case "U4 non-ascii" { param($d) W "$d\AAM Cloud values.txt" $cloudText.Replace("Sole Copy & Co", "K$([char]0xEF)rti Caf$([char]0xE9) & Co"); W "$d\sole-aam-key.json" $key }
Check "U4 non-ASCII firm name (UTF-8 without BOM) is kept" ($u4.V['Firm Name'] -eq "K$([char]0xEF)rti Caf$([char]0xE9) & Co") $u4.V['Firm Name']
$u5 = Run-Case "U5 key elsewhere" { param($d) W "$d\AAM Cloud values.txt" $cloudText; W "$d\NAS\sole-aam-key.json" $key }
Check "U5 named key not next to setup: the note names it" ($u5.V['Cloud Key File'] -eq '' -and $u5.V['Fill note'] -match 'Cloud Key File: sole-aam-key.json is not next to setup') $u5.V['Fill note']
Check "D two key files: the note says choose one" ($d2.V['Fill note'] -match '2 key files .* are next to setup') $d2.V['Fill note']

# G: the shipped installer (no PrefillTest) has no /DUMPPREFILL switch: it must not write the dump file.
$iscc2 = $cands | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1
if ($iscc2) {
    & $iscc2 /Q "/DMyAppVersion=0.0.0" "/DDistDir=$root\dist" "/O$tmp" /FrelSetup (Join-Path $root "v2\installer\aam.iss")
    Check "G release installer compiles without PrefillTest" ($LASTEXITCODE -eq 0 -and (Test-Path "$tmp\relSetup.exe")) ""
    $iss = [IO.File]::ReadAllText((Join-Path $root "v2\installer\aam.iss"))
    Check "G /DUMPPREFILL code sits inside #ifdef PrefillTest" ($iss -match '(?s)#ifdef PrefillTest\r?\n// Test switch /DUMPPREFILL.*?#endif' -and ([regex]::Matches($iss, 'DUMPPREFILL')).Count -ge 1) ""
    $outside = [regex]::Replace($iss, '(?s)#ifdef PrefillTest.*?#(else|endif)', '')
    Check "G no DUMPPREFILL outside the PrefillTest blocks" (-not $outside.Contains('DUMPPREFILL|}')) ""
}

Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
if ($fail) { "FAILED: $fail"; exit 1 } else { "All prefill checks passed." }
