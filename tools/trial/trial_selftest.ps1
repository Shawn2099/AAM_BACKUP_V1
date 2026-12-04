# trial_selftest.ps1 - local checks of the trial scripts. Touches NO real destination, no service, no share.
#   1. parse every script,  2. pure-logic checks (quiet window, prefix guard, lab file text, restore answers,
#   output parser, hand rclone args, seed plan, tree compare on temp folders),
#   3. a -DryRun run of both trials into a temp tree (no processes started, nothing real),
#   4. optional (-LabAam <path to a testseams aam.exe>): render a lab file for each instance and run
#      `aam.exe --lab-file <file> version`, which validates the lab file and touches nothing.
param([string]$LabAam = '', [string]$Rclone = '', [string]$Temp = '')
$ErrorActionPreference = 'Stop'
if (-not $Temp) { $Temp = Join-Path ([IO.Path]::GetTempPath()) ('aam_trial_selftest_' + [guid]::NewGuid().ToString('N').Substring(0, 8)) }
$top = Join-Path $Temp 'aam_lab'
New-Item -ItemType Directory -Force $top | Out-Null
$fail = 0
function Check { param([bool]$c, [string]$m) if ($c) { Write-Host "ok   $m" } else { Write-Host "FAIL $m"; $script:fail++ } }

# 1 parse
foreach ($f in 'trial_lib', 'trial_restore', 'trial_adopt', 'trial_ctl', 'trial_cleanup', 'trial_selftest') {
    $e = $null; $t = $null
    [void][System.Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot "$f.ps1"), [ref]$t, [ref]$e)
    Check ($e.Count -eq 0) "parses: $f.ps1"
    $raw = [IO.File]::ReadAllBytes((Join-Path $PSScriptRoot "$f.ps1"))
    Check (-not ($raw | Where-Object { $_ -gt 127 })) "ascii only: $f.ps1"
}

# 2 pure logic
. (Join-Path $PSScriptRoot 'trial_lib.ps1')
$tc = New-TrialContext -Name 'adopt' -Suffix '_st' -LabTop $top -DataTop (Join-Path $Temp 'data\aam_lab') -CloudTop (Join-Path $Temp 'cloud\aam_lab') -DryRun
Check (Test-QuietWindow ([datetime]'2026-12-05 22:30:00')) 'quiet 22:30'
Check (Test-QuietWindow ([datetime]'2026-12-05 02:59:59')) 'quiet 02:59'
Check (-not (Test-QuietWindow ([datetime]'2026-12-05 03:00:00'))) 'not quiet 03:00'
Check (-not (Test-QuietWindow ([datetime]'2026-12-05 22:29:59'))) 'not quiet 22:29'
Check (Test-LabPrefix 'aam-v2-test-restore_a') 'prefix ok'
Check (Test-LabPrefix 'aam-v2-test-restore') 'prefix ok, empty suffix'
Check (-not (Test-LabPrefix 'aam_lab_trial_restore_a')) 'old aam_lab_trial_ prefix refused'
Check (-not (Test-LabPrefix 'v2trial')) 'prefix v2trial refused'
Check (-not (Test-LabPrefix '')) 'empty prefix refused'
Check (-not (Test-LabPrefix 'aam_lab_trial_x/../v2trial')) 'path trick refused'
Check ((New-RestoreAnswers $true 'nas' 1 'E:\r') -eq "2`n1`nE:\r`nYES`n`n") 'restore answers nas'
Check ((New-RestoreAnswers $true 'cloud' 1 'E:\r') -eq "1`n1`nE:\r`nYES`n`n") 'restore answers cloud'
Check ((New-RestoreAnswers $false 'cloud' 1 'E:\r') -eq "1`nE:\r`nYES`n`n") 'restore answers no nas'
$rows = ConvertFrom-RunOutput "FY26-27: Completed (12 files, 3456 bytes)`nFY26-27: Safety stop: decision needed (0 files, 0 bytes) - Backup target has files but no backup marker`nnoise"
Check ($rows.Count -eq 2 -and $rows[0].Files -eq 12 -and $rows[1].Fault -like '*no backup marker') 'run output parser'
$plan = Get-SeedPlan
Check ($plan.Count -ge 30) "seed plan has $($plan.Count) files"
Check (@($plan | Where-Object { $_.Path -like '*~$*' -or $_.Path -like '*Thumbs.db' -or $_.Path -like '*desktop.ini' }).Count -eq 0) 'seed plan has no excluded names'
Check (@($plan | Select-Object -ExpandProperty Path | Sort-Object -Unique).Count -eq $plan.Count) 'seed plan paths unique'
$a = Get-HandUploadArgs -Kind 'nas' -Src 'S' -Dest 'D' -LogFile 'L'
Check (($a -join ' ') -match '--exclude /\.AAM_TARGET_MOUNTED' -and $a[0] -eq 'copy') 'hand args nas'
$i = New-LabInstance -Key 'main' -Short 'TRIAL_ADOPT_ST' -Port 18992 -NasFolder $tc.Folder
$txt = New-LabFileText $i
$keys = @($txt -split "`n" | Where-Object { $_ -match '^[a-z_]+ = ' } | ForEach-Object { ($_ -split ' = ')[0] })
Check ($keys.Count -eq 13) "lab file has 13 keys (got $($keys.Count))"
Check ($txt -match 'service_name = "AamLab_TRIAL_ADOPT_ST"') 'lab service name'
Check ($txt -match 'home = "[A-Za-z]:\\\\') 'lab home doubled backslashes'
Check ($txt -notmatch 'C:\\\\AAMBackup') 'no production path'
$thrown = $false; try { New-LabInstance -Key 'bad' -Short 'X' -Port 8443 | Out-Null } catch { $thrown = $true }
Check $thrown 'port 8443 refused'
$thrown = $false; try { New-LabInstance -Key 'bad2' -Short 'X' -Port 18991 -RealCloud -RealBucket 'b' -CloudPrefix 'v2trial/x' | Out-Null } catch { $thrown = $true }
Check $thrown 'real prefix v2trial refused'
$ans = (New-AnswersJson $i 'Passw0rd-lab-1') | ConvertFrom-Json
Check ($ans.cloud_schedule -eq 'manual' -and $ans.nas_schedule -eq 'manual' -and $ans.nas_path -like '\\*aam_lab_trial_*') 'answers manual schedules and lab NAS path'
Check (-not ((New-AnswersJson $i 'x') -match 'smtp_password|gcs_key|nas_password')) 'answers carry no secrets'
$k = New-FakeGcsKey 'Trial_Adopt'
Check (($k | ConvertFrom-Json).client_email -like '*@lab.invalid' -and $k -notmatch "`n") 'fake key shape, one line'
# tree compare on temp folders
$d1 = Join-Path $Temp 'cmp1'; $d2 = Join-Path $Temp 'cmp2'
$tcReal = $global:TC; $tcReal.DryRun = $false
New-TrialSource -SourceRoot $d1 -FyName 'FY26-27' | Out-Null
Copy-Item (Join-Path $d1 'FY26-27') $d2 -Recurse
$c = Compare-Trees -Ref (Join-Path $d1 'FY26-27') -Other $d2 -ReportPath (Join-Path $Temp 'cmp_a.txt') -Title 'selftest equal'
Check ($c.Differences -eq 0 -and $c.Same -eq $plan.Count) "compare equal trees: $($c.Same) same"
[IO.File]::WriteAllBytes((Join-Path $d2 'GST\Document 01 (GST).dat'), [byte[]](1, 2, 3))
Remove-Item (Join-Path $d2 'Notes\Document 01 (Notes).dat')
[IO.File]::WriteAllBytes((Join-Path $d2 'extra.txt'), [byte[]](9))
$c = Compare-Trees -Ref (Join-Path $d1 'FY26-27') -Other $d2 -ReportPath (Join-Path $Temp 'cmp_b.txt') -Title 'selftest differ'
Check ($c.Different -eq 1 -and $c.Missing -eq 1 -and $c.Extra -eq 1 -and $c.Differences -eq 3) 'compare finds 1 DIFF, 1 MISSING, 1 EXTRA'
$tcReal.DryRun = $true

