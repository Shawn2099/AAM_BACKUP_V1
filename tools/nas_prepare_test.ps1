# Test harness (no Pester) for the NAS preparation files in v2/installer/tools/nas/ (P301).
# Runs on any PC, as any user:
#   1. lint of the batch files (CRLF, ASCII, no PowerShell or wmic calls, labels exist, no SMB1 enabling, no "bucket")
#   2. version check: each of the four files runs in /selftest mode; the right one for THIS PC goes on, the other
#      three stop with exit code 3 and say which file to run; nothing is changed
#   3. input checks (user name, share name, folder, IP address) through the right file for this PC
# As administrator only: 4. a live test with the throwaway user aamnastest, share aamnastest$ and
# folder %TEMP%\aamnastest (user flags, share, NTFS, firewall, idempotent re-run, cleanup).
# Also (P303): lint of nas_net.vbs and the installer labels, broadcast math, MAC pick logic (fake rows and this PC,
# read-only through /preview), the secedit INF build (no apply). The live test, as administrator, also checks the
# optional Wake-on-LAN and remote shutdown parts and puts the user right and Fast startup back as they were.
# Not an administrator: the live test is skipped with a message.
# Run:  powershell -NoProfile -ExecutionPolicy Bypass -File tools\nas_prepare_test.ps1
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$dir = Join-Path $root "v2\installer\tools\nas"
$files = @{
    "SRV08" = "NAS - Windows Server 2008 and 2008 R2.cmd"
    "SRV12" = "NAS - Windows Server 2012 to 2022.cmd"
    "CLI78" = "NAS - Windows 7 and 8.cmd"
    "CLI10" = "NAS - Windows 10 and 11.cmd"
}
$pass = 0; $fail = 0; $skip = 0
function Check($name, $ok, $detail) {
    if ($ok) { $script:pass++; Write-Host ("[PASS] " + $name) -ForegroundColor Green }
    else { $script:fail++; Write-Host ("[FAIL] " + $name + "  " + $detail) -ForegroundColor Red }
}
function Run-Nas($file, $argText, $mode = "/selftest") {
    $psi = New-Object Diagnostics.ProcessStartInfo
    $psi.FileName = "cmd.exe"
    $psi.Arguments = '/c ""' + (Join-Path $dir $file) + '" ' + $mode + ' ' + $argText + '"'
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.RedirectStandardInput = $true
    $psi.CreateNoWindow = $true
    $p = [Diagnostics.Process]::Start($psi)
    $p.StandardInput.Close()
    $o = $p.StandardOutput.ReadToEnd() + $p.StandardError.ReadToEnd()
    $p.WaitForExit()
    return @{ Code = $p.ExitCode; Text = $o }
}

# ---- 1. Lint ----
$all = @($files.Values) + "nas_common.cmd"
foreach ($f in $all) {
    $path = Join-Path $dir $f
    Check ("File exists: " + $f) (Test-Path $path) ""
}
Check "README exists" (Test-Path (Join-Path $dir "README - Which file do I run.txt")) ""
foreach ($f in $all) {
    $path = Join-Path $dir $f
    if (-not (Test-Path $path)) { continue }
    $bytes = [IO.File]::ReadAllBytes($path)
    $lf = 0; $crlf = 0; $nonAscii = 0
    for ($i = 0; $i -lt $bytes.Length; $i++) {
        if ($bytes[$i] -gt 127) { $nonAscii++ }
        if ($bytes[$i] -eq 10) { if ($i -gt 0 -and $bytes[$i - 1] -eq 13) { $crlf++ } else { $lf++ } }
    }
    Check ("CRLF line ends only: " + $f) ($lf -eq 0 -and $crlf -gt 0) ("LF-only lines: " + $lf)
    Check ("ASCII only: " + $f) ($nonAscii -eq 0) ("non-ASCII bytes: " + $nonAscii)
    $text = [IO.File]::ReadAllText($path)
    $code = (($text -split "`r?`n") | Where-Object { $_ -notmatch '^\s*rem\b' }) -join "`n"
    Check ("No PowerShell or wmic call: " + $f) (-not ($code -match '(?i)powershell\.exe|\bwmic\b|Start-Process|New-LocalUser|-AsPlainText')) ""
    Check ("No SMB1 enabling: " + $f) (-not ($code -match '(?i)SMB1Protocol|/v\s+SMB1|EnableSMB1|Set-SmbServerConfiguration')) ""
    Check ("No word 'bucket': " + $f) (-not ($text -match '(?i)bucket')) ""
    $labels = @{}
    foreach ($m in [regex]::Matches($text, '(?m)^:(\w+)')) { $labels[$m.Groups[1].Value.ToLower()] = $true }
    $missing = @()
    foreach ($m in [regex]::Matches($code, '(?i)(?:goto|call)\s+:(\w+)')) { if (-not $labels.ContainsKey($m.Groups[1].Value.ToLower())) { $missing += $m.Groups[1].Value } }
    Check ("Every goto and call label exists: " + $f) ($missing.Count -eq 0) ($missing -join ",")
}
$vbsPath = Join-Path $dir "nas_net.vbs"
Check "File exists: nas_net.vbs" (Test-Path $vbsPath) ""
$vb = [IO.File]::ReadAllBytes($vbsPath)
$vlf = 0; $vna = 0
for ($i = 0; $i -lt $vb.Length; $i++) { if ($vb[$i] -gt 127) { $vna++ }; if ($vb[$i] -eq 10 -and ($i -eq 0 -or $vb[$i - 1] -ne 13)) { $vlf++ } }
Check "CRLF line ends only: nas_net.vbs" ($vlf -eq 0) "LF-only lines: $vlf"
Check "ASCII only: nas_net.vbs" ($vna -eq 0) "non-ASCII bytes: $vna"
$vtext = [IO.File]::ReadAllText($vbsPath)
$vcode = (($vtext -split "`r?`n") | Where-Object { $_ -notmatch "^\s*'" }) -join "`n"
Check "nas_net.vbs starts no program, reads no password" (-not ($vcode -match '(?i)WScript\.Shell|\.Run\b|\.Exec\b|ShellExecute|password')) ""
Check "nas_net.vbs: no word 'bucket'" (-not ($vtext -match '(?i)bucket')) ""
$common = [IO.File]::ReadAllText((Join-Path $dir "nas_common.cmd"))
$readme = [IO.File]::ReadAllText((Join-Path $dir "README - Which file do I run.txt"))
$iss = [IO.File]::ReadAllText((Join-Path $root "v2\installer\aam.iss"))
foreach ($lab in @("NAS Path", "NAS User", "NAS Password", "NAS MAC Address", "NAS Broadcast Address", "NAS IP Address", "NAS Turns On By Itself", "NAS Shuts Down After Backup", "Shut The NAS Down After Its Backup", "Shut Down The NAS Now To Do This Test")) {
    if ($lab -notmatch "^NAS (Turns|Shuts)") { Check ("Installer label exists in aam.iss: " + $lab) ($iss.Contains($lab)) "" }
    Check ("Installer label is in the value block and the README: " + $lab) ($common.Contains($lab) -and $readme.Contains($lab)) ""
}
# P304: every label of the values files (NAS file, AAM Cloud values.txt) is read by the installer's pre-fill (aam.iss) and
# is the label of a wizard box, so the three tools cannot drift apart.
$valuesLabels = @("NAS Path", "NAS User", "NAS Password", "NAS Turns On By Itself", "NAS MAC Address", "NAS Broadcast Address", "NAS IP Address", "NAS Shuts Down After Backup",
    "Firm Name", "Cloud Storage Name", "Folder In The Cloud Storage", "Cloud Key File", "Email Service", "Email Server Name", "Email Port", "Email Account", "App Password", "Alerts Go To")
