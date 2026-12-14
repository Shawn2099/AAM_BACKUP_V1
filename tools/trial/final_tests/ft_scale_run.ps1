# Test 3, step 2: Run Backup Now for the NAS and the cloud with the scale data in the source. Samples aam.exe, rclone.exe and
# MsMpEng.exe every second (procs_*.csv) and the dashboard (login, /health, /status, /runs) every 5 s with ft_dash_probe.py.
# Then an independent check of ScaleTest against both copies with rclone (NAS by download, cloud by MD5).
param([string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300', [string]$Tag = 'scale_add', [switch]$NoVerify)
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Add-Type -AssemblyName System.Security
Initialize-Evidence $Evid
$sd = Join-Path $Evid 'scale'; New-Item -ItemType Directory -Force $sd | Out-Null
$stop = Join-Path $sd "$Tag.stop"; Remove-Item $stop -ErrorAction SilentlyContinue
# dashboard probe (password from the DPAPI file, only in the child's environment)
$blob = [IO.File]::ReadAllBytes('C:\v2trial_stage\fresh_secrets\admin_password.dpapi')
$pw = [Text.Encoding]::UTF8.GetString([Security.Cryptography.ProtectedData]::Unprotect($blob, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)).Trim()
$psi = New-Object Diagnostics.ProcessStartInfo
$psi.FileName = $script:Python; $psi.Arguments = "-I `"$PSScriptRoot\ft_dash_probe.py`" `"$sd\dash_$Tag.csv`" 14400 5 `"$stop`""
$psi.UseShellExecute = $false; $psi.CreateNoWindow = $true; $psi.EnvironmentVariables['AAM_PW'] = $pw
$probe = [Diagnostics.Process]::Start($psi); $pw = $null
Write-Log "probe started pid $($probe.Id)" 'scale_log.txt'
Start-Sleep 20
$t0 = Get-Date
Write-Log "free: E: $([math]::Round((Get-PSDrive E).Free/1GB,1)) GB; source ScaleTest: $((Get-TreeSize 'E:\v2trial_source\FY26-27\ScaleTest').Files) files" 'scale_log.txt'
$out = [ordered]@{}
foreach ($t in @('nas', 'cloud')) {
    $r = Invoke-AamRun -Target $t -Tag "${Tag}_$t" -MaxMinutes 200
    Write-Log "$Tag $t : row $($r.RowId) status $($r.Row.status) reason '$($r.Row.status_reason)' run $($r.RunSeconds) s, queue wait $($r.QueueWaitSeconds) s" 'scale_log.txt'
    Write-Log "  summary: $($r.RunSummary)" 'scale_log.txt'
    $out[$t] = [pscustomobject]@{ row = $r.RowId; status = $r.Row.status; reason = $r.Row.status_reason; run_seconds = $r.RunSeconds; queue_wait_s = $r.QueueWaitSeconds; start = $r.Row.started_at; end = $r.Row.ended_at; peak = $r.Peak; summary = $r.RunSummary; logdir = $r.RunLogDir }
}
Start-Sleep 20
Set-Content $stop 'stop'
Start-Sleep 8
# dashboard summary
$d = Import-Csv "$sd\dash_$Tag.csv"
$sum = $d | Group-Object path | ForEach-Object { $s = $_.Group | % { [double]$_.seconds } | Sort-Object; [pscustomobject]@{ path = $_.Name; n = $s.Count; avg = [math]::Round(($s | Measure-Object -Average).Average, 3); p95 = $s[[math]::Min($s.Count - 1, [int][math]::Floor($s.Count * 0.95))]; max = $s[-1]; errors = @($_.Group | ? { $_.code -notmatch '^200$' }).Count } }
$sum | Format-Table -Auto | Out-String | Add-Content (Join-Path $sd "dash_summary_$Tag.txt")
$out.dash = $sum
if (-not $NoVerify) {
    $sec = $null
    $blob = [IO.File]::ReadAllBytes('C:\ProgramData\AAM\secrets.dpapi')
    $plain = [Security.Cryptography.ProtectedData]::Unprotect($blob, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
    $sec = [Text.Encoding]::UTF8.GetString($plain).TrimStart([char]0xFEFF) | ConvertFrom-Json; [Array]::Clear($plain, 0, $plain.Length)
    $rclone = 'C:\Program Files\AAM Backup\rclone.exe'
    $obs = (Invoke-UpgExe -File $rclone -ArgList @('obscure', [string]$sec.nas_password)).Out.Trim()
    $envNas = @{ RCLONE_CONFIG_NASX_TYPE = 'smb'; RCLONE_CONFIG_NASX_HOST = 'DESKTOP-N7II2M6'; RCLONE_CONFIG_NASX_USER = 'aambackup'; RCLONE_CONFIG_NASX_PASS = $obs; RCLONE_CONFIG_NASX_DOMAIN = 'DESKTOP-N7II2M6' }
    $envGcs = @{ RCLONE_CONFIG_GCSX_TYPE = 'google cloud storage'; RCLONE_CONFIG_GCSX_SERVICE_ACCOUNT_CREDENTIALS = [string]$sec.gcs_key_json; RCLONE_CONFIG_GCSX_BUCKET_POLICY_ONLY = 'true' }
    $sec = $null
    $src = 'E:\v2trial_source\FY26-27\ScaleTest'
    $v = [ordered]@{}
    foreach ($x in @(@{ n = 'nas'; remote = 'NASX:aam_nas/v2trial/FY26-27/ScaleTest'; e = $envNas; extra = @('--download') }, @{ n = 'cloud'; remote = 'GCSX:aam-backup-demo-innovizta/v2trial/FY26-27/ScaleTest'; e = $envGcs; extra = @() })) {
        $sw = [Diagnostics.Stopwatch]::StartNew()
        $r = Invoke-UpgExe -File $rclone -ArgList (@('check', $src, $x.remote, '--one-way', '--combined', "$sd\check_$($Tag)_$($x.n).txt") + $x.extra) -EnvAdd $x.e -TimeoutSec 3600
        $lines = if (Test-Path "$sd\check_$($Tag)_$($x.n).txt") { Get-Content "$sd\check_$($Tag)_$($x.n).txt" } else { @() }
        $v[$x.n] = [pscustomobject]@{ exit = $r.Exit; seconds = [int]$sw.Elapsed.TotalSeconds; equal = @($lines | ? { $_ -like '= *' }).Count; differ = @($lines | ? { $_ -like '* *' -and $_ -notlike '= *' }).Count; tail = ($r.Out -split "`n" | Select-Object -Last 4) -join ' | ' }
        Write-Log "independent check $($x.n): exit $($r.Exit), equal $($v[$x.n].equal), not equal $($v[$x.n].differ), $($v[$x.n].seconds) s" 'scale_log.txt'
    }
    $out.verify = $v
}


