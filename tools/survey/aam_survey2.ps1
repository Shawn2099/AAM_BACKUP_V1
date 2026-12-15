<#
 AAM follow-up survey (read-only). PowerShell 5.1. ~25 minutes at most.
 MUST be run from an ELEVATED prompt (Run as administrator).
 Changes NOTHING: queries only. No vssadmin create/delete/resize, no w32tm /config or /resync,
 no service start/stop, no registry writes.
 Output: aam_survey2_<yyyyMMdd_HHmm>.txt next to the script (or -OutDir).
#>
param([string]$OutDir, [string[]]$SourcePath, [switch]$SkipElevationCheck)  # SkipElevationCheck is for dev-PC testing only

$ErrorActionPreference = 'Continue'
if (-not $OutDir) {
    $OutDir = if ($PSScriptRoot) { $PSScriptRoot } else { (Get-Location).Path }
}
if (-not (Test-Path -LiteralPath $OutDir)) { New-Item -ItemType Directory -Path $OutDir -Force | Out-Null }
$Stamp = Get-Date -Format 'yyyyMMdd_HHmm'
$OutFile = Join-Path $OutDir "aam_survey2_$Stamp.txt"
$script:Buf = New-Object System.Text.StringBuilder
$Started = Get-Date

function Out-Line([string]$s) { [void]$script:Buf.AppendLine($s) }
function Flush-Out {
    [System.IO.File]::WriteAllText($OutFile, $script:Buf.ToString(), (New-Object System.Text.UTF8Encoding($true)))
}
function Section([string]$name, [scriptblock]$body) {
    Out-Line ''
    Out-Line ('=' * 70)
    Out-Line $name
    Out-Line ('=' * 70)
    Write-Host "Running: $name"
    try { & $body } catch { Out-Line ("SECTION FAILED: " + $_.Exception.Message) }
    Flush-Out
}
function Sub([string]$t) { Out-Line ''; Out-Line "--- $t ---" }
# Run an external read-only command with a timeout; append its output.
function Run-Cmd([string]$exe, [string]$cmdArgs, [int]$timeoutSec = 60) {
    Sub "$exe $cmdArgs"
    try {
        $psi = New-Object System.Diagnostics.ProcessStartInfo
        $psi.FileName = $exe; $psi.Arguments = $cmdArgs
        $psi.UseShellExecute = $false; $psi.CreateNoWindow = $true
        $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true
        $p = [System.Diagnostics.Process]::Start($psi)
        $so = $p.StandardOutput.ReadToEndAsync(); $se = $p.StandardError.ReadToEndAsync()
        if (-not $p.WaitForExit($timeoutSec * 1000)) {
            try { $p.Kill() } catch {}
            Out-Line "(timed out after $timeoutSec s)"
        }
        $o = $so.Result; $e = $se.Result
        if ($o) { Out-Line $o.TrimEnd() }
        if ($e) { Out-Line ("[stderr] " + $e.TrimEnd()) }
        Out-Line "(exit code $($p.ExitCode))"
    } catch { Out-Line ("could not run: " + $_.Exception.Message) }
}
function Has-Cmd([string]$n) { [bool](Get-Command $n -ErrorAction SilentlyContinue) }
function RegVal($path, $name) {
    try {
        $v = (Get-ItemProperty -LiteralPath $path -Name $name -ErrorAction Stop).$name
        return "$v"
    } catch { return "(not set)" }
}