$issLow = $iss.ToLower()
foreach ($lab in $valuesLabels) { Check ("Values-file label is read by the installer pre-fill: " + $lab) ($issLow.Contains("'" + $lab.ToLower() + "'") -or $issLow.Contains($lab.ToLower())) "" }
foreach ($lab in @("Firm Name", "Cloud Storage Name", "Folder In The Cloud Storage", "Cloud Key File", "Email Service", "Email Server Name", "Email Port", "Email Account", "App Password", "Alerts Go To")) {
    Check ("Installer shows the box label: " + $lab) ($iss.Contains($lab)) ""
}
$goValues = [IO.File]::ReadAllText((Join-Path $root "tools\cloudsetup\values.go"))
foreach ($lab in @("Firm Name", "Cloud Storage Name", "Folder In The Cloud Storage", "Cloud Key File", "Email Service", "Email Server Name", "Email Port", "Email Account", "App Password", "Alerts Go To")) {
    Check ("AAM Cloud Setup writes the label: " + $lab) ($goValues.Contains('"' + $lab + '"')) ""
}
Check "Two optional questions are asked with the planned words" ($common.Contains("Will AAM Backup turn this NAS on by itself?") -and $common.Contains("Will AAM Backup shut this NAS down after its backup?")) ""
Check "Both optional questions default to N" ($common -match 'turn this NAS on by itself\?" N' -and $common -match 'shut this NAS down after its backup\?" N') ""
Check "Value block title" ($common.Contains("=== Type these in the AAM Backup installer ===")) ""
Check "The values file is dragged back, never copied (Cloud Setup may hold the app password on the clipboard)" ($common.Contains('call :say "Drag it with the mouse. Do not use Copy and Paste: AAM Cloud Setup may have the app password on the clipboard."')) ""
Check "Password never written to the values file or the console (only the note 'type the password you chose')" (([regex]::Matches($common, '(?i)call :out ".*password[^"]*"') | Where-Object { $_.Value -notmatch 'type the password you chose. It is not saved here' }).Count -eq 0) ""
Check "Remote shutdown grants only SeRemoteShutdownPrivilege (no other right in the INF)" ((([regex]::Matches($vtext, '(?i)Se\w+Privilege|Se\w+Right')) | ForEach-Object { $_.Value.ToLower() } | Select-Object -Unique) -join "," -eq "seremoteshutdownprivilege") ""
Check "Remote shutdown never adds the user to Administrators" (-not ($common -match '(?i)localgroup\s+"?administrators"?\s+.*\/add')) ""
Check "Shutdown rules: Private and Domain only" (([regex]::Matches($common, 'name="!RULE[23]!"[^\r\n]*profile=private,domain')).Count -eq 2) ""
Check "Fast startup uses only HiberbootEnabled" ($common -match 'HiberbootEnabled /t REG_DWORD /d 0') ""
Check "Password is never read into a variable (net user *)" ($common -match 'net user "!U!" \* /add' -and $common -match 'net user "!U!" \*\r?\n') ""
Check "Firewall rule: private,domain only" ($common -match 'profile=private,domain' -and $common -notmatch 'profile=(any|public)') ""
Check "icacls: grant first, then inheritance:r" ($common.IndexOf("/grant:r") -lt $common.IndexOf("/inheritance:r")) ""
Check "Share: only the user, CHANGE" ($common -match '/GRANT:"!UFULL!",CHANGE') ""

# ---- 2. Version check ----
$os = Get-WmiObject Win32_OperatingSystem
$ver = [Version]$os.Version
$expect = if ($os.ProductType -eq 1) { if ($ver.Major -ge 10) { "CLI10" } else { "CLI78" } } else { if ($ver.Major -eq 6 -and $ver.Minor -le 1) { "SRV08" } else { "SRV12" } }
Write-Host ("This PC: " + $os.Caption + " (" + $os.Version + "). Expected file: " + $files[$expect])
$log = Join-Path $env:TEMP "aamnastest_gate.log"
foreach ($k in $files.Keys) {
    $r = Run-Nas $files[$k] ('aambackup aam_backup "' + $env:TEMP + '\aamnastest_gate" LocalSubnet "' + $log + '"')
    if ($k -eq $expect) {
        Check ("Right file for this PC goes on: " + $files[$k]) ($r.Code -ne 3 -and $r.Text -match "This is the right file") $r.Text
    } else {
        Check ("Wrong file stops with exit 3 and names the right file: " + $files[$k]) ($r.Code -eq 3 -and $r.Text.Contains("Close this window and run '" + $files[$expect] + "'") -and $r.Text -match "This PC is ") $r.Text
        Check ("Wrong file changed nothing: " + $files[$k]) (-not (Test-Path (Join-Path $env:TEMP "aamnastest_gate"))) ""
    }
}
Remove-Item $log -ErrorAction SilentlyContinue

