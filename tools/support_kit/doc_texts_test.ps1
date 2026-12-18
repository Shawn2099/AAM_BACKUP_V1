# Test: the screen texts that the support documents quote are texts that the programs really show.
# On site there is no AI and no search, so a "PASS when you see" text must be what the screen says.
#   1. every `quoted` text on a "PASS when you see" line of docs\handover\OWNER_REHEARSAL.md is in the sources;
#   2. every text in the list $Pinned below (quoted in other documents) is in the sources;
#   3. the field names of FIELD_NAMES.md are the labels of AAM Cloud Setup (values.go), the NAS file (nas_common.cmd)
#      and the installer (aam.iss);
#   4. stale words: no "oauth_client", "-AllowDummy", "unverified app", "bucket" (outside the allowed hints) and no
#      old preparation time in the documents of the kit;
#   5. a made-up text is reported as missing (the test can fail).
# A quoted text may hold placeholders: <...> and "..." stand for "anything". Each literal part (4 characters or more)
# must be in the sources. The installer shows a test result as "Passed. " or "Failed. " + the text of the check and adds
# a full stop, so those are allowed around a part too.
#   powershell -NoProfile -ExecutionPolicy Bypass -File tools\support_kit\doc_texts_test.ps1 [-All]
# -All also lists every other `quoted` text of the kit documents that is not in the sources (for a review by a person:
# many are file names, paths or commands, which is right).
param([switch]$All)
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent (Split-Path -Parent $here)
$fail = 0
function Check($name, $ok, $detail) { if ($ok) { "PASS  $name" } else { "FAIL  $name  $detail"; $script:fail++ } }

