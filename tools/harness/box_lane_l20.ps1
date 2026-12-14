# The L20 two-year launcher (docs/HARNESS.md section 4, "Holding the lab clock", and 4a; docs/experiments/L20_README.md).
# Runs a long lane on the trial box in chunks of lab days, fully detached, and keeps going on its own:
#   - each chunk is one `aamsim run --until-day N [--resume]`; chunk ends are fixed lab days (-ChunkEnds) inside
#     calm stretches, so no multi-day office state crosses a chunk boundary;
#   - the PAUSE: from -HoldFrom (22:30) box time it creates <lane>\hold.request; the running aamsim freezes the lab
#     clock at its next idle moment (lab service suspended, watchdog task off) and the lane is still until the
#     real AamBackup install on the box has finished its night (it starts at -RealAt 23:00; done = no real
#     rclone.exe for -IdleMin minutes after one was seen, or none seen -NoRunGraceMin minutes after -RealAt),
#     capped at -HoldCap (03:00); then the request is removed and the lab clock continues from where it stopped;
#   - a failed chunk is logged and retried (cleanup without purge, then --resume); judge differences never stop it;
#   - the overseer loop (`aamsim oversee`) runs beside it; a stop.request (overseer or a person) stops it cleanly;
#   - evidence is copied to <lane folder>_evidence on the share every -EvidenceMin minutes outside the hold
#     window and after each chunk (`aamsim evidence`); an unreachable share is retried later.
# Nothing is ever purged or deleted by this script.
#
# Start it ON THE BOX, elevated, detached (never Start-Process inside ssh; it dies with the session):
#   $cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_L20\box_lane_l20.ps1 -Kit C:\aam_labkit_L20 -Scenario L20_two_year_remote.toml -NasSecretDpapi C:\ProgramData\AAM_pre_v1_20261204\secrets.dpapi'
#   Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = 'C:\aam_labkit_L20' }
# Status: <lab root>\<short>\launcher\<stem>_status.txt (one line per step) and the day table results\daytable.md.
param(
    [string]$Kit = 'C:\aam_labkit_L20',
    [Parameter(Mandatory)] [string]$Scenario,
    [string]$LabRoot = 'C:\aam_sim',
    [string]$NasSecretDpapi = '',
    [string]$NasSecretKey = 'nas_password',
    [string]$ChunkEnds = '',          # "3,10,40,..." lab days a chunk ends on (after its morning judgment)
    [int]$ChunkDays = 30,             # when -ChunkEnds runs out
    [Alias('UntilDay', 'Days')]
    [int]$ToDay = 0,                  # stop after this lab day (0: the lane's last day); run again with a larger
                                      # value to extend the same lane (--resume continues from the last judged day)
    [string]$Near = '90s',            # real-speed lead before a schedule point or event (lab time)
    [string]$After = '60s',           # real-speed margin after a point (lab time); working time is extra
    [string]$Quiet = '90s',           # real speed goes on this long after the product's last trace record
    [string]$HoldFrom = '22:30',      # box time the hold is requested (the real install runs at -RealAt)
    [string]$RealAt = '23:00',        # the real install's nightly start
    [string]$HoldCap = '03:00',       # the hold ends here at the latest
    [int]$IdleMin = 10,               # minutes with no real rclone after one was seen = the real night is done
    [int]$NoRunGraceMin = 45,         # no real rclone seen this long after -RealAt = no real night
    [string]$RealService = 'AamBackup',
    [int]$EvidenceMin = 30,
    [switch]$NoHold                   # tests only
)
$ErrorActionPreference = 'Stop'
$sc = Join-Path $Kit $Scenario
$name = (Select-String -Path $sc -Pattern '^name\s*=\s*"(L\d\d[^"_]*)' | Select-Object -First 1).Matches.Groups[1].Value
$days = [int](Select-String -Path $sc -Pattern '^days\s*=\s*(\d+)' | Select-Object -First 1).Matches.Groups[1].Value
if ($ToDay -le 0 -or $ToDay -gt $days) { $ToDay = $days }
$base = Join-Path $LabRoot $name
$LogDir = Join-Path $base 'launcher'
New-Item -ItemType Directory -Force $LogDir | Out-Null
$stem = [IO.Path]::GetFileNameWithoutExtension($Scenario)
$status = Join-Path $LogDir "${stem}_status.txt"
$holdReq = Join-Path $base 'hold.request'
$stopReq = Join-Path $base 'stop.request'
function Status($m) { "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) $m" | Add-Content $status }
# The lane summary (audit F8): counts of DAY OK, DIFF, INVALID and of days with something not judged, written by aamsim
# to results\summary.txt at every morning judgment.
function LaneSummary($when) {
    $sf = Join-Path $base 'results\summary.txt'
    if (Test-Path $sf) { Status "SUMMARY at ${when}: $((Get-Content $sf -Raw).Trim())" } else { Status "SUMMARY at ${when}: no day judged yet" }
}
"$PID" | Set-Content (Join-Path $LogDir 'launcher.pid')
Remove-Item (Join-Path $LogDir 'DONE') -ErrorAction SilentlyContinue
Status "launcher pid ${PID}: lane $name, days to $ToDay, kit $Kit, near $Near after $After quiet $Quiet, hold from $HoldFrom (real night $RealAt, cap $HoldCap) for service $RealService"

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
        Status "remote NAS password read from $NasSecretDpapi into the process environment only"
    } catch { Status "STOP: cannot read $NasSecretDpapi : $($_.Exception.Message)"; exit 1 }
}

