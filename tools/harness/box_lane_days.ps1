# Runs a harness lane on the trial box day by day, fully detached from ssh, and stops (without purging) when a
# day fails. Each lab day is one `aamsim run --until-day N` chunk (the first without --resume when the lane has
# no state yet, the rest with --resume). After each chunk it appends a line to the status file and copies the
# chunk's output to <lab root>\<short>\results\run_dayNN.out. Poll the status file over ssh.
#
# Start it ON THE BOX, elevated, detached (never Start-Process inside ssh; it dies with the session):
#   $cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit\box_lane_days.ps1 -Scenario L00c_demo_cut.toml -FromDay 1 -ToDay 3'
#   Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = 'C:\aam_labkit' }
# The parent of the started process is WmiPrvSE, not sshd. Check with
#   Get-CimInstance Win32_Process -Filter "Name='powershell.exe'" | ? CommandLine -like '*box_lane_days*'
#
# A day "fails" when aamsim exits non-zero, or (with -StopOnDiff, the default) when the day's row has judge
# differences. The lane's state, results and box objects are kept for inspection; resume with -FromDay N.
# It never touches C:\AAMBackup* or the AamBackup services.
param(
    [string]$Kit = 'C:\aam_labkit',
    [Parameter(Mandatory)] [string]$Scenario,
    [int]$FromDay = 1,
    [int]$ToDay = 3,
    [string]$LabRoot = 'C:\aam_sim',
    [bool]$StopOnDiff = $true
)
$ErrorActionPreference = 'Stop'
$sc = Join-Path $Kit $Scenario
$name = (Select-String -Path $sc -Pattern '^name\s*=\s*"(L\d\d[^"_]*)' | Select-Object -First 1).Matches.Groups[1].Value
$base = Join-Path $LabRoot $name
$status = Join-Path $Kit "$([IO.Path]::GetFileNameWithoutExtension($Scenario))_status.txt"
function Status($m) { "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) $m" | Add-Content $status }
Status "launcher pid ${PID}: days $FromDay..$ToDay, lane folder $base"
for ($d = $FromDay; $d -le $ToDay; $d++) {
    $out = Join-Path $Kit ("run_day{0:D2}.out" -f $d)
    $resume = Test-Path (Join-Path $base 'state.json')
    $a = @('run', '--aam', "$Kit\aam.exe", '--rclone', "$Kit\rclone.exe", '--until-day', "$d")
    if ($resume) { $a += '--resume' }
    $a += $sc
    Status "day $d start: aamsim $($a -join ' ')"
    $p = Start-Process -FilePath "$Kit\aamsim.exe" -ArgumentList $a -WorkingDirectory $Kit -NoNewWindow -PassThru `
        -RedirectStandardOutput $out -RedirectStandardError "$out.err"
    $p.WaitForExit()
    $code = $p.ExitCode
    $res = Join-Path $base 'results'
    if (Test-Path $res) { Copy-Item $out, "$out.err" $res -Force -ErrorAction SilentlyContinue }
    $row = Join-Path $res ("day-{0:D2}.json" -f $d)
    $judge = '(no day row)'
    if (Test-Path $row) { $j = Get-Content $row -Raw | ConvertFrom-Json; $judge = "$($j.judge); targets: " + (($j.targets | % { "$($_.name)=$($_.judge)" }) -join ', ') + "; mails $(@($j.mails).Count)" }
    Status "day $d end: exit $code; $judge"
    if ($code -ne 0) { Status "STOP: aamsim exit $code on day $d (nothing purged)"; exit 1 }
    if ($StopOnDiff -and $judge -like '*differences*') { Status "STOP: judge differences on day $d (nothing purged)"; exit 1 }
}
Status "DONE days $FromDay..$ToDay"
