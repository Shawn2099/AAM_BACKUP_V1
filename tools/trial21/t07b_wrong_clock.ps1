# t07b_wrong_clock.ps1 - one DAYTIME boot with a wrong clock (a dead CMOS battery), then a safe clock repair.
# OWNER APPROVAL REQUIRED: this reboots the trial box (normally never restarted) and runs it with a wrong date.
# Purpose: row 13: with a clock years back, AAM must run NO backup/check/FY step, stamp nothing, send one critical mail
# if mail can still go (TLS may fail under a wrong date: that is an observation), and resume when the clock is right.
# New in 2.1 (#39/#41): a clock 5-60 min off no longer blocks next-year folder creation; deadlines are not stored under
# an unchecked clock. -Minutes mode tests that small skew WITHOUT a reboot.
# The program never sets the clock (P188). This script does, by hand-equivalent steps, and records how to undo.
# Preconditions: owner approval (-OwnerApproved); no RUNNING row; the box has Windows Time as a non-domain machine
#   (it will NOT step a clock that is more than 15 h wrong by itself, V30; check with w32tm /query /status);
#   time of day 10:00-14:00 (the wrong clock window should stay under 30 minutes; never cross 17:00).
# Actions: Set | Observe | Fix.
#   Set      (-Mode Boot default) records true UTC from NTP (UDP 123, no certificate needed), stops the service, stops
#            Windows Time, sets the clock to -WrongTime (default 2021-03-10 10:30 local), reboots.
#            (-Mode Skew -Minutes 20) sets the clock N minutes forward, no reboot, service left running.
#   Observe  snapshot while the clock is wrong (run it in the first 5-10 minutes after the boot).
#   Fix      reads true time from NTP (or -ManualTime 'yyyy-MM-dd HH:mm' typed from your phone, local time), sets the
#            clock, starts Windows Time and resyncs, then snapshots and checks that no run row carries a wrong year.
# Undo = Fix. If the box does not answer after the reboot: console in, run Fix; or set the date and time in Settings
# from the phone clock, then run Fix to verify. A safety task is NOT possible (the task scheduler runs on the wrong
# clock too): do not leave the box in this state when you go home.
param([Parameter(Mandatory)][ValidateSet('Set', 'Observe', 'Fix')][string]$Action,
      [ValidateSet('Boot', 'Skew')][string]$Mode = 'Boot', [int]$Minutes = 20, [string]$WrongTime = '2021-03-10 10:30',
      [string]$ManualTime = '', [switch]$OwnerApproved, [switch]$Confirm)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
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
    return ([datetime]'1900-01-01T00:00:00Z').ToUniversalTime().AddSeconds([double]$sec).AddMilliseconds([double]$frac * 1000 / 4294967296)
}
switch ($Action) {
  'Set' {
    if (-not (Show-T21Plan "Wrong clock ($Mode)" @(
        'Read true UTC from NTP and save it with the local offset in the state file.',
        $(if ($Mode -eq 'Boot') { "Stop service and Windows Time; set the clock to $WrongTime; Restart-Computer." } else { "Set the clock $Minutes minutes forward; service stays up." }),
        'Run -Action Observe within 10 minutes, then -Action Fix.') ($Confirm -and $OwnerApproved))) { return }
    if ((Get-Date).Hour -lt 10 -or (Get-Date).Hour -ge 14) { throw 'Run between 10:00 and 14:00.' }
    if (Test-T21RunActive) { throw 'A run is active.' }
    $utc = Get-NtpUtc
    @{ ntpUtcAtSet = $utc.ToString('o'); localAtSet = (Get-Date).ToString('o'); mode = $Mode; setAt = (Get-Date).ToString('s') } | ConvertTo-Json | Set-Content $stateF
    Write-T21Log "true UTC $($utc.ToString('o')); local clock offset before: $([math]::Round(((Get-Date).ToUniversalTime() - $utc).TotalSeconds, 1)) s"
    Save-T21Snapshot -Label 'before_clock' -Doctor | Out-Null
    if ($Mode -eq 'Skew') {
        Set-Date ((Get-Date).AddMinutes($Minutes)) | Out-Null
        Write-T21Log "clock moved $Minutes min forward; now $(Get-Date -Format s)"
    } else {
        Stop-Service $T21.Service -Force; Wait-T21Svc 'Stopped' 120 | Out-Null
        Stop-Service w32time -Force -ErrorAction SilentlyContinue
        Set-Date ([datetime]::Parse($WrongTime)) | Out-Null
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
    if (-not (Show-T21Plan 'Repair the clock' @('Get true time (NTP or -ManualTime).', 'Set-Date; start Windows Time; w32tm /resync.', 'Snapshot; scan the database dump for wrong years.') $Confirm)) { return }
    if ($ManualTime) { $local = [datetime]::Parse($ManualTime) } else { $local = (Get-NtpUtc).ToLocalTime() }
    Set-Date $local | Out-Null
    Set-Service w32time -StartupType Automatic -ErrorAction SilentlyContinue
    Start-Service w32time -ErrorAction SilentlyContinue
    & w32tm /resync /force 2>&1 | Out-String | Write-T21Log
    $off = [math]::Round(((Get-Date).ToUniversalTime() - (Get-NtpUtc)).TotalSeconds, 1)
    Write-T21Log "clock now $(Get-Date -Format s); offset to NTP $off s (must be under 2)"
    if ((Get-T21Svc) -ne 'Running') { Start-Service $T21.Service }
    Start-Sleep 120
    $d = Save-T21Snapshot -Label 'clock_fixed' -Doctor
    $yr = (Get-Date).Year
    $bad = @(Select-String -Path (Join-Path $d 'db_dump.txt') -Pattern '\b(19\d\d|20[0-9]{2})-\d\d-\d\d' -ErrorAction SilentlyContinue | Where-Object { $_.Matches[0].Value.Substring(0, 4) -lt ($yr - 1) -and $_.Matches[0].Value.Substring(0, 4) -ne '1970' })
    Write-T21Log "database lines with a year older than last year: $($bad.Count) (compare to before_clock snapshot; rows from 2021 would mean the wrong clock was stamped)"
    Write-Host 'PASS: offset under 2 s; service Running; doctor clock row PASS; the night after runs normally; no run row dated in the wrong period.'
  }
}
