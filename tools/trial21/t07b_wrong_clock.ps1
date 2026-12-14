# t07b_wrong_clock.ps1 - one DAYTIME boot with a wrong clock (a dead CMOS battery), then a safe clock repair.
# OWNER APPROVAL REQUIRED: this reboots the trial box (normally never restarted) and runs it with a wrong date.
# Purpose: row 13: with a clock years back, AAM must run NO backup/check/FY step, stamp nothing, send one critical mail
# if mail can still go (TLS may fail under a wrong date: that is an observation), and resume when the clock is right.
# New in 2.1 (#39/#41): a clock 5-60 min off no longer blocks next-year folder creation; deadlines are not stored under
# an unchecked clock. -Mode Skew -Minutes N tests that small skew WITHOUT a reboot.
# The program never sets the clock (P188). This script does, and records how to undo.
# Preconditions: owner approval (-OwnerApproved); no RUNNING/QUEUED row; the box has Windows Time as a non-domain machine
#   (it will NOT step a clock more than 15 h wrong by itself, V30; check w32tm /query /status); 10:00-14:00 for Set;
#   the wrong clock should stay under 30 minutes. Fix is allowed at ANY time of day (never blocked by the quiet window).
# Actions: Set | Observe | Fix. Each acting call detaches (after the reboot, run t21_status.ps1 for the logs).
#   Set      (-Mode Boot default) reads true UTC from NTP (UDP 123, no certificate), checks it is sane (year 2024-2040
#            and within 1 day of the current local clock, so a bad NTP reply cannot be applied), saves the state
#            including Windows Time's start type, stops the service and Windows Time, sets -WrongTime, reboots.
#            (-Mode Skew -Minutes 20) moves the clock N minutes forward, no reboot, service left running.
#   Observe  snapshot while the clock is wrong (within 5-10 minutes after the boot).
#   Fix      NTP time (sanity-checked, year 2024-2040) or -ManualTime 'yyyy-MM-dd HH:mm' (local); sets the clock,
#            restores Windows Time to its ORIGINAL start type, resyncs, snapshots, scans for wrong-year rows.
# Undo = Fix. If the box does not answer: console in and run Fix; or set the date and time in Settings from the phone
# clock, then run Fix to verify. A safety task is useless (the scheduler runs on the wrong clock too).
param([Parameter(Mandatory)][ValidateSet('Set', 'Observe', 'Fix')][string]$Action,
      [ValidateSet('Boot', 'Skew')][string]$Mode = 'Boot', [int]$Minutes = 20, [string]$WrongTime = '2021-03-10 10:30',
      [string]$ManualTime = '', [switch]$OwnerApproved, [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
if ($Action -ne 'Fix') { Assert-T21NotQuiet }
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters ($Confirm.IsPresent -and ($Action -ne 'Set' -or $OwnerApproved.IsPresent))) { return }
$stateF = Join-Path $T21.EvRoot 't21_clock_state.json'
New-T21Evidence -Test "clock_$($Action.ToLower())" | Out-Null

# Minimal SNTP client: returns UTC from an NTP server, no TLS involved.
function Get-NtpUtc {
    param([string]$Server = 'time.windows.com')
    $pkt = New-Object byte[] 48; $pkt[0] = 0x1B
    $u = New-Object Net.Sockets.UdpClient; $u.Client.ReceiveTimeout = 5000
    try {
        $u.Connect($Server, 123); [void]$u.Send($pkt, 48)
        $ep = New-Object Net.IPEndPoint([Net.IPAddress]::Any, 0); $r = $u.Receive([ref]$ep)
    } finally { $u.Close() }
    $sec = [uint64]0; 40..43 | ForEach-Object { $sec = $sec * 256 + $r[$_] }
    $frac = [uint64]0; 44..47 | ForEach-Object { $frac = $frac * 256 + $r[$_] }
    $t = ([datetime]'1900-01-01T00:00:00Z').ToUniversalTime().AddSeconds([double]$sec).AddMilliseconds([double]$frac * 1000 / 4294967296)
    if ($t.Year -lt 2024 -or $t.Year -gt 2040) { throw "NTP reply is not sane: $($t.ToString('o')). Clock not changed." }
    return $t
}
function Get-W32Start {
    $s = Get-CimInstance Win32_Service -Filter "Name='w32time'"
    $d = (Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Services\w32time' -Name DelayedAutostart -ErrorAction SilentlyContinue).DelayedAutostart
    return @{ mode = $s.StartMode; delayed = [int]$d }
}
function Set-W32Start { param($mode, $delayed)
    $m = switch ($mode) { 'Auto' { 'auto' } 'Manual' { 'demand' } 'Disabled' { 'disabled' } default { 'demand' } }
    [void](Invoke-T21Native -Exe 'sc.exe' -ArgList @('config', 'w32time', 'start=', $m))
    Set-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Services\w32time' -Name DelayedAutostart -Value ([int]$delayed) -ErrorAction SilentlyContinue
}
switch ($Action) {
  'Set' {
    if (-not (Show-T21Plan "Wrong clock ($Mode)" @(
        'Read true UTC from NTP (sanity-checked) and save it with the local offset and the w32time start type in the state file.',
        $(if ($Mode -eq 'Boot') { "Stop service and Windows Time; set the clock to $WrongTime; Restart-Computer." } else { "Set the clock $Minutes minutes forward; service stays up." }),
        'Run -Action Observe within 10 minutes, then -Action Fix.') ($Confirm -and $OwnerApproved))) { return }
    if ((Get-Date).Hour -lt 10 -or (Get-Date).Hour -ge 14) { throw 'Run between 10:00 and 14:00.' }
    if (Test-Path $stateF) { throw "State file $stateF exists (a clock test was set and not fixed?). Run -Action Fix first." }
    if (Test-T21RunActive) { throw 'A run is active or queued.' }
    $utc = Get-NtpUtc
    $drift = [math]::Abs(((Get-Date).ToUniversalTime() - $utc).TotalHours)
    if ($drift -gt 24) { throw "The current local clock is $([math]::Round($drift,1)) h away from NTP. The box is already wrong: run Fix, do not Set." }
    $w = Get-W32Start
    @{ ntpUtcAtSet = $utc.ToString('o'); localAtSet = (Get-Date).ToString('o'); mode = $Mode; setAt = (Get-Date).ToString('s'); w32Mode = $w.mode; w32Delayed = $w.delayed } | ConvertTo-Json | Set-Content $stateF
    Write-T21Log "true UTC $($utc.ToString('o')); local clock offset before: $([math]::Round(((Get-Date).ToUniversalTime() - $utc).TotalSeconds, 1)) s; w32time start $($w.mode) delayed $($w.delayed)"
    Save-T21Snapshot -Label 'before_clock' -Doctor | Out-Null
    if ($Mode -eq 'Skew') {
        Set-Date ((Get-Date).AddMinutes($Minutes)) | Out-Null
        Write-T21Log "clock moved $Minutes min forward; now $(Get-Date -Format s). Run Observe, then Fix."
    } else {
        try {
            Stop-T21Svc
            Stop-Service w32time -Force -ErrorAction SilentlyContinue
            Set-Date ([datetime]::Parse($WrongTime)) | Out-Null
        } catch {
            Write-T21Log "Set failed ($($_.Exception.Message)); restoring: clock from NTP, service started."
            Set-Date (Get-NtpUtc).ToLocalTime() | Out-Null; Start-Service w32time -ErrorAction SilentlyContinue
            if ((Get-T21Svc) -ne 'Running') { Start-T21Svc }
            Remove-Item $stateF -Force -ErrorAction SilentlyContinue
            throw
        }
        Write-T21Log "clock set to $(Get-Date -Format s); rebooting in 10 s"
        Start-Sleep 10
        Restart-Computer -Force
    }
  }
  'Observe' {
    if (-not (Show-T21Plan 'Observe under the wrong clock' @('Snapshot (do not fix yet).') $Confirm)) { return }
    Write-T21Log "clock now: $(Get-Date -Format s)  service: $(Get-T21Svc)"
    Save-T21Snapshot -Label 'wrong_clock' -Doctor | Out-Null
    Write-Host 'OBSERVE: no run started; doctor clock row FAIL; dashboard banner; Event Log; one critical mail (or none if TLS fails: note it); nothing stamped with the wrong date.'
  }
  'Fix' {
    if (-not (Show-T21Plan 'Repair the clock' @('Get true time (NTP, sanity-checked, or -ManualTime).', 'Set-Date; restore w32time start type; start it; w32tm /resync.', 'Snapshot; scan the database dump for wrong years.') $Confirm)) { return }
    if ($ManualTime) {
        $local = [datetime]::Parse($ManualTime)
        if ($local.Year -lt 2024 -or $local.Year -gt 2040) { throw "ManualTime year $($local.Year) is not sane." }
    } else { $local = (Get-NtpUtc).ToLocalTime() }
    Set-Date $local | Out-Null
    $st = if (Test-Path $stateF) { Get-Content $stateF -Raw | ConvertFrom-Json } else { $null }
    if ($st) { Set-W32Start $st.w32Mode $st.w32Delayed } else { Write-T21Log 'No state file: w32time start type left as it is.' }
    Start-Service w32time -ErrorAction SilentlyContinue
    $w = Invoke-T21Native -Exe 'w32tm' -ArgList @('/resync', '/force'); Write-T21Log "w32tm resync exit $($w.Exit): $($w.Out)"
    try { $off = [math]::Round(((Get-Date).ToUniversalTime() - (Get-NtpUtc)).TotalSeconds, 1) } catch { $off = $null; Write-T21Log "NTP check failed ($($_.Exception.Message)): offset unknown; check the clock against your phone" }
    Write-T21Log "clock now $(Get-Date -Format s); offset to NTP $off s (must be under 2)"
    if ((Get-T21Svc) -ne 'Running') { Start-T21Svc }
    if ($null -ne $off -and [math]::Abs($off) -lt 5 -and (Test-Path $stateF)) { Move-Item $stateF ($stateF + '.fixed_' + (Get-Date -Format 'yyyyMMdd_HHmmss')) }
    Start-Sleep 120
    $d = Save-T21Snapshot -Label 'clock_fixed' -Doctor
    $yr = (Get-Date).Year
    $bad = @(Select-String -Path (Join-Path $d 'db_dump.txt') -Pattern '\b(19\d\d|20[0-9]{2})-\d\d-\d\d' -ErrorAction SilentlyContinue | Where-Object { [int]$_.Matches[0].Value.Substring(0, 4) -lt ($yr - 1) -and $_.Matches[0].Value.Substring(0, 4) -ne '1970' })
    Write-T21Log "database lines with a year older than last year: $($bad.Count) (compare to before_clock snapshot; rows from 2021 would mean the wrong clock was stamped)"
    Write-Host 'PASS: offset under 2 s; service Running; doctor clock row PASS; the night after runs normally; no run row dated in the wrong period.'
  }
}
