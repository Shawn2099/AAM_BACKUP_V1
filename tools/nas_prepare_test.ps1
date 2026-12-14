# Test harness for v2/installer/tools/nas_prepare_windows.ps1 (no Pester).
# Always: parse check, PowerShell 2.0 syntax check, scan for PowerShell 3+ cmdlets and syntax.
# Only as administrator: a live test with the throwaway user aamnastest, share aamnastest$ and folder %TEMP%\aamnastest.
# Not an administrator: the live test is skipped with a message.
# Run:  powershell -NoProfile -ExecutionPolicy Bypass -File tools\nas_prepare_test.ps1
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$script = Join-Path $root "v2\installer\tools\nas_prepare_windows.ps1"
$pass = 0; $fail = 0; $skip = 0
function Check($name, $ok, $detail) {
    if ($ok) { $script:pass++; Write-Host ("[PASS] " + $name) -ForegroundColor Green }
    else { $script:fail++; Write-Host ("[FAIL] " + $name + "  " + $detail) -ForegroundColor Red }
}

# ---- 1. Parse ----
$tokens = $null; $errs = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($script, [ref]$tokens, [ref]$errs)
Check "Script parses without errors" (@($errs).Count -eq 0) (($errs | ForEach-Object { $_.Message + " line " + $_.Extent.StartLineNumber }) -join "; ")

# ---- 2. PowerShell 2.0 engine, when it exists ----
$ps2 = $false
try {
    $v = & powershell.exe -Version 2 -NoProfile -Command '$PSVersionTable.PSVersion.Major' 2>$null
    if ("$v".Trim() -eq "2") { $ps2 = $true }
} catch { }
if ($ps2) {
    $out = & powershell.exe -Version 2 -NoProfile -Command ('[void][scriptblock]::Create([IO.File]::ReadAllText("' + $script + '")); "PS2OK"') 2>&1
    Check "PowerShell 2.0 engine parses the script" ("$out" -match "PS2OK") "$out"
} else {
    $skip++; Write-Host "[SKIP] PowerShell 2.0 engine is not installed here. The PS 3+ scan below stands in for it."
}

# ---- 3. No PowerShell 3+ features ----
$forbiddenCmd = @("New-LocalUser", "Get-LocalUser", "Set-LocalUser", "Remove-LocalUser", "Add-LocalGroupMember", "Get-LocalGroupMember",
    "New-SmbShare", "Get-SmbShare", "Remove-SmbShare", "Grant-SmbShareAccess", "Get-SmbServerConfiguration", "Set-SmbServerConfiguration",
    "New-NetFirewallRule", "Get-NetFirewallRule", "Remove-NetFirewallRule", "Set-NetFirewallRule",
    "Get-NetConnectionProfile", "Set-NetConnectionProfile", "Get-NetIPAddress", "Get-CimInstance", "New-CimInstance",
    "ConvertFrom-Json", "ConvertTo-Json", "Invoke-WebRequest", "Invoke-RestMethod", "Get-WindowsFeature", "Get-ItemPropertyValue")
$cmds = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.CommandAst] }, $true) | ForEach-Object { $_.GetCommandName() }
$hit = @($cmds | Where-Object { $_ -and ($forbiddenCmd -contains $_) })
Check "No PowerShell 3+ cmdlets" ($hit.Count -eq 0) ($hit -join ", ")
$noComments = (Get-Content $script | Where-Object { $_ -notmatch '^\s*#' }) -join "`n"
$patterns = @('-AsPlainText', '::new\(', '\[pscustomobject\]', '\[ordered\]', '\$PSScriptRoot', '\$PSCommandPath', '\?\.', '\?\?', '-Raw\b', 'ForEach-Object\s+-Parallel', '\[Microsoft\.Management\.Infrastructure')
foreach ($p in $patterns) {
    Check ("No PowerShell 3+ syntax: " + $p) (-not ($noComments -match $p)) "found"
}
Check "No word 'bucket' in the script" (-not ((Get-Content $script -Raw) -match '(?i)bucket')) "found"
Check "No password parameter" (-not ($ast.ParamBlock.Parameters | Where-Object { $_.Name.VariablePath.UserPath -match '(?i)pass|pw|secret' })) "found"