# ---------- the hold (pause for the real install's night) ----------
$script:holdNight = ''      # the key of the window whose hold is done
$script:holdSince = $null
$script:runSeen = $false
$script:idleSince = $null
function TimeOf($hhmm) { [TimeSpan]::Parse($hhmm) }
# InSpan: t in [a, b) on a 24-hour circle (the span may wrap midnight).
function InSpan($t, $a, $b) { if ($a -le $b) { return ($t -ge $a -and $t -lt $b) } else { return ($t -ge $a -or $t -lt $b) } }
# RealRclone: rclone.exe processes that are not the lane's own (the lab programs run from the lab root and the
# kit): the real install's night. Matched by parent (the real service) or by any path outside the lab folders.
function RealRclone($svcPid) {
    @(Get-CimInstance Win32_Process -Filter "Name='rclone.exe'" -ErrorAction SilentlyContinue | Where-Object {
        $exe = [string]$_.ExecutablePath
        ($svcPid -and $_.ParentProcessId -eq $svcPid) -or ($exe -and -not $exe.StartsWith($LabRoot, 'OrdinalIgnoreCase') -and -not $exe.StartsWith($Kit, 'OrdinalIgnoreCase'))
    })
}
function HoldTick {
    if ($NoHold) { return }
    $now = Get-Date
    $t = $now.TimeOfDay
    $from = TimeOf $HoldFrom; $cap = TimeOf $HoldCap; $real = TimeOf $RealAt
    $inWindow = InSpan $t $from $cap
    # The window's key: the date on which it opened.
    $key = if ($t -ge $from) { $now.Date.ToString('yyyy-MM-dd') } else { $now.Date.AddDays(-1).ToString('yyyy-MM-dd') }
    if (-not (Test-Path $holdReq)) {
        if ($inWindow -and $script:holdNight -ne $key) {
            "requested $($now.ToString('s'))" | Set-Content $holdReq
            $script:holdSince = $now; $script:runSeen = $false; $script:idleSince = $null
            Status "HOLD requested for the window of $key (the lane freezes at its next idle moment)"
        }
        return
    }
    if ($script:holdSince -eq $null) { $script:holdSince = $now }   # a request left by an earlier launcher
    $frozen = Test-Path (Join-Path $base 'hold.state')
    $release = ''
    $sinceReal = ($t - $real).TotalMinutes; if ($sinceReal -lt -720) { $sinceReal += 1440 } elseif ($sinceReal -gt 720) { $sinceReal -= 1440 }
    if (-not $inWindow) {
        $release = "the cap $HoldCap was reached (logged: the real install may still run)"
    } elseif ($sinceReal -ge 0) {
        $svc = Get-CimInstance Win32_Service -Filter "Name='$RealService'" -ErrorAction SilentlyContinue
        $svcPid = if ($svc) { [int]$svc.ProcessId } else { 0 }
        $kids = RealRclone $svcPid
        if ($kids.Count -gt 0) {
            if (-not $script:runSeen) { Status "HOLD: the real install's rclone seen (pid $($kids[0].ProcessId), $($kids[0].ExecutablePath))" }
            $script:runSeen = $true; $script:idleSince = $null
        } elseif ($script:idleSince -eq $null) { $script:idleSince = $now }
        $idle = if ($script:idleSince) { ($now - $script:idleSince).TotalMinutes } else { 0 }
        if ($script:runSeen -and $idle -ge $IdleMin) { $release = "the real install's night is done (no rclone for $IdleMin min after its run)" }
        elseif (-not $script:runSeen -and $sinceReal -ge $NoRunGraceMin) {
            $st = if ($svc) { $svc.State } else { 'absent' }
            $release = "no real rclone seen in $NoRunGraceMin min after $RealAt (service $RealService $st)"
        }
    }
    if ($release) {
        Remove-Item $holdReq -Force
        $script:holdNight = $key
        $len = [int]($now - $script:holdSince).TotalMinutes
        Status "HOLD released for the window of ${key}: $release; requested $len min ago; lane frozen at release: $frozen"
    }
}