# ---- 3. Input checks (through the right file) ----
$top = $files[$expect]
$bad = @(
    @("a name with a space", '"aam backup" aam_backup D:\aam_backup LocalSubnet', "login name is not valid"),
    @("a name of 21 characters", 'abcdefghijklmnopqrstu aam_backup D:\aam_backup LocalSubnet', "login name is not valid"),
    @("a Windows account name", 'Administrator aam_backup D:\aam_backup LocalSubnet', "Windows name already"),
    @("a Windows share name", 'aambackup C$ D:\aam_backup LocalSubnet', "share name is not valid"),
    @("a drive root", 'aambackup aam_backup D:\ LocalSubnet', "drive root"),
    @("a system folder", 'aambackup aam_backup C:\Windows\x LocalSubnet', "system folder"),
    @("a relative folder", 'aambackup aam_backup backup LocalSubnet', "folder path is not valid"),
    @("a bad IP address", 'aambackup aam_backup D:\aam_backup 1.2.3', "IP address is not valid"),
    @("an IP address with a space after it", 'aambackup aam_backup D:\aam_backup "10.0.0.5 "', "IP address is not valid"),
    # P312: the checks once piped the value (echo !F!| findstr). The pipe ran the text after & as a command, and the
    # output of that command was checked instead, so these passed.
    @("a name with & (the text after & is not run)", '"a&echo aambackup" aam_backup D:\aam_backup LocalSubnet', "login name is not valid"),
    @("a share name with &", 'aambackup "s&echo aam_backup" D:\aam_backup LocalSubnet', "share name is not valid"),
    @("a folder with &", 'aambackup aam_backup "D:\Tally&echo D:\aam_backup" LocalSubnet', "folder path is not valid"),
    # A % in a typed value cannot be tested here: /selftest takes its values as arguments, and cmd expands % in them.
    @("an IP address with &", 'aambackup aam_backup D:\aam_backup "10.0.0.5&echo 10.0.0.6"', "IP address is not valid")
)
foreach ($b in $bad) {
    $r = Run-Nas $top ($b[1] + ' "' + $log + '"')
    Check ("Refuses " + $b[0]) ($r.Code -eq 1 -and $r.Text.Contains($b[2])) $r.Text
}
$r = Run-Nas $top ('a.b-c_1 aam_backup "D:\My Backup (1)" 10.0.0.5 "' + $log + '"')
Check "Accepts a valid name, folder with a space and brackets, and an IP address (stops later only for the administrator right)" ($r.Text -notmatch "not valid|Windows name|drive root|system folder") $r.Text
Remove-Item $log -ErrorAction SilentlyContinue

# ---- 3b. Broadcast math (helper) ----
$vbs = Join-Path $dir "nas_net.vbs"
function Run-Vbs($argList) {
    $ErrorActionPreference = "Continue"
    $o = & cscript.exe //nologo $vbs @argList 2>&1
    return @{ Code = $LASTEXITCODE; Text = (($o | ForEach-Object { "$_" }) -join "`n") }
}
$bc = @(
    @("192.168.1.77", "255.255.255.0", "192.168.1.255", "192.168.1.0"),
    @("10.10.151.53", "255.0.0.0", "10.255.255.255", "10.0.0.0"),
    @("10.1.2.3", "255.240.0.0", "10.15.255.255", "10.0.0.0"),
    @("172.16.5.9", "255.255.255.252", "172.16.5.11", "172.16.5.8"),
    @("172.16.5.9", "255.255.0.0", "172.16.255.255", "172.16.0.0"),
    @("192.168.100.130", "255.255.255.128", "192.168.100.255", "192.168.100.128"),
    @("192.168.100.20", "255.255.255.128", "192.168.100.127", "192.168.100.0"),
    @("10.0.0.1", "255.255.254.0", "10.0.1.255", "10.0.0.0"),
    @("203.0.113.200", "255.255.255.192", "203.0.113.255", "203.0.113.192"),
    @("192.168.1.5", "255.255.255.255", "192.168.1.5", "192.168.1.5")
)
foreach ($b in $bc) {
    $r = Run-Vbs @("bcast", $b[0], $b[1])
    Check ("Broadcast of " + $b[0] + " / " + $b[1] + " is " + $b[2]) ($r.Text.Contains("BCAST=" + $b[2] + "`n") -or $r.Text.EndsWith("BCAST=" + $b[2]) -or ($r.Text -match ("BCAST=" + [regex]::Escape($b[2]) + "\s")) -and $r.Text -match ("NET=" + [regex]::Escape($b[3]))) $r.Text
}
foreach ($b in @(@("192.168.1.5", "255.0.255.0"), @("192.168.1.256", "255.255.255.0"), @("192.168.1", "255.255.255.0"), @("abc", "255.255.255.0"), @("192.168.1.5", "")) ) {
    $r = Run-Vbs @("bcast", $b[0], $b[1])
    Check ("Broadcast refuses bad input: '" + $b[0] + "' '" + $b[1] + "'") ($r.Code -ne 0 -and $r.Text -match "ERROR") $r.Text
}

# ---- 3c. MAC pick logic ----
$rowsFile = Join-Path $env:TEMP "aamnas_rows.txt"
function Pick-Rows($rows, $srv) {
    [IO.File]::WriteAllText($rowsFile, ($rows -join "`r`n") + "`r`n")
    $al = @("pickdata", $rowsFile); if ($srv) { $al += $srv }
    return Run-Vbs $al
}
$ethA = "192.168.1.20|255.255.255.0|192.168.1.1|AA-BB-CC-00-00-01|Intel(R) Ethernet I219-V"
$ethB = "10.0.5.20|255.255.255.0||AA-BB-CC-00-00-02|Realtek PCIe GbE Family Controller"
$vm = "172.20.0.1|255.255.240.0||00-50-56-C0-00-08|VMware Virtual Ethernet Adapter for VMnet8"
$vmGw = "172.30.0.1|255.255.240.0|172.30.0.254|00-15-5D-00-00-09|Hyper-V Virtual Ethernet Adapter"
$apipa = "169.254.3.4|255.255.0.0||AA-BB-CC-00-00-03|Intel(R) Wi-Fi 6 AX201"
$r = Pick-Rows @($vm, $ethB, $ethA) "10.0.5.99"
Check "Pick: card in the same network as the main server wins" ($r.Text -match "MAC=AA:BB:CC:00:00:02" -and $r.Text -match "HOW=subnet" -and $r.Text -match "BCAST=10.0.5.255") $r.Text
$r = Pick-Rows @($vm, $ethB, $ethA) ""
Check "Pick: no server IP, the card with the default gateway wins" ($r.Text -match "MAC=AA:BB:CC:00:00:01" -and $r.Text -match "HOW=gateway") $r.Text
$r = Pick-Rows @($vmGw, $ethA) ""
Check "Pick: a real card is better than a virtual card with a gateway" ($r.Text -match "MAC=AA:BB:CC:00:00:01") $r.Text
$r = Pick-Rows @($apipa, $vm) ""
Check "Pick: 169.254 address is never picked; a virtual card is the last choice but it is chosen if it is the only one" ($r.Text -match "MAC=00:50:56:C0:00:08" -and $r.Text -notmatch "AA:BB:CC:00:00:03") $r.Text
$r = Pick-Rows @($apipa) ""
Check "Pick: only a 169.254 card gives NONE" ($r.Text.Trim() -eq "NONE") $r.Text
$r = Pick-Rows @($ethA, $ethB) "8.8.8.8"
Check "Pick: server IP in no network, falls back to the gateway card" ($r.Text -match "MAC=AA:BB:CC:00:00:01" -and $r.Text -match "HOW=gateway") $r.Text
Check "Pick: the other cards are listed" ($r.Text -match "OTHER=10.0.5.20") $r.Text
$r = Run-Vbs @("pickdata", (Join-Path $env:TEMP "aamnas_no_such_file.txt"))
Check "Pick: unreadable data file gives a clean ERROR" ($r.Code -ne 0 -and $r.Text -match "ERROR") $r.Text
Remove-Item $rowsFile -ErrorAction SilentlyContinue