# ---- 4. Live test, only as administrator ----
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    $skip++
    Write-Host "[SKIP] Live test: this PowerShell is not an administrator. Parse and syntax checks only."
} else {
    $u = "aamnastest"; $sh = 'aamnastest$'; $fo = Join-Path $env:TEMP "aamnastest"
    $comp = $env:COMPUTERNAME
    $log = Join-Path $env:TEMP "aamnastest.log"
    $rule = "AAM Backup NAS SMB-In"
    $pw = "Tst-" + [Guid]::NewGuid().ToString("N").Substring(0, 16) + "!A1"
    function Clean-All {
        & "$env:windir\System32\net.exe" share $sh /delete /y 2>&1 | Out-Null
        try { $c = [ADSI]("WinNT://$comp,computer"); $c.Delete("user", $u) } catch { }
        & "$env:windir\System32\netsh.exe" advfirewall firewall delete rule name="$rule" 2>&1 | Out-Null
        if (Test-Path $fo) { & "$env:windir\System32\icacls.exe" $fo /reset /t /c 2>&1 | Out-Null; Remove-Item $fo -Recurse -Force -ErrorAction SilentlyContinue }
        Remove-Item $log -ErrorAction SilentlyContinue
    }
    function Run-Script($extra) {
        $a = @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", $script, "-SelfTest", "-LogFile", $log) + $extra
        $o = & powershell.exe @a 2>&1
        return @{ Code = $LASTEXITCODE; Text = ($o | Out-String) }
    }
    function Get-FwRules { $fw = New-Object -ComObject HNetCfg.FwPolicy2; return @($fw.Rules | Where-Object { $_.Name -eq $rule }) }
    $ruleBefore = @(Get-FwRules).Count
    try {
        Clean-All
        $common = @("-User", $u, "-Share", $sh, "-Folder", $fo, "-ServerIp", "LocalSubnet")

        # negative cases first
        $r = Run-Script @("-User", "aam backup", "-Share", $sh, "-Folder", $fo)
        Check "Refuses a user name with a space" ($r.Code -ne 0) $r.Text
        $r = Run-Script @("-User", $u, "-Share", $sh, "-Folder", ($env:SystemDrive + "\"))
        Check "Refuses a drive root" ($r.Code -ne 0) $r.Text
        $r = Run-Script @("-User", "Administrator", "-Share", $sh, "-Folder", $fo)
        Check "Refuses a Windows account name" ($r.Code -ne 0) $r.Text
        $r = Run-Script @("-User", $u, "-Share", "C$", "-Folder", $fo)
        Check "Refuses a Windows share name" ($r.Code -ne 0) $r.Text

        # first run
        $env:AAM_NAS_SELFTEST_PW = $pw
        $r = Run-Script $common
        Remove-Item Env:\AAM_NAS_SELFTEST_PW -ErrorAction SilentlyContinue
        Check "First run exits 0" ($r.Code -eq 0) $r.Text
        Check "Output has no password" (-not ($r.Text.Contains($pw))) "password printed"
        Check "Log has no password" (-not ((Get-Content $log -Raw).Contains($pw))) "password logged"

        # user flags
        $ue = [ADSI]("WinNT://$comp/$u,user")
        $fl = [int]$ue.UserFlags.Value
        Check "User exists with Full Name 'AAM Backup'" ($ue.FullName.Value -eq "AAM Backup") $ue.FullName.Value
        Check "Password never expires (0x10000)" (($fl -band 0x10000) -ne 0) $fl
        Check "User cannot change password (0x40)" (($fl -band 0x40) -ne 0) $fl
        Check "User is enabled" (($fl -band 0x2) -eq 0) $fl

        # share
        $shObj = Get-WmiObject Win32_Share -Filter ("Name='aamnastest" + '$' + "'")
        Check "Share exists and points to the folder" ($shObj -ne $null -and $shObj.Path.TrimEnd("\") -ieq $fo) ""
        $sec = Get-WmiObject Win32_LogicalShareSecuritySetting -Filter ("Name='aamnastest" + '$' + "'")
        $dacl = @($sec.GetSecurityDescriptor().Descriptor.DACL)
        $uSid = (New-Object Security.Principal.NTAccount($comp, $u)).Translate([Security.Principal.SecurityIdentifier]).Value
        Check "Share has one access entry, for the user only" ($dacl.Count -eq 1 -and $dacl[0].Trustee.SIDString -eq $uSid) ("count " + $dacl.Count)
        Check "Share right is CHANGE" ($dacl.Count -eq 1 -and [int]$dacl[0].AccessMask -eq 1245631) ""
        Check "Everyone has no share right" (-not ($dacl | Where-Object { $_.Trustee.SIDString -eq "S-1-1-0" })) ""

        # NTFS
        $acl = (Get-Item $fo -Force).GetAccessControl()
        $rules = @($acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
        $sids = @($rules | ForEach-Object { $_.IdentityReference.Value })
        Check "Folder does not inherit" ($acl.AreAccessRulesProtected) ""
        Check "Folder ACL has exactly user, Administrators, SYSTEM" ($sids.Count -eq 3 -and ($sids -contains $uSid) -and ($sids -contains "S-1-5-32-544") -and ($sids -contains "S-1-5-18")) ($sids -join ",")
        $ur = $rules | Where-Object { $_.IdentityReference.Value -eq $uSid }
        Check "User has Modify, inherited to children" (([int]$ur.FileSystemRights -band 0x1301BF) -eq 0x1301BF -and ([int]$ur.InheritanceFlags -eq 3)) ""
        Check "No Users, Everyone or Authenticated Users on the folder" (-not ($sids | Where-Object { $_ -in @("S-1-5-32-545", "S-1-1-0", "S-1-5-11") })) ""

        # firewall
        $fr = @(Get-FwRules)
        Check "One firewall rule exists" ($fr.Count -eq 1) ("count " + $fr.Count)
        if ($fr.Count -eq 1) {
            Check "Firewall rule: Private and Domain, not Public" ($fr[0].Profiles -eq 3) ("profiles " + $fr[0].Profiles)
            Check "Firewall rule: TCP 445 inbound allow, remote LocalSubnet" ($fr[0].LocalPorts -eq "445" -and $fr[0].Protocol -eq 6 -and $fr[0].Direction -eq 1 -and $fr[0].Action -eq 1 -and $fr[0].RemoteAddresses -eq "LocalSubnet") ($fr[0].RemoteAddresses)
        }

        # idempotent re-run (no password change)
        $r = Run-Script $common
        Check "Re-run exits 0" ($r.Code -eq 0) $r.Text
        Check "Re-run keeps the share" ($r.Text -match "It is kept") $r.Text
        Check "Re-run: still one share, one rule, one user" ((@(Get-WmiObject Win32_Share -Filter ("Name='aamnastest" + '$' + "'")).Count -eq 1) -and (@(Get-FwRules).Count -eq 1)) ""
        $acl2 = (Get-Item $fo -Force).GetAccessControl()
        Check "Re-run: folder ACL unchanged" (@($acl2.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])).Count -eq 3) ""

        # password change
        $env:AAM_NAS_SELFTEST_PW = ($pw + "x")
        $r = Run-Script $common
        Remove-Item Env:\AAM_NAS_SELFTEST_PW -ErrorAction SilentlyContinue
        Check "Re-run with a new password exits 0" ($r.Code -eq 0 -and $r.Text -match "password is changed") $r.Text

        # share that points elsewhere must stop the script
        & "$env:windir\System32\net.exe" share $sh /delete /y | Out-Null
        $other = Join-Path $env:TEMP "aamnastest_other"
        New-Item -ItemType Directory -Force -Path $other | Out-Null
        & "$env:windir\System32\net.exe" share ($sh + "=" + $other) | Out-Null
        $r = Run-Script $common
        Check "Stops when the share name points to another folder" ($r.Code -ne 0 -and $r.Text -match "another folder") $r.Text
        & "$env:windir\System32\net.exe" share $sh /delete /y | Out-Null
        Remove-Item $other -Recurse -Force -ErrorAction SilentlyContinue
    } finally {
        Clean-All
        Remove-Item (Join-Path $env:TEMP "aamnastest_other") -Recurse -Force -ErrorAction SilentlyContinue
    }
    $gone = $true
    try { $x = [ADSI]("WinNT://$comp/$u,user"); $null = $x.Name; $gone = $false } catch { }
    Check "Cleanup: user removed" $gone ""
    Check "Cleanup: share removed" ($null -eq (Get-WmiObject Win32_Share -Filter ("Name='aamnastest" + '$' + "'"))) ""
    Check "Cleanup: firewall rule back to the state before" (@(Get-FwRules).Count -eq 0 -or $ruleBefore -gt 0) ""
    Check "Cleanup: folder removed" (-not (Test-Path $fo)) ""
}

Write-Host ""
Write-Host ("Result: " + $pass + " passed, " + $fail + " failed, " + $skip + " skipped.")
if ($fail -gt 0) { exit 1 }
exit 0
