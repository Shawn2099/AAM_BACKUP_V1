# Test 1 of the 2.1.1 final tests: restore from the NAS and from the cloud with the product's `aam restore`,
# a by-hand single file and sub-folder restore (P214: the product restores whole FY folders only), the live-source guard.
# Compares every file by SHA-256 against the live source. Reads the live source and the backups; writes only under -Root.
param([string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300', [string]$Stamp = (Get-Date -Format 'HHmm'))
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Add-Type -AssemblyName System.Security
Initialize-Evidence $Evid
$Root = "E:\restore_test_$Stamp"
$Src = 'E:\v2trial_source\FY26-27'
$sd = Join-Path $Evid 'restore'; New-Item -ItemType Directory -Force $sd | Out-Null
$result = [ordered]@{}
New-Item -ItemType Directory -Force $Root | Out-Null
Write-Log "restore test root $Root" 'restore_log.txt'

# --- before: source listing (path, size, mtime) and last backup end times
function Get-List([string]$p) { Get-ChildItem -LiteralPath ('\\?\' + $p) -Recurse -File -Force | ForEach-Object { '{0}|{1}|{2}' -f $_.FullName.Substring(4 + $p.Length), $_.Length, $_.LastWriteTime.ToString('s') } | Sort-Object }
Get-List $Src | Set-Content (Join-Path $sd 'source_before.txt') -Encoding UTF8
$runs = Get-Runs 6
Format-UpgRuns $runs | Set-Content (Join-Path $sd 'runs_before.txt') -Encoding UTF8
$lastNas = ($runs | ? { $_.target -eq 'nas' -and $_.status -eq 'SUCCESS' } | select -Last 1).ended_at
$lastCloud = ($runs | ? { $_.target -eq 'cloud' -and $_.status -eq 'SUCCESS' } | select -Last 1).ended_at
Write-Log "last SUCCESS ended: nas $lastNas cloud $lastCloud" 'restore_log.txt'
$result.last_nas = $lastNas; $result.last_cloud = $lastCloud

# --- 1a. guard: restore into the live source must be refused (typed answers; never YES)
function Invoke-Restore([string]$tag, [string]$stdin, [int]$timeout = 900) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $r = Invoke-UpgExe -File $script:Aam -ArgList @('restore') -StdIn $stdin -TimeoutSec $timeout
    $sw.Stop()
    $out = "# stdin: " + ($stdin -replace "`n", ' / ') + "`r`n# exit $($r.Exit)  seconds $([int]$sw.Elapsed.TotalSeconds)`r`n" + $r.Out
    Set-Content -LiteralPath (Join-Path $sd "restore_$tag.out") -Value $out -Encoding UTF8
    return [pscustomobject]@{ Exit = $r.Exit; Out = $r.Out; Seconds = [math]::Round($sw.Elapsed.TotalSeconds, 1) }
}
$g = "2`n1`nE:\v2trial_source\FY26-27\restore_here`nE:\v2trial_source`nE:\v2trial_source\FY26-27`nE:\v2trial_source\..\v2trial_source\FY26-27\x`n\\DESKTOP-N7II2M6\aam_nas\v2trial\x`nq`n"
$gr = Invoke-Restore 'guard_nas' $g
Write-Log "guard run (NAS) exit $($gr.Exit); source still untouched check below" 'restore_log.txt'
$g2 = "1`n1`nE:\v2trial_source\FY26-27\restore_here`nq`n"
$gr2 = Invoke-Restore 'guard_cloud' $g2
$result.guard_nas_exit = $gr.Exit; $result.guard_cloud_exit = $gr2.Exit
$result.guard_refusals = ([regex]::Matches($gr.Out + $gr2.Out, 'Do not restore into the live data folder\. Live files can be lost\.')).Count

# --- 1b/1c. whole FY restore from NAS and cloud
foreach ($t in @(@{ n = 'nas'; ans = '2'; last = $lastNas }, @{ n = 'cloud'; ans = '1'; last = $lastCloud })) {
    $dest = Join-Path $Root $t.n
    $r = Invoke-Restore ("whole_" + $t.n) ("{0}`n1`n{1}`nYES`n" -f $t.ans, $dest)
    Write-Log "restore $($t.n): exit $($r.Exit) in $($r.Seconds) s" 'restore_log.txt'
    $result["restore_$($t.n)_exit"] = $r.Exit; $result["restore_$($t.n)_seconds"] = $r.Seconds
    if (Test-Path -LiteralPath $dest) {
        $c = Compare-Trees -Ref $Src -Other $dest -Report (Join-Path $sd "hash_$($t.n).tsv")
        Write-Log ("compare $($t.n): source $($c.RefCount) restored $($c.OtherCount) SAME $($c.Same) DIFFERENT $($c.Different) MISSING $($c.Missing) EXTRA $($c.Extra)") 'restore_log.txt'
        $result["hash_$($t.n)"] = $c
    }
}

# --- 1d. by hand: a single file and a sub-folder, from the NAS and from the cloud (rclone; secrets only in memory)
$sec = $null
$blob = [IO.File]::ReadAllBytes('C:\ProgramData\AAM\secrets.dpapi')
$plain = [Security.Cryptography.ProtectedData]::Unprotect($blob, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
$sec = [Text.Encoding]::UTF8.GetString($plain).TrimStart([char]0xFEFF) | ConvertFrom-Json
[Array]::Clear($plain, 0, $plain.Length)
$rclone = 'C:\Program Files\AAM Backup\rclone.exe'
$obs = (Invoke-UpgExe -File $rclone -ArgList @('obscure', [string]$sec.nas_password)).Out.Trim()   # short-lived argument on this box only
$envNas = @{ RCLONE_CONFIG_NASX_TYPE = 'smb'; RCLONE_CONFIG_NASX_HOST = 'DESKTOP-N7II2M6'; RCLONE_CONFIG_NASX_USER = 'aambackup'; RCLONE_CONFIG_NASX_PASS = $obs; RCLONE_CONFIG_NASX_DOMAIN = 'DESKTOP-N7II2M6' }
$envGcs = @{ RCLONE_CONFIG_GCSX_TYPE = 'google cloud storage'; RCLONE_CONFIG_GCSX_SERVICE_ACCOUNT_CREDENTIALS = [string]$sec.gcs_key_json; RCLONE_CONFIG_GCSX_BUCKET_POLICY_ONLY = 'true' }
$sec = $null
# pick one stable file and one sub-folder from the source listing
$files = Get-ChildItem -LiteralPath $Src -Recurse -File | ? { $_.Length -gt 1000 -and $_.FullName.Length -lt 200 -and $_.Name -match '^[\x20-\x7e]+$' }
$oneFile = $files | Sort-Object LastWriteTime | select -First 1
$relFile = $oneFile.FullName.Substring($Src.Length + 1)
$subDir = Get-ChildItem -LiteralPath $Src -Directory | Where-Object { $_.Name -match '^[\x20-\x7e]+$' } | Sort-Object { (Get-ChildItem $_.FullName -Recurse -File).Count } | select -Last 1
$relDir = $subDir.Name
Write-Log "by-hand file: $relFile; sub-folder: $relDir" 'restore_log.txt'
$result.byhand_file = $relFile; $result.byhand_dir = $relDir
foreach ($t in @(@{ n = 'nas'; remote = 'NASX:aam_nas/v2trial/FY26-27'; e = $envNas }, @{ n = 'cloud'; remote = 'GCSX:aam-backup-demo-innovizta/v2trial/FY26-27'; e = $envGcs })) {
    $df = Join-Path $Root ("byhand_file_" + $t.n)
    $dd = Join-Path $Root ("byhand_dir_" + $t.n)
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $r1 = Invoke-UpgExe -File $rclone -ArgList @('copyto', ($t.remote + '/' + ($relFile -replace '\\', '/')), (Join-Path $df ($oneFile.Name)), '--log-level', 'INFO') -EnvAdd $t.e -TimeoutSec 300
    $s1 = $sw.Elapsed.TotalSeconds; $sw.Restart()
    $r2 = Invoke-UpgExe -File $rclone -ArgList @('copy', ($t.remote + '/' + ($relDir -replace '\\', '/')), $dd, '--log-level', 'INFO') -EnvAdd $t.e -TimeoutSec 300
    $s2 = $sw.Elapsed.TotalSeconds
    Set-Content (Join-Path $sd "byhand_$($t.n).out") -Value ("file: exit $($r1.Exit) s=$s1`r`n$($r1.Out)`r`ndir: exit $($r2.Exit) s=$s2`r`n$($r2.Out)") -Encoding UTF8
    $h1 = if (Test-Path -LiteralPath (Join-Path $df $oneFile.Name)) { (Get-FileHash (Join-Path $df $oneFile.Name)).Hash } else { 'missing' }
    $hs = (Get-FileHash -LiteralPath $oneFile.FullName).Hash
    $c = Compare-Trees -Ref (Join-Path $Src $relDir) -Other $dd -Report (Join-Path $sd "hash_byhand_dir_$($t.n).tsv")
    Write-Log ("by-hand $($t.n): file exit $($r1.Exit) ($([math]::Round($s1,1)) s) hash equal: $($h1 -eq $hs); dir exit $($r2.Exit) ($([math]::Round($s2,1)) s) source $($c.RefCount) got $($c.OtherCount) SAME $($c.Same) DIFF $($c.Different) MISSING $($c.Missing) EXTRA $($c.Extra)") 'restore_log.txt'
    $result["byhand_$($t.n)"] = [pscustomobject]@{ file_exit = $r1.Exit; file_equal = ($h1 -eq $hs); file_s = [math]::Round($s1, 1); dir_exit = $r2.Exit; dir_s = [math]::Round($s2, 1); dir = $c }
}

# --- after: source must be untouched
Get-List $Src | Set-Content (Join-Path $sd 'source_after.txt') -Encoding UTF8
$result.source_changed_during_test = ((Get-FileHash (Join-Path $sd 'source_before.txt')).Hash -ne (Get-FileHash (Join-Path $sd 'source_after.txt')).Hash)
$result.root = $Root
$result | ConvertTo-Json -Depth 6 | Set-Content (Join-Path $sd 'restore_result.json') -Encoding UTF8
Write-Log 'restore test done' 'restore_log.txt'
$result | ConvertTo-Json -Depth 6