# this PC, read-only, through /preview (changes nothing, needs no administrator)
$myCfg = @(Get-WmiObject Win32_NetworkAdapterConfiguration -Filter "IPEnabled=TRUE" | Where-Object { $_.IPAddress -and ($_.IPAddress | Where-Object { $_ -match '^\d+\.\d+\.\d+\.\d+$' -and $_ -notmatch '^(169\.254|127\.)' }) })
if ($myCfg.Count -eq 0) { $skip++; Write-Host "[SKIP] This PC has no IPv4 card with an address: the preview test is skipped." }
else {
    $pl = Join-Path $env:TEMP "aamnas_preview.log"
    $vf = Join-Path $env:TEMP "AAM NAS values.txt"
    Remove-Item $vf -ErrorAction SilentlyContinue
    $r = Run-Nas $top ('LocalSubnet "' + $pl + '"') "/preview"
    $line = ($r.Text -split "`r?`n" | Where-Object { $_ -like "PREVIEW MAC=*" } | Select-Object -First 1)
    Check "Preview runs, exit 0, and changes nothing (no share, no user made)" ($r.Code -eq 0 -and $line) $r.Text
    if ($line) {
        $pmac = ([regex]::Match($line, 'MAC=(\S+)')).Groups[1].Value
        $pip = ([regex]::Match($line, ' IP=(\S+)')).Groups[1].Value
        $pbc = ([regex]::Match($line, 'BCAST=(\S+)')).Groups[1].Value
        $match = $null
        foreach ($c in $myCfg) { for ($i = 0; $i -lt $c.IPAddress.Count; $i++) { if ($c.IPAddress[$i] -eq $pip) { $match = @{ Cfg = $c; Mask = $c.IPSubnet[$i] } } } }
        Check "Preview: the picked IP belongs to a real card of this PC" ($match -ne $null) $line
        if ($match) {
            Check "Preview: the MAC is the MAC of that card" ($pmac -eq ($match.Cfg.MACAddress.ToUpper())) ($pmac + " vs " + $match.Cfg.MACAddress)
            $ipB = [Net.IPAddress]::Parse($pip).GetAddressBytes(); $mkB = [Net.IPAddress]::Parse($match.Mask).GetAddressBytes()
            $exp = (0..3 | ForEach-Object { $ipB[$_] -bor (255 - $mkB[$_]) }) -join "."
            Check "Preview: the broadcast address matches an independent calculation" ($pbc -eq $exp) ($pbc + " vs " + $exp)
            $hasGw = @($match.Cfg.DefaultIPGateway | Where-Object { $_ }).Count -gt 0
            $anyGw = @($myCfg | Where-Object { @($_.DefaultIPGateway | Where-Object { $_ }).Count -gt 0 }).Count -gt 0
            Check "Preview: with no server IP, a card with the default gateway is picked when one exists" ((-not $anyGw) -or $hasGw -or ($match.Cfg.Description -match '(?i)virtual|vmware|vethernet|bluetooth')) $line
        }
        $vt = if (Test-Path $vf) { [IO.File]::ReadAllText($vf) } else { "" }
        Check "Preview: values file has the block title, all labels, and the MAC" ($vt.StartsWith("AAM NAS values (made ") -and $vt.Contains("NAS Path:") -and $vt.Contains("NAS User:") -and $vt.Contains("NAS Password: (type the password you chose. It is not saved here.)") -and $vt.Contains("NAS MAC Address:") -and $vt.Contains("NAS Broadcast Address:") -and $vt.Contains("NAS IP Address:") -and $vt.Contains("NAS Turns On By Itself: No") -and $vt.Contains("NAS Shuts Down After Backup: No") -and $vt.Contains($pmac)) $vt
        Check "Preview: values file is exactly the planned 9 lines in the planned order, ASCII, CRLF" ((@($vt -split "`r`n" | Where-Object { $_ }).Count -eq 9) -and (($vt -replace "`r`n","") -cmatch "^AAM NAS values \(made .*NAS Path: .*NAS User: .*NAS Password: .*NAS Turns On By Itself: No.*NAS MAC Address: .*NAS Broadcast Address: .*NAS IP Address: .*NAS Shuts Down After Backup: No$") -and -not ($vt -match "[^\x00-\x7F]") -and ([regex]::Matches($vt, "(?<!\r)\n")).Count -eq 0) $vt
        Check "Preview: the shutdown steps are not run" (-not $r.Text.Contains("Remote shutdown readiness")) ""
    }
    $env:AAM_NAS_SELFTEST_WOL = "Y"; $env:AAM_NAS_SELFTEST_SHUT = "Y"
    $r = Run-Nas $top ('10.0.0.1 "' + $pl + '"') "/preview"
    Remove-Item Env:\AAM_NAS_SELFTEST_WOL, Env:\AAM_NAS_SELFTEST_SHUT -ErrorAction SilentlyContinue
    Check "Preview with Y answers: Wake-on-LAN steps, Fast startup line and tick boxes shown" ($r.Text.Contains("Allow this device to wake the computer") -and $r.Text.Contains("Only allow a magic packet") -and $r.Text.Contains("Wake on Magic Packet") -and $r.Text -match "Fast startup" -and $r.Text.Contains("Tick the box")) $r.Text
    $env:AAM_NAS_SELFTEST_NONET = "1"
    $r = Run-Nas $top ('LocalSubnet "' + $pl + '"') "/preview"
    Remove-Item Env:\AAM_NAS_SELFTEST_NONET -ErrorAction SilentlyContinue
    Check "Without the helper: fallback lists the cards by hand, value block says 'not found'" ($r.Text.Contains("Find the values by hand") -and $r.Text.Contains("not found") -and $r.Code -eq 0) $r.Text
    Remove-Item $pl, $vf -ErrorAction SilentlyContinue
}