# ---- the sources: every program text that a support person sees ----
$srcFiles = @()
$srcFiles += Get-ChildItem (Join-Path $root "tools\cloudsetup") -Filter *.go | Where-Object { $_.Name -notlike '*_test.go' }
$srcFiles += Get-Item (Join-Path $root "v2\installer\aam.iss")
$srcFiles += Get-ChildItem (Join-Path $root "v2\installer\tools\nas") -Include *.cmd, *.vbs -Recurse
$srcFiles += Get-Item (Join-Path $root "tools\support_kit\CHECK_THIS_KIT.template.cmd")
$srcFiles += Get-Item (Join-Path $root "tools\support_kit\build_kit.ps1")
$srcFiles += Get-Item (Join-Path $root "tools\support_kit\make_problem_card.ps1")   # its -Check message (the rehearsal quotes it)
$srcFiles += Get-Item (Join-Path $root "tools\nas_prepare_test.ps1")                # its Result line (the rehearsal runs it)
$srcFiles += Get-ChildItem (Join-Path $root "v2\internal\setup") -Filter *.go | Where-Object { $_.Name -notlike '*_test.go' }
$srcFiles += Get-ChildItem (Join-Path $root "v2\internal\web") -Filter *.go | Where-Object { $_.Name -notlike '*_test.go' }
$srcFiles += Get-ChildItem (Join-Path $root "v2\internal\web\templates") -Filter *.html
$sb = New-Object Text.StringBuilder
foreach ($f in $srcFiles) { [void]$sb.Append([IO.File]::ReadAllText($f.FullName)).Append("`n") }
# Unquote the source languages: Go \" and \\, Inno Setup '', batch ^( ^) ^& ^< ^> ^| ^^ and %%.
$corpus = $sb.ToString().Replace('\"', '"').Replace('\\', '\').Replace("''", "'") -replace '\^([()&<>|^!])', '$1'
$corpus = $corpus.Replace('%%', '%')
Check "The sources are read ($($srcFiles.Count) files)" ($srcFiles.Count -ge 40 -and $corpus.Length -gt 200000) "$($srcFiles.Count) files"

# Templates: one per source line that builds a text from fixed parts and values (Go "%s" and "+ x +", Inno Setup
# "' + x + '", batch !X! and %X%, html {{.X}}). A quoted text with a real value in it (for example "gcloud 595.0.0" or
# "500 INR") matches a template when its fixed parts are there in the same order and the values fill the holes.
$H = [char]1
$templates = New-Object Collections.Generic.List[object]
foreach ($f in $srcFiles) {
    $ext = $f.Extension.ToLower()
    foreach ($line in [IO.File]::ReadAllLines($f.FullName)) {
        $t = $null
        if ($ext -eq '.go') {
            $lits = @([regex]::Matches($line, '"((?:[^"\\]|\\.)*)"') | ForEach-Object { $_.Groups[1].Value })
            if ($lits.Count) { $t = ($lits -join $H).Replace('\"', '"').Replace('\\', '\') -replace '%[-+# 0-9.]*[a-zA-Z]', $H; $t = $t.Replace('%%', '%') }
        } elseif ($ext -eq '.iss') {
            $lits = @([regex]::Matches($line, "'((?:[^']|'')*)'") | ForEach-Object { $_.Groups[1].Value })
            if ($lits.Count) { $t = ($lits -join $H).Replace("''", "'") }
        } elseif ($ext -eq '.ps1' -and $line -match '"\s*\+\s*\$') {
            $lits = @([regex]::Matches($line, '"((?:[^"`]|`.)*)"') | ForEach-Object { $_.Groups[1].Value })
            if ($lits.Count) { $t = $lits -join $H }
        } elseif ($ext -eq '.cmd' -or $ext -eq '.ps1' -or $ext -eq '.vbs') {
            $t = ($line -replace '![A-Za-z_0-9:~,=-]+!|%~?[A-Za-z_0-9]+%|%~[a-z]*[0-9]|%%~?[a-z]|\{\{[A-Z]+\}\}', $H) -replace '\^([()&<>|^!])', '$1'
            # the batch command in front of a text is not shown: echo, call :say "...", set /p "X=..."
            $t = $t -replace '^\s*''?\s*(?:if [^(]*\(\s*)?(?:>>?"[^"]*"\s*)?(?:@?echo[ (.]|call :\w+ "|set /p "\w+=)', ''
        } else {
            $t = $line -replace '\{\{[^}]*\}\}', $H
        }
        if ($t -and $t.Contains($H)) {
            $pieces = @($t.Split($H) | ForEach-Object { $_ })
            if ((($pieces | Measure-Object -Property Length -Sum).Sum) -ge 6) { $templates.Add($pieces) }
        }
    }
}
# Regex for "any end of s" and "any start of s" (a quoted part may begin or end inside a fixed part of a template).
function Get-SufRx([string]$s) { $r = ''; foreach ($c in $s.ToCharArray()) { $r = if ($r) { "(?:$r)?" + [regex]::Escape([string]$c) } else { [regex]::Escape([string]$c) } }; return "(?:$r)?" }
function Get-PreRx([string]$s) { $r = ''; $a = $s.ToCharArray(); [array]::Reverse($a); foreach ($c in $a) { $r = if ($r) { [regex]::Escape([string]$c) + "(?:$r)?" } else { [regex]::Escape([string]$c) } }; return "(?:$r)?" }
# openStart / openEnd: the quoted text has a placeholder (<...> or ...) right before / after this part, so the part may
# begin / end inside a value. Otherwise a value at its begin or end must be one word (a version, a number, an address).
function Test-Template([string]$p, [bool]$openStart, [bool]$openEnd) {
    foreach ($pc in $templates) {
        # cheap filter: a fixed part of 4 or more characters is in the quoted part, or the part starts inside one
        $hit = $false
        foreach ($x in $pc) { $y = $x.Trim(" .,:;()[]`"'".ToCharArray()); if ($y.Length -ge 4 -and $p.Contains($y)) { $hit = $true; break } }
        if (-not $hit) { continue }
        for ($i = 0; $i -lt $pc.Count; $i++) {
            for ($j = $i + 1; $j -lt $pc.Count; $j++) {
                if ($pc[$i].Length -gt 300 -or $pc[$j].Length -gt 300) { continue }
                $rx = '^(?<a>' + (Get-SufRx $pc[$i]) + ')(?<h1>.+?)'
                $inner = 0
                for ($k = $i + 1; $k -lt $j; $k++) { $rx += [regex]::Escape($pc[$k]) + '(?<h' + ($k + 1) + '>.+?)'; $inner += $pc[$k].Length }
                $rx += '(?<b>' + (Get-PreRx $pc[$j]) + ')$'
                $m = [regex]::Match($p, $rx)
                # The quoted part must begin in a fixed part (or in a value next to a placeholder, or in a one-word
                # value) and end in the same way: a changed word before or after the values is then found.
                if (-not $m.Success) { continue }
                $first = $m.Groups['h1'].Value
                $last = $m.Groups['h' + $j].Value
                # (a one-word value: no space, and a digit, @, \ or . in it, like 595.0.0, 500 or a@b.com)
                if ($pc[$i].Length -gt 0 -and $m.Groups['a'].Length -eq 0 -and -not $openStart -and ($first -match '\s' -or $first -notmatch '[0-9@\\.]')) { continue }
                if ($pc[$j].Length -gt 0 -and $m.Groups['b'].Length -eq 0 -and -not $openEnd -and ($last -match '\s' -or $last -notmatch '[0-9@\\.]')) { continue }
                if (($m.Groups['a'].Length + $m.Groups['b'].Length + $inner) -ge [math]::Min(8, [int]($p.Length / 2))) { return $true }
            }
        }
    }
    return $false
}
function Test-Part([string]$p, [bool]$openStart, [bool]$openEnd) {
    # A part after a placeholder for a folder (<kit folder>\file) starts with "\": the file name is the fixed text.
    foreach ($q in @($p, ($p -replace '^(Passed|Failed)\. ', ''), $p.TrimStart('\'))) {
        if ($corpus.Contains($q)) { return $true }
        $r = $q.TrimEnd('.')
        if ($r.Length -ge 4 -and $corpus.Contains($r)) { return $true }
        if (Test-Template $q $openStart $openEnd) { return $true }
    }
    return $false
}
# Test-Quote: every literal part of a quoted text is in the sources. Returns the missing parts.
function Test-Quote([string]$t) {
    $sep = '<[^>]*>|\.\.\.| N%'
    $parts = [regex]::Split($t, $sep)
    $miss = @()
    for ($i = 0; $i -lt $parts.Count; $i++) {
        $p = $parts[$i].Trim()
        if ($p.Length -lt 4) { continue }
        if (-not (Test-Part $p ($i -gt 0) ($i -lt $parts.Count - 1))) { $miss += $p }
    }
    return , $miss
}
# A quoted file name, path or command (one word with \ or a file extension) is not a screen text.
function Test-IsName([string]$q) { return ($q -notmatch '\s' -and $q -match '\\|\.(json|txt|cmd|exe|ps1|md|html|zip)$') -or $q -match '^\.\\|^(powershell|go|net|netsh) ' }
function Get-Quotes([string]$line) { return @([regex]::Matches($line, '`([^`]+)`') | ForEach-Object { $_.Groups[1].Value }) }

# 5. the test can fail
Check "A made-up text is reported as missing" ((Test-Quote 'Passed. The moon is made of <x> cheese.').Count -ge 1) ""
Check "A text with real values matches its template" ((Test-Quote 'Budget saved: 500 INR a month for the project <id>. Alerts at 50%, 90% and 100%.').Count -eq 0) ""
Check "A changed word in a text with values is reported" ((Test-Quote 'Budget kept: 500 INR a month for the project <id>.').Count -ge 1) ""

# ---- 1. OWNER_REHEARSAL "PASS when you see" ----
$reh = Get-Content -Encoding UTF8 -Path (Join-Path $root "docs\handover\OWNER_REHEARSAL.md")
$n = 0; $bad = @()
foreach ($l in $reh) {
    if ($l -notmatch '\*\*(PASS when you see|If not):\*\*') { continue }
    foreach ($q in (Get-Quotes $l)) {
        if (Test-IsName $q) { continue }
        $n++
        $m = Test-Quote $q
        if ($m.Count) { $bad += "[$q] missing: $($m -join ' | ')" }
    }
}
Check "Every PASS text of OWNER_REHEARSAL.md is in the sources ($n texts)" ($n -ge 40 -and $bad.Count -eq 0) ("`n    " + ($bad -join "`n    "))

# ---- 2. texts quoted in the other documents (the screen texts a person must recognise) ----
$Pinned = @(
    # OWNER_REHEARSAL.md, the steps (not PASS lines)
    'Preparing Google tools (one time, about 1-3 minutes)...',
    'Google tools ready (gcloud <v> in ...)',
    'Google tools: ready in ...',
    'Signed in as <the spare Gmail>.',
    'Firm name (the client''s firm)',
    'Plan:',
    'Start now? (yes or no)',
    'Passed (set: nobody can delete the project by mistake)',
    'Set up the e-mail account now? (yes or no)',
    'Send the test e-mail to which address?',
    'Copy the app password to the clipboard, to paste it in the installer? (yes or no)',
    'Login name of the backup user [aambackup]',
    'Name of the shared folder [aam_backup]',
    'Folder to share',
    'IP address of the main server [LocalSubnet]',
    'Will AAM Backup turn this NAS on by itself?',
    'Will AAM Backup shut this NAS down after its backup?',
    'Filled from (check each page):',
    'Shut Down The NAS Now To Do This Test (make sure that no one uses it)',
    'The clipboard is cleared.',
    'Delete these files now? (Y/N):',
    'Delete this kit folder. Right-click the zip file, Properties, tick Unblock at the bottom, OK.',
    '[OK] The files are not marked as downloaded from the internet.',
    'Not finished: <n> step(s) failed.',
    'The path of the kit folder is longer than 150 characters',
    # FIELD_NAMES.md and CLOUD_SETUP_TOOL.md
    'Found the key file <name> (no values file).',
    'Cloud Storage Name: type it. It is in AAM Cloud values.txt or in the Cloud Setup summary.',
    'No values files found: type the values by hand',
    'Load Values File...',
    'Press C and Enter to copy the app password again. Press Enter when it is pasted in the installer.',
    'Do not copy other text or files until you have pasted it in the installer (or press C to copy it again).',
    'The app password is on the clipboard again.',
    'AAM Cloud Setup test email',
    'Cloud Setup check: OK',
    'Signed in as',
    # START_HERE.template.html, CLOUD_SETUP_TOOL.md, BEFORE_YOU_INSTALL.md, INSTALL_AND_FIRST_DAY.md (2026-12-14 audit)
    'The app password is on the clipboard. Run the installer (3 - Install AAM Backup.cmd) and paste it with Ctrl+V on the Email Account page.',
    'Add people who may see or manage the backups now? (yes or no)',
    'The user aambackup exists. Change the password? [Y/N, default N]',
    'Copy the NAS folder to this PC''s disk or a pen drive, then run it from there.',
    'Move the kit to a folder without ! in its name.',
    'AAM Backup is installed.',
    'AAM Backup is NOT installed',
    'Not Tested (skipped)',
    'Do you want to continue?',
    'Earlier Settings Found',
    'Check Again',
    'Skip This Test',
    'How To Prepare The NAS',
    'Look At These Settings',
    'Check And Restart',
    'Restart AAM Backup',
    'Save NAS Password',
    'Nothing is backed up yet',
    'The first backup runs now',
    'The first backup is not complete yet',
    'Your files are safe in 2 places',
    'Running Now',
    'Last Good Backup',
    'Open Cloud Storage In Google'
)
$bad = @()
foreach ($q in $Pinned) { $m = Test-Quote $q; if ($m.Count) { $bad += "[$q] missing: $($m -join ' | ')" } }
Check "Every pinned screen text is in the sources ($($Pinned.Count))" ($bad.Count -eq 0) ("`n    " + ($bad -join "`n    "))

# ---- 3. field names: one name in every tool (P304) ----
$fnLines = Get-Content -Encoding UTF8 -Path (Join-Path $root "docs\handover\FIELD_NAMES.md") | Where-Object { $_ -match '^\| [A-Z]' }
$fields = @($fnLines | Select-Object -Skip 1 | ForEach-Object { ($_.Trim('|').Split('|')[0].Trim()) -replace ' \(Yes or No\)$', '' })
$valuesGo = Get-Content -Raw -Path (Join-Path $root "tools\cloudsetup\values.go")
$nasCmd = Get-Content -Raw -Path (Join-Path $root "v2\installer\tools\nas\nas_common.cmd")
$iss = Get-Content -Raw -Path (Join-Path $root "v2\installer\aam.iss")
$goLabels = @([regex]::Matches($valuesGo, '(?m)^\s+Lbl\w+\s*=\s*"([^"]+)"') | ForEach-Object { $_.Groups[1].Value })
Check "values.go has the Cloud labels ($($goLabels.Count))" ($goLabels.Count -ge 10) ""
$bad = @()
foreach ($g in $goLabels) { if ($fields -notcontains $g) { $bad += "values.go label not in FIELD_NAMES.md: $g" } }
$ignored = @('NAS IP Address', 'NAS Password', 'App Password')   # the installer ignores these lines on purpose
$noBox = @('NAS IP Address', 'NAS Turns On By Itself', 'NAS Shuts Down After Backup')  # no text box (a tick box or none)
foreach ($f in $fields) {
    # Every field is a label that the installer reads (ApplyValue compares the label in small letters).
    if ($ignored -notcontains $f -and -not $iss.Contains("'" + $f.ToLower() + "'")) { $bad += "aam.iss does not read the label: $f" }
    # ... and the label of an installer box, without the hint in brackets.
    if ($noBox -notcontains $f -and -not ($iss.Contains("'" + $f + ":") -or $iss.Contains("'" + $f + " ("))) { $bad += "aam.iss has no box with the label: $f" }
}
foreach ($f in ($fields | Where-Object { $_ -like 'NAS *' })) {
    if (-not $nasCmd.Contains("$f")) { $bad += "nas_common.cmd does not write the label: $f" }
}
Check "FIELD_NAMES.md, values.go, nas_common.cmd and aam.iss use the same labels ($($fields.Count) fields)" ($fields.Count -ge 18 -and $bad.Count -eq 0) ("`n    " + ($bad -join "`n    "))

# ---- 4. stale words in the kit documents ----
$kitDocs = @(Get-ChildItem (Join-Path $root "docs\handover") -Filter *.md) + @(Get-Item (Join-Path $root "tools\support_kit\START_HERE.template.html")) + @(Get-Item (Join-Path $root "v2\installer\tools\nas\README - Which file do I run.txt"))
$bad = @()
foreach ($d in $kitDocs) {
    $i = 0
    foreach ($l in (Get-Content -Encoding UTF8 -Path $d.FullName)) {
        $i++
        if ($l -match 'oauth_client|AllowDummy|unverified app|unverified-app|test users?\b|GCLOUD_FILES') { $bad += "$($d.Name):$i stale sign-in or gcloud text: $($l.Trim())" }
        if ($l -match 'about 1-2 minutes') { $bad += "$($d.Name):$i old time (the tool says about 1-3 minutes): $($l.Trim())" }
        # Old screen texts that were wrong in the documents (2026-12-14 audit): the history chip says Safe; the clipboard
        # lines of clipboard.go; the NAS question has the user name and [Y/N, default N]; the fill note is on Firm And Cloud.
        if ($l -match 'say Success|Now run the installer and paste|Ctrl\+V on the Email page|press Enter here to clear the clipboard|"Change the password\? Y/N"|first page of the installer says|First page: `Filled from') { $bad += "$($d.Name):$i old screen text: $($l.Trim())" }
        # Cloud Setup waits with the app password on the clipboard while the NAS file runs: the NAS values file is
        # dragged, never copied (Copy replaces the clipboard).
        if ($l -match '(?i)\bcopy\b[^.]{0,20}AAM NAS values\.txt') { $bad += "$($d.Name):$i copies AAM NAS values.txt (drag it: the app password is on the clipboard): $($l.Trim())" }
        # "bucket" only where Google's own word is explained, as Google's console menu name ("Cloud Storage, then
        # Buckets" in the manual fallback), or as a code name, flag or command.
        $plain = [regex]::Replace($l, '`[^`]*`', '')
        $plain = $plain -replace 'Google calls it a bucket|Google lists it under Buckets|under Buckets|\(Google calls it a bucket\)|Google''s name for a cloud storage|Cloud Storage, then Buckets|cloud\.bucket', ''
        if ($plain -match '(?i)\bbuckets?\b') { $bad += "$($d.Name):$i says bucket: $($l.Trim())" }
    }
}
Check "No stale sign-in, gcloud or bucket text in the kit documents ($($kitDocs.Count) files)" ($bad.Count -eq 0) ("`n    " + ($bad -join "`n    "))

if ($All) {
    "`n-- every other quoted text that is not in the sources (review by a person) --"
    foreach ($d in $kitDocs) {
        $i = 0
        foreach ($l in (Get-Content -Encoding UTF8 -Path $d.FullName)) {
            $i++
            $qs = @(Get-Quotes $l) + @([regex]::Matches($l, '<(code|strong|em)>([^<]+)</\1>') | ForEach-Object { [Net.WebUtility]::HtmlDecode($_.Groups[2].Value) })
            $qs += @([regex]::Matches(([regex]::Replace($l, '<[^>]+>', '')), '"([^"]{4,120})"|\*\*([^*]{4,80})\*\*') | ForEach-Object { [Net.WebUtility]::HtmlDecode($_.Groups[1].Value + $_.Groups[2].Value) })
            foreach ($q in $qs) { if (Test-IsName $q) { continue }; $m = Test-Quote $q; if ($m.Count) { "$($d.Name):$i  [$q]" } }
        }
    }
}

""
if ($fail) { "FAILED: $fail check(s)."; exit 1 }
"All checks passed."
exit 0
