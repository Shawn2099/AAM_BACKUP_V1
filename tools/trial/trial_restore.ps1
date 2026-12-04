# trial_restore.ps1 - TRIAL A: restore (P214). Written, not run before 2026-12-05.
# Start it through trial_ctl.ps1 (detached). Read docs/experiments/TRIAL_RESTORE_ADOPT_README.md first.
#
# Instance "std": a lab install with a NAS destination (a lab folder on the dev PC share) and the cloud stand-in
#   (a local folder behind the remote aam_gcs:). Seeds one FY folder, backs up to both, changes the source,
#   backs up again, then `aam restore` from the NAS and from the cloud stand-in, SHA-256 of every file against the
#   live source (exit evidence: 0 differences), and a by-hand restore of the OLD copy of a file from the NAS
#   _versions folder, compared with the hash recorded before the change.
# Optional instance "real" (-RealCloud): a cloud-only lab install on the REAL bucket under the prefix
#   aam-v2-test-restore<suffix>/ (tests use only aam-v2-test* prefixes; never v2trial/, never empty). Needs the real key from the old install's DPAPI
#   file. Restores that prefix with `aam restore` and fetches an older object generation through the GCS JSON API
#   (rclone 1.76 cannot see noncurrent versions). Without -RealCloud the older-version step is SKIPPED, not passed.
param(
    [string]$Suffix = '', [string]$Kit = 'C:\aam_labkit_TRIAL',
    [string]$LabTop = 'C:\aam_lab', [string]$DataTop = 'E:\aam_lab', [string]$CloudTop = 'F:\aam_lab',
    [string]$NasHost = 'DESKTOP-N7II2M6', [string]$NasShare = 'aam_nas', [string]$NasUser = 'aambackup',
    [string]$NasSecretDpapi = 'C:\ProgramData\AAM_pre_v1_20261204\secrets.dpapi',
    [switch]$RealCloud, [string]$RealBucket = '',
    [switch]$DryRun, [switch]$NoQuietCheck
)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'trial_lib.ps1')
$tc = New-TrialContext -Name 'restore' -Suffix $Suffix -Kit $Kit -LabTop $LabTop -DataTop $DataTop -CloudTop $CloudTop `
    -NasHost $NasHost -NasShare $NasShare -NasUser $NasUser -NasSecretDpapi $NasSecretDpapi -DryRun:$DryRun -NoQuietCheck:$NoQuietCheck

$short1 = 'TRIAL_RESTORE' + $Suffix.ToUpper().Replace('_', '')
$short2 = 'TRIAL_RESTOREREAL' + $Suffix.ToUpper().Replace('_', '')
$FY = 'FY26-27'
$GROW = 'Ledgers\Document 01 (Ledgers).dat'
$SAME = 'GST\Document 01 (GST).dat'
$realPrefix = ('aam-v2-test-restore' + $Suffix.ToLower())

function Invoke-RestoreAndCompare {
    param($i, [bool]$HasNas, [string]$From, [string]$Tag)
    $dest = Pj $i.Restored ($Tag + '_' + (Get-Date).ToString('HHmmss'))   # new name per attempt: a failed restore leaves its folder
    Assert-That (-not (Test-Path -LiteralPath $dest)) "restore destination $dest must not exist yet"
    if ($From -eq 'nas') { Disconnect-Share }   # aam restore opens its own session with the same login
    $r = Invoke-AamRestore $i $HasNas $From $dest $Tag
    Assert-That ($r.Exit -eq 0) "aam restore from $From exit $($r.Exit): $($r.Out)"
    Assert-That ($r.Files -gt 0) "aam restore from $From printed 'Done. N files restored' with N > 0 (output: $($r.Out))"
    $c = Compare-Trees -Ref (Pj $i.Source $FY) -Other $dest -ReportPath (Get-EvidencePath "hash_restore_$Tag") -Title "live source vs aam restore from $From"
    Write-Status "hash report $($c.Report): SAME $($c.Same); DIFFERENT $($c.Different); MISSING $($c.Missing); EXTRA $($c.Extra); DIFFERENCES $($c.Differences)"
    Assert-That ($c.Differences -eq 0) "restore from $From equals the source: $($c.Differences) differences (see $($c.Report))"
    return "restored $($r.Files) files; compared $($c.OtherCount); SAME $($c.Same); DIFFERENCES 0"
}

# Reads a GCS object generation through the JSON API (read-only scope). The key comes from memory, never from disk.
function Get-GcsToken {
    param([string]$KeyJson)
    $k = $KeyJson | ConvertFrom-Json
    Enable-Tls12
    $b64 = { param([byte[]]$b) ([Convert]::ToBase64String($b)).TrimEnd('=').Replace('+', '-').Replace('/', '_') }
    $now = [int]([DateTimeOffset]::UtcNow.ToUnixTimeSeconds())
    $hdr = & $b64 ([Text.Encoding]::UTF8.GetBytes('{"alg":"RS256","typ":"JWT"}'))
    $claim = @{ iss = $k.client_email; scope = 'https://www.googleapis.com/auth/devstorage.read_only'; aud = 'https://oauth2.googleapis.com/token'; iat = $now; exp = $now + 3000 } | ConvertTo-Json -Compress
    $pay = & $b64 ([Text.Encoding]::UTF8.GetBytes($claim))
    $pem = ($k.private_key -replace '-----[A-Z ]+-----', '' -replace '\s', '')
    $key = [Security.Cryptography.CngKey]::Import([Convert]::FromBase64String($pem), [Security.Cryptography.CngKeyBlobFormat]::Pkcs8PrivateBlob)
    $rsa = New-Object Security.Cryptography.RSACng($key)
    $sig = $rsa.SignData([Text.Encoding]::UTF8.GetBytes("$hdr.$pay"), [Security.Cryptography.HashAlgorithmName]::SHA256, [Security.Cryptography.RSASignaturePadding]::Pkcs1)
    $jwt = "$hdr.$pay." + (& $b64 $sig)
    $resp = Invoke-RestMethod -Method Post -Uri 'https://oauth2.googleapis.com/token' -Body @{ grant_type = 'urn:ietf:params:oauth:grant-type:jwt-bearer'; assertion = $jwt }
    return $resp.access_token
}

function Get-RealKeyCompact {
    # The real service-account key from the old install's DPAPI file, as one compact JSON line, in memory only.
    $o = Get-DpapiObject $tc.NasSecretDpapi
    $k = [string]$o.gcs_key_json; $o = $null
    if ($k.Length -lt 100) { throw 'no gcs_key_json in the old install secrets' }
    return ($k | ConvertFrom-Json | ConvertTo-Json -Compress)
}

$code = Invoke-TrialMain -What 'trial A (restore)' -Body {
    $s = New-LabInstance -Key 'std' -Short $short1 -Port 18990 -NasFolder $tc.Folder
    $r2 = $null
    if ($RealCloud) {
        if (-not $RealBucket) { throw 'with -RealCloud give -RealBucket <bucket name> (the lab prefix is fixed by the script)' }
        $r2 = New-LabInstance -Key 'real' -Short $short2 -Port 18991 -RealCloud -RealBucket $RealBucket -CloudPrefix $realPrefix
    }
    $ports = @(18990); if ($r2) { $ports += 18991 }
    $src = Pj $s.Source $FY

    Invoke-Step 'preflight' {
        Test-Preflight -Ports $ports
        Assert-That (Test-ShareFolderState $tc.Folder) "NAS folder $($tc.Folder) must not exist yet (start with a new -Suffix)"
        Assert-That (-not (Test-Path $s.CloudRoot)) "cloud stand-in folder $($s.CloudRoot) must not exist yet"
        'elevated, kit ok, ports free, lab NAS folder and cloud stand-in are new'
    }

    Invoke-Step 'seed' {
        $n = New-TrialSource -SourceRoot $s.Source -FyName $FY
        Assert-That ($n -ge 30) "seeded at least 30 files (got $n)"
        $mf = Get-TreeHashes $src
        Write-TextFile (Pj $tc.Evidence 'manifest_original_source.txt') ((($mf.Values | Sort-Object Path | ForEach-Object { "$($_.Sha)  $($_.Size)  $($_.Path)" })) -join "`r`n")
        "seeded $n files under $src; original manifest saved"
    }

    Invoke-Step 'install' { Install-LabInstance $s; "installed $($s.Service); service stopped, task disabled, both schedules manual" }

    Invoke-Step 'backup1' {
        $o = @()
        foreach ($t in 'nas', 'cloud') {
            $r = Invoke-Backup $s $t "backup1_$t"
            $files = 0; foreach ($x in $r.Rows) { $files += $x.Files }
            Assert-That ($r.Exit -eq 0) "first $t backup exit $($r.Exit): $($r.Summary) $($r.Err)"
            Assert-That ($files -ge 30) "first $t backup copied at least 30 files (rows say $files)"
            $o += "$t exit 0, $files files"
        }
        $o
    }

    Invoke-Step 'change_source' {
        $rec = Invoke-SourceChange -SourceRoot $s.Source -FyName $FY -RecordPath (Pj $tc.Evidence 'changes_recorded.txt')
        "source changed and recorded: $($rec.Count) lines in evidence\changes_recorded.txt (old and new hashes)"
    }

    Invoke-Step 'backup2' {
        $o = @()
        foreach ($t in 'nas', 'cloud') {
            $r = Invoke-Backup $s $t "backup2_$t"
            $files = 0; foreach ($x in $r.Rows) { $files += $x.Files }
            Assert-That ($r.Exit -eq 0) "second $t backup exit $($r.Exit): $($r.Summary) $($r.Err)"
            Assert-That ($files -ge 3) "second $t backup copied at least the 3 changed or new files (rows say $files)"
            $o += "$t exit 0, $files files"
        }
        $o
    }

    Invoke-Step 'restore_nas_and_hash' { Invoke-RestoreAndCompare $s $true 'nas' 'nas' }
    Invoke-Step 'restore_cloud_standin_and_hash' { Invoke-RestoreAndCompare $s $true 'cloud' 'cloud' }

    Invoke-Step 'hand_restore_nas_versions' {
        # The superseded copies sit in <nas path>\_versions\<yyyy-MM-dd_HHmm>_<FY>\ . Restore them by hand with
        # rclone copyto and check each against the hash recorded BEFORE the change.
        $rec = Pj $tc.Evidence 'changes_recorded.txt'
        $env = @{}
        Connect-Share
        try {
            $vroot = $s.NasPath + '\_versions'
            if ($tc.DryRun) { $vroot = Join-Path $tc.Base '_dryrun_no_share' }
            Assert-That (Test-Path -LiteralPath $vroot) "NAS _versions folder exists at $vroot"
            $o = @()
            foreach ($pair in @(@('EDIT_GROW', $GROW), @('EDIT_SAMESIZE', $SAME), @('DELETE', 'Bills\Document 02 (Bills).dat'))) {
                $old = Get-RecordedValue $rec $pair[0] 'old'
                $leaf = Split-Path $pair[1] -Leaf
                $hits = @(Get-ChildItem -LiteralPath $vroot -Recurse -File -Filter $leaf -ErrorAction SilentlyContinue)
                Assert-That ($hits.Count -ge 1) "_versions holds an old copy of '$leaf' (found $($hits.Count))"
                $ok = $false; $n = 0
                foreach ($h in $hits) {
                    $n++
                    $out = Pj $s.Restored ("hand_nas_versions\$($pair[0])_$n\$leaf")
                    $a = @('copyto', $h.FullName, $out)
                    $r = Invoke-Proc -Exe $s.Rclone -ArgList $a -Env $env -TimeoutSec 300 -OutFile (Get-OutFile "hand_versions_$($pair[0])_$n") -Label "hand rclone copyto _versions ($leaf)"
                    Assert-That ($r.Exit -eq 0) "hand rclone copyto from _versions exit $($r.Exit)"
                    if (-not $tc.DryRun) {
                        $got = Get-FileSha256 $out
                        Write-Status "_versions copy $($h.FullName) -> sha256 $got ; recorded original $old"
                        if ($got -eq $old) { $ok = $true }
                    }
                }
                Assert-That $ok "one _versions copy of '$leaf' equals the ORIGINAL hash $old"
                $o += "$($pair[0]) $leaf restored by hand, equals original"
            }
        } finally { Disconnect-Share }
        $o
    }

    if ($r2) {
        $rsrc = Pj $r2.Source $FY
        Invoke-Step 'real_install' {
            $kc = Get-RealKeyCompact
            Install-LabInstance $r2 -GcsKeyJson $kc
            $kc = $null
            "installed $($r2.Service) on bucket $($r2.Bucket), prefix $($r2.Prefix)/ (key by stdin, not shown)"
        }
        Invoke-Step 'real_seed_backup1' {
            $n = New-TrialSource -SourceRoot $r2.Source -FyName $FY
            $h = Get-FileSha256 (Pj $rsrc $GROW)
            Set-Fact 'real_grow_original_sha' $h
            $r = Invoke-Backup $r2 'cloud' 'real_backup1' 2400
            Assert-That ($r.Exit -eq 0) "real-bucket first backup exit $($r.Exit): $($r.Summary) $($r.Err)"
            "seeded $n files; original sha256 of '$GROW' recorded; backup 1: $($r.Summary)"
        }
        Invoke-Step 'real_change_backup2' {
            $fs = [IO.File]::Open((Pj $rsrc $GROW), [IO.FileMode]::Append); $x = New-DeterministicBytes 9101 4096; $fs.Write($x, 0, $x.Length); $fs.Dispose()
            $r = Invoke-Backup $r2 'cloud' 'real_backup2' 2400
            Assert-That ($r.Exit -eq 0) "real-bucket second backup exit $($r.Exit): $($r.Summary) $($r.Err)"
            "edited '$GROW' (grown); backup 2: $($r.Summary)"
        }
        Invoke-Step 'real_restore_and_hash' {
            # no NAS in this instance: aam restore skips the target question
            Invoke-RestoreAndCompare $r2 $false 'cloud' 'real_cloud'
        }
        Invoke-Step 'real_older_generation' {
            # rclone 1.76 has no --gcs-versions: ask the JSON API for the generations of one object.
            $kc = Get-RealKeyCompact
            $tok = Get-GcsToken $kc
            $kc = $null
            $obj = $r2.Prefix + '/' + $FY + '/' + ($GROW -replace '\\', '/')
            $h = @{ Authorization = "Bearer $tok" }
            $base = 'https://storage.googleapis.com/storage/v1/b/' + $r2.Bucket + '/o'
            $list = Invoke-RestMethod -Headers $h -Uri ($base + '?versions=true&prefix=' + [uri]::EscapeDataString($obj))
            $items = @($list.items | Where-Object { $_.name -eq $obj })
            Write-Status "generations of gs://$($r2.Bucket)/$obj : $($items.Count) (live: $(@($items | Where-Object { -not $_.timeDeleted }).Count))"
            $old = @($items | Where-Object { $_.timeDeleted })
            if ($old.Count -eq 0) {
                Write-Status 'FINDING: no noncurrent generation was listed. Bucket versioning may be off, or the second backup did not replace the object. Not a pass.'
                Set-Fact 'real_older_generation' 'NOT_FOUND'
                return 'NO OLDER GENERATION LISTED (recorded as a finding, not a pass)'
            }
            $want = Get-Fact 'real_grow_original_sha'
            $out = Pj $r2.Restored 'hand_older_generation\older.dat'
            New-Item -ItemType Directory -Force (Split-Path $out) | Out-Null
            $ok = $false
            foreach ($g in $old) {
                Invoke-WebRequest -Headers $h -UseBasicParsing -OutFile $out -Uri ($base + '/' + [uri]::EscapeDataString($obj) + '?generation=' + $g.generation + '&alt=media')
                $got = Get-FileSha256 $out
                Write-Status "generation $($g.generation) sha256 $got ; original $want"
                if ($got -eq $want) { $ok = $true; break }
            }
            Assert-That $ok 'one older object generation equals the original file hash'
            Set-Fact 'real_older_generation' 'PASS'
            'older generation downloaded by the JSON API equals the original hash'
        }
    }

    Invoke-Step 'evidence' {
        Set-Fact 'real_fingerprint_end' (Get-RealInstallFingerprint)
        $a = Get-Fact 'real_fingerprint_start'; $b = Get-Fact 'real_fingerprint_end'
        Write-Status "real install fingerprint at end: $b"
        Assert-That ($a -eq $b) 'the real install is unchanged between start and end of the trial'
        Copy-Evidence 'end of trial A'
        $skipped = ''
        if (-not $r2) { $skipped = ' Older object version from the bucket: SKIPPED (no -RealCloud), not passed.' }
        "evidence under $($tc.Base) and $($tc.EvidenceNas); real install unchanged.$skipped"
    }
}
exit $code
