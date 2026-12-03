# VSS behaviour test for Windows 10/11 (Windows PowerShell 5.1, elevated window).
# Everything is done on a new throw-away VHDX (max 1 GB) under .\work\. Result: .\result.txt
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File .\vss_win11_test.ps1
#   powershell -NoProfile -ExecutionPolicy Bypass -File .\vss_win11_test.ps1 -CleanupOnly
#
# Safety rules built in:
#  - shadow copies are created only for the test volume and deleted only by recorded ID,
#    and only if the shadow copy's volume is the test volume (Remove-OurSnap);
#  - shadow storage is changed only with /for = the test volume (Assert-TestVolume);
#  - no shadow copy is made unless the test volume's storage is first pinned to itself;
#  - existing shadow copies and storage settings are only listed, before and after;
#  - diskpart only creates, attaches or detaches the new VHDX, selected by file path; it formats nothing.
# The file is ASCII only on purpose (PowerShell 5.1 reads BOM-less files as ANSI).
[CmdletBinding()]
param([switch]$CleanupOnly)

Set-StrictMode -Version 2
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$Here       = $PSScriptRoot
$WorkRoot   = Join-Path $Here 'work'
$StateFile  = Join-Path $WorkRoot 'state.json'
$ResultFile = Join-Path $Here 'result.txt'
$Rclone     = Join-Path $Here '..\..\..\v2\third_party\rclone\v1.76.0\rclone.exe'
$RcloneSha  = 'ACD80683E23151E93BBE0D6FFA74D26E542EC510332F630BEECB9944F8D1A623'
$Sys32      = Join-Path $env:SystemRoot 'System32'
$VssAdmin   = Join-Path $Sys32 'vssadmin.exe'
$DiskPart   = Join-Path $Sys32 'diskpart.exe'
$PsExe      = Join-Path $Sys32 'WindowsPowerShell\v1.0\powershell.exe'
$CapBytes   = [uint64](320MB)

$script:St = $null          # run state
$script:Results = New-Object Collections.ArrayList
$script:Unsafe = $false     # set when a safety check fails: no more snapshot tests
$script:Holders = @()
$script:CanLog = $false

# ---------------------------------------------------------------- logging

function Protect-Text([string]$t) {
    foreach ($p in @(@($env:USERPROFILE, '%USERPROFILE%'), @($env:COMPUTERNAME, '%COMPUTERNAME%'), @($env:USERNAME, '%USERNAME%'))) {
        if ($p[0]) { $t = $t -replace [regex]::Escape($p[0]), $p[1] }
    }
    $t
}
function Log([string]$msg) {
    $line = Protect-Text ('{0}  {1}' -f (Get-Date -Format 'HH:mm:ss.fff'), $msg)
    Write-Host $line
    if ($script:CanLog) { try { Add-Content -LiteralPath $ResultFile -Value $line -Encoding UTF8 } catch { Write-Host "log write failed" } }
}
function Result([string]$test, [string]$status, [string]$note) {
    [void]$script:Results.Add(('{0,-4} {1}: {2}' -f $status, $test, $note))
    Log "RESULT $status $test : $note"
}

# ---------------------------------------------------------------- read-only helpers

function Get-FreeMB([string]$path) {
    [math]::Floor((New-Object IO.DriveInfo ([IO.Path]::GetPathRoot($path))).AvailableFreeSpace / 1MB)
}
function Assert-HostSpace {
    $f = Get-FreeMB $env:SystemDrive
    if ($f -lt 700) { throw "free space on the system drive fell to $f MB; stopping" }
}
function Get-VolumeGuid([string]$letter) {
    $v = @(Get-CimInstance Win32_Volume -Filter "DriveLetter='$($letter):'")
    if ($v.Count -eq 1) { [string]$v[0].DeviceID } else { $null }
}
function Get-Shadows { @(Get-CimInstance Win32_ShadowCopy) }
function Get-Storage {
    @(Get-CimInstance Win32_ShadowStorage | ForEach-Object {
        [pscustomobject]@{ For = [string]$_.Volume.DeviceID; On = [string]$_.DiffVolume.DeviceID; Max = [string]$_.MaxSpace; Raw = $_ }
    })
}
function Get-VssService { Get-CimInstance Win32_Service -Filter "Name='VSS'" }
function Get-VolumeName([string]$guid) {
    $v = @(Get-CimInstance Win32_Volume | Where-Object { $_.DeviceID -eq $guid })
    if ($v.Count -and $v[0].DriveLetter) { $v[0].DriveLetter } else { 'volume without letter' }
}
function Get-Baseline {
    [pscustomobject]@{
        Volumes = @(Get-CimInstance Win32_Volume | ForEach-Object { [string]$_.DeviceID })
        Shadows = @(Get-Shadows | ForEach-Object { '{0}|{1}' -f $_.ID, $_.VolumeName })
        Storage = @(Get-Storage | ForEach-Object { '{0}|{1}|{2}' -f $_.For, $_.On, $_.Max })
    }
}
function Show-Baseline($b, [string]$title) {
    Log "$title : existing shadow copies=$($b.Shadows.Count), storage associations=$($b.Storage.Count)"
    foreach ($s in $b.Storage) {
        $p = $s.Split('|')
        Log "  storage for $(Get-VolumeName $p[0]) on $(Get-VolumeName $p[1]) max=$($p[2]) bytes"
    }
    foreach ($g in @($b.Shadows | ForEach-Object { $_.Split('|')[1] } | Group-Object)) { Log "  shadow copies of $(Get-VolumeName $g.Name): $($g.Count)" }
}
function Compare-Baseline {
    $old = $script:St.Baseline
    $now = Get-Baseline
    Show-Baseline $now 'AFTER'
    $oldShadows = @($old.Shadows); $oldStorage = @($old.Storage)
    $missing = @($oldShadows | Where-Object { $now.Shadows -notcontains $_ })
    $added = @($now.Shadows | Where-Object { $oldShadows -notcontains $_ -and (@($old.Volumes) -contains $_.Split('|')[1]) })
    $stGone = @($oldStorage | Where-Object { $now.Storage -notcontains $_ })
    $stNew = @($now.Storage | Where-Object { $oldStorage -notcontains $_ })
    if ($missing.Count -or $stGone.Count) {
        Result 'existing-state' 'FAIL' "ATTENTION: $($missing.Count) earlier shadow copies are gone, $($stGone.Count) storage settings changed or gone. This script does not touch them; check what else ran."
    } elseif ($added.Count -or $stNew.Count) {
        Result 'existing-state' 'WARN' "earlier copies and settings intact; $($added.Count) new copies / $($stNew.Count) new settings not made by this script (left alone)"
    } else {
        Result 'existing-state' 'PASS' 'existing shadow copies and storage settings are identical before and after'
    }
}