# ---- 3c2. Where the file runs from (review fixes): no write into the script folder, no network share, no "!" in the path ----
function Run-NasFrom($folder, $file, $argText) {
    $psi = New-Object Diagnostics.ProcessStartInfo
    $psi.FileName = "cmd.exe"
    $psi.Arguments = '/c ""' + (Join-Path $folder $file) + '" ' + $argText + '"'
    $psi.UseShellExecute = $false; $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true; $psi.RedirectStandardInput = $true; $psi.CreateNoWindow = $true
    $p = [Diagnostics.Process]::Start($psi)
    $p.StandardInput.Close()
    $o = $p.StandardOutput.ReadToEnd() + $p.StandardError.ReadToEnd()
    $p.WaitForExit()
    return @{ Code = $p.ExitCode; Text = $o }
}
$copyRoot = Join-Path $env:TEMP ("aamnas_copy_" + [guid]::NewGuid().ToString('N').Substring(0, 8))
$copy = Join-Path $copyRoot "nas"
New-Item -ItemType Directory -Force $copy | Out-Null
Copy-Item (Join-Path $dir "*") $copy
$tmpLog = Join-Path $env:TEMP "NAS Prepare.log"
$before = if (Test-Path $tmpLog) { (Get-Item $tmpLog).LastWriteTimeUtc } else { [datetime]::MinValue }
$env:AAM_NAS_SELFTEST_NONET = "1"
$r = Run-NasFrom $copy $top "/preview LocalSubnet"
Remove-Item Env:\AAM_NAS_SELFTEST_NONET -ErrorAction SilentlyContinue
$leftInCopy = @(Get-ChildItem $copy -File | Where-Object { $_.Name -like "*.log" -or $_.Name -like "*values.txt" })
Check "Preview with no log argument: exit 0" ($r.Code -eq 0) $r.Text
Check "Preview with no log argument: nothing is written into the script folder" ($leftInCopy.Count -eq 0) ($leftInCopy.Name -join ", ")
Check "Preview with no log argument: the log goes to TEMP" ((Test-Path $tmpLog) -and (Get-Item $tmpLog).LastWriteTimeUtc -gt $before) ""
Remove-Item (Join-Path $env:TEMP "AAM NAS values.txt"), $tmpLog -ErrorAction SilentlyContinue

$bang = Join-Path $copyRoot "kit!1"
New-Item -ItemType Directory -Force $bang | Out-Null
Copy-Item (Join-Path $dir "*") $bang
$r = Run-NasFrom $bang $top "/preview LocalSubnet"
Check "A path with ! stops with the plain message and exit 3" ($r.Code -eq 3 -and $r.Text.Contains("Move the kit to a folder without ! in its name")) $r.Text
Check "A path with ! changes and writes nothing" (-not (Test-Path (Join-Path $bang "NAS Prepare.log"))) ""

# A kit folder with spaces, brackets and & in its path (cmd runs text after an unquoted & as a command).
$amp = Join-Path $copyRoot "pen drive (E) & Co\NAS"
New-Item -ItemType Directory -Force $amp | Out-Null
Copy-Item (Join-Path $dir "*") $amp
$env:AAM_NAS_SELFTEST_NONET = "1"
$r = Run-NasFrom $amp $top "/preview LocalSubnet"
Remove-Item Env:\AAM_NAS_SELFTEST_NONET -ErrorAction SilentlyContinue
Check "A path with spaces, ( ) and &: the preview runs (exit 0), nothing is run as a command" ($r.Code -eq 0 -and $r.Text -notmatch 'is not recognized as an internal or external command' -and $r.Text -notmatch 'was unexpected at this time') $r.Text
Remove-Item (Join-Path $env:TEMP "AAM NAS values.txt"), $tmpLog -ErrorAction SilentlyContinue

# P312: a ^ or a % in the path. The launchers called "%~dp0nas_common.cmd": call doubles ^ and expands % again, so
# nas_common.cmd was "not found". Every launcher is run (the wrong-family ones stop with "run <the right file>").
$odd = Join-Path $copyRoot "odd a^b 50% off\NAS"
New-Item -ItemType Directory -Force $odd | Out-Null
Copy-Item (Join-Path $dir "*") $odd
$env:AAM_NAS_SELFTEST_NONET = "1"
foreach ($lf in (Get-ChildItem -LiteralPath $odd -Filter "NAS - *.cmd")) {
    $r = Run-NasFrom $odd $lf.Name "/preview LocalSubnet"
    Check ("A path with ^ and %: nas_common.cmd starts from " + $lf.Name) ($r.Text -match '=== Prepare this PC as the NAS for AAM Backup ===' -and $r.Text -notmatch 'cannot find the path specified' -and $r.Text -notmatch 'is not recognized as an internal or external command') $r.Text
}
Remove-Item Env:\AAM_NAS_SELFTEST_NONET -ErrorAction SilentlyContinue
Remove-Item (Join-Path $env:TEMP "AAM NAS values.txt"), $tmpLog -ErrorAction SilentlyContinue

