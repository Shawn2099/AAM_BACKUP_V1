# Test of the site problem card (docs\handover\SITE_PROBLEM_CARD.md, made by make_problem_card.ps1).
#   1. the committed card is exactly what the sources make (no drift);
#   2. every [FAILED] text of nas_common.cmd has a row (parsed here on its own, not with the generator's code);
#   3. every Cloud Setup problem (Title and Fix in problems.go) has a row;
#   4. every curated row still quotes a text that is in its source file (check.go, aam.iss, the Cloud Setup sources);
#   5. the number of Failed texts in check.go and aam.iss is the number the card was written for: a new one means a
#      new row is needed (then change the numbers here).
#   powershell -NoProfile -ExecutionPolicy Bypass -File tools\support_kit\problem_card_test.ps1
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent (Split-Path -Parent $here)
$fail = 0
function Check($name, $ok, $detail) { if ($ok) { "PASS  $name" } else { "FAIL  $name  $detail"; $script:fail++ } }

$out = & powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $here "make_problem_card.ps1") -Check
Check "The committed card is what the sources make" ($LASTEXITCODE -eq 0) ($out -join ' ')

$card = Get-Content -Raw -Encoding UTF8 -Path (Join-Path $root "docs\handover\SITE_PROBLEM_CARD.md")
$cmd = Get-Content -Raw -Path (Join-Path $root "v2\installer\tools\nas\nas_common.cmd")

# 2. NAS: each message, with every !VAR! as "anything", must be the first cell of a row.
$msgs = @()
foreach ($m in [regex]::Matches($cmd, 'call :(?:fail|stopearly) "([^"]*)"')) { $msgs += $m.Groups[1].Value }
foreach ($m in [regex]::Matches($cmd, '(?m)^\s*echo \[FAILED\] (.+?)\r?$')) { if ($m.Groups[1].Value -notmatch '%~') { $msgs += $m.Groups[1].Value.Trim() } }
$msgs = $msgs | Select-Object -Unique
Check "nas_common.cmd has [FAILED] texts" ($msgs.Count -ge 30) "found $($msgs.Count)"
$missing = @()
foreach ($t in $msgs) {
    $rx = '(?m)^\| ' + (([regex]::Escape($t)) -replace '!\w+!(\\\.!\w+!)?', '.+?') + ' \|'
    if ($card -notmatch $rx) { $missing += $t }
}
Check "Every [FAILED] text of nas_common.cmd has a row ($($msgs.Count))" ($missing.Count -eq 0) ("missing: " + ($missing -join ' || '))

# 3. Cloud Setup: Title and Fix of every KnownProblems entry.
$pg = Get-Content -Raw -Path (Join-Path $root "tools\cloudsetup\problems.go")
$unq = { param($s) $s -replace '\\"', '"' }
$titles = @([regex]::Matches($pg, '(?m)^\s+Title:\s+"((?:[^"\\]|\\.)*)"') | ForEach-Object { & $unq $_.Groups[1].Value })
$fixes = @([regex]::Matches($pg, '(?m)^\s+Fix:\s+"((?:[^"\\]|\\.)*)"') | ForEach-Object { & $unq $_.Groups[1].Value })
Check "problems.go has problems" ($titles.Count -ge 15 -and $titles.Count -eq $fixes.Count) "$($titles.Count) titles, $($fixes.Count) fixes"
$missing = @()
for ($i = 0; $i -lt $titles.Count; $i++) {
    if (-not $card.Contains("| " + $titles[$i] + " | " + $fixes[$i] + " |")) { $missing += $titles[$i] }
}
Check "Every Cloud Setup problem has a row with its fix ($($titles.Count))" ($missing.Count -eq 0) ("missing: " + ($missing -join ' || '))

# 4. curated rows quote real texts
. (Join-Path $here "make_problem_card.ps1")
$bad = @()
foreach ($r in ($CloudExtra + $Installer)) {
    $src = Get-Content -Raw -Path (Join-Path $root $r.File)
    if (-not $src.Contains($r.Src)) { $bad += "$($r.File): $($r.Src)" }
    if (-not $card.Contains($r.See)) { $bad += "not on the card: $($r.See)" }
}
Check "Every curated row quotes a text that is in its source ($(($CloudExtra + $Installer).Count))" ($bad.Count -eq 0) ($bad -join ' || ')

# 5. sentinels
$checkGo = Get-Content -Raw -Path (Join-Path $root "v2\internal\setup\check.go")
$iss = Get-Content -Raw -Path (Join-Path $root "v2\installer\aam.iss")
$nFail = ([regex]::Matches($checkGo, 'CheckFail,')).Count
$nIss = ([regex]::Matches($iss, "'FAIL', '")).Count
Check "check.go has 26 Failed texts and aam.iss 2 (else review section 3 of the card)" ($nFail -eq 26 -and $nIss -eq 2) "check.go $nFail, aam.iss $nIss"

# the card is plain: no tab, no stray placeholder
Check "No NAS variable is left on the card" ($card -notmatch '![A-Z0-9_]+!') ""

if ($fail) { "FAILED: $fail"; exit 1 } else { "All problem card checks passed."; exit 0 }