function Evidence($why) {
    $out = Join-Path $LogDir 'evidence.out'
    try {
        $p = Start-Process -FilePath "$Kit\aamsim.exe" -ArgumentList @('evidence', $sc) -WorkingDirectory $Kit -NoNewWindow -PassThru `
            -RedirectStandardOutput $out -RedirectStandardError "$out.err"
        $null = $p.Handle
        if (-not $p.WaitForExit(15 * 60 * 1000)) { $p.Kill(); Status "evidence copy ($why): killed after 15 min" ; return }
        $msg = ((Get-Content $out, "$out.err" -ErrorAction SilentlyContinue) -join ' ').Trim()
        Status "evidence copy ($why): exit $($p.ExitCode) $msg"
    } catch { Status "evidence copy ($why) failed: $($_.Exception.Message)" }
}

function LastDay {
    $st = Join-Path $base 'state.json'
    if (-not (Test-Path $st)) { return 0 }
    try { return [int]((Get-Content $st -Raw | ConvertFrom-Json).last_day) } catch { return -1 }
}

# ---------- the overseer loop beside ----------
$ov = Join-Path $LogDir 'oversee.out'
$have = @(Get-CimInstance Win32_Process -Filter "Name='aamsim.exe'" -ErrorAction SilentlyContinue | Where-Object { $_.CommandLine -like '*oversee*' -and $_.CommandLine -like "*$Scenario*" })
if ($have.Count -gt 0) {
    Status "overseer already running (pid $($have[0].ProcessId)); not started again"
} else {
    $ovp = Start-Process -FilePath "$Kit\aamsim.exe" -ArgumentList @('oversee', $sc) -WorkingDirectory $Kit -PassThru -WindowStyle Hidden `
        -RedirectStandardOutput $ov -RedirectStandardError "$ov.err"
    Status "overseer pid $($ovp.Id) started"
}

$ends = @()
if ($ChunkEnds) { $ends = $ChunkEnds.Split(',') | ForEach-Object { [int]$_.Trim() } | Sort-Object }
$lastEvidence = Get-Date
$fails = 0
while ($true) {
    $done = LastDay
    if ($done -ge $ToDay) { break }
    if (Test-Path $stopReq) { Status "STOP: $stopReq found ($((Get-Content $stopReq -Raw).Trim())); nothing purged"; exit 1 }
    # Never start a chunk inside the hold: wait until it is released.
    HoldTick
    while (Test-Path $holdReq) { Start-Sleep 30; HoldTick }
    $from = $done + 1
    $to = ($ends | Where-Object { $_ -ge $from } | Select-Object -First 1)
    if (-not $to) { $to = $from + $ChunkDays - 1 }
    if ($to -gt $ToDay) { $to = $ToDay }
    $out = Join-Path $LogDir ("run_day{0:D3}-{1:D3}.out" -f $from, $to)
    $a = @('run', '--aam', "$Kit\aam.exe", '--rclone', "$Kit\rclone.exe", '--until-day', "$to", '--near', $Near, '--after', $After, '--quiet', $Quiet)
    if (Test-Path (Join-Path $base 'state.json')) { $a += '--resume' }
    $a += $sc
    Status "chunk days $from..$to start: aamsim $($a -join ' ')"
    $t0 = Get-Date
    $p = Start-Process -FilePath "$Kit\aamsim.exe" -ArgumentList $a -WorkingDirectory $Kit -NoNewWindow -PassThru `
        -RedirectStandardOutput $out -RedirectStandardError "$out.err"
    $null = $p.Handle
    $seen = $done
    while (-not $p.HasExited) {
        Start-Sleep 20
        HoldTick
        $now = LastDay
        if ($now -gt $seen) {
            for ($d = $seen + 1; $d -le $now; $d++) {
                $row = Join-Path $base ("results\day-{0:D2}.json" -f $d)
                if (Test-Path $row) {
                    $j = Get-Content $row -Raw | ConvertFrom-Json
                    $tg = ($j.targets | ForEach-Object { "$($_.name)=$($_.judge)" }) -join ', '
                    Status ("day {0} {1}: {2}; {3}; mails {4} ({5}); health {6}; {7:N1} real min" -f $d, $j.date, $j.verdict, $tg, (@($j.mail_labels) -join ' '), $j.mail_verdict, $j.health, $j.real_min)
                }
            }
            $seen = $now
        }
        if (-not (Test-Path $holdReq) -and ((Get-Date) - $lastEvidence).TotalMinutes -ge $EvidenceMin) { Evidence 'periodic'; $lastEvidence = Get-Date }
    }
    $code = $p.ExitCode
    if ($null -eq $code -or "$code" -eq '') { $code = 'unknown' }
    Status ("chunk days {0}..{1} end: exit {2}, {3:N0} real min, last judged day {4}" -f $from, $to, $code, ((Get-Date) - $t0).TotalMinutes, (LastDay))
    LaneSummary 'chunk end'
    Evidence 'chunk end'; $lastEvidence = Get-Date
    if ("$code" -ne '0') {
        if (Test-Path $stopReq) { continue }
        $fails++
        if ($fails -gt 4) { Status "STOP: $fails failed chunks in a row (nothing purged); see $out.err"; exit 1 }
        Status "chunk failed ($fails in a row): cleanup without purge, then retry from the last judged day in 2 min"
        $cl = Start-Process -FilePath "$Kit\aamsim.exe" -ArgumentList @('cleanup', $sc) -WorkingDirectory $Kit -NoNewWindow -PassThru `
            -RedirectStandardOutput "$out.cleanup" -RedirectStandardError "$out.cleanup.err"
        $null = $cl.Handle; $cl.WaitForExit()
        Start-Sleep 120
        continue
    }
    $fails = 0
}
"done $((Get-Date).ToString('s'))" | Set-Content (Join-Path $LogDir 'DONE')
Status "DONE: lab days to $ToDay judged; nothing purged"
LaneSummary 'DONE'