# 3 dry run of both trials
foreach ($t in 'restore', 'adopt') {
    $args2 = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', (Join-Path $PSScriptRoot "trial_$t.ps1"), '-Suffix', '_dry', '-LabTop', $top,
        '-DataTop', (Join-Path $Temp 'data\aam_lab'), '-CloudTop', (Join-Path $Temp 'cloud\aam_lab'), '-Kit', (Join-Path $Temp 'nokit'), '-DryRun', '-NoQuietCheck')
    $out = & powershell.exe @args2 2>&1 | Out-String
    $ec = $LASTEXITCODE
    $st = Join-Path $top "aam_lab_trial_$t`_dry\launcher\${t}_status.txt"
    $txt = ''; if (Test-Path $st) { $txt = Get-Content $st -Raw }
    Check ($ec -eq 0) "dry run $t exit 0 (got $ec)"
    if ($ec -ne 0) { Write-Host $out }
    Check ($txt -match 'DONE trial') "dry run $t reached DONE"
    Check ($txt -notmatch 'FAIL') "dry run $t has no FAIL line"
    # resume: a second start skips every step
    $out = & powershell.exe @args2 2>&1 | Out-String
    $txt2 = Get-Content $st -Raw
    Check (([regex]::Matches($txt2, 'SKIP \(done')).Count -ge 5) "dry run $t second start skips finished steps"
    # stop.request stops before the first step
    $sf = Join-Path $top "aam_lab_trial_$t`_dry\launcher\stop.request"
    Set-Content $sf 'selftest'
    Remove-Item (Join-Path $top "aam_lab_trial_$t`_dry\launcher\state.txt")
    $out = & powershell.exe @args2 2>&1 | Out-String
    Check ($LASTEXITCODE -eq 2) "dry run $t with stop.request exits 2 (got $LASTEXITCODE)"
    Remove-Item $sf
}