# ---------------------------------------------------------------- state and guards

function Save-State { $script:St | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $StateFile -Encoding UTF8 }
function Get-RunDir {
    if ([string]$script:St.Run -notmatch '^\d{8}_\d{6}$') { throw 'state file: bad run name' }
    Join-Path $WorkRoot $script:St.Run
}
function Get-VhdPath { Join-Path (Get-RunDir) "aam_vsstest_$($script:St.Run).vhdx" }
function Get-Ledger {
    $ids = @()
    foreach ($n in 'ids.txt', 'child_id.txt') {
        $f = Join-Path (Get-RunDir) $n
        if (Test-Path -LiteralPath $f) {
            foreach ($l in @(Get-Content -LiteralPath $f)) {
                $m = [regex]::Match($l, '\{[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}\}')
                # volume GUIDs never appear in these files, only shadow copy IDs
                if ($m.Success) { $ids += $m.Value }
            }
        }
    }
    @($ids | Select-Object -Unique)
}
# The only volume this script may snapshot or whose storage it may change.
function Assert-TestVolume {
    $g = [string]$script:St.Guid; $l = [string]$script:St.Letter
    if ($g -notmatch '^\\\\\?\\Volume\{[0-9a-fA-F-]{36}\}\\$') { throw 'guard: no test volume recorded' }
    if ($l -notmatch '^[D-Z]$' -or "$($l):" -eq $env:SystemDrive) { throw 'guard: bad test drive letter' }
    if (@($script:St.Baseline.Volumes) -contains $g) { throw 'guard: recorded test volume existed before the run' }
    if ((Get-VolumeGuid $l) -ne $g) { throw "guard: drive $($l): is not the test volume" }
}

function Invoke-VssAdmin([string[]]$a) {
    $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    try { $out = @(& $VssAdmin @a 2>&1 | ForEach-Object { "$_" }); $code = $LASTEXITCODE } finally { $ErrorActionPreference = $old }
    $last = @($out | Where-Object { $_.Trim() }) | Select-Object -Last 1
    [pscustomobject]@{ Code = $code; Last = [string]$last }
}

# The only function that deletes a shadow copy.
function Remove-OurSnap([string]$id) {
    if (@(Get-Ledger) -notcontains $id) { Log "guard: $id is not in our ledger, not deleting"; return $false }
    $s = @(Get-Shadows | Where-Object { $_.ID -eq $id })
    if ($s.Count -eq 0) { return $true }
    if ($s.Count -ne 1 -or [string]$s[0].VolumeName -ne [string]$script:St.Guid -or @($script:St.Baseline.Volumes) -contains [string]$s[0].VolumeName) {
        Log "guard: $id is not a copy of the test volume, not deleting"; return $false
    }
    try { $s[0] | Remove-CimInstance }
    catch {
        Log "  CIM delete failed: $($_.Exception.Message); trying vssadmin delete by ID"
        $r = Invoke-VssAdmin @('delete', 'shadows', "/shadow=$id", '/quiet')
        Log "  vssadmin delete shadows exit=$($r.Code) $($r.Last)"
    }
    return (@(Get-Shadows | Where-Object { $_.ID -eq $id }).Count -eq 0)
}

# Removes only the storage association(s) FOR the test volume.
function Remove-TestAssociation {
    Assert-TestVolume
    $g = [string]$script:St.Guid; $l = [string]$script:St.Letter
    foreach ($a in @(Get-Storage | Where-Object { $_.For -eq $g })) {
        try { $a.Raw | Remove-CimInstance; Log '  test volume storage association removed (CIM)' }
        catch {
            Log "  CIM removal of test association failed: $($_.Exception.Message)"
            $r = Invoke-VssAdmin @('delete', 'shadowstorage', "/for=$($l):", "/on=$($a.On)", '/quiet')
            Log "  vssadmin delete shadowstorage /for=$($l): exit=$($r.Code) $($r.Last)"
        }
    }
}