# ---- elevation check ----
$isAdmin = $false
try {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $isAdmin = (New-Object Security.Principal.WindowsPrincipal($id)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
} catch {}
Out-Line 'AAM follow-up survey 2 (READ-ONLY)'
Out-Line 'This script must be run from an ELEVATED PowerShell prompt. It changes nothing.'
Out-Line "Started : $($Started.ToString('yyyy-MM-dd HH:mm:ss zzz'))"
Out-Line "Host    : $env:COMPUTERNAME"
Out-Line "PS      : $($PSVersionTable.PSVersion)"
Out-Line "Elevated: $isAdmin"
if (-not $isAdmin -and -not $SkipElevationCheck) {
    Write-Host 'ERROR: not elevated. Open PowerShell with "Run as administrator" and run again.' -ForegroundColor Red
    Out-Line 'NOT ELEVATED: results below will be incomplete. Aborting.'
    Flush-Out
    exit 1
}

# ---- 1 ----
$script:DomainRole = $null; $script:DomainName = $null
Section '1. MACHINE' {
    $cs = Get-CimInstance Win32_ComputerSystem
    $script:DomainRole = $cs.DomainRole; $script:DomainName = $cs.Domain
    $roles = @('Standalone workstation','Member workstation','Standalone server','Member server','Backup domain controller','Primary domain controller')
    Out-Line "Name              : $($cs.Name)"
    Out-Line "Domain            : $($cs.Domain)"
    Out-Line "DomainRole        : $($cs.DomainRole) ($($roles[[int]$cs.DomainRole]))"
    Out-Line "Manufacturer      : $($cs.Manufacturer)"
    Out-Line "Model             : $($cs.Model)"
    Out-Line "HypervisorPresent : $($cs.HypervisorPresent)"
    Out-Line "Logical CPUs      : $($cs.NumberOfLogicalProcessors)  Physical sockets: $($cs.NumberOfProcessors)"
    Out-Line ("RAM GB           : {0:N1}" -f ($cs.TotalPhysicalMemory / 1GB))
    $os = Get-CimInstance Win32_OperatingSystem
    Out-Line "OS                : $($os.Caption) build $($os.BuildNumber) ($($os.Version))"
    Out-Line "Last boot         : $($os.LastBootUpTime)"
    $cpu = Get-CimInstance Win32_Processor
    foreach ($c in $cpu) { Out-Line "CPU               : $($c.Name.Trim()); cores $($c.NumberOfCores); logical $($c.NumberOfLogicalProcessors)" }
    $bios = Get-CimInstance Win32_BIOS
    Out-Line "BIOS             : $($bios.Manufacturer) $($bios.SMBIOSBIOSVersion)"
}

# ---- 2 ----
Section '2. TIME (read-only queries)' {
    Run-Cmd 'w32tm.exe' '/query /status /verbose'
    Run-Cmd 'w32tm.exe' '/query /source'
    Run-Cmd 'w32tm.exe' '/query /configuration'
    Run-Cmd 'w32tm.exe' '/query /peers'

    Sub 'Local time and UTC'
    Out-Line ("Local : " + (Get-Date).ToString('yyyy-MM-dd HH:mm:ss.fff zzz'))
    Out-Line ("UTC   : " + (Get-Date).ToUniversalTime().ToString('yyyy-MM-dd HH:mm:ss.fff'))
    Out-Line ("TimeZone: " + (Get-TimeZone).Id)

    Sub 'HTTP Date header from https://www.google.com (coarse, 1 s resolution)'
    try {
        [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
        $req = [Net.HttpWebRequest]::Create('https://www.google.com')
        $req.Method = 'HEAD'; $req.Timeout = 15000; $req.AllowAutoRedirect = $false
        $t0 = [DateTime]::UtcNow
        $resp = $req.GetResponse()
        $t1 = [DateTime]::UtcNow
        $dh = $resp.Headers['Date']; $resp.Close()
        $srv = [DateTime]::Parse($dh, [Globalization.CultureInfo]::InvariantCulture, [Globalization.DateTimeStyles]::AdjustToUniversal -bor [Globalization.DateTimeStyles]::AssumeUniversal)
        $rtt = ($t1 - $t0).TotalMilliseconds
        $mid = $t0.AddMilliseconds($rtt / 2)
        $off = ($mid - $srv).TotalSeconds
        Out-Line "Request sent (UTC)     : $($t0.ToString('HH:mm:ss.fff'))"
        Out-Line "Response received (UTC): $($t1.ToString('HH:mm:ss.fff'))"
        Out-Line "Round trip ms         : $([math]::Round($rtt))"
        Out-Line "Server Date header    : $dh"
        Out-Line ("Local clock minus server: {0:N1} s (uncertainty about +/- {1:N1} s: 1 s header resolution plus half round trip)" -f $off, (1 + $rtt/2000))
    } catch { Out-Line ("HTTP Date check failed: " + $_.Exception.Message) }

    Sub 'Registry (read only)'
    $w = 'HKLM:\SYSTEM\CurrentControlSet\Services\W32Time\Config'
    Out-Line "MaxPosPhaseCorrection: $(RegVal $w 'MaxPosPhaseCorrection')"
    Out-Line "MaxNegPhaseCorrection: $(RegVal $w 'MaxNegPhaseCorrection')"
    Out-Line "AnnounceFlags         : $(RegVal $w 'AnnounceFlags')"
    $p = 'HKLM:\SYSTEM\CurrentControlSet\Services\W32Time\Parameters'
    Out-Line "Type                  : $(RegVal $p 'Type')"
    Out-Line "NtpServer             : $(RegVal $p 'NtpServer')"

    Sub 'Time-Service events, last 7 days (IDs 12,29,35,36,37,47,50,129,134,142,144)'
    $ids = 12,29,35,36,37,47,50,129,134,142,144
    $ev = @(Get-WinEvent -FilterHashtable @{LogName='System'; ProviderName='Microsoft-Windows-Time-Service'; Id=$ids; StartTime=(Get-Date).AddDays(-7)} -ErrorAction SilentlyContinue)
    Out-Line "Total events: $($ev.Count)"
    foreach ($i in $ids) {
        $n = @($ev | Where-Object { $_.Id -eq $i }).Count
        Out-Line ("  ID {0,-4}: {1}" -f $i, $n)
    }
    Out-Line 'Newest 5:'
    foreach ($e in ($ev | Sort-Object TimeCreated -Descending | Select-Object -First 5)) {
        $m = ($e.Message -replace '\s+', ' ')
        if ($m.Length -gt 300) { $m = $m.Substring(0, 300) }
        Out-Line ("  {0}  ID {1}  {2}" -f $e.TimeCreated.ToString('yyyy-MM-dd HH:mm:ss'), $e.Id, $m)
    }
}

# ---- 3 ----
Section '3. AD ROLES' {
    $dom = $script:DomainName
    if (Has-Cmd 'netdom.exe') { Run-Cmd 'netdom.exe' 'query fsmo' } else { Out-Line 'netdom not present (N/A)' }
    if ($dom -and $dom -ne 'WORKGROUP' -and (Has-Cmd 'nltest.exe')) {
        Run-Cmd 'nltest.exe' "/dsgetdc:$dom /pdc"
        Run-Cmd 'nltest.exe' "/dclist:$dom"
    } else { Out-Line 'Not domain joined or nltest missing (N/A)' }
}

# ---- 4 ----
Section '4. AD FILE LOCATIONS' {
    $n = 'HKLM:\SYSTEM\CurrentControlSet\Services\NTDS\Parameters'
    Out-Line "DSA Database file    : $(RegVal $n 'DSA Database file')"
    Out-Line "Database log files   : $(RegVal $n 'Database log files path')"
    Out-Line "DSA Working Directory: $(RegVal $n 'DSA Working Directory')"
    $l = 'HKLM:\SYSTEM\CurrentControlSet\Services\Netlogon\Parameters'
    Out-Line "SysVol path          : $(RegVal $l 'SysVol')"
}

# ---- 5 ----
Section '5. DISKS' {
    Sub 'Volumes'
    Get-CimInstance Win32_Volume | Where-Object { $_.DriveType -eq 3 } | ForEach-Object {
        Out-Line ("{0,-30} letter={1,-3} fs={2,-5} label={3,-15} size={4:N1} GB free={5:N1} GB" -f $_.Name, $_.DriveLetter, $_.FileSystem, $_.Label, ($_.Capacity/1GB), ($_.FreeSpace/1GB))
    }
    Sub 'Physical disks'
    try { Get-CimInstance Win32_DiskDrive | ForEach-Object { Out-Line ("{0}  {1:N0} GB  {2}" -f $_.Model, ($_.Size/1GB), $_.InterfaceType) } } catch { Out-Line $_.Exception.Message }

    $budgetEnd = (Get-Date).AddMinutes(8)   # cap for the whole folder walk
    foreach ($dl in 'D:', 'E:') {
        Sub "Top-level folders of $dl (files / bytes per folder, whole tree counted via robocopy /L)"
        if (-not (Test-Path -LiteralPath "$dl\")) { Out-Line "$dl not present"; continue }
        $rootFiles = @(Get-ChildItem -LiteralPath "$dl\" -File -Force -ErrorAction SilentlyContinue)
        Out-Line ("(files directly in {0}\ : {1}, {2:N0} bytes)" -f $dl, $rootFiles.Count, ($rootFiles | Measure-Object Length -Sum).Sum)
        $dirs = @(Get-ChildItem -LiteralPath "$dl\" -Directory -Force -ErrorAction SilentlyContinue)
        foreach ($d in $dirs) {
            if ((Get-Date) -gt $budgetEnd) { Out-Line ("{0,-40} skipped (time cap reached)" -f $d.Name); continue }
            try {
                $psi = New-Object System.Diagnostics.ProcessStartInfo
                $psi.FileName = 'robocopy.exe'
                $psi.Arguments = '"' + $d.FullName + '" "' + $env:TEMP + '\aam_nonexistent_dst" /L /E /XJ /NJH /NFL /NDL /NP /BYTES /R:0 /W:0'
                $psi.UseShellExecute = $false; $psi.CreateNoWindow = $true
                $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true
                $p = [System.Diagnostics.Process]::Start($psi)
                $so = $p.StandardOutput.ReadToEndAsync(); $null = $p.StandardError.ReadToEndAsync()
                if (-not $p.WaitForExit(90000)) { try { $p.Kill() } catch {}; Out-Line ("{0,-40} timed out after 90 s" -f $d.Name); continue }
                $txt = $so.Result
                $f = [regex]::Match($txt, 'Files\s*:\s+(\d+)')
                $b = [regex]::Match($txt, 'Bytes\s*:\s+(\d+)')
                if ($f.Success -and $b.Success) {
                    Out-Line ("{0,-40} files={1,10}  bytes={2,16:N0}  ({3:N2} GB)" -f $d.Name, [int64]$f.Groups[1].Value, [int64]$b.Groups[1].Value, ([int64]$b.Groups[1].Value/1GB))
                } else { Out-Line ("{0,-40} could not parse robocopy summary" -f $d.Name) }
            } catch { Out-Line ("{0,-40} error: {1}" -f $d.Name, $_.Exception.Message) }
        }
    }
}

# ---- 6 ----
Section '6. VSS (list only)' {
    Run-Cmd 'vssadmin.exe' 'list shadows'
    Run-Cmd 'vssadmin.exe' 'list shadowstorage'
    Run-Cmd 'vssadmin.exe' 'list writers'
    Sub 'Scheduled tasks mentioning vssadmin / ShadowCopy / shadow'
    $found = 0
    foreach ($t in @(Get-ScheduledTask -ErrorAction SilentlyContinue)) {
        $hit = $false
        foreach ($a in @($t.Actions)) {
            $s = "$($a.Execute) $($a.Arguments)"
            if ($s -match 'vssadmin|ShadowCopy|shadowcopy|diskshadow') { $hit = $true; $line = $s }
        }
        if ($hit) {
            $found++
            $trg = (@($t.Triggers) | ForEach-Object { $_.CimClass.CimClassName + ' ' + $_.StartBoundary } ) -join '; '
            Out-Line ("{0}{1}  state={2}  action: {3}  triggers: {4}" -f $t.TaskPath, $t.TaskName, $t.State, $line, $trg)
        }
    }
    if (-not $found) { Out-Line '(none found)' }
    Sub 'Windows Server Backup'
    $wsb = if (Has-Cmd "Get-WindowsFeature") { Get-WindowsFeature -Name Windows-Server-Backup -ErrorAction SilentlyContinue } else { $null }
    if ($wsb) { Out-Line "Windows-Server-Backup feature installed: $($wsb.Installed)" } else { Out-Line 'Get-WindowsFeature not available' }
    if (Has-Cmd 'wbadmin.exe') { Run-Cmd 'wbadmin.exe' 'get versions' 90 } else { Out-Line 'wbadmin not present' }
}

# ---- 7 ----
Section '7. NETWORK (no speed test)' {
    $cfg = @(Get-CimInstance Win32_NetworkAdapterConfiguration | Where-Object { $_.IPEnabled })
    foreach ($c in $cfg) {
        Out-Line "Adapter : $($c.Description)"
        Out-Line "  Default gateway: $(@($c.DefaultIPGateway) -join ', ')"
        Out-Line "  DNS servers    : $(@($c.DNSServerSearchOrder) -join ', ')"
    }
}

# ---- 8 ----
Section '8. SHARES (names and paths only)' {
    Get-SmbShare | ForEach-Object { Out-Line ("{0,-25} {1}" -f $_.Name, $_.Path) }
}

# ---- 9 ----
# Look-alike names (issue #63, U1). rclone treats two names in the SAME folder that differ only in
# Unicode form (NFC vs NFD) or case as one file: only one is backed up, exit code 0. READ-ONLY walk:
# reparse points (junctions/symlinks) are not entered, unreadable folders are skipped, \\?\ prefix for long paths.
Section '9. LOOK-ALIKE NAMES (Unicode NFC/NFD twins, issue #63)' {
    $roots = @()
    if ($SourcePath) { $roots = @($SourcePath) } else { foreach ($dl in 'D:', 'E:') { if (Test-Path -LiteralPath "$dl\") { $roots += "$dl\" } } }
    if (-not $roots.Count) { Out-Line 'No folders to scan (D: and E: not present, no -SourcePath given)'; return }
    $nonAscii = New-Object System.Text.RegularExpressions.Regex('[^\x00-\x7F]')
    $foldersScanned = 0; $namesSeen = [int64]0; $notNfc = 0; $denied = 0; $skippedLinks = 0
    $groups = New-Object System.Collections.ArrayList
    $nfcList = New-Object System.Collections.ArrayList
    $started9 = Get-Date
    foreach ($root in $roots) {
        $full = try { [System.IO.Path]::GetFullPath($root) } catch { $root }
        $long = if ($full.StartsWith('\\?\')) { $full } elseif ($full.StartsWith('\\')) { '\\?\UNC\' + $full.Substring(2) } else { '\\?\' + $full }
        $long = $long.TrimEnd('\')
        if ($long.Length -eq 6) { $long += '\' }   # \\?\D: -> \\?\D:\
        Out-Line "Scanning: $full"
        $stack = New-Object System.Collections.Generic.Stack[string]
        $stack.Push($long)
        while ($stack.Count -gt 0) {
            $dir = $stack.Pop()
            $foldersScanned++
            if (($foldersScanned % 20000) -eq 0) { Write-Host "  ...$foldersScanned folders scanned" }
            $map = $null
            try {
                $di = New-Object System.IO.DirectoryInfo($dir)
                foreach ($e in $di.EnumerateFileSystemInfos()) {
                    $namesSeen++
                    $isDir = ($e.Attributes -band [System.IO.FileAttributes]::Directory) -ne 0
                    $isLink = ($e.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0
                    if ($isLink) { $skippedLinks++ }   # the link's own name is still checked; its target is never entered
                    elseif ($isDir) { $stack.Push($e.FullName) }
                    $n = $e.Name
                    if (-not $nonAscii.IsMatch($n)) { continue }   # plain ASCII names are unique on NTFS
                    if (-not $n.IsNormalized([Text.NormalizationForm]::FormC)) { $notNfc++; [void]$nfcList.Add(($dir.TrimEnd([char]92) + [char]92 + $n)) }
                    $key = $n.Normalize([Text.NormalizationForm]::FormC).ToLowerInvariant()
                    if ($null -eq $map) { $map = New-Object "System.Collections.Generic.Dictionary[string,System.Collections.ArrayList]" ([StringComparer]::Ordinal) }
                    if (-not $map.ContainsKey($key)) { $map[$key] = New-Object System.Collections.ArrayList }
                    [void]$map[$key].Add($n)
                }
            } catch { $denied++; continue }
            if ($map) {
                foreach ($k in $map.Keys) {
                    $names = @($map[$k])
                    if ($names.Count -ge 2) {
                        $shown = $dir -replace '^\\\\\?\\UNC\\', '\\' -replace '^\\\\\?\\', ''
                        [void]$groups.Add(@{ Dir = $shown; Names = $names })
                    }
                }
            }
        }
    }
    Sub 'Summary'
    Out-Line "Folders scanned        : $foldersScanned"
    Out-Line "Names seen             : $namesSeen"
    Out-Line "Links not followed     : $skippedLinks"
    Out-Line "Folders unreadable     : $denied (access denied or error, skipped)"
    Out-Line "Names not in NFC form  : $notNfc (informational; harmless unless a twin exists)"
    Out-Line "TWIN GROUPS FOUND      : $($groups.Count)"
    Out-Line ("Scan time             : {0:N0} s" -f ((Get-Date) - $started9).TotalSeconds)
    if ($groups.Count -gt 0) {
        Sub "Twin groups (all $($groups.Count); each group = names in one folder that rclone treats as one file)"
        $i = 0
        foreach ($g in $groups) {
            $i++
            Out-Line ("[{0}] {1}" -f $i, $g.Dir)
            foreach ($n in $g.Names) {
                $cp = (($n.ToCharArray() | Where-Object { [int]$_ -gt 127 } | ForEach-Object { 'U+{0:X4}' -f [int]$_ }) -join ' ')
                Out-Line ("      {0}   (non-ASCII: {1})" -f ($g.Dir.TrimEnd([char]92) + [char]92 + $n), $cp)
            }
        }
        Write-Host ''
        Write-Host "Twin groups found: $($groups.Count). First $([math]::Min(50, $groups.Count)):" -ForegroundColor Yellow
        $i = 0
        foreach ($g in ($groups | Select-Object -First 50)) {
            $i++; Write-Host ("[{0}] {1}" -f $i, $g.Dir)
            foreach ($n in $g.Names) { Write-Host ("      " + ($g.Dir.TrimEnd([char]92) + [char]92 + $n)) }
        }
        $msg = 'these files would not all be backed up; rename one of each pair before install, see issue #63'
        Out-Line ''; Out-Line $msg
        Write-Host $msg -ForegroundColor Red
    } else {
        Out-Line 'No look-alike name pairs found.'
        Write-Host 'Look-alike names: none found.'
    }
    if ($nfcList.Count -gt 0) {
        Sub "Names not in NFC form (informational, first 200 of $($nfcList.Count))"
        foreach ($x in ($nfcList | Select-Object -First 200)) { Out-Line ($x -replace '^\\\\\?\\UNC\\', '\\' -replace '^\\\\\?\\', '') }
    }
}

Out-Line ''
Out-Line "Finished: $((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) (took $([int]((Get-Date) - $Started).TotalMinutes) min)"
Flush-Out
Write-Host "Done. Send back: $OutFile"