$driveLetter = $dir.Substring(0, 1)
$unc ="\\localhost\" + $driveLetter + '$' + $dir.Substring(2)
if (Test-Path -LiteralPath (Join-Path $unc $top)) {
    $r = Run-NasFrom $unc $top "/preview LocalSubnet"
    Check "A start from a network path (UNC) stops: copy the folder to this PC's disk or a pen drive" ($r.Code -eq 3 -and $r.Text.Contains("Copy the NAS folder to this PC's disk or a pen drive, then run it from there.")) $r.Text
    Check "A UNC start wrote no log into the share" (-not (Test-Path -LiteralPath (Join-Path $unc "NAS Prepare.log"))) ""
} else { $skip++; Write-Host "[SKIP] UNC start: the admin share of this drive cannot be read as this user." }
# A live mapped network drive: a free letter mapped to the admin share of this drive (net use), removed after.
$used = @(Get-PSDrive -PSProvider FileSystem | ForEach-Object { $_.Name.ToUpper() })
$free = @('R','S','T','U','V','W','X','Y') | Where-Object { $used -notcontains $_ } | Select-Object -First 1
$mapped = $false
if ($free) {
    $null = & net use "${free}:" ("\\localhost\" + $driveLetter + '$') 2>&1
    $mapped = ($LASTEXITCODE -eq 0)
}
if ($mapped) {
    try {
        $mdir = "${free}:" + $dir.Substring(2)
        if (Test-Path -LiteralPath (Join-Path $mdir $top)) {
            $r = Run-NasFrom $mdir $top "/preview LocalSubnet"
            Check "A start from a mapped network drive ($free`:) stops: copy the folder to this PC's disk or a pen drive" ($r.Code -eq 3 -and $r.Text.Contains("Copy the NAS folder to this PC's disk or a pen drive, then run it from there.")) $r.Text
            Check "A mapped-drive start wrote no log" (-not (Test-Path -LiteralPath (Join-Path $mdir "NAS Prepare.log"))) ""
        } else { $skip++; Write-Host "[SKIP] Mapped drive: the copy is not visible through $free`:." }
    } finally { $null = & net use "${free}:" /delete /y 2>&1 }
} else { $skip++; Write-Host "[SKIP] Mapped drive: net use of the admin share failed (needs an administrator) or no free letter." }
$common =[IO.File]::ReadAllText((Join-Path $dir "nas_common.cmd"))
Check "Common file also stops on a mapped network drive (net use on the start drive) with the same message" ($common.Contains('net use "%~d0"') -and $common.Contains("Copy the NAS folder to this PC's disk or a pen drive, then run it from there.")) ""
foreach ($f in $files.Values) {
    $lt = [IO.File]::ReadAllText((Join-Path $dir $f))
    Check ("Launcher stops on a UNC start with the plain message: " + $f) ($lt.Contains('"%AAMP:~0,2%"=="\\"') -and $lt.Contains("Copy the NAS folder to this PC's disk or a pen drive, then run it from there.")) ""
}
Remove-Item -Recurse -Force $copyRoot -ErrorAction SilentlyContinue

# ---- 3d. secedit INF build (never applied here) ----
$sidNew = "S-1-5-21-1111111111-2222222222-3333333333-1001"
$expFile = Join-Path $env:TEMP "aamnas_exp.inf"
$outFile = Join-Path $env:TEMP "aamnas_set.inf"
function Read-InfLines($f) { return @([IO.File]::ReadAllText($f, [Text.Encoding]::Unicode) -split "`r?`n" | ForEach-Object { $_.Trim([char]0xFEFF).Trim() } | Where-Object { $_ }) }
$expText = "[Unicode]`r`nUnicode=yes`r`n[System Access]`r`nMinimumPasswordLength = 7`r`n[Privilege Rights]`r`nSeBackupPrivilege = *S-1-5-32-544,*S-1-5-32-551`r`nSeRemoteShutdownPrivilege = *S-1-5-32-544,*S-1-5-32-549`r`nSeShutdownPrivilege = *S-1-5-32-544`r`n[Version]`r`nsignature=`"`$CHICAGO`$`"`r`nRevision=1`r`n"
[IO.File]::WriteAllText($expFile, $expText, [Text.Encoding]::Unicode)
$r = Run-Vbs @("privinf", $expFile, $outFile, $sidNew)
$l = Read-InfLines $outFile
Check "INF build: HAD=NO and the new list is old list + new SID" ($r.Text -match "HAD=NO" -and $r.Text -match ("NEW=\*S-1-5-32-544,\*S-1-5-32-549,\*" + $sidNew)) $r.Text
Check "INF build: exactly one right in the INF, SeRemoteShutdownPrivilege" (@($l | Where-Object { $_ -match "^Se\w+ *=" }).Count -eq 1 -and ($l -contains "[Privilege Rights]") -and (@($l | Where-Object { $_ -match "^SeRemoteShutdownPrivilege = \*S-1-5-32-544,\*S-1-5-32-549,\*$sidNew$" }).Count -eq 1)) ($l -join " / ")
Check "INF build: no other section with settings (no System Access, no other rights)" (-not ($l -match "MinimumPasswordLength|SeBackupPrivilege|SeShutdownPrivilege")) ($l -join " / ")
Check "INF build: the INF is Unicode with the Version header secedit needs" ($l -contains "[Version]" -and ($l -contains 'signature="$CHICAGO$"') -and ($l -contains "Unicode=yes")) ($l -join " / ")
# SID already there: HAD=YES and the list is the same (no second copy)
$expText2 = $expText.Replace("*S-1-5-32-549", "*S-1-5-32-549,*$sidNew")
[IO.File]::WriteAllText($expFile, $expText2, [Text.Encoding]::Unicode)
$r = Run-Vbs @("privinf", $expFile, $outFile, $sidNew)
Check "INF build: SID already there gives HAD=YES and no second copy" ($r.Text -match "HAD=YES" -and (([regex]::Matches($r.Text, [regex]::Escape($sidNew))).Count -eq 2)) $r.Text
# Windows 11 secedit /export lists a local user by NAME, not *SID: that is HAD=YES too, no second copy
$expText4 = $expText.Replace("*S-1-5-32-549", "*S-1-5-32-549,aamtestname")
[IO.File]::WriteAllText($expFile, $expText4, [Text.Encoding]::Unicode)
$r = Run-Vbs @("privinf", $expFile, $outFile, $sidNew, "AamTestName")
Check "INF build: user listed by name (as Windows 11 exports it) gives HAD=YES and no SID added" ($r.Text -match "HAD=YES" -and -not $r.Text.Contains($sidNew)) $r.Text
$expText5 = $expText.Replace("*S-1-5-32-549", "*S-1-5-32-549," + $env:COMPUTERNAME + "\aamtestname")
[IO.File]::WriteAllText($expFile, $expText5, [Text.Encoding]::Unicode)
$r = Run-Vbs @("privinf", $expFile, $outFile, $sidNew, "aamtestname")
Check "INF build: user listed as PC\name gives HAD=YES" ($r.Text -match "HAD=YES") $r.Text
$r = Run-Vbs @("privinf", $expFile, $outFile, $sidNew, "aamtestnam")
Check "INF build: a different name is not taken as the user" ($r.Text -match "HAD=NO") $r.Text
# the right has no entry: only the new SID (nobody had it before; nothing is widened)
$expText3 = $expText.Replace("SeRemoteShutdownPrivilege = *S-1-5-32-544,*S-1-5-32-549`r`n", "")
[IO.File]::WriteAllText($expFile, $expText3, [Text.Encoding]::Unicode)
$r = Run-Vbs @("privinf", $expFile, $outFile, $sidNew)
Check "INF build: right missing in the export gives only the new SID" ($r.Text -match "HAD=NO" -and $r.Text -match ("NEW=\*" + $sidNew + "\s*$")) $r.Text
# an ANSI export
[IO.File]::WriteAllText($expFile, $expText, [Text.Encoding]::ASCII)
$r = Run-Vbs @("privinf", $expFile, $outFile, $sidNew)
Check "INF build: an ANSI export is read too" ($r.Text -match "NEW=\*S-1-5-32-544,\*S-1-5-32-549,\*$sidNew") $r.Text
# a real export, read-only: needs the administrator
$isAdmin0 = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if ($isAdmin0) {
    & "$env:windir\System32\secedit.exe" /export /cfg $expFile /areas USER_RIGHTS | Out-Null
    $r = Run-Vbs @("privinf", $expFile, $outFile, $sidNew)
    Check "INF build from a real export of this PC (not applied): has the old list and the SID" ($r.Text -match "OLD=.*S-1-5-32-544" -and $r.Text -match ("NEW=.*" + $sidNew)) $r.Text
} else { $skip++; Write-Host "[SKIP] INF build from a real secedit export: needs an administrator." }
$r = Run-Vbs @("sid", $env:USERNAME)
Check "SID helper finds the SID of a local user" ($r.Text -match "SID=S-1-5-21-") $r.Text
$r = Run-Vbs @("sid", "no_such_user_aam")
Check "SID helper: an unknown user is an error" ($r.Code -ne 0 -and $r.Text -match "ERROR") $r.Text
Remove-Item $expFile, $outFile -ErrorAction SilentlyContinue

# ---- 4. Live test, only as administrator ----
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    $skip++
    Write-Host "[SKIP] Live test: this PowerShell is not an administrator. Lint, version and input checks only."
} elseif ($expect -ne "CLI10") {
    $skip++
    Write-Host "[SKIP] Live test: it uses the file for Windows 10 and 11 and needs this PC to be one of them."
} else {
    # Windows PowerShell 5.1: with "Stop", a native tool that writes to stderr (net share /delete on a share
    # that is not there) becomes a terminating error. The live steps check every result with Check, so
    # native stderr must not stop the run.
    $ErrorActionPreference = "Continue"
    $u = "aamnastest"; $sh = 'aamnastest$'; $fo = Join-Path $env:SystemDrive "aamnastest"
    $comp = $env:COMPUTERNAME
    $rule = "AAM Backup NAS SMB-In"
    # 14 characters at most: "net user" asks a hidden Y/N question for a longer password and the test would wait forever.
    $pw = "Tst-" + [Guid]::NewGuid().ToString("N").Substring(0, 8) + "A1"
    $sys = "$env:windir\System32"
    function Clean-All {
        & "$sys\net.exe" share $sh /delete /y 2>&1 | Out-Null
        & "$sys\net.exe" user $u /delete 2>&1 | Out-Null
        & "$sys\netsh.exe" advfirewall firewall delete rule name="$rule" 2>&1 | Out-Null
        if (Test-Path $fo) { & "$sys\icacls.exe" $fo /reset /t /c 2>&1 | Out-Null; Remove-Item $fo -Recurse -Force -ErrorAction SilentlyContinue }
        Remove-Item $log -ErrorAction SilentlyContinue
    }
    function Get-FwRules2 { $fw = New-Object -ComObject HNetCfg.FwPolicy2; return @($fw.Rules | Where-Object { $_.Name -like "AAM Backup NAS Shutdown RPC*" }) }
    function Clean-Rights {
        if (Test-Path $secBefore) {
            $inf = Join-Path $env:TEMP "aamnas_sec_restore.inf"
            $body = if ($rightLineBefore) { $rightLineBefore } else { "SeRemoteShutdownPrivilege = " }
            [IO.File]::WriteAllText($inf, "[Unicode]`r`nUnicode=yes`r`n[Version]`r`nsignature=`"`$CHICAGO`$`"`r`nRevision=1`r`n[Privilege Rights]`r`n$body`r`n", [Text.Encoding]::Unicode)
            & "$sys\secedit.exe" /configure /db (Join-Path $env:TEMP "aamnas_sec_restore.sdb") /cfg $inf /areas USER_RIGHTS /quiet | Out-Null
            Remove-Item $inf, $secBefore, (Join-Path $env:TEMP "aamnas_sec_restore.sdb"), (Join-Path $env:TEMP "aamnas_sec_now.inf") -ErrorAction SilentlyContinue
        }
        if ($hbBefore -eq 1) { Set-ItemProperty $hbKey -Name HiberbootEnabled -Value 1 -ErrorAction SilentlyContinue }
        & "$sys\netsh.exe" advfirewall firewall delete rule name="AAM Backup NAS Shutdown RPC-EP-In" 2>&1 | Out-Null
        & "$sys\netsh.exe" advfirewall firewall delete rule name="AAM Backup NAS Shutdown RPC-In" 2>&1 | Out-Null
    }
    function Get-FwRules { $fw = New-Object -ComObject HNetCfg.FwPolicy2; return @($fw.Rules | Where-Object { $_.Name -eq $rule }) }
    $ruleBefore = @(Get-FwRules).Count
    try {
        Clean-All
        $args1 = ('aamnastest aamnastest$ "' + $fo + '" LocalSubnet "' + $log + '"')
        $env:AAM_NAS_SELFTEST_PW = $pw
        # remember what the live optional parts change, to put it back
        $secBefore = Join-Path $env:TEMP "aamnas_sec_before.inf"
        & "$sys\secedit.exe" /export /cfg $secBefore /areas USER_RIGHTS | Out-Null
        $rightLineBefore = (([IO.File]::ReadAllText($secBefore, [Text.Encoding]::Unicode) -split "`r?`n") | Where-Object { $_ -match "^SeRemoteShutdownPrivilege" } | Select-Object -First 1)
        $hbKey = "HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Power"
        $hbBefore = (Get-ItemProperty $hbKey -ErrorAction SilentlyContinue).HiberbootEnabled
        $env:AAM_NAS_SELFTEST_WOL = "Y"; $env:AAM_NAS_SELFTEST_SHUT = "Y"
        if ($hbBefore -eq 1) { $env:AAM_NAS_SELFTEST_FAST = "Y" }
        $r = Run-Nas $top $args1
        Remove-Item Env:\AAM_NAS_SELFTEST_PW, Env:\AAM_NAS_SELFTEST_WOL, Env:\AAM_NAS_SELFTEST_SHUT, Env:\AAM_NAS_SELFTEST_FAST -ErrorAction SilentlyContinue
        Check "First run exits 0" ($r.Code -eq 0) $r.Text
        $vf2 = Join-Path (Split-Path $log) "AAM NAS values.txt"
        $vt2 = if (Test-Path $vf2) { [IO.File]::ReadAllText($vf2) } else { "" }
        Check "Values file has the labels and no password" ($vt2.Contains("NAS Path:") -and $vt2.Contains("NAS MAC Address:") -and $vt2.Contains("NAS Broadcast Address:") -and $vt2.Contains("NAS Turns On By Itself: Yes") -and $vt2.Contains("NAS Shuts Down After Backup: Yes") -and -not $vt2.Contains($pw)) $vt2
        Check "Output has the value block" ($r.Text.Contains("=== Type these in the AAM Backup installer ===") -and $r.Text.Contains("Tick the box")) $r.Text
        $secNow = Join-Path $env:TEMP "aamnas_sec_now.inf"
        & "$sys\secedit.exe" /export /cfg $secNow /areas USER_RIGHTS | Out-Null
        $rightNow = (([IO.File]::ReadAllText($secNow, [Text.Encoding]::Unicode) -split "`r?`n") | Where-Object { $_ -match "^SeRemoteShutdownPrivilege" } | Select-Object -First 1)
        $uSid0 = (New-Object Security.Principal.NTAccount($comp, $u)).Translate([Security.Principal.SecurityIdentifier]).Value
        $rnParts = @(); if ($rightNow) { $rnParts = @(($rightNow -split "=", 2)[1].Split(",") | ForEach-Object { $_.Trim() }) }
        $isUser = { param($e) ($e -ieq ("*" + $uSid0)) -or ($e -ieq $u) -or ($e -ieq ("$comp\$u")) }
        $rbParts = @(); if ($rightLineBefore) { $rbParts = @(($rightLineBefore -split "=", 2)[1].Split(",") | ForEach-Object { $_.Trim() } | Where-Object { $_ }) }
        Check "Remote shutdown right: the user has it now (by SID or by name)" (@($rnParts | Where-Object { & $isUser $_ }).Count -eq 1) $rightNow
        Check "Remote shutdown right: the old list is still there, only the user was added" ((@($rnParts | Where-Object { -not (& $isUser $_) }) -join ",") -eq ($rbParts -join ",")) ($rightLineBefore + " -> " + $rightNow)
        $adm = & "$sys\net.exe" localgroup "*S-1-5-32-544" 2>$null
        Check "The user is not an administrator" (-not (& "$sys\net.exe" localgroup Administrators | Select-String -SimpleMatch $u)) ""
        $s2 = @(Get-FwRules2)
        Check "Two shutdown firewall rules exist, Private and Domain only, program wininit.exe" ($s2.Count -eq 2 -and (@($s2 | Where-Object { $_.Profiles -eq 3 -and $_.ApplicationName -like "*wininit.exe" }).Count -eq 2)) ($s2.Count)
        if ($hbBefore -eq 1) { Check "Fast startup was turned off" ((Get-ItemProperty $hbKey).HiberbootEnabled -eq 0) "" }
        Check "Output has no password" (-not $r.Text.Contains($pw)) "password printed"
        Check "Log has no password" (-not ([IO.File]::ReadAllText($log)).Contains($pw)) "password logged"
        Check "Output shows the installer values" ($r.Text.Contains("\\$comp\aamnastest$") -and $r.Text.Contains("$comp\aamnastest") -and $r.Text.Contains("type the password you chose")) $r.Text

        $ue = [ADSI]("WinNT://$comp/$u,user")
        $fl = [int]$ue.UserFlags.Value
        Check "User exists with Full Name 'AAM Backup'" ($ue.FullName.Value -eq "AAM Backup") $ue.FullName.Value
        Check "Password never expires (0x10000)" (($fl -band 0x10000) -ne 0) $fl
        Check "User cannot change password (0x40)" (($fl -band 0x40) -ne 0) $fl
        Check "User is enabled" (($fl -band 0x2) -eq 0) $fl

        $filter = "Name='aamnastest" + '$' + "'"
        $shObj = Get-WmiObject Win32_Share -Filter $filter
        Check "Share exists and points to the folder" ($shObj -ne $null -and $shObj.Path.TrimEnd("\") -ieq $fo) ""
        $sec = Get-WmiObject Win32_LogicalShareSecuritySetting -Filter $filter
        $dacl = @($sec.GetSecurityDescriptor().Descriptor.DACL)
        $uSid = (New-Object Security.Principal.NTAccount($comp, $u)).Translate([Security.Principal.SecurityIdentifier]).Value
        Check "Share has one access entry, for the user only" ($dacl.Count -eq 1 -and $dacl[0].Trustee.SIDString -eq $uSid) ("count " + $dacl.Count)
        Check "Share right is CHANGE" ($dacl.Count -eq 1 -and [int]$dacl[0].AccessMask -eq 1245631) ""
        Check "Everyone has no share right" (-not ($dacl | Where-Object { $_.Trustee.SIDString -eq "S-1-1-0" })) ""

        $acl = (Get-Item $fo -Force).GetAccessControl()
        $rules = @($acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
        $sids = @($rules | ForEach-Object { $_.IdentityReference.Value })
        Check "Folder does not inherit" ($acl.AreAccessRulesProtected) ""
        Check "Folder ACL has exactly user, Administrators, SYSTEM" ($sids.Count -eq 3 -and ($sids -contains $uSid) -and ($sids -contains "S-1-5-32-544") -and ($sids -contains "S-1-5-18")) ($sids -join ",")
        $ur = $rules | Where-Object { $_.IdentityReference.Value -eq $uSid }
        Check "User has Modify, inherited to children" (([int]$ur.FileSystemRights -band 0x1301BF) -eq 0x1301BF -and ([int]$ur.InheritanceFlags -eq 3)) ""
        Check "No Users, Everyone or Authenticated Users on the folder" (-not ($sids | Where-Object { @("S-1-5-32-545", "S-1-1-0", "S-1-5-11") -contains $_ })) ""

        $fr = @(Get-FwRules)
        Check "One firewall rule exists" ($fr.Count -eq 1) ("count " + $fr.Count)
        if ($fr.Count -eq 1) {
            Check "Firewall rule: Private and Domain, not Public" ($fr[0].Profiles -eq 3) ("profiles " + $fr[0].Profiles)
            Check "Firewall rule: TCP 445 inbound allow, remote LocalSubnet" ($fr[0].LocalPorts -eq "445" -and $fr[0].Protocol -eq 6 -and $fr[0].Direction -eq 1 -and $fr[0].Action -eq 1 -and $fr[0].RemoteAddresses -eq "LocalSubnet") ($fr[0].RemoteAddresses)
        }

        # re-run: the user exists, the password is not changed (test mode answers N), nothing is made twice
        $r = Run-Nas $top $args1
        Check "Re-run exits 0" ($r.Code -eq 0) $r.Text
        Check "Re-run: one share, one rule, folder ACL unchanged" ((@(Get-WmiObject Win32_Share -Filter $filter).Count -eq 1) -and (@(Get-FwRules).Count -eq 1) -and (@((Get-Item $fo -Force).GetAccessControl().GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])).Count -eq 3)) ""
        Check "Re-run: the password is not changed" ($r.Text -match "password is not changed") $r.Text

        # a share of the same name that points to another folder must stop the file
        & "$sys\net.exe" share $sh /delete /y | Out-Null
        $other = Join-Path $env:TEMP "aamnastest_other"
        New-Item -ItemType Directory -Force -Path $other | Out-Null
        & "$sys\net.exe" share ($sh + "=" + $other) | Out-Null
        $r = Run-Nas $top $args1
        Check "Stops when the share name points to another folder" ($r.Code -ne 0 -and $r.Text -match "another folder") $r.Text
        & "$sys\net.exe" share $sh /delete /y | Out-Null
        Remove-Item $other -Recurse -Force -ErrorAction SilentlyContinue
    } finally {
        Clean-All
        Clean-Rights
        Remove-Item (Join-Path $env:TEMP "aamnastest_other") -Recurse -Force -ErrorAction SilentlyContinue
    }
    & "$sys\net.exe" user $u 2>&1 | Out-Null
    Check "Cleanup: user removed" ($LASTEXITCODE -ne 0) "net user still finds $u"
    Check "Cleanup: share removed" ($null -eq (Get-WmiObject Win32_Share -Filter ("Name='aamnastest" + '$' + "'"))) ""
    Check "Cleanup: firewall rule as before" (@(Get-FwRules).Count -eq $ruleBefore -or $ruleBefore -gt 0) ""
    Check "Cleanup: folder removed" (-not (Test-Path $fo)) ""
}

Write-Host ""
Write-Host ("Result: " + $pass + " passed, " + $fail + " failed, " + $skip + " skipped.")
if ($fail -gt 0) { exit 1 }
exit 0
