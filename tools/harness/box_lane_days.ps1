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
# A remote-NAS lane (scenario lab.nas = "remote", e.g. L00d) needs the real share's password. Pass
# -NasSecretDpapi <file>: a whole-file DPAPI blob in LocalMachine scope holding JSON with the key -NasSecretKey
# (default nas_password), such as the old install's C:\ProgramData\AAM\secrets.dpapi, read only. The value is
# decrypted in memory and handed to aamsim in AAM_INT_NAS_PASSWORD (process environment only); it is never
# written to a file or printed.
#
# Logs: the launcher's own log and the status file go to -LogDir (default <lab root>\<short>\launcher, the
# lane's folder) as well as the status file in the kit folder.
#
# A day "fails" when aamsim exits non-zero, or (with -StopOnDiff, the default) when the day's row has judge
# differences. -NoStopOnDiff runs every day (`-StopOnDiff $false` binds only under -Command, not -File).
# The lane's state, results and box objects are kept for inspection; resume with -FromDay N.
# It never touches C:\AAMBackup* or the AamBackup services.
param(
    [string]$Kit = 'C:\aam_labkit',
    [Parameter(Mandatory)] [string]$Scenario,
    [int]$FromDay = 1,
    [int]$ToDay = 3,
    [string]$LabRoot = 'C:\aam_sim',
    [bool]$StopOnDiff = $true,
    [switch]$NoStopOnDiff,   # run every day even with judge differences (a [bool] cannot be given with -File)
    [string]$NasSecretDpapi = '',
    [string]$NasSecretKey = 'nas_password',
    [string]$LogDir = ''
)
$ErrorActionPreference = 'Stop'
if ($NoStopOnDiff) { $StopOnDiff = $false }
$sc = Join-Path $Kit $Scenario
$name = (Select-String -Path $sc -Pattern '^name\s*=\s*"(L\d\d[^"_]*)' | Select-Object -First 1).Matches.Groups[1].Value
$base = Join-Path $LabRoot $name
if (-not $LogDir) { $LogDir = Join-Path $base 'launcher' }
New-Item -ItemType Directory -Force $LogDir | Out-Null
$stem = [IO.Path]::GetFileNameWithoutExtension($Scenario)
$status = Join-Path $Kit "${stem}_status.txt"
$status2 = Join-Path $LogDir "${stem}_status.txt"
$log = Join-Path $LogDir "${stem}_launcher.log"
function Status($m) {
    $l = "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) $m"
    $l | Add-Content $status; $l | Add-Content $status2; $l | Add-Content $log
}
Status "launcher pid ${PID}: days $FromDay..$ToDay, lane folder $base, logs $LogDir"
if ($NasSecretDpapi) {
    try {
        Add-Type -AssemblyName System.Security
        $blob = [IO.File]::ReadAllBytes($NasSecretDpapi)
        $plain = [Security.Cryptography.ProtectedData]::Unprotect($blob, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
        $obj = [Text.Encoding]::UTF8.GetString($plain).TrimStart([char]0xFEFF) | ConvertFrom-Json
        [Array]::Clear($plain, 0, $plain.Length)
        $pw = [string]$obj.$NasSecretKey
        Remove-Variable obj
        if (-not $pw) { Status "STOP: no '$NasSecretKey' in $NasSecretDpapi"; exit 1 }
        $env:AAM_INT_NAS_PASSWORD = $pw
        Remove-Variable pw
        Status "remote NAS password read from $NasSecretDpapi (key $NasSecretKey) into the process environment only"
    } catch { Status "STOP: cannot read $NasSecretDpapi : $($_.Exception.Message)"; exit 1 }
}
for ($d = $FromDay; $d -le $ToDay; $d++) {
    $out = Join-Path $LogDir ("run_day{0:D2}.out" -f $d)
    $resume = Test-Path (Join-Path $base 'state.json')
    $a = @('run', '--aam', "$Kit\aam.exe", '--rclone', "$Kit\rclone.exe", '--until-day', "$d")
    if ($resume) { $a += '--resume' }
    $a += $sc
    Status "day $d start: aamsim $($a -join ' ')"
    # The mail sink (<lane>\results\mail\mail-NNNNNN.eml): the chunk's mails are the files it adds. The day
    # row's list is kept too; it is the mails in the row's window (L00d: the row and the sink disagreed).
    $sink = Join-Path $base 'results\mail'
    $mailsBefore = @(Get-ChildItem -Path $sink -Filter 'mail-*.eml' -ErrorAction SilentlyContinue).Count
    $p = Start-Process -FilePath "$Kit\aamsim.exe" -ArgumentList $a -WorkingDirectory $Kit -NoNewWindow -PassThru `
        -RedirectStandardOutput $out -RedirectStandardError "$out.err"
    $null = $p.Handle # cache the handle now, or ExitCode comes back empty after the exit (Windows PowerShell 5.1)
    $p.WaitForExit()
    $code = $p.ExitCode
    if ($null -eq $code -or "$code" -eq '') { $code = 'unknown' }
    $res = Join-Path $base 'results'
    if (Test-Path $res) { Copy-Item $out, "$out.err" $res -Force -ErrorAction SilentlyContinue }
    $row = Join-Path $res ("day-{0:D2}.json" -f $d)
    $mailsNew = @(Get-ChildItem -Path $sink -Filter 'mail-*.eml' -ErrorAction SilentlyContinue).Count - $mailsBefore
    $judge = "(no day row); mails sent $mailsNew"
    if (Test-Path $row) {
        $j = Get-Content $row -Raw | ConvertFrom-Json
        # @($null).Count is 1 in PowerShell: count only real subjects (JSON "mails": null is none).
        $inRow = @($j.mails | Where-Object { $_ }).Count
        $judge = "$($j.judge); targets: " + (($j.targets | % { "$($_.name)=$($_.judge)" }) -join ', ') + "; mails sent $mailsNew (day row lists $inRow)"
    }
    Status "day $d end: exit $code; $judge"
    if ("$code" -ne '0') { Status "STOP: aamsim exit $code on day $d (nothing purged)"; exit 1 }
    if ($StopOnDiff -and $judge -like '*differences*') { Status "STOP: judge differences on day $d (nothing purged)"; exit 1 }
}
Status "DONE days $FromDay..$ToDay"
