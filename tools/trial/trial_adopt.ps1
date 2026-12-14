# trial_adopt.ps1 - TRIAL B: hand first upload, then adopt (P194, P196). Written, not run before 2026-12-05.
# Start it through trial_ctl.ps1 (detached). Read docs/experiments/TRIAL_RESTORE_ADOPT_README.md first.
#
# Part 1, instance "main" (the folder name matches): seed a small lab source with one FY folder, upload it BY HAND
#   with rclone (the RUNBOOK section 6 commands) to a lab NAS folder and a lab cloud folder, install the lab
#   instance, first run must stop at the marker check (AAM-DST-10), `aam decide adopt_target`, the next run copies
#   nothing, a later edit copies exactly that file.
# Part 2, instance "wrong" (the year is copied under a different folder name): source folder "FY 26-27", hand copy
#   "FY26-27". P196(2) says the year is copied again under the source's name. This part RECORDS what happens.
# Lab names only. Nothing is deleted. Secrets stay in memory and in stdin pipes.
param(
    [string]$Suffix = '', [string]$Kit = 'C:\aam_labkit_TRIAL',
    [string]$LabTop = 'C:\aam_lab', [string]$DataTop = 'E:\aam_lab', [string]$CloudTop = 'F:\aam_lab',
    [string]$NasHost = 'DESKTOP-N7II2M6', [string]$NasShare = 'aam_nas', [string]$NasUser = 'aambackup',
    [string]$NasSecretDpapi = 'C:\ProgramData\AAM_pre_v1_20261204\secrets.dpapi',
    [switch]$DryRun, [switch]$NoQuietCheck, [switch]$SkipWrongName
)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'trial_lib.ps1')
$tc = New-TrialContext -Name 'adopt' -Suffix $Suffix -Kit $Kit -LabTop $LabTop -DataTop $DataTop -CloudTop $CloudTop `
    -NasHost $NasHost -NasShare $NasShare -NasUser $NasUser -NasSecretDpapi $NasSecretDpapi -DryRun:$DryRun -NoQuietCheck:$NoQuietCheck

$short1 = 'TRIAL_ADOPT' + $Suffix.ToUpper().Replace('_', '')
$short2 = 'TRIAL_ADOPTW' + $Suffix.ToUpper().Replace('_', '')
$nasMain = $tc.Folder
$nasWrong = $tc.Folder + '_wrong'
$FY = 'FY26-27'
$FYWRONG = 'FY 26-27'
$BLOCK_RE = 'DST-10|no backup marker|decision needed'

function Invoke-HandUpload {
    # The RUNBOOK section 6 hand upload of one year folder; then a hand `rclone check` of the result.
    param($i, [string]$Kind, [string]$SrcFy, [string]$DestFy, [string]$Tag)
    $log = Pj $tc.StepsDir ("hand_${Tag}_$($i.Key).rclone.log")
    $chk = Pj $tc.StepsDir ("hand_${Tag}_$($i.Key).check.txt")
    $env = @{}
    if ($Kind -eq 'nas') { $dest = $i.NasPath + '\' + $DestFy; Connect-Share } else { $dest = 'aam_gcs:' + $i.CloudRoot + '\' + $DestFy; $env = Get-StandInEnv }
    try {
        $a = Get-HandUploadArgs -Kind $Kind -Src $SrcFy -Dest $dest -LogFile $log
        $r = Invoke-Proc -Exe $i.Rclone -ArgList $a -Env $env -TimeoutSec 1800 -OutFile (Get-OutFile "hand_$Tag") -Label "hand rclone copy ($Kind)"
        Assert-That ($r.Exit -eq 0) "hand rclone copy to $Kind exit $($r.Exit): $($r.Err)"
        $c = Invoke-Proc -Exe $i.Rclone -ArgList (Get-HandCheckArgs -Src $SrcFy -Dest $dest -Combined $chk) -Env $env -TimeoutSec 900 -OutFile (Get-OutFile "handcheck_$Tag") -Label "hand rclone check ($Kind)"
        Assert-That ($c.Exit -eq 0) "hand rclone check of the $Kind copy exit $($c.Exit) (see $chk)"
    } finally { if ($Kind -eq 'nas') { Disconnect-Share } }
    return $dest
}

function Test-MarkerOnNas {
    param($i)
    if ($tc.DryRun) { return $false }
    Connect-Share
    try { return (Test-Path -LiteralPath ($i.NasPath + '\.AAM_TARGET_MOUNTED')) } finally { Disconnect-Share }
}
function Test-MarkerOnCloud {
    param($i)
    return (Test-Path -LiteralPath (Pj $i.CloudRoot '.AAM_TARGET_MOUNTED'))
}

function Assert-BlockedRun {
    # First run of a hand-uploaded, marker-less destination: no copy, stopped at the marker check.
    param($i, [string]$Target, [string]$Tag)
    $r = Invoke-Backup $i $Target $Tag
    $st = Save-Status $i "status_$Tag"
    $text = $r.Out + "`n" + $r.Err + "`n" + $st
    $files = 0; foreach ($x in $r.Rows) { $files += $x.Files }
    Assert-That ($text -match $BLOCK_RE) "the first $Target run must stop at the marker check (expected AAM-DST-10 / 'no backup marker' / 'decision needed' in the run output or aam status)"
    Assert-That ($files -eq 0) "the stopped $Target run copied 0 files (rows say $files)"
    $mk = if ($Target -eq 'nas') { Test-MarkerOnNas $i } else { Test-MarkerOnCloud $i }
    Assert-That (-not $mk) "no marker was written on the $Target destination by the stopped run"
    return "exit $($r.Exit); $($r.Summary); marker absent; blocked text found"
}

function Invoke-Adopt {
    param($i, [string]$Target, [string]$Tag)
    $r = Invoke-Aam $i @('decide', 'adopt_target', '--target', $Target, '--yes') -Tag $Tag -TimeoutSec 300
    Assert-That ($r.Exit -eq 0) "decide adopt_target --target $Target exit $($r.Exit): $($r.Err) $($r.Out)"
    Assert-That ($r.Out -match 'Saved') "decide adopt_target printed 'Saved (decision N)' (got: $($r.Out.Trim()))"
    return $r.Out.Trim()
}

function Assert-NothingCopied {
    param($i, [string]$Target, [string]$Tag, [string]$SrcFy, [string]$DestFyPath)
    $r = Invoke-Backup $i $Target $Tag
    $files = 0; $bytes = 0; foreach ($x in $r.Rows) { $files += $x.Files; $bytes += $x.Bytes }
    $copied = Get-CopiedCount $r.RunDirs
    $cs = Get-CopiedTxtState $r.RunDirs
    Assert-That ($r.Exit -eq 0) "adopted $Target run exit $($r.Exit) (rows: $($r.Summary))"
    Assert-That ($r.Rows.Count -ge 1) "the adopted $Target run printed at least one row (got: $($r.Out))"
    Assert-That ($files -eq 0 -and $bytes -eq 0) "adopted $Target run: 0 files and 0 bytes copied (rows say $files files, $bytes bytes)"
    Assert-That ($copied -le 0) "adopted $Target run: no 'Copied' line in its transfer log (found $copied)"
    $mk = if ($Target -eq 'nas') { Test-MarkerOnNas $i } else { Test-MarkerOnCloud $i }
    Assert-That $mk "marker now exists on the $Target destination (the decision wrote it)"
    return "exit $($r.Exit); $($r.Summary); copied lines in transfer log $(if ($copied -lt 0) { 'NO LOG FOUND (row counts are the only evidence)' } else { $copied }); copied.txt: $cs; marker present"
}

function Compare-Dest {
    param($i, [string]$Target, [string]$SrcFy, [string]$DestFy, [string]$Tag)
    if ($Target -eq 'nas') {
        Connect-Share
        try { $c = Compare-Trees -Ref $SrcFy -Other ($i.NasPath + '\' + $DestFy) -ReportPath (Get-EvidencePath "hash_${Tag}") -Title "$Tag source vs NAS $DestFy" }
        finally { Disconnect-Share }
    } else {
        $c = Compare-Trees -Ref $SrcFy -Other (Pj $i.CloudRoot $DestFy) -ReportPath (Get-EvidencePath "hash_${Tag}") -Title "$Tag source vs cloud stand-in $DestFy"
    }
    return $c
}

$code = Invoke-TrialMain -What 'trial B (hand upload, adopt)' -Body {
    $m = New-LabInstance -Key 'main' -Short $short1 -Port 18992 -NasFolder $nasMain
    $w = $null
    if (-not $SkipWrongName) { $w = New-LabInstance -Key 'wrong' -Short $short2 -Port 18993 -NasFolder $nasWrong }
    $ports = @(18992); if ($w) { $ports += 18993 }

    Invoke-Step 'preflight' {
        Test-Preflight -Ports $ports
        Assert-That (Test-ShareFolderState $nasMain) "NAS folder $nasMain must not exist yet (a lab folder is never reused: start with a new -Suffix)"
        if ($w) { Assert-That (Test-ShareFolderState $nasWrong) "NAS folder $nasWrong must not exist yet" }
        Assert-That (-not (Test-Path $m.CloudRoot)) "cloud stand-in folder $($m.CloudRoot) must not exist yet"
        'elevated, kit ok, ports free, lab NAS folders and cloud stand-in folders are new'
    }

    Invoke-Step 'seed_main' {
        $n = New-TrialSource -SourceRoot $m.Source -FyName $FY
        Assert-That ($n -ge 30) "seeded at least 30 files (got $n)"
        $mf = Get-TreeHashes (Pj $m.Source $FY)
        Write-TextFile (Pj $tc.Evidence 'manifest_main_source.txt') ((($mf.Values | Sort-Object Path | ForEach-Object { "$($_.Sha)  $($_.Size)  $($_.Path)" })) -join "`r`n")
        "seeded $n files under $($m.Source)\$FY; manifest saved in evidence"
    }

    Invoke-Step 'hand_upload_nas' {
        $d = Invoke-HandUpload $m 'nas' (Pj $m.Source $FY) $FY 'nas'
        "rclone copy then rclone check ok: $d"
    }
    Invoke-Step 'hand_upload_cloud' {
        $d = Invoke-HandUpload $m 'cloud' (Pj $m.Source $FY) $FY 'cloud'
        "rclone copy then rclone check ok: $d"
    }

    Invoke-Step 'install_main' {
        Install-LabInstance $m
        "installed $($m.Service); service stopped, task disabled, both schedules manual"
    }

    Invoke-Step 'first_run_nas_must_stop' { Assert-BlockedRun $m 'nas' 'run1_nas' }
    Invoke-Step 'first_run_cloud_must_stop' { Assert-BlockedRun $m 'cloud' 'run1_cloud' }

    Invoke-Step 'adopt_nas' { Invoke-Adopt $m 'nas' 'decide_nas' }
    Invoke-Step 'adopt_cloud' { Invoke-Adopt $m 'cloud' 'decide_cloud' }

    Invoke-Step 'run2_nas_copies_nothing' { Assert-NothingCopied $m 'nas' 'run2_nas' }
    Invoke-Step 'run2_cloud_copies_nothing' { Assert-NothingCopied $m 'cloud' 'run2_cloud' }

    Invoke-Step 'hash_after_adopt' {
        $a = Compare-Dest $m 'nas' (Pj $m.Source $FY) $FY 'main_nas_after_adopt'
        $b = Compare-Dest $m 'cloud' (Pj $m.Source $FY) $FY 'main_cloud_after_adopt'
        Assert-That ($a.Differences -eq 0 -and $b.Differences -eq 0) "destinations equal the source after adopt (NAS differences $($a.Differences), cloud differences $($b.Differences))"
        "NAS: SAME $($a.Same), differences $($a.Differences); cloud: SAME $($b.Same), differences $($b.Differences)"
    }

    Invoke-Step 'edit_one_file_then_runs' {
        $f = Pj (Pj $m.Source $FY) 'Notes\Document 01 (Notes).dat'
        $fs = [IO.File]::Open($f, [IO.FileMode]::Append); $x = New-DeterministicBytes 7001 2048; $fs.Write($x, 0, $x.Length); $fs.Dispose()
        $out = @()
        foreach ($t in 'nas', 'cloud') {
            $r = Invoke-Backup $m $t "run3_$t"
            $files = 0; foreach ($y in $r.Rows) { $files += $y.Files }
            Assert-That ($r.Exit -eq 0) "run after one edit ($t) exit $($r.Exit): $($r.Summary)"
            Assert-That ($files -eq 1) "exactly the 1 edited file is copied to $t (rows say $files)"
            $out += "$t copied $files file"
        }
        $a = Compare-Dest $m 'nas' (Pj $m.Source $FY) $FY 'main_nas_after_edit'
        $b = Compare-Dest $m 'cloud' (Pj $m.Source $FY) $FY 'main_cloud_after_edit'
        Assert-That ($a.Differences -eq 0 -and $b.Differences -eq 0) "destinations equal the source after the edit (NAS $($a.Differences), cloud $($b.Differences))"
        ($out -join '; ') + '; hashes equal'
    }

    if ($w) {
        # Wrong-name case. The product names the year folder after the SOURCE folder ("FY 26-27") and remembers
        # that name; the hand copy used "FY26-27". P196(2) expects the year to be copied again under "FY 26-27".
        # This part records what happens; it fails only when a step cannot be carried out at all.
        Invoke-Step 'wrong_seed' {
            $n = New-TrialSource -SourceRoot $w.Source -FyName $FYWRONG
            "seeded $n files under $($w.Source)\$FYWRONG"
        }
        Invoke-Step 'wrong_hand_upload_nas' { $d = Invoke-HandUpload $w 'nas' (Pj $w.Source $FYWRONG) $FY 'nas'; "hand copy to $d" }
        Invoke-Step 'wrong_hand_upload_cloud' { $d = Invoke-HandUpload $w 'cloud' (Pj $w.Source $FYWRONG) $FY 'cloud'; "hand copy to $d" }
        Invoke-Step 'wrong_install' { Install-LabInstance $w; "installed $($w.Service)" }
        Invoke-Step 'wrong_run1_nas' {
            $r = Invoke-Backup $w 'nas' 'wrong_run1_nas'; $st = Save-Status $w 'wrong_status_nas'
            "OBSERVED: exit $($r.Exit); $($r.Summary); blocked text present: $(($r.Out + $st) -match $BLOCK_RE)"
        }
        Invoke-Step 'wrong_run1_cloud' {
            $r = Invoke-Backup $w 'cloud' 'wrong_run1_cloud'; $st = Save-Status $w 'wrong_status_cloud'
            "OBSERVED: exit $($r.Exit); $($r.Summary); blocked text present: $(($r.Out + $st) -match $BLOCK_RE)"
        }
        Invoke-Step 'wrong_adopt' {
            $a = Invoke-Adopt $w 'nas' 'wrong_decide_nas'
            $b = Invoke-Adopt $w 'cloud' 'wrong_decide_cloud'
            "nas: $a; cloud: $b"
        }
        Invoke-Step 'wrong_run2' {
            $o = @()
            foreach ($t in 'nas', 'cloud') {
                $r = Invoke-Backup $w $t "wrong_run2_$t"
                $files = 0; foreach ($y in $r.Rows) { $files += $y.Files }
                $copied = Get-CopiedCount $r.RunDirs
                $o += "OBSERVED $t after adopt: exit $($r.Exit); rows say $files files; Copied lines in log $copied; $($r.Summary)"
                Set-Fact "wrong_run2_${t}_files" "$files"
            }
            # Where the year ended up: folder names at the destinations.
            Connect-Share
            $nd = '(dry run)'
            try { if (-not $tc.DryRun) { $nd = @(Get-ChildItem -LiteralPath $w.NasPath -Directory -ErrorAction SilentlyContinue | ForEach-Object { $_.Name }) -join ', ' } } finally { Disconnect-Share }
            $cd = @(Get-ChildItem -LiteralPath $w.CloudRoot -Directory -ErrorAction SilentlyContinue | ForEach-Object { $_.Name }) -join ', '
            $o += "NAS folders now: [$nd]"
            $o += "cloud stand-in folders now: [$cd]"
            $o += 'P196(2) expects the year copied again under "FY 26-27": compare the two lists with that'
            $o
        }
    }

    Invoke-Step 'evidence' {
        Set-Fact 'real_fingerprint_end' (Get-RealInstallFingerprint)
        $s = Get-Fact 'real_fingerprint_start'; $e = Get-Fact 'real_fingerprint_end'
        Write-Status "real install fingerprint at end: $e"
        Assert-That ($s -eq $e) 'the real install is unchanged between start and end of the trial'
        Copy-Evidence 'end of trial B'
        "evidence under $($tc.Base) and $($tc.EvidenceNas); real install unchanged"
    }
}
exit $code
