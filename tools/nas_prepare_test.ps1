# Test harness (no Pester) for the NAS preparation files in v2/installer/tools/nas/ (P301).
# Runs on any PC, as any user:
#   1. lint of the batch files (CRLF, ASCII, no PowerShell or wmic calls, labels exist, no SMB1 enabling, no "bucket")
#   2. version check: each of the four files runs in /selftest mode; the right one for THIS PC goes on, the other
#      three stop with exit code 3 and say which file to run; nothing is changed
#   3. input checks (user name, share name, folder, IP address) through the right file for this PC
# As administrator only: 4. a live test with the throwaway user aamnastest, share aamnastest$ and
# folder %TEMP%\aamnastest (user flags, share, NTFS, firewall, idempotent re-run, cleanup).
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
function Run-Nas($file, $argText) {
    $psi = New-Object Diagnostics.ProcessStartInfo
    $psi.FileName = "cmd.exe"
    $psi.Arguments = '/c ""' + (Join-Path $dir $file) + '" /selftest ' + $argText + '"'
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true
    $p = [Diagnostics.Process]::Start($psi)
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
$common = [IO.File]::ReadAllText((Join-Path $dir "nas_common.cmd"))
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
    @("a bad IP address", 'aambackup aam_backup D:\aam_backup 1.2.3', "IP address is not valid")
)
foreach ($b in $bad) {
    $r = Run-Nas $top ($b[1] + ' "' + $log + '"')
    Check ("Refuses " + $b[0]) ($r.Code -eq 1 -and $r.Text.Contains($b[2])) $r.Text
}
$r = Run-Nas $top ('a.b-c_1 aam_backup "D:\My Backup (1)" 10.0.0.5 "' + $log + '"')
Check "Accepts a valid name, folder with a space and brackets, and an IP address (stops later only for the administrator right)" ($r.Text -notmatch "not valid|Windows name|drive root|system folder") $r.Text
Remove-Item $log -ErrorAction SilentlyContinue

# ---- 4. Live test, only as administrator ----
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    $skip++
    Write-Host "[SKIP] Live test: this PowerShell is not an administrator. Lint, version and input checks only."
} elseif ($expect -ne "CLI10") {
    $skip++
    Write-Host "[SKIP] Live test: it uses the file for Windows 10 and 11 and needs this PC to be one of them."
} else {
    $u = "aamnastest"; $sh = 'aamnastest$'; $fo = Join-Path $env:TEMP "aamnastest"
    $comp = $env:COMPUTERNAME
    $rule = "AAM Backup NAS SMB-In"
    $pw = "Tst-" + [Guid]::NewGuid().ToString("N").Substring(0, 16) + "A1"
    $sys = "$env:windir\System32"
    function Clean-All {
        & "$sys\net.exe" share $sh /delete /y 2>&1 | Out-Null
        & "$sys\net.exe" user $u /delete 2>&1 | Out-Null
        & "$sys\netsh.exe" advfirewall firewall delete rule name="$rule" 2>&1 | Out-Null
        if (Test-Path $fo) { & "$sys\icacls.exe" $fo /reset /t /c 2>&1 | Out-Null; Remove-Item $fo -Recurse -Force -ErrorAction SilentlyContinue }
        Remove-Item $log -ErrorAction SilentlyContinue
    }
    function Get-FwRules { $fw = New-Object -ComObject HNetCfg.FwPolicy2; return @($fw.Rules | Where-Object { $_.Name -eq $rule }) }
    $ruleBefore = @(Get-FwRules).Count
    try {
        Clean-All
        $args1 = ('aamnastest aamnastest$ "' + $fo + '" LocalSubnet "' + $log + '"')
        $env:AAM_NAS_SELFTEST_PW = $pw
        $r = Run-Nas $top $args1
        Remove-Item Env:\AAM_NAS_SELFTEST_PW -ErrorAction SilentlyContinue
        Check "First run exits 0" ($r.Code -eq 0) $r.Text
        Check "Output has no password" (-not $r.Text.Contains($pw)) "password printed"
        Check "Log has no password" (-not ([IO.File]::ReadAllText($log)).Contains($pw)) "password logged"
        Check "Output shows the installer values" ($r.Text.Contains("\\$comp\aamnastest$") -and $r.Text.Contains("$comp\aamnastest") -and $r.Text.Contains("the password you typed")) $r.Text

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
        Remove-Item (Join-Path $env:TEMP "aamnastest_other") -Recurse -Force -ErrorAction SilentlyContinue
    }
    $x = $null
    try { $x = [ADSI]("WinNT://$comp/$u,user"); $null = $x.Name } catch { $x = $null }
    Check "Cleanup: user removed" ($x -eq $null) ""
    Check "Cleanup: share removed" ($null -eq (Get-WmiObject Win32_Share -Filter ("Name='aamnastest" + '$' + "'"))) ""
    Check "Cleanup: firewall rule as before" (@(Get-FwRules).Count -eq $ruleBefore -or $ruleBefore -gt 0) ""
    Check "Cleanup: folder removed" (-not (Test-Path $fo)) ""
}

Write-Host ""
Write-Host ("Result: " + $pass + " passed, " + $fail + " failed, " + $skip + " skipped.")
if ($fail -gt 0) { exit 1 }
exit 0