# 4 optional lab file validation with a real lab build
if ($LabAam) {
    foreach ($key in 'main', 'wrong') {
        $inst = New-LabInstance -Key "chk$key" -Short "TRIAL_CHK$($key.ToUpper())" -Port 18995 -NasFolder 'aam_lab_trial_chk'
        New-Item -ItemType Directory -Force $inst.Base | Out-Null
        Write-TextFile $inst.LabFile (New-LabFileText $inst)
        Write-TextFile $inst.Offset "0 0`n"
        $o = & $LabAam --lab-file $inst.LabFile version 2>&1 | Out-String
        Check ($LASTEXITCODE -eq 0) "lab build accepts the lab file ($key): $($o.Trim())"
    }
}
# 5 the REAL process path (DryRun off): Invoke-Proc quoting, stdin, env; Invoke-Aam; the hand rclone commands
$tcReal.DryRun = $false
$e0 = ConvertFrom-RunOutput ''
Check ($e0.Count -eq 0) 'no rows parsed from empty output (count 0, not 1)'
$e2 = ConvertFrom-RunOutput "FY26-27: Completed (1 files, 2 bytes)`nFY26-27: Completed (3 files, 4 bytes)"
Check ($e2.Count -eq 2) 'two rows parsed from two lines'
$p = Invoke-Proc -Exe 'powershell.exe' -ArgList @('-NoProfile', '-Command', '[Console]::In.ReadToEnd(); $env:TRIAL_X; "a b"') -Stdin "line one`n" -Env @{ TRIAL_X = 'envvalue' } -TimeoutSec 60
Check ($p.Exit -eq 0 -and $p.Out -match 'line one' -and $p.Out -match 'envvalue' -and $p.Out -match 'a b') 'Invoke-Proc: arguments with spaces, stdin and env reach the child'
if ($LabAam) {
    $inst = New-LabInstance -Key 'chkreal' -Short 'TRIAL_CHKREAL' -Port 18996 -NasFolder 'aam_lab_trial_chk'
    New-Item -ItemType Directory -Force $inst.Base | Out-Null
    Write-TextFile $inst.LabFile (New-LabFileText $inst); Write-TextFile $inst.Offset "0 0`n"
    $inst.Aam = $LabAam
    $v = Invoke-Aam $inst @('version') -Tag 'selftest_version' -TimeoutSec 60 -NoEnv
    Check ($v.Exit -eq 0 -and $v.Out -match 'aam') 'Invoke-Aam runs the lab build with --lab-file'
}
if ($Rclone) {
    $rc = Join-Path $Temp 'rc'
    $src = Join-Path $rc 'src'
    $n = New-TrialSource -SourceRoot $src -FyName 'FY 26-27'
    $fy = Join-Path $src 'FY 26-27'
    [IO.File]::WriteAllBytes((Join-Path $fy 'Notes\~$lock.dat'), [byte[]](1))
    [IO.File]::WriteAllBytes((Join-Path $fy 'Thumbs.db'), [byte[]](1))
    $ri = @{ Rclone = $Rclone }
    foreach ($kind in 'cloud', 'nas') {
        if ($kind -eq 'cloud') { $dest = 'aam_gcs:' + (Join-Path $rc 'cloudroot') + '\FY26-27'; $envh = Get-StandInEnv; $plain = Join-Path $rc 'cloudroot\FY26-27' }
        else { $dest = Join-Path $rc 'nasroot\FY26-27'; $envh = @{}; $plain = $dest }
        $a = Get-HandUploadArgs -Kind $kind -Src $fy -Dest $dest -LogFile (Join-Path $rc "hand_$kind.log")
        $r = Invoke-Proc -Exe $Rclone -ArgList $a -Env $envh -TimeoutSec 300 -Label "selftest hand copy $kind"
        Check ($r.Exit -eq 0) "hand rclone copy ($kind) exit 0 (got $($r.Exit): $($r.Err))"
        $chk = Join-Path $rc "check_$kind.txt"
        $r = Invoke-Proc -Exe $Rclone -ArgList (Get-HandCheckArgs -Src $fy -Dest $dest -Combined $chk) -Env $envh -TimeoutSec 300 -Label "selftest hand check $kind"
        Check ($r.Exit -eq 0) "hand rclone check ($kind) exit 0 (got $($r.Exit): $($r.Err))"
        $lines = @(Get-Content $chk | Where-Object { $_ -notmatch '^= ' })
        Check ($lines.Count -eq 0) "rclone check combined file has only '=' lines ($kind)"
        $c = Compare-Trees -Ref $fy -Other $plain -ReportPath (Join-Path $rc "hash_$kind.txt") -Title "selftest $kind"
        Check ($c.Same -eq $plan.Count -and $c.Missing -eq 2 -and $c.Extra -eq 0 -and $c.Different -eq 0) "copy has all $($plan.Count) files, and not the 2 excluded names ($kind): same $($c.Same) missing $($c.Missing)"
    }
}
$tcReal.DryRun = $true

Write-Host "selftest temp tree: $Temp (kept)"
if ($fail) { Write-Host "$fail check(s) FAILED"; exit 1 } else { Write-Host 'all checks passed'; exit 0 }
