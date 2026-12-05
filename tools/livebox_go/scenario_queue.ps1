<#
Scenario queue for the live-box simulator: runs lanes ONE AFTER ANOTHER, detached, evidence on disk.
PS 5.1 safe. Never touches C:\AAMBackup. Never deletes or purges lanes or evidence.

Run ONCE from an ELEVATED PowerShell 5.1 window (the NAS lane uses the admin share \\<this PC>\C$):

  powershell -NoProfile -ExecutionPolicy Bypass -File <repo>\tools\livebox_go\scenario_queue.ps1

The script checks elevation, relaunches itself hidden and detached (you can close the window), then runs:
  1 S1 normal           fy, 10 days from 2027-01-02
  2 S2+S3+S6 faults     fy, 16 days from 2027-01-02: pc_off, cloud_down, nas_off x4 days, nas_off_no_mail
  3 S5 NAS loss         fy from 2027-01-02, 8 days; then (lane stopped) 3 NAS files deleted, 2 moved, 2 overwritten; resume to 16 days
  4 FY change           fy, 15 days from 2027-03-20
  5 Whole drive         whole_drive, 10 days from 2027-01-02
  6 S8 odd names        fy, 7 days from 2027-01-02 (odd names are in every seed tree; own seed)
Everything goes to C:\AAMLivebox\queue_<stamp>\ : queue.log, queue_summary.txt, one out/err/exit file per lane.
Stop file C:\AAMLivebox\queue_<stamp>\STOP ends the queue after the current lane.
Lane evidence: C:\AAMLivebox\<q1_name>\<lane>\ev (run.json, days.jsonl, snapshots.jsonl, manifests\, timings.jsonl, summary.json, REPORT.md).

  -DryRun   prints the plan and the exact command lines; runs nothing, writes nothing, needs no elevation.
#>
param(
    [string]$Exe = "C:\AAMLivebox\lbq.test.exe",
    [string]$Root = "C:\AAMLivebox",
    [string]$Rclone = "C:\Users\malliath\Desktop\aam_rc\v2\third_party\rclone\v1.76.0\rclone.exe",
    [string]$ProdRoot = "C:\AAMBackup",
    [string]$Stamp = "",
    [string]$TrialBoxIp = "10.10.153.208",
    [double]$MinFreeGB = 6,
    [int]$IdleSeconds = 600,
    [switch]$DryRun,
    [switch]$Detached
)
$ErrorActionPreference = "Stop"
if ($Stamp -eq "") { $Stamp = (Get-Date).ToString("yyyyMMdd_HHmmss") }
$QueueDir = Join-Path $Root ("queue_" + $Stamp)
$QLog = Join-Path $QueueDir "queue.log"
$StopFile = Join-Path $QueueDir "STOP"
$SelfPath = $MyInvocation.MyCommand.Path