function Get-TestAssociation { @(Get-Storage | Where-Object { $_.For -eq [string]$script:St.Guid }) }
# Without an association Windows may choose another volume (seen in the lab: C:, unbounded).
function Assert-StoragePinned {
    $a = @(Get-TestAssociation)
    if (@($a | Where-Object { $_.On -ne [string]$script:St.Guid }).Count) { $script:Unsafe = $true; throw 'test volume storage points to another volume' }
    if ($a.Count -eq 0) { throw 'shadow storage is not pinned to the test volume, so no copy is made' }
}

# Creates a shadow copy of the test volume, records it, then proves its storage is on the test volume.
function New-TestSnap([string]$label) {
    if ($script:Unsafe) { throw 'a safety check failed earlier; no more snapshots' }
    Assert-TestVolume
    Assert-HostSpace
    Assert-StoragePinned
    $t = [Diagnostics.Stopwatch]::StartNew()
    $r = Invoke-CimMethod -ClassName Win32_ShadowCopy -MethodName Create -Arguments @{ Volume = "$($script:St.Letter):\"; Context = 'ClientAccessible' }
    $ms = [int]$t.ElapsedMilliseconds
    if ($r.ReturnValue -ne 0) { return [pscustomobject]@{ rv = $r.ReturnValue; id = $null; dev = $null; ms = $ms; label = $label } }
    $id = [string]$r.ShadowID
    Add-Content -LiteralPath (Join-Path (Get-RunDir) 'ids.txt') -Value "$id $label" -Encoding ASCII
    Confirm-StorageOnTestVolume $id
    $s = @(Get-Shadows | Where-Object { $_.ID -eq $id })
    if ($s.Count -ne 1) { throw "created copy $id is not listed" }
    [pscustomobject]@{ rv = 0; id = $id; dev = [string]$s[0].DeviceObject; ms = $ms; label = $label }
}
function Confirm-StorageOnTestVolume([string]$id) {
    $a = @(Get-TestAssociation)
    $bad = @($a | Where-Object { $_.On -ne [string]$script:St.Guid })
    if ($a.Count -ge 1 -and $bad.Count -eq 0) { return }
    $script:Unsafe = $true
    $where = if ($bad.Count) { Get-VolumeName $bad[0].On } else { 'unknown (no association visible)' }
    [void](Remove-OurSnap $id)
    Remove-TestAssociation
    Result 'storage-location' 'FAIL' "shadow storage of the test volume was $where, not the test volume. Our copy was deleted; snapshot tests stopped."
    throw 'unsafe shadow storage location'
}

# ---------------------------------------------------------------- test volume

function Invoke-DiskPart([string[]]$lines) {
    $f = Join-Path (Get-RunDir) 'diskpart.txt'
    Set-Content -LiteralPath $f -Value $lines -Encoding ASCII
    $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    try { $out = @(& $DiskPart /s $f 2>&1 | ForEach-Object { "$_" }); $code = $LASTEXITCODE } finally { $ErrorActionPreference = $old }
    if ($code -ne 0) { throw "diskpart failed (exit $code): $((@($out | Where-Object { $_.Trim() }) | Select-Object -Last 2) -join ' | ')" }
}
function New-TestVolume {
    $vhd = Get-VhdPath
    if (Test-Path -LiteralPath $vhd) { throw 'VHDX already exists' }
    $used = @([IO.DriveInfo]::GetDrives() | ForEach-Object { $_.Name.Substring(0, 1) })
    $used += @(Get-PSDrive -PSProvider FileSystem | ForEach-Object { $_.Name })
    $used += @(Get-CimInstance Win32_LogicalDisk | ForEach-Object { $_.DeviceID.Substring(0, 1) })
    if (Test-Path 'HKCU:\Network') { $used += @(Get-ChildItem 'HKCU:\Network' | ForEach-Object { $_.PSChildName }) }
    $letter = @('T', 'U', 'V', 'W', 'Y', 'R', 'S', 'Q', 'P') | Where-Object { $used -notcontains $_ -and -not (Test-Path "$($_):\") } | Select-Object -First 1
    if (-not $letter) { throw 'no free drive letter' }

    Invoke-DiskPart @("create vdisk file=`"$vhd`" maximum=1024 type=expandable", "select vdisk file=`"$vhd`"", 'attach vdisk')
    $disk = @(Get-DiskImage -ImagePath $vhd | Get-Disk)
    if ($disk.Count -ne 1) { throw 'cannot identify the disk of the new VHDX' }
    $d = $disk[0]
    if ([string]$d.BusType -ne 'File Backed Virtual' -or $d.Size -gt 1100MB -or $d.IsBoot -or $d.IsSystem -or
        [string]$d.PartitionStyle -ne 'RAW' -or @(Get-Partition -DiskNumber $d.Number -ErrorAction SilentlyContinue).Count -ne 0) {
        throw 'the attached disk does not look like our new empty VHDX; not formatting'
    }
    Log "new VHDX verified: disk number $($d.Number), $([int]($d.Size / 1MB)) MB, empty, file backed"
    # partition and format through the disk object just verified; the letter is assigned after formatting
    $d | Initialize-Disk -PartitionStyle MBR
    $part = New-Partition -DiskNumber $d.Number -UseMaximumSize
    $part | Format-Volume -FileSystem NTFS -NewFileSystemLabel 'AAMVSSTEST' -Confirm:$false | Out-Null
    $part | Set-Partition -NewDriveLetter $letter
    for ($i = 0; $i -lt 20 -and -not (Get-VolumeGuid $letter); $i++) { Start-Sleep -Milliseconds 500 }
    $p = Get-Partition -DriveLetter $letter
    if ($p.DiskNumber -ne $d.Number) { throw "drive $($letter): is not on the new VHDX" }
    $guid = Get-VolumeGuid $letter
    if (-not $guid -or @($script:St.Baseline.Volumes) -contains $guid) { throw 'test volume identity check failed' }
    $script:St.Letter = $letter
    $script:St.Guid = $guid
    Save-State
    Assert-TestVolume
    Log "test volume ready on $($letter):"
}

# Pin the test volume's shadow storage to itself BEFORE the first snapshot (it may otherwise land elsewhere).
function Set-TestStorage {
    Assert-TestVolume
    $v = "$($script:St.Letter):\"
    try {
        $r = Invoke-CimMethod -ClassName Win32_ShadowStorage -MethodName Create -Arguments @{ Volume = $v; DiffVolume = $v; MaxSpace = $CapBytes }
        Log "storage add via CIM Win32_ShadowStorage.Create: rv=$($r.ReturnValue)"
    } catch { Log "storage add via CIM Win32_ShadowStorage.Create: failed: $($_.Exception.Message)" }
    if (@(Get-TestAssociation).Count -eq 0) {
        $l = "$($script:St.Letter):"
        $r = Invoke-VssAdmin @('add', 'shadowstorage', "/for=$l", "/on=$l", '/maxsize=320MB')
        Log "storage add via vssadmin add shadowstorage: exit=$($r.Code) $($r.Last)"
    }
    if (@(Get-TestAssociation).Count -eq 0) {
        $l = "$($script:St.Letter):"
        $r = Invoke-VssAdmin @('resize', 'shadowstorage', "/for=$l", "/on=$l", '/maxsize=320MB')
        Log "storage add via vssadmin resize shadowstorage: exit=$($r.Code) $($r.Last)"
    }
    $a = @(Get-TestAssociation)
    if ($a.Count -eq 0) { Log 'no explicit association possible on this Windows' }
    elseif (@($a | Where-Object { $_.On -ne [string]$script:St.Guid }).Count) { $script:Unsafe = $true; Remove-TestAssociation; throw 'association points away from the test volume' }
    else { Log "association: test volume on itself, max=$($a[0].Max) bytes" }
}

# ---------------------------------------------------------------- file helpers

function New-Bytes([int]$n, [int]$seed) { $b = New-Object byte[] $n; (New-Object Random $seed).NextBytes($b); , $b }
function Get-Sha([byte[]]$b) { $h = [Security.Cryptography.SHA256]::Create(); try { [BitConverter]::ToString($h.ComputeHash($b)) -replace '-', '' } finally { $h.Dispose() } }
function Invoke-Rclone([string[]]$a) {
    $cfg = Join-Path (Get-RunDir) 'rclone.conf'
    $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    try { $out = @(& $Rclone @a --config $cfg 2>&1 | ForEach-Object { "$_" }); $code = $LASTEXITCODE } finally { $ErrorActionPreference = $old }
    [pscustomobject]@{ Code = $code; Errors = @($out | Where-Object { $_ -match 'ERROR|Failed' } | Select-Object -First 6) }
}

# ---------------------------------------------------------------- tests

function Test-Create {
    $s = New-TestSnap 't1'
    Log "test1 Win32_ShadowCopy.Create ClientAccessible: ReturnValue=$($s.rv) time=$($s.ms) ms"
    if ($s.rv -ne 0) { Result '1 create' 'FAIL' "ReturnValue=$($s.rv)"; return $false }
    $c = @(Get-Shadows | Where-Object { $_.ID -eq $s.id })[0]
    Log "  Persistent=$($c.Persistent) NoAutoRelease=$($c.NoAutoRelease) ClientAccessible=$($c.ClientAccessible) NoWriters=$($c.NoWriters) device=$($s.dev)"
    $ok = Remove-OurSnap $s.id
    if ($ok) { Result '1 create' 'PASS' "rv=0 in $($s.ms) ms on client Windows" } else { Result '1 create' 'FAIL' 'created but could not delete' }
    return $true
}

function Test-Read {
    $t = "$($script:St.Letter):\"
    $src = $t + 'src'; $copy = $t + 'copy'; $live = $t + 'live'
    [void][IO.Directory]::CreateDirectory("$src\sub")
    $expect = @{}
    $seed = 10
    foreach ($n in 'normal.bin', 'exclusive.bin', 'rangelock.bin', 'sub\other.bin') {
        $seed++; $b = New-Bytes 2MB $seed
        [IO.File]::WriteAllBytes("$src\$n", $b); $expect[$n] = Get-Sha $b
    }
    $s = $null
    try {
        $hx = [IO.File]::Open("$src\exclusive.bin", 'Open', 'ReadWrite', 'None'); $script:Holders += $hx
        $hr = [IO.File]::Open("$src\rangelock.bin", 'Open', 'ReadWrite', 'ReadWrite,Delete'); $script:Holders += $hr
        $hr.Lock(0, $hr.Length)

        $c = Invoke-Rclone @('copy', $src, $live, '--retries', '1', '--low-level-retries', '1')
        $liveBlocked = ($c.Code -ne 0) -and -not (Test-Path -LiteralPath "$live\exclusive.bin") -and -not (Test-Path -LiteralPath "$live\rangelock.bin")
        Log "test2 control, rclone from the live volume: exit=$($c.Code) both held files unreadable=$liveBlocked"

        $s = New-TestSnap 't2'
        if ($s.rv -ne 0) { Result '2 read' 'FAIL' "create rv=$($s.rv)"; return }
        [IO.File]::WriteAllBytes("$src\normal.bin", (New-Bytes 2MB 99))
        $c = Invoke-Rclone @('copy', "$($s.dev)\src", $copy, '--skip-links', '--retries', '1')
        Log "test2 rclone copy from $($s.dev)\src : exit=$($c.Code)"
        $c.Errors | ForEach-Object { Log "  $_" }
        $bad = @()
        foreach ($n in $expect.Keys) {
            $f = "$copy\$n"
            $same = (Test-Path -LiteralPath $f) -and ((Get-FileHash -LiteralPath $f -Algorithm SHA256).Hash -eq $expect[$n])
            Log "  $n hash equals snapshot-time content: $same"
            if (-not $same) { $bad += $n }
        }
        if ($c.Code -eq 0 -and $bad.Count -eq 0 -and $liveBlocked) { Result '2 read' 'PASS' 'GLOBALROOT read; exclusive and range-locked files copied, hashes equal' }
        else { Result '2 read' 'FAIL' "exit=$($c.Code) mismatched=$($bad -join ',') controlBlocked=$liveBlocked" }
    } finally {
        foreach ($h in $script:Holders) { try { $h.Dispose() } catch {} }
        $script:Holders = @()
        if ($s -and $s.id) { Log "test2 delete: $(Remove-OurSnap $s.id)" }
    }
}

function Test-Cycles {
    $good = 0
    for ($k = 1; $k -le 10; $k++) {
        [IO.File]::WriteAllText("$($script:St.Letter):\cycle.txt", "cycle $k")
        $s = New-TestSnap "cycle$k"
        if ($s.rv -ne 0) { Log "test3 cycle $k create rv=$($s.rv)"; continue }
        $t = [Diagnostics.Stopwatch]::StartNew()
        $ok = Remove-OurSnap $s.id
        Log "test3 cycle $k create=$($s.ms) ms delete=$([int]$t.ElapsedMilliseconds) ms deleted=$ok"
        if ($ok) { $good++ }
    }
    $left = @(Get-Shadows | Where-Object { $_.VolumeName -eq [string]$script:St.Guid }).Count
    $st = if ($good -eq 10 -and $left -eq 0) { 'PASS' } else { 'FAIL' }
    Result '3 ten cycles' $st "$good/10 created and deleted by ID, $left left on test volume"
}

function Set-TestMax([string]$how, [uint64]$bytes) {
    Assert-TestVolume
    $a = @(Get-TestAssociation)
    if ($a.Count -ne 1 -or $a[0].On -ne [string]$script:St.Guid) { Log "  $how : no single test association"; return $false }
    if ($how -eq 'CIM') {
        try { $a[0].Raw | Set-CimInstance -Property @{ MaxSpace = $bytes } } catch { Log "  limit via CIM Set MaxSpace: failed: $($_.Exception.Message)"; return $false }
    } else {
        $l = "$($script:St.Letter):"
        $r = Invoke-VssAdmin @('resize', 'shadowstorage', "/for=$l", "/on=$l", "/maxsize=$([int]($bytes / 1MB))MB")
        Log "  vssadmin resize shadowstorage exit=$($r.Code) $($r.Last)"
        if ($r.Code -ne 0) { return $false }
    }
    $now = [double](@(Get-TestAssociation)[0].Max)
    $ok = [math]::Abs($now - [double]$bytes) -le 2MB
    Log "  limit via $how : asked $bytes, reads back $now, works=$ok"
    return $ok
}

function Write-Region([string]$file, [int]$region, [int]$seed) {
    Assert-HostSpace
    $b = New-Bytes 1MB $seed
    $f = [IO.File]::Open($file, 'Open', 'Write', 'ReadWrite')
    try { $f.Position = [long]$region * 40MB; for ($i = 0; $i -lt 40; $i++) { $f.Write($b, 0, $b.Length) }; $f.Flush($true) } finally { $f.Dispose() }
}

function Test-Eviction {
    $data = "$($script:St.Letter):\data.bin"
    $regions = 10
    $b = New-Bytes 1MB 5
    $f = [IO.File]::Create($data)
    try { for ($i = 0; $i -lt $regions * 40; $i++) { $f.Write($b, 0, $b.Length) }; $f.Flush($true) } finally { $f.Dispose() }
    $since = (Get-Date).AddSeconds(-2)
    $snaps = @()
    $seen = @{}
    $order = New-Object Collections.ArrayList
    $region = 0; $written = 0
    $capSet = $false
    try {
        foreach ($label in 'user1', 'user2', 'user3') {
            $s = New-TestSnap $label
            if ($s.rv -ne 0) { Result '4 eviction' 'FAIL' "create $label rv=$($s.rv)"; return }
            $snaps += $s
            if ($label -eq 'user1') {
                $cim = Set-TestMax 'CIM' ([uint64](400MB)); $vsa = Set-TestMax 'vssadmin' ([uint64](360MB))
                if ($cim) { $capSet = Set-TestMax 'CIM' $CapBytes } elseif ($vsa) { $capSet = Set-TestMax 'vssadmin' $CapBytes }
                else { $now = [double](@(Get-TestAssociation)[0].Max); $capSet = ($now -le 400MB) }
                Log "test4 limit: CIM works=$cim vssadmin resize works=$vsa small limit in force=$capSet max=$(@(Get-TestAssociation)[0].Max)"
                if (-not $capSet) { Result '4 eviction' 'FAIL' 'no way found to set a small limit on the test volume'; return }
            }
            Write-Region $data $region (100 + $region); $region++; $written += 40
            Start-Sleep -Seconds 2
        }
        $ours = New-TestSnap 'ours'
        if ($ours.rv -ne 0) { Result '4 eviction' 'FAIL' "create ours rv=$($ours.rv)"; return }
        $snaps += $ours
        for ($step = 0; $step -le 14; $step++) {
            if ($step -gt 0) {
                Write-Region $data ($region % $regions) (200 + $step); $region++; $written += 40
                Start-Sleep -Seconds 3
            }
            $ids = @(Get-Shadows | Where-Object { $_.VolumeName -eq [string]$script:St.Guid } | ForEach-Object { $_.ID })
            $present = @($snaps | Where-Object { $ids -contains $_.id } | ForEach-Object { $_.label })
            $gone = @($snaps | Where-Object { $ids -notcontains $_.id -and -not $seen.ContainsKey($_.label) } | ForEach-Object { $_.label })
            foreach ($g in $gone) { $seen[$g] = $true }
            if ($gone.Count) { [void]$order.Add("$($gone -join '+') at $written MB") }
            Log "test4 overwritten=$written MB present=[$($present -join ', ')]$(if ($step -eq 0) { ' (right after creating ours)' })"
            if ($present -notcontains 'ours') { break }
        }
        $ev = @(Get-WinEvent -FilterHashtable @{ LogName = 'System'; ProviderName = 'volsnap'; StartTime = $since } -ErrorAction SilentlyContinue)
        foreach ($e in @($ev | Sort-Object TimeCreated)) {
            $mine = ([string]$e.Message) -match "\b$($script:St.Letter):"
            Log "  volsnap event $($e.Id) at $($e.TimeCreated.ToString('HH:mm:ss')) mentions test drive=$mine"
        }
        if ($seen.Count) {
            Result '4 eviction' 'PASS' "measured. Older copies evicted: $(@($seen.Keys | Where-Object { $_ -ne 'ours' }).Count)/3. Order: $($order -join ' -> ')"
        } else { Result '4 eviction' 'FAIL' "inconclusive: nothing evicted after $written MB" }
    } finally {
        foreach ($s in $snaps) { if (-not (Remove-OurSnap $s.id)) { Log "test4 could not delete $($s.label)" } }
        if (Test-Path -LiteralPath $data) { Remove-Item -LiteralPath $data -Force }
    }
}

function Test-Leftover {
    Assert-TestVolume
    Assert-HostSpace
    Assert-StoragePinned
    $run = Get-RunDir
    $child = Join-Path $run 'child.ps1'
    $out = Join-Path $run 'child_id.txt'
    Set-Content -LiteralPath $child -Encoding ASCII -Value @'
param($Letter, $Guid, $Out)
$ErrorActionPreference = 'Stop'
$v = Get-CimInstance Win32_Volume -Filter "DriveLetter='$($Letter):'"
if ($v.DeviceID.TrimEnd('\') -ne $Guid) { exit 1 }
$r = Invoke-CimMethod -ClassName Win32_ShadowCopy -MethodName Create -Arguments @{ Volume = "$($Letter):\"; Context = 'ClientAccessible' }
Set-Content -LiteralPath "$Out.tmp" -Value "$($r.ReturnValue) $($r.ShadowID)" -Encoding ASCII
Move-Item -LiteralPath "$Out.tmp" -Destination $Out
Start-Sleep -Seconds 600
'@
    $a = "-NoProfile -ExecutionPolicy Bypass -File `"$child`" -Letter $($script:St.Letter) -Guid `"$($script:St.Guid.TrimEnd('\'))`" -Out `"$out`""
    $p = Start-Process -FilePath $PsExe -ArgumentList $a -PassThru -WindowStyle Hidden
    $script:St.ChildPid = $p.Id; Save-State
    try {
        for ($i = 0; $i -lt 120 -and -not (Test-Path -LiteralPath $out) -and -not $p.HasExited; $i++) { Start-Sleep -Milliseconds 500 }
        if (-not (Test-Path -LiteralPath $out)) { Result '5 leftover' 'FAIL' 'child did not report a snapshot'; return }
        $parts = ([string](Get-Content -LiteralPath $out -TotalCount 1)).Split(' ')
        if ($parts[0] -ne '0') { Result '5 leftover' 'FAIL' "child create rv=$($parts[0])"; return }
        $id = $parts[1]
        Confirm-StorageOnTestVolume $id
        Stop-Process -Id $p.Id -Force
        [void]$p.WaitForExit(10000)
        Start-Sleep -Seconds 5
        $there = @(Get-Shadows | Where-Object { $_.ID -eq $id }).Count -eq 1
        $deleted = Remove-OurSnap $id
        Log "test5 child killed; copy $id still present=$there; deleted by recorded ID=$deleted"
        if ($there -and $deleted) { Result '5 leftover' 'PASS' 'survived the killed process, found and removed by ID' }
        else { Result '5 leftover' 'FAIL' "present after kill=$there deleted=$deleted" }
    } finally {
        if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
    }
}

function Test-ModifyWindow {
    Assert-TestVolume
    $t = "$($script:St.Letter):\"
    $got = @{}
    foreach ($mode in 'with2s', 'without') {
        $src = $t + "mw_$mode\src"; $dst = $t + "mw_$mode\dst"
        [void][IO.Directory]::CreateDirectory($src)
        $extra = @(); if ($mode -eq 'with2s') { $extra = @('--modify-window', '2s') }
        [IO.File]::WriteAllText("$src\a.txt", 'AAAAAAAA')
        $stamp = [IO.File]::GetLastWriteTimeUtc("$src\a.txt")
        $c1 = Invoke-Rclone (@('sync', $src, $dst, '--skip-links') + $extra)
        [IO.File]::WriteAllText("$src\a.txt", 'BBBBBBBB')
        [IO.File]::SetLastWriteTimeUtc("$src\a.txt", $stamp.AddSeconds(1))   # same size, mtime exactly 1 s later
        $c2 = Invoke-Rclone (@('sync', $src, $dst, '--skip-links') + $extra)
        $got[$mode] = [IO.File]::ReadAllText("$dst\a.txt")
        Log "test6 $mode : exit=$($c1.Code),$($c2.Code) destination after second sync=$($got[$mode]) (source=BBBBBBBB)"
    }
    if ($got['with2s'] -eq 'AAAAAAAA' -and $got['without'] -eq 'BBBBBBBB') { Result '6 modify-window' 'PASS' 'confirmed: with 2s the change is missed; without it the change is copied' }
    else { Result '6 modify-window' 'FAIL' "unexpected: with2s=$($got['with2s']) without=$($got['without'])" }
}

function Invoke-Test([string]$name, [scriptblock]$body) {
    Log "---------------- $name"
    try { & $body }
    catch { Result $name 'FAIL' "error: $($_.Exception.Message) (script line $($_.InvocationInfo.ScriptLineNumber))" }
}

# ---------------------------------------------------------------- cleanup

function Invoke-Cleanup {
    Log '---------------- cleanup'
    $ok = $true
    foreach ($h in $script:Holders) { try { $h.Dispose() } catch {} }
    $run = Get-RunDir
    $vhd = Get-VhdPath

    # leftover child (only if that PID still is our child script)
    try {
        if ($script:St.ChildPid) {
            $c = @(Get-CimInstance Win32_Process -Filter "ProcessId=$([int]$script:St.ChildPid)")
            if ($c.Count -and ([string]$c[0].CommandLine).Contains((Join-Path $run 'child.ps1'))) { Stop-Process -Id $c[0].ProcessId -Force; Start-Sleep -Seconds 2 }
        }
    } catch { Log "child cleanup: $($_.Exception.Message)" }

    try {
        # after a reboot or a closed window the VHDX may be detached: attach it so our copies can be removed properly
        if ($script:St.Guid -and (Test-Path -LiteralPath $vhd) -and -not (Get-DiskImage -ImagePath $vhd).Attached) {
            Invoke-DiskPart @("select vdisk file=`"$vhd`"", 'attach vdisk'); Start-Sleep -Seconds 3
        }
    } catch { Log "re-attach: $($_.Exception.Message)" }

    try {
        if ($script:St.Guid) {
            foreach ($id in @(Get-Ledger)) { if (-not (Remove-OurSnap $id)) { $ok = $false; Log "could not delete $id" } }
            $n = @(Get-Shadows | Where-Object { $_.VolumeName -eq [string]$script:St.Guid }).Count
            Log "shadow copies left on test volume: $n"
        }
    } catch { $ok = $false; Log "snapshot cleanup: $($_.Exception.Message)" }

    try { if ($script:St.Guid -and (Get-VolumeGuid $script:St.Letter) -eq [string]$script:St.Guid) { Remove-TestAssociation } }
    catch { Log "association cleanup: $($_.Exception.Message)" }

    try {
        if (Test-Path -LiteralPath $vhd) {
            for ($i = 1; $i -le 5 -and (Get-DiskImage -ImagePath $vhd).Attached; $i++) {
                try { Dismount-DiskImage -ImagePath $vhd | Out-Null } catch { Log "detach try $i : $($_.Exception.Message)" }
                Start-Sleep -Seconds 2
            }
            if ((Get-DiskImage -ImagePath $vhd).Attached) { Invoke-DiskPart @("select vdisk file=`"$vhd`"", 'detach vdisk') }
            Remove-Item -LiteralPath $vhd -Force
            Log 'VHDX detached and deleted'
        }
    } catch { $ok = $false; Log "VHDX cleanup: $($_.Exception.Message)" }

    try {
        $svc = Get-VssService
        if ($svc.StartMode -ne $script:St.VssStart) {
            $type = @{ Auto = 'Automatic'; Manual = 'Manual'; Disabled = 'Disabled' }[[string]$script:St.VssStart]
            Set-Service -Name VSS -StartupType $type
            Log "VSS start type restored to $type"
        } else { Log "VSS service start type unchanged ($($svc.StartMode)), state=$($svc.State)" }
    } catch { $ok = $false; Log "VSS service check: $($_.Exception.Message)" }

    try {
        Compare-Baseline
        $g = [string]$script:St.Guid
        if ($g -and (@(Get-Storage | Where-Object { $_.For -eq $g }).Count -or @(Get-Shadows | Where-Object { $_.VolumeName -eq $g }).Count)) {
            $ok = $false; Log 'something for the test volume is still listed'
        }
    } catch { $ok = $false; Log "final comparison: $($_.Exception.Message)" }

    if ($ok) {
        try {
            if ((Split-Path $run -Parent) -eq $WorkRoot -and -not (Test-Path -LiteralPath $vhd)) { Remove-Item -LiteralPath $run -Recurse -Force }
            Remove-Item -LiteralPath $StateFile -Force
            Log 'cleanup complete'
        } catch { Log "work folder removal: $($_.Exception.Message)" }
    } else { Log 'CLEANUP INCOMPLETE. State file kept. Run again with -CleanupOnly.' }
}

# ---------------------------------------------------------------- main

$admin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $admin) { Write-Host 'REFUSED: run this from an elevated PowerShell window. Nothing was changed.'; exit 2 }

if ($CleanupOnly) {
    if (-not (Test-Path -LiteralPath $StateFile)) { Write-Host 'No state file: nothing to clean up.'; exit 0 }
    $script:St = Get-Content -LiteralPath $StateFile -Raw | ConvertFrom-Json
    $script:CanLog = $true
    Log "=== CleanupOnly $(Get-Date -Format 'yyyy-MM-dd')"
    Invoke-Cleanup
    $script:Results | ForEach-Object { Log $_ }
    exit 0
}

# preflight: nothing is changed until all of this passes
try {
    if (Test-Path -LiteralPath $StateFile) { throw 'an earlier run was not cleaned up: run with -CleanupOnly first' }
    $os = Get-CimInstance Win32_OperatingSystem
    if ($os.ProductType -ne 1) { throw 'this script is for client Windows only' }
    if ($PSVersionTable.PSVersion.Major -ne 5) { throw 'run it in Windows PowerShell 5.1 (powershell.exe)' }
    if ($Here -match '[^\x20-\x7E]' -or $Here.StartsWith('\\')) { throw 'script folder must be a local path with ASCII characters' }
    if ([IO.Path]::GetPathRoot($Here).TrimEnd('\') -ne $env:SystemDrive) { Write-Host 'note: the VHDX will be on a drive other than the system drive' }
    foreach ($d in @($env:SystemDrive, $Here)) { if ((Get-FreeMB $d) -lt 2048) { throw "less than 2 GB free ($(Get-FreeMB $d) MB)" } }
    if (-not (Test-Path -LiteralPath $Rclone)) { throw 'rclone.exe 1.76.0 not found under v2\third_party' }
    $Rclone = (Resolve-Path -LiteralPath $Rclone).Path
    if ((Get-FileHash -LiteralPath $Rclone -Algorithm SHA256).Hash -ne $RcloneSha) { throw 'rclone.exe hash differs from the tested 1.76.0' }
    if (@(Get-ChildItem -LiteralPath $WorkRoot -Filter '*.vhdx' -Recurse -ErrorAction SilentlyContinue).Count) { throw 'a VHDX is left in the work folder without a state file; look at it by hand' }
    $svc = Get-VssService
    if ($svc.StartMode -eq 'Disabled') { throw 'the VSS service is disabled; the script will not change it' }
    $baseline = Get-Baseline      # if this cannot be read we cannot compare, so it must succeed
} catch {
    Write-Host "REFUSED: $($_.Exception.Message). Nothing was changed."
    exit 2
}

# rclone must not pick up the user's own settings (this process only)
Get-ChildItem Env: | Where-Object { $_.Name -like 'RCLONE_*' } | ForEach-Object { Remove-Item "Env:\$($_.Name)" }

[void][IO.Directory]::CreateDirectory($WorkRoot)
$script:St = [pscustomobject]@{ Run = (Get-Date -Format 'yyyyMMdd_HHmmss'); Letter = $null; Guid = $null; ChildPid = 0; VssStart = [string]$svc.StartMode; Baseline = $baseline }
[void][IO.Directory]::CreateDirectory((Get-RunDir))
Set-Content -LiteralPath $ResultFile -Value "VSS test on client Windows, $(Get-Date -Format 'yyyy-MM-dd HH:mm')" -Encoding UTF8
$script:CanLog = $true
Save-State

try {
    Log "$($os.Caption) $($os.Version); PowerShell $($PSVersionTable.PSVersion); free on system drive $(Get-FreeMB $env:SystemDrive) MB"
    Log "VSS service before: StartMode=$($svc.StartMode) State=$($svc.State)"
    Show-Baseline $baseline 'BEFORE'
    New-TestVolume
    $canSnap = $false
    Invoke-Test 'storage pin' { Set-TestStorage }
    $pinned = (-not $script:Unsafe) -and @(Get-TestAssociation).Count -gt 0
    if ($pinned) { Invoke-Test '1 create' { $script:canSnap = [bool](Test-Create | Select-Object -Last 1) } }
    else { Result '1-5' 'BLOCKED' 'storage could not be pinned to the test volume; Create was NOT attempted, so nothing is proved about it' }
    if ($script:canSnap -and -not $script:Unsafe) {
        Invoke-Test '2 read' { Test-Read }
        if (-not $script:Unsafe) { Invoke-Test '3 ten cycles' { Test-Cycles } }
        if (-not $script:Unsafe) { Invoke-Test '5 leftover' { Test-Leftover } }
        # eviction last of the snapshot tests: it fills the test volume's shadow storage
        if (-not $script:Unsafe) { Invoke-Test '4 eviction' { Test-Eviction } }
    } elseif ($pinned) { Result '2-5' 'SKIP' 'snapshots not usable, see test 1' }
    Invoke-Test '6 modify-window' { Test-ModifyWindow }
}
catch { Result 'run' 'FAIL' "stopped: $($_.Exception.Message) (script line $($_.InvocationInfo.ScriptLineNumber))" }
finally {
    Invoke-Cleanup
    Log '================ SUMMARY'
    $script:Results | ForEach-Object { Log $_ }
    Log "free on system drive now: $(Get-FreeMB $env:SystemDrive) MB"
}