function Test-Elevated {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $p = New-Object Security.Principal.WindowsPrincipal($id)
    return $p.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Write-QLog([string]$Msg) {
    $line = (Get-Date).ToString("yyyy-MM-dd HH:mm:ss") + "  " + $Msg
    if ($DryRun) { Write-Host $line; return }
    Add-Content -Path $QLog -Value $line -Encoding UTF8
}

# --- lane prefix: q1_, or q2_ ... when q1_ lanes already exist (stamps must be new, evidence is never overwritten)
function Get-QPrefix {
    $n = 1
    while (Get-ChildItem -Path $Root -Directory -Filter ("q" + $n + "_*") -ErrorAction SilentlyContinue) { $n++ }
    return "q" + $n + "_"
}

$Common = "-lb.dev -lb.scale=40 -lb.large-file-mb=2 -lb.prod-roots=$ProdRoot -lb.rclone-src=$Rclone"

function New-LaneDef([string]$Name, [string]$Title, [string]$Extra, [string]$Kind, [string]$Prefix) {
    return @{ Name = $Name; Title = $Title; Stamp = ($Prefix + $Name); Lane = $Name; Extra = $Extra; Kind = $Kind }
}

function Get-Lanes([string]$Prefix) {
    $s5 = "-lb.mode=fy -lb.start=2027-01-02"
    $lanes = @()
    $lanes += (New-LaneDef "s1_normal" "S1 normal, fy, 10 days" "-lb.mode=fy -lb.start=2027-01-02 -lb.days=10" "plain" $Prefix)
    # Saturdays: Jan 2, 9, 16 (NAS weekly check night = Saturday night); Sundays idle: Jan 3, 10, 17.
    # nas_off Jan 12-15 (4 days in a row), then Jan 16 (Sat check night) and 17 show recovery.
    $faults = "2027-01-04=pc_off,2027-01-07=cloud_down,2027-01-09=nas_off_no_mail,2027-01-12=nas_off,2027-01-13=nas_off,2027-01-14=nas_off,2027-01-15=nas_off"
    $lanes += (New-LaneDef "s236_faults" "S2+S3+S6 faults, fy, 16 days" "-lb.mode=fy -lb.start=2027-01-02 -lb.days=16 -lb.faults=$faults" "plain" $Prefix)
    $lanes += (New-LaneDef "s5_nasloss" "S5 NAS loss, fy, 8 days + tamper + resume to 16 days" "$s5" "nasloss" $Prefix)
    $lanes += (New-LaneDef "s7_fychange" "FY change, fy, 15 days from 2027-03-20" "-lb.mode=fy -lb.start=2027-03-20 -lb.days=15" "plain" $Prefix)
    $lanes += (New-LaneDef "s9_whole" "Whole drive, 10 days" "-lb.mode=whole_drive -lb.start=2027-01-02 -lb.days=10" "plain" $Prefix)
    $lanes += (New-LaneDef "s8_oddnames" "S8 odd names (unicode + long names are in every seed tree), 7 days, own seed" "-lb.mode=fy -lb.start=2027-01-02 -lb.days=7 -lb.seed=oddnames8" "plain" $Prefix)
    return $lanes
}

function Get-LaneArgs($Lane, [string]$Extra, [bool]$Resume) {
    $a = "-test.run ^TestLiveboxLane`$ -test.timeout 0 -test.v -lb.lane=" + $Lane.Lane + " -lb.stamp=" + $Lane.Stamp + " " + $Extra + " " + $Common
    if ($Resume) { $a = $a + " -lb.resume" }
    return $a
}

# --- SMB housekeeping (Windows 11 Home allows 20 inbound sessions)
function Get-SmbCount {
    try { return @(Get-SmbSession -ErrorAction Stop).Count } catch { return -1 }
}
function Close-IdleSmb([string]$Why) {
    $before = Get-SmbCount
    $closed = 0
    try {
        $idle = @(Get-SmbSession -ErrorAction Stop | Where-Object { $_.SecondsIdle -gt $IdleSeconds -and $_.ClientComputerName -notlike ("*" + $TrialBoxIp + "*") })
        foreach ($s in $idle) {
            try { Close-SmbSession -SessionId $s.SessionId -Force -ErrorAction Stop; $closed++ } catch { Write-QLog ("  SMB close failed for session " + $s.SessionId + ": " + $_.Exception.Message) }
        }
    } catch { Write-QLog ("  SMB listing failed: " + $_.Exception.Message) }
    $after = Get-SmbCount
    Write-QLog ("  SMB sessions ($Why): before=$before closed=$closed after=$after (never closes $TrialBoxIp)")
}

function Get-FreeGB { return [math]::Round((Get-PSDrive -Name C).Free / 1GB, 2) }

# --- run the lane test binary to completion; returns exit code (or -999 when it did not start)
function Invoke-Lane([string]$Tag, [string]$ArgLine) {
    $out = Join-Path $QueueDir ($Tag + "_out.txt")
    $err = Join-Path $QueueDir ($Tag + "_err.txt")
    $exitf = Join-Path $QueueDir ($Tag + "_exit.txt")
    try {
        $p = Start-Process -FilePath $Exe -ArgumentList $ArgLine -WorkingDirectory $QueueDir -NoNewWindow -Wait -PassThru -RedirectStandardOutput $out -RedirectStandardError $err
        $code = $p.ExitCode
    } catch {
        Write-QLog ("  could not start: " + $_.Exception.Message)
        $code = -999
    }
    Set-Content -Path $exitf -Value $code
    return $code
}

# --- S5 tamper: lane is stopped; damage the NAS FY folder and record exact paths + before hashes
function Invoke-NasTamper($Lane) {
    $nasRoot = Join-Path (Join-Path (Join-Path $Root $Lane.Stamp) $Lane.Lane) "nas"
    $fyDir = Get-ChildItem -Path $nasRoot -Directory -ErrorAction Stop | Where-Object { $_.Name -match '^FY\d\d-\d\d$' } | Sort-Object Name | Select-Object -First 1
    if ($null -eq $fyDir) { throw "no FY folder under $nasRoot" }
    $files = @(Get-ChildItem -Path $fyDir.FullName -Recurse -File -ErrorAction Stop | Where-Object { $_.Name -notlike ".*" -and $_.Name -notlike "*.aam*" } | Sort-Object FullName)
    if ($files.Count -lt 20) { throw ("only " + $files.Count + " files in " + $fyDir.FullName + ", too few to tamper") }
    # deterministic spread: delete 3, move 2, overwrite 2
    $pick = @{}
    $idx = @(2, 9, 16, 5, 12, 7, 14)
    $role = @("delete", "delete", "delete", "move", "move", "overwrite", "overwrite")
    $log = Join-Path $QueueDir "s5_tamper.log"
    $hashes = @()
    for ($i = 0; $i -lt 7; $i++) {
        $f = $files[$idx[$i] * [math]::Floor($files.Count / 20)]
        $h = (Get-FileHash -Path $f.FullName -Algorithm SHA256).Hash
        $hashes += @{ Role = $role[$i]; Path = $f.FullName; Size = $f.Length; Sha256 = $h }
    }
    $lines = @()
    $lines += ("S5 tamper " + (Get-Date).ToString("s") + "  NAS FY folder: " + $fyDir.FullName + "  (files seen: " + $files.Count + ")")
    $moveDir = Join-Path $fyDir.FullName "_moved_by_s5"
    foreach ($h in $hashes) {
        $lines += ("BEFORE  " + $h.Role + "  " + $h.Path + "  size=" + $h.Size + "  sha256=" + $h.Sha256)
    }
    Set-Content -Path $log -Value $lines -Encoding UTF8
    foreach ($h in $hashes) {
        if ($h.Role -eq "delete") {
            Remove-Item -LiteralPath $h.Path -Force
            Add-Content -Path $log -Value ("DONE    deleted " + $h.Path) -Encoding UTF8
        } elseif ($h.Role -eq "move") {
            if (-not (Test-Path -LiteralPath $moveDir)) { New-Item -ItemType Directory -Path $moveDir | Out-Null }
            $dest = Join-Path $moveDir (Split-Path -Leaf $h.Path)
            Move-Item -LiteralPath $h.Path -Destination $dest
            Add-Content -Path $log -Value ("DONE    moved " + $h.Path + " -> " + $dest) -Encoding UTF8
        } else {
            $bytes = New-Object byte[] ([int][math]::Max(64, [math]::Min($h.Size, 4096)))
            (New-Object Random 5150).NextBytes($bytes)
            [IO.File]::WriteAllBytes($h.Path, $bytes)
            $after = (Get-FileHash -Path $h.Path -Algorithm SHA256).Hash
            Add-Content -Path $log -Value ("DONE    overwrote " + $h.Path + "  new sha256=" + $after) -Encoding UTF8
        }
    }
    Write-QLog ("  S5 tamper done, details in " + $log)
}

# =============================== main ===============================
if ($DryRun) {
    Write-Host "DRY RUN (nothing is run or written). Elevated now: $(Test-Elevated)"
    Write-Host "Queue folder would be : $QueueDir"
    Write-Host "Test binary           : $Exe  (exists: $(Test-Path $Exe))"
    Write-Host "rclone                : $Rclone  (exists: $(Test-Path $Rclone))"
    Write-Host "C: free               : $(Get-FreeGB) GB (each lane needs >= $MinFreeGB GB, else the queue stops)"
    Write-Host "SMB sessions now      : $(Get-SmbCount)"
    $prefix = Get-QPrefix
    Write-Host "Lane stamp prefix     : $prefix"
    Write-Host ""
    $n = 0
    foreach ($ln in (Get-Lanes $prefix)) {
        $n++
        Write-Host ("--- lane $n : " + $ln.Title)
        Write-Host ("    evidence : $Root\" + $ln.Stamp + "\" + $ln.Lane + "\ev")
        if ($ln.Kind -eq "nasloss") {
            Write-Host ("    phase 1  : $Exe " + (Get-LaneArgs $ln ($ln.Extra + " -lb.days=8") $false))
            Write-Host "    tamper   : in <lane>\nas\FY26-27 delete 3 files, move 2 to _moved_by_s5, overwrite 2; paths + before hashes to queue s5_tamper.log"
            Write-Host ("    phase 2  : $Exe " + (Get-LaneArgs $ln ($ln.Extra + " -lb.days=16") $true))
        } else {
            Write-Host ("    command  : $Exe " + (Get-LaneArgs $ln $ln.Extra $false))
        }
        Write-Host "    before each lane: free-space check, close idle SMB sessions (> $IdleSeconds s, not $TrialBoxIp), log SMB counts before/after"
    }
    exit 0
}

if (-not (Test-Elevated)) {
    Write-Host "STOP: this window is not elevated. The NAS lane needs the admin share (\\this-PC\C`$)."
    Write-Host "Close it, open 'Windows PowerShell' with 'Run as administrator', and run the command again."
    exit 2
}
if (-not (Test-Path $Exe)) { Write-Host "STOP: test binary not found: $Exe"; exit 2 }
if (-not (Test-Path $Rclone)) { Write-Host "STOP: rclone not found: $Rclone"; exit 2 }

if (-not $Detached) {
    New-Item -ItemType Directory -Path $QueueDir -Force | Out-Null
    $argl = "-NoProfile -ExecutionPolicy Bypass -File `"$SelfPath`" -Detached -Stamp $Stamp -Exe `"$Exe`" -Root `"$Root`" -Rclone `"$Rclone`" -ProdRoot `"$ProdRoot`" -TrialBoxIp $TrialBoxIp -MinFreeGB $MinFreeGB -IdleSeconds $IdleSeconds"
    $p = Start-Process -FilePath "powershell.exe" -ArgumentList $argl -WindowStyle Hidden -PassThru
    Set-Content -Path (Join-Path $QueueDir "queue.pid") -Value $p.Id
    Write-Host "Queue started, detached (pid $($p.Id)). You can close this window."
    Write-Host "Queue folder : $QueueDir"
    Write-Host "Progress     : $QLog"
    Write-Host "Stop after current lane: create the file $StopFile"
    exit 0
}

# ---- detached worker ----
New-Item -ItemType Directory -Path $QueueDir -Force | Out-Null
$prefix = Get-QPrefix
$lanes = Get-Lanes $prefix
$results = @()
$qStart = Get-Date
Write-QLog ("queue $Stamp started; prefix=$prefix; exe=$Exe; elevated=" + (Test-Elevated) + "; C: free=" + (Get-FreeGB) + " GB; lanes=" + $lanes.Count)
$stopReason = ""
foreach ($ln in $lanes) {
    if (Test-Path $StopFile) { $stopReason = "STOP file found"; Write-QLog "STOP file found, queue ends before lane $($ln.Name)"; break }
    $free = Get-FreeGB
    if ($free -lt $MinFreeGB) {
        $stopReason = "C: free $free GB < $MinFreeGB GB before lane $($ln.Name)"
        Write-QLog ("QUEUE STOPPED: " + $stopReason)
        break
    }
    $evPath = Join-Path (Join-Path (Join-Path $Root $ln.Stamp) $ln.Lane) "ev"
    $t0 = Get-Date
    Write-QLog ("LANE START $($ln.Name) [" + $ln.Title + "] stamp=" + $ln.Stamp + " C: free=$free GB")
    Close-IdleSmb "before lane"
    $code = 0
    try {
        if ($ln.Kind -eq "nasloss") {
            $a1 = Get-LaneArgs $ln ($ln.Extra + " -lb.days=8") $false
            Write-QLog ("  phase 1: $Exe $a1")
            $code = Invoke-Lane ($ln.Name + "_p1") $a1
            Write-QLog ("  phase 1 exit=$code")
            if (Test-Path (Join-Path $evPath "state.json")) {
                try { Invoke-NasTamper $ln } catch { Write-QLog ("  S5 tamper FAILED, no resume: " + $_.Exception.Message); $code = -998 }
                if ($code -ne -998) {
                    Close-IdleSmb "before S5 resume"
                    $a2 = Get-LaneArgs $ln ($ln.Extra + " -lb.days=16") $true
                    Write-QLog ("  phase 2: $Exe $a2")
                    $code = Invoke-Lane ($ln.Name + "_p2") $a2
                    Write-QLog ("  phase 2 exit=$code")
                }
            } else {
                Write-QLog "  phase 1 left no state.json: lane did not run, skipping tamper and resume"
            }
        } else {
            $a = Get-LaneArgs $ln $ln.Extra $false
            Write-QLog "  command: $Exe $a"
            $code = Invoke-Lane $ln.Name $a
        }
    } catch {
        Write-QLog ("  lane error: " + $_.Exception.Message)
        $code = -997
    }
    $t1 = Get-Date
    $wall = [int]($t1 - $t0).TotalSeconds
    $verdict = "ok"
    if ($code -eq 3) { $verdict = "FAIL checks (exit 3, see REPORT.md)" }
    elseif ($code -eq 1) { $verdict = "ran; simulator checks reported FAIL (judge from evidence)" }
    elseif ($code -eq -999 -or -not (Test-Path (Join-Path $evPath "summary.json"))) { $verdict = "ERROR / did not run (exit $code)" }
    elseif ($code -ne 0) { $verdict = "ERROR (exit $code, see the out and err files)" }
    Write-QLog ("LANE END   $($ln.Name) exit=$code wall=${wall}s verdict=$verdict ev=$evPath")
    Close-IdleSmb "after lane"
    $results += ("{0,-12} {1,-52} start={2} end={3} wall={4}s exit={5} {6}`r`n             ev={7}" -f $ln.Name, $ln.Title, $t0.ToString("HH:mm:ss"), $t1.ToString("HH:mm:ss"), $wall, $code, $verdict, $evPath)
}
$qEnd = Get-Date
$sum = @()
$sum += "AAM live-box scenario queue $Stamp"
$sum += ("started " + $qStart.ToString("s") + "  ended " + $qEnd.ToString("s") + "  wall " + [int]($qEnd - $qStart).TotalSeconds + " s")
if ($stopReason -ne "") { $sum += ("ended early: " + $stopReason) }
$sum += ("lanes run: " + $results.Count + " of " + $lanes.Count)
$sum += ""
$sum += $results
$sum += ""
$sum += "Per lane detail: <ev>\REPORT.md and summary.json. Tamper record of S5: s5_tamper.log in this folder. Full log: queue.log"
Set-Content -Path (Join-Path $QueueDir "queue_summary.txt") -Value $sum -Encoding UTF8
Write-QLog "queue finished"
