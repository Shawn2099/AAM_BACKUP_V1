# =======================================================================
# Prepare a Windows PC as the NAS for AAM Backup.
# Run it ON THE NAS PC. Right-click this file, choose "Run with PowerShell", and accept the administrator question.
#
# It works on Windows Server 2008 R2 SP1, 2012, 2012 R2, 2016, 2019, 2022 and on Windows 7, 8.1, 10, 11
# (Windows Server 2008 and Vista also work, with SMB 2.0). It needs only tools that Windows has built in
# and it is written for PowerShell 2.0. Windows Server 2003 and Windows XP have no SMB2: they are not supported.
#
# What it does, and nothing else:
#   1. Checks the Windows version, the SMB2 protocol and the Server service. It never turns SMB1 on.
#   2. Makes (or updates) one local user. You type the user name (a default is offered) and the password.
#      The password is typed by you every time. It is never a default, never printed, never logged, never saved.
#   3. Makes (or checks) the folder. Only that user (Modify), Administrators and SYSTEM have rights on it.
#   4. Shares the folder. Only that user can change files (share right CHANGE). Everyone has no right.
#   5. Adds one firewall rule: TCP 445 in, on Private and Domain networks only, never on Public.
# Then it prints what to type on the NAS page of AAM Backup Setup.
# You can run it again at any time. It does not make anything twice.
#
# Parameters (all are asked for when you do not give them):
#   -User     the login name        (default aambackup)
#   -Share    the share name        (default aam_backup)
#   -Folder   the folder to share   (no default)
#   -ServerIp the IP address of the main server (default LocalSubnet)
#   -LogFile  the log file          (default: next to this script)
#   -SelfTest no questions; for our own tests. It reads the password from the environment variable
#             AAM_NAS_SELFTEST_PW (only with this switch). There is no password parameter.
# =======================================================================
param(
    [string]$User = "",
    [string]$Share = "",
    [string]$Folder = "",
    [string]$ServerIp = "",
    [string]$LogFile = "",
    [switch]$SelfTest
)

$script:Failed = 0
$script:ScriptPath = $MyInvocation.MyCommand.Path
$script:FullName = "AAM Backup"
$script:RuleName = "AAM Backup NAS SMB-In"
$script:Computer = $env:COMPUTERNAME
$script:SidAdmins = "S-1-5-32-544"
$script:SidSystem = "S-1-5-18"
$script:SidUsers = "S-1-5-32-545"
$script:SidEveryone = "S-1-1-0"
$script:SidAuthUsers = "S-1-5-11"
$script:ShareChangeMask = 1245631   # 0x1301BF = CHANGE

# ---------- log and output ----------
if (-not $LogFile) {
    if ($script:ScriptPath) { $LogFile = Join-Path (Split-Path -Parent $script:ScriptPath) "nas_prepare_windows.log" }
    else { $LogFile = Join-Path $env:TEMP "nas_prepare_windows.log" }
}
function Write-Log($text) {
    try { Add-Content -Path $LogFile -Value ((Get-Date).ToString("yyyy-MM-dd HH:mm:ss") + "  " + $text) } catch { }
}
function Say($text) { Write-Host $text; Write-Log $text }
function Step-Ok($text) { Write-Host ("[OK] " + $text) -ForegroundColor Green; Write-Log ("[OK] " + $text) }
function Step-Note($text) { Write-Host ("[NOTE] " + $text) -ForegroundColor Yellow; Write-Log ("[NOTE] " + $text) }
function Step-Fail($text, $fix) {
    $script:Failed = $script:Failed + 1
    Write-Host ("[FAILED] " + $text) -ForegroundColor Red
    Write-Host ("         Fix: " + $fix) -ForegroundColor Red
    Write-Log ("[FAILED] " + $text + "  Fix: " + $fix)
}
function Finish($code) {
    Write-Log ("End. Exit code " + $code)
    if (-not $SelfTest) { Write-Host ""; Read-Host "Press Enter to close" | Out-Null }
    exit $code
}

# ---------- helpers ----------
function Invoke-Native($exe, $arguments) {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $exe
    $psi.Arguments = $arguments
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true
    $p = [System.Diagnostics.Process]::Start($psi)
    $out = $p.StandardOutput.ReadToEnd()
    $err = $p.StandardError.ReadToEnd()
    $p.WaitForExit()
    $r = New-Object PSObject -Property @{ ExitCode = $p.ExitCode; Output = ($out + $err) }
    return $r
}
function Sys32($name) { return (Join-Path $env:windir ("System32\" + $name)) }

function Ask-Value($prompt, $default) {
    if ($default) { $a = Read-Host ($prompt + " [" + $default + "]") } else { $a = Read-Host $prompt }
    if ($a) { $a = $a.Trim() }
    if (-not $a) { return $default }
    return $a
}
function Ask-YesNo($prompt, $defaultYes) {
    if ($SelfTest) { return $defaultYes }
    if ($defaultYes) { $hint = "Y/n" } else { $hint = "y/N" }
    while ($true) {
        $a = Read-Host ($prompt + " " + $hint)
        if (-not $a) { return $defaultYes }
        $a = $a.Trim().ToLower()
        if ($a -eq "y" -or $a -eq "yes") { return $true }
        if ($a -eq "n" -or $a -eq "no") { return $false }
        Write-Host "Type Y or N."
    }
}
function Sid-ToName($sidText) {
    $sid = New-Object System.Security.Principal.SecurityIdentifier($sidText)
    return $sid.Translate([System.Security.Principal.NTAccount]).Value
}
function Test-Admin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $p = New-Object Security.Principal.WindowsPrincipal($id)
    return $p.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}
function Test-UserName($name) {
    if ($name -notmatch '^[A-Za-z0-9._-]{1,20}$') { return $false }
    if ($name -match '^\.+$') { return $false }
    return $true
}
function Test-ShareName($name) {
    if ($name -notmatch '^[A-Za-z0-9._-]{1,80}\$?$') { return $false }
    if ($name -match '^(ADMIN|IPC|PRINT|FAX)\$$' -or $name -match '^[A-Za-z]\$$') { return $false }
    return $true
}
function Test-ServerIp($text) {
    if ($text -eq "LocalSubnet") { return $true }
    if ($text -notmatch '^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$') { return $false }
    foreach ($i in 1..4) { if ([int]$Matches[$i] -gt 255) { return $false } }
    return $true
}
function Norm-Path($p) {
    if (-not $p) { return "" }
    $p = $p.Trim().Trim('"')
    while ($p.Length -gt 3 -and $p.EndsWith("\")) { $p = $p.Substring(0, $p.Length - 1) }
    return $p
}

# ---------- elevation ----------
if (-not (Test-Admin)) {
    if ($SelfTest) { Write-Host "[FAILED] The self test needs an administrator."; exit 2 }
    if (-not $script:ScriptPath) { Write-Host "[FAILED] Cannot find the script path. Save the script as a file and run it again."; Read-Host "Press Enter to close" | Out-Null; exit 2 }
    Write-Host "This script needs an administrator. Windows will ask you now."
    $argList = "-NoProfile -ExecutionPolicy Bypass -File `"" + $script:ScriptPath + "`""
    if ($User) { $argList += " -User `"" + $User + "`"" }
    if ($Share) { $argList += " -Share `"" + $Share + "`"" }
    if ($Folder) { $argList += " -Folder `"" + $Folder + "`"" }
    if ($ServerIp) { $argList += " -ServerIp `"" + $ServerIp + "`"" }
    if ($LogFile) { $argList += " -LogFile `"" + $LogFile + "`"" }
    try { Start-Process -FilePath "powershell.exe" -ArgumentList $argList -Verb RunAs }
    catch { Write-Host "[FAILED] The administrator question was not accepted. Run the script again and choose Yes."; Read-Host "Press Enter to close" | Out-Null; exit 2 }
    exit 0
}
$ErrorActionPreference = "Stop"

Write-Host ""
Write-Host "=== Prepare this PC as the NAS for AAM Backup ===" -ForegroundColor Cyan
Write-Log ("Start. Computer " + $script:Computer + ". Log file " + $LogFile)

# ---------- 1. Windows version, SMB2, Server service ----------
$os = Get-WmiObject Win32_OperatingSystem
$verParts = $os.Version.Split(".")
$major = [int]$verParts[0]
$minor = [int]$verParts[1]
Write-Log ("OS " + $os.Caption + " " + $os.Version + " product type " + $os.ProductType)
if ($major -lt 6) {
    Step-Fail ("This is " + $os.Caption + " (version " + $os.Version + "). It has no SMB2. AAM Backup cannot use it as the NAS.") "Use a PC with Windows Server 2008 or newer, or Windows Vista or newer, as the NAS."
    Finish 1
}
if ($os.ProductType -eq 2) {
    Step-Fail "This PC is a domain controller. A domain controller has no local users. This script would make a domain user." "Use another PC as the NAS. Do not use a domain controller."
    Finish 1
}
Step-Ok ("Windows: " + $os.Caption + " (version " + $os.Version + ").")
if ($major -eq 6 -and $minor -eq 0) { Step-Note "This Windows version has SMB 2.0 only. It is allowed. A newer Windows version is better." }

$smb2 = $null
try { $smb2 = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters").SMB2 } catch { }
if ($smb2 -ne $null -and [int]$smb2 -eq 0) {
    Step-Fail "SMB2 is turned off on this PC (registry value SMB2 is 0). AAM Backup cannot connect without SMB2." "Set the registry value SMB2 to 1 in HKLM\SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters, restart this PC and run the script again. Do not turn on SMB1."
} else {
    Step-Ok "SMB2 is on. The script does not change SMB1."
}
try {
    $svc = Get-Service -Name LanmanServer
    if ($svc.Status -ne "Running") { Start-Service -Name LanmanServer; Step-Ok "The Server service was stopped. It is started now." }
    else { Step-Ok "The Server service is running." }
} catch {
    Step-Fail "The Server service does not run. A share cannot work without it." "Start the service named Server (LanmanServer) in Services, then run the script again."
}

# ---------- 2. Questions ----------
Write-Host ""
if (-not $User) {
    if ($SelfTest) { $User = "aambackup" }
    else {
        Say "The account has the Full Name 'AAM Backup'. A space in a login name causes quoting trouble in SMB logins (NAS\AAM Backup)."
        Say "So the login name has no space. Default: aambackup."
        $User = Ask-Value "Login name of the backup user" "aambackup"
    }
}
while (-not (Test-UserName $User)) {
    if ($SelfTest) { Step-Fail "The user name is not valid." "Use 1 to 20 characters: letters, digits, dot, dash or underscore. No spaces."; Finish 1 }
    Write-Host "The login name must have 1 to 20 characters: letters, digits, dot, dash or underscore. It must not have a space, because a space in the login name causes quoting trouble in SMB logins." -ForegroundColor Yellow
    $User = Ask-Value "Login name of the backup user" "aambackup"
}
$reserved = @("administrator", "guest", "system", "users", "administrators", "everyone", "defaultaccount", "krbtgt", "none")
if ($reserved -contains $User.ToLower() -or $User.ToLower() -eq $script:Computer.ToLower()) {
    Step-Fail ("The name '" + $User + "' is a Windows name already. The script must not change it.") "Run the script again and use another name, for example aambackup."
    Finish 1
}
if (-not $Share) {
    if ($SelfTest) { $Share = "aam_backup" } else { $Share = Ask-Value "Name of the shared folder" "aam_backup" }
}
while (-not (Test-ShareName $Share)) {
    if ($SelfTest) { Step-Fail "The share name is not valid." "Use letters, digits, dot, dash or underscore (1 to 80 characters). It must not be a Windows share name such as C$ or ADMIN$."; Finish 1 }
    Write-Host "The share name must have letters, digits, dot, dash or underscore only. It must not be a Windows share name such as C$ or ADMIN$." -ForegroundColor Yellow
    $Share = Ask-Value "Name of the shared folder" "aam_backup"
}
if (-not $Folder) {
    if ($SelfTest) { Step-Fail "No folder is given." "Give the -Folder parameter."; Finish 1 }
    Say "The folder must be new or empty, or one that you already use for AAM Backup. Nothing else must be in it."
    $Folder = Read-Host "Folder to share (for example D:\aam_backup)"
}
$Folder = Norm-Path $Folder
if (-not $ServerIp) {
    if ($SelfTest) { $ServerIp = "LocalSubnet" }
    else {
        Say "The firewall opens port 445 only for the main server. Type the IP address of the main server, or press Enter for LocalSubnet (every PC in this network)."
        $ServerIp = Ask-Value "IP address of the main server" "LocalSubnet"
    }
}
while (-not (Test-ServerIp $ServerIp)) {
    if ($SelfTest) { Step-Fail "The IP address is not valid." "Type an IPv4 address such as 192.168.1.10, or LocalSubnet."; Finish 1 }
    Write-Host "Type an IPv4 address such as 192.168.1.10, or LocalSubnet." -ForegroundColor Yellow
    $ServerIp = Ask-Value "IP address of the main server" "LocalSubnet"
}
Write-Log ("User " + $User + ". Share " + $Share + ". Folder " + $Folder + ". Server IP " + $ServerIp)

# Folder rules
if ($Folder -notmatch '^[A-Za-z]:\\') { Step-Fail "The folder path is not a full local path." "Type a full folder path with a drive letter, for example D:\aam_backup."; Finish 1 }
if ($Folder -match '^[A-Za-z]:\\?$') { Step-Fail "The folder is a drive root." "Use a folder on the drive, for example D:\aam_backup. Do not share a whole drive."; Finish 1 }
if ($Folder -match '[<>|"?*]') { Step-Fail "The folder path has characters that are not allowed." "Use a normal folder path, for example D:\aam_backup."; Finish 1 }
$drive = $null
try { $drive = New-Object System.IO.DriveInfo($Folder.Substring(0, 1)) } catch { }
if ($drive -eq $null -or -not $drive.IsReady -or $drive.DriveType -ne [System.IO.DriveType]::Fixed) {
    Step-Fail "The drive of the folder is not a fixed local disk that is ready." "Use a folder on a fixed disk of this PC."
    Finish 1
}
$lowFolder = $Folder.ToLower()
$systemFolders = @($env:windir, $env:ProgramFiles, ${env:ProgramFiles(x86)}, $env:ProgramData)
foreach ($f in $systemFolders) {
    if (-not $f) { continue }
    $lf = (Norm-Path $f).ToLower()
    if ($lowFolder -eq $lf -or $lowFolder.StartsWith($lf + "\")) {
        Step-Fail ("The folder is in or is a system folder (" + $f + ").") "Use a new folder of its own, for example D:\aam_backup."
        Finish 1
    }
}
if ($lowFolder -eq ($drive.Name.ToLower() + "users")) {
    Step-Fail "The folder is the Users folder." "Use a new folder of its own, for example D:\aam_backup."
    Finish 1
}

# Share that exists already
$shareObj = $null
try { $shareObj = Get-WmiObject Win32_Share -Filter ("Name='" + $Share + "'") } catch { }
$shareSamePath = $false
if ($shareObj -ne $null) {
    if ((Norm-Path $shareObj.Path).ToLower() -ne $lowFolder) {
        Step-Fail ("A share named '" + $Share + "' exists and it points to another folder: " + $shareObj.Path) "Use another share name, or delete that share by hand if you do not need it (net share <name> /delete). The script does not change it."
        Finish 1
    }
    $shareSamePath = $true
}

# Folder content
if (Test-Path -LiteralPath $Folder) {
    if (-not (Get-Item -LiteralPath $Folder -Force).PSIsContainer) { Step-Fail "The folder path is a file." "Use the path of a folder."; Finish 1 }
    $items = @(Get-ChildItem -LiteralPath $Folder -Force)
    if ($items.Count -gt 0 -and -not $shareSamePath) {
        $names = @()
        foreach ($it in ($items | Select-Object -First 5)) { $names += $it.Name }
        Step-Note ("The folder is not empty (" + $items.Count + " items). The first ones: " + ($names -join ", "))
        Say "AAM Backup must have a folder of its own. Other data in it is at risk, and the backup user could change it."
        if (-not (Ask-YesNo "Use this folder anyway?" $false)) {
            Step-Fail "The folder is not empty and it is not used for AAM Backup." "Use a new or empty folder, then run the script again."
            Finish 1
        }
    }
}

# ---------- 3. The user ----------
$userFull = $script:Computer + "\" + $User
$changePw = $false
$userIsNew = $false
$comp = [ADSI]("WinNT://" + $script:Computer + ",computer")
$u = $null
try { $u = [ADSI]("WinNT://" + $script:Computer + "/" + $User + ",user"); $null = $u.Name } catch { $u = $null }
if ($u -ne $null -and $u.psbase.SchemaClassName -ne "User") {
    Step-Fail ("'" + $User + "' is not a user.") "Use another login name."
    Finish 1
}
if ($u -eq $null) { $userIsNew = $true; $changePw = $true }
else {
    $mine = ($u.FullName.Value -eq $script:FullName)
    if (-not $mine) {
        Step-Note ("The user '" + $User + "' exists, and this script did not make it (its Full Name is not 'AAM Backup').")
        if (-not (Ask-YesNo "Use this account for AAM Backup? The script changes its flags." $false)) {
            Step-Fail ("The user '" + $User + "' exists and it is not an AAM Backup account.") "Run the script again and use another login name."
            Finish 1
        }
    }
    if ($SelfTest) { $changePw = [bool]$env:AAM_NAS_SELFTEST_PW }
    else { $changePw = Ask-YesNo ("The user " + $User + " exists. Change the password?") $false }
}

$secure = $null
if ($changePw) {
    if ($SelfTest) {
        $secure = New-Object System.Security.SecureString
        foreach ($ch in $env:AAM_NAS_SELFTEST_PW.ToCharArray()) { $secure.AppendChar($ch) }
        Remove-Item Env:\AAM_NAS_SELFTEST_PW -ErrorAction SilentlyContinue
    } else {
        Say "Now type the password for the backup user. You will type it again in AAM Backup Setup (NAS page). The script does not show, log or save it."
        while ($true) {
            $pw1 = Read-Host -AsSecureString ("Password for '" + $User + "' (10 characters at least)")
            $pw2 = Read-Host -AsSecureString "Type the password again"
            $same = ($pw1.Length -eq $pw2.Length)
            if ($same) {
                $b1 = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($pw1)
                $b2 = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($pw2)
                for ($i = 0; $i -lt $pw1.Length; $i++) {
                    if ([Runtime.InteropServices.Marshal]::ReadInt16($b1, $i * 2) -ne [Runtime.InteropServices.Marshal]::ReadInt16($b2, $i * 2)) { $same = $false }
                }
                [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($b1)
                [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($b2)
            }
            if (-not $same) { Write-Host "The two passwords are not the same. Try again." -ForegroundColor Yellow; continue }
            if ($pw1.Length -lt 10) { Write-Host "The password has less than 10 characters. Use a longer password." -ForegroundColor Yellow; continue }
            $secure = $pw1
            break
        }
    }
    if ($secure.Length -lt 10) { Step-Fail "The password has less than 10 characters." "Use a password of 10 characters or more."; Finish 1 }
}

try {
    if ($userIsNew) { $u = $comp.Create("user", $User) }
    if ($changePw) {
        $bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
        try {
            $plain = [Runtime.InteropServices.Marshal]::PtrToStringAuto($bstr)
            $u.SetPassword($plain)
            $plain = $null
        } finally {
            [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr)
        }
        $secure.Dispose()
    }
    $u.SetInfo()
    $u.FullName = $script:FullName
    $u.Description = "AAM Backup account for the NAS share. Made by nas_prepare_windows.ps1."
    # 0x10000 password never expires, 0x40 user cannot change the password.
    # Clear 0x2 disabled, 0x10 locked out, 0x20 password not required.
    $flags = [int]$u.UserFlags.Value
    $flags = ($flags -bor 0x10000 -bor 0x40) -band (-bnot (0x2 -bor 0x10 -bor 0x20))
    $u.UserFlags = $flags
    $u.SetInfo()
    # A normal local user is a member of the Users group.
    $usersName = (Sid-ToName $script:SidUsers).Split("\")[-1]
    $g = [ADSI]("WinNT://" + $script:Computer + "/" + $usersName + ",group")
    $isMember = $false
    foreach ($m in @($g.psbase.Invoke("Members"))) {
        $mn = $m.GetType().InvokeMember("Name", "GetProperty", $null, $m, $null)
        if ($mn -eq $User) { $isMember = $true }
    }
    if (-not $isMember) { $g.Add($u.psbase.Path) }
    if ($userIsNew) { Step-Ok ("User " + $userFull + " is made. Full Name: AAM Backup. The password never expires. The user cannot change the password.") }
    elseif ($changePw) { Step-Ok ("User " + $userFull + " exists. The password is changed. The flags are checked.") }
    else { Step-Ok ("User " + $userFull + " exists. The password is not changed. The flags are checked.") }
} catch {
    $m = $_.Exception.Message
    if ($_.Exception.InnerException) { $m = $_.Exception.InnerException.Message }
    Step-Fail ("The user could not be made or changed. Windows said: " + $m.Trim()) "Use a password that follows the password rules of this PC (longer, with upper and lower case letters, digits and a symbol), then run the script again."
    Finish 1
}
$sidUser = (New-Object System.Security.Principal.NTAccount($script:Computer, $User)).Translate([System.Security.Principal.SecurityIdentifier]).Value
Write-Log ("User SID " + $sidUser)

# ---------- 4. The folder and its NTFS rights ----------
function Test-FolderAcl($path, $sidUserText) {
    $acl = (Get-Item -LiteralPath $path -Force).GetAccessControl()
    if (-not $acl.AreAccessRulesProtected) { return "The folder still inherits rights from its parent." }
    $seenUser = $false; $seenAdmin = $false; $seenSystem = $false
    foreach ($r in $acl.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier])) {
        $s = $r.IdentityReference.Value
        $rights = [int]$r.FileSystemRights
        if ($r.AccessControlType -ne "Allow") { return ("A deny rule exists for " + $s + ".") }
        if ($s -eq $sidUserText) {
            if (($rights -band 0x1301BF) -ne 0x1301BF) { return "The backup user has less than Modify." }
            if ($rights -band 0x40000) { return "The backup user can change the rights (more than Modify)." }
            $seenUser = $true
        }
        elseif ($s -eq $script:SidAdmins) { $seenAdmin = $true }
        elseif ($s -eq $script:SidSystem) { $seenSystem = $true }
        else { return ("Another account has rights on the folder: " + $s + ".") }
    }
    if (-not ($seenUser -and $seenAdmin -and $seenSystem)) { return "One of the needed rights is missing." }
    return ""
}
try {
    if (-not (Test-Path -LiteralPath $Folder)) { New-Item -ItemType Directory -Path $Folder | Out-Null }
    $icacls = Sys32 "icacls.exe"
    # Grant first, then cut the inheritance, then remove explicit Users, Everyone and Authenticated Users rights.
    $res = Invoke-Native $icacls ('"' + $Folder + '" /grant:r "' + $userFull + ':(OI)(CI)M" "*' + $script:SidAdmins + ':(OI)(CI)F" "*' + $script:SidSystem + ':(OI)(CI)F"')
    if ($res.ExitCode -ne 0) { throw ("icacls grant: " + $res.Output.Trim()) }
    $res = Invoke-Native $icacls ('"' + $Folder + '" /inheritance:r')
    if ($res.ExitCode -ne 0) { throw ("icacls inheritance: " + $res.Output.Trim()) }
    $res = Invoke-Native $icacls ('"' + $Folder + '" /remove:g "*' + $script:SidUsers + '" "*' + $script:SidEveryone + '" "*' + $script:SidAuthUsers + '"')
    if ($res.ExitCode -ne 0) { throw ("icacls remove: " + $res.Output.Trim()) }
    $bad = Test-FolderAcl $Folder $sidUser
    if ($bad) {
        Step-Fail ("The rights on the folder are not as planned: " + $bad) "Remove the other rights by hand (right-click the folder, Properties, Security), or use a new folder, then run the script again."
    } else {
        Step-Ok ("Folder " + $Folder + ": " + $userFull + " has Modify. Administrators and SYSTEM have Full control. No other account has rights.")
    }
} catch {
    Step-Fail ("The folder rights could not be set. " + $_.Exception.Message) "Check that the drive uses NTFS (not FAT) and that you are an administrator. Then run the script again."
    Finish 1
}

# ---------- 5. The share ----------
function Get-ShareAce($name) {
    $sec = Get-WmiObject Win32_LogicalShareSecuritySetting -Filter ("Name='" + $name + "'")
    if ($sec -eq $null) { return $null }
    $r = $sec.GetSecurityDescriptor()
    $out = @()
    if ($r.Descriptor.DACL -ne $null) {
        foreach ($ace in $r.Descriptor.DACL) {
            $out += (New-Object PSObject -Property @{ Sid = $ace.Trustee.SIDString; Mask = [int]$ace.AccessMask; Type = [int]$ace.AceType })
        }
    }
    return ,$out
}
function Test-ShareAcl($name, $sidUserText) {
    $aces = Get-ShareAce $name
    if ($aces -eq $null) { return "The share was not found." }
    if ($aces.Count -ne 1) { return ("The share has " + $aces.Count + " access entries. It must have one.") }
    if ($aces[0].Sid -ne $sidUserText) { return "The share gives access to another account." }
    if ($aces[0].Type -ne 0) { return "The share entry is not an Allow entry." }
    if ($aces[0].Mask -ne $script:ShareChangeMask) { return "The share right is not CHANGE." }
    return ""
}
function Set-ShareAclOnlyUser($name, $sidUserText) {
    $sidObj = New-Object System.Security.Principal.SecurityIdentifier($sidUserText)
    $bytes = New-Object byte[] $sidObj.BinaryLength
    $sidObj.GetBinaryForm($bytes, 0)
    $trustee = ([wmiclass]"Win32_Trustee").CreateInstance()
    $trustee.SID = $bytes
    $ace = ([wmiclass]"Win32_ACE").CreateInstance()
    $ace.AccessMask = $script:ShareChangeMask
    $ace.AceType = 0
    $ace.AceFlags = 0
    $ace.Trustee = $trustee
    $sd = ([wmiclass]"Win32_SecurityDescriptor").CreateInstance()
    $sd.ControlFlags = 4
    $sd.DACL = @($ace)
    $sec = Get-WmiObject Win32_LogicalShareSecuritySetting -Filter ("Name='" + $name + "'") -EnableAllPrivileges
    $r = $sec.SetSecurityDescriptor($sd)
    return $r.ReturnValue
}
try {
    $keep = $false
    if ($shareSamePath) {
        $bad = Test-ShareAcl $Share $sidUser
        if (-not $bad) { $keep = $true; Step-Ok ("Share \\" + $script:Computer + "\" + $Share + " exists, points to this folder and has the right access. It is kept.") }
        else {
            Step-Note ("The share exists, and it is made again because: " + $bad)
            $res = Invoke-Native (Sys32 "net.exe") ('share "' + $Share + '" /delete /y')
            if ($res.ExitCode -ne 0) { throw ("net share delete: " + $res.Output.Trim()) }
        }
    }
    if (-not $keep) {
        $res = Invoke-Native (Sys32 "net.exe") ('share "' + $Share + '=' + $Folder + '" /GRANT:"' + $userFull + '",CHANGE /CACHE:None')
        if ($res.ExitCode -ne 0) { throw ("net share: " + $res.Output.Trim()) }
        $bad = Test-ShareAcl $Share $sidUser
        if ($bad) {
            $rv = Set-ShareAclOnlyUser $Share $sidUser
            if ($rv -ne 0) { throw ("share rights could not be set (code " + $rv + ")") }
            $bad = Test-ShareAcl $Share $sidUser
        }
        if ($bad) { throw $bad }
        Step-Ok ("Folder " + $Folder + " is shared as \\" + $script:Computer + "\" + $Share + ". Only " + $userFull + " has access (CHANGE). Everyone has no right.")
    }
} catch {
    Step-Fail ("The share could not be made as planned. " + $_.Exception.Message) "Delete the share by hand (net share <name> /delete) if it exists, check that you are an administrator, then run the script again."
}

# ---------- 6. Network profile and firewall ----------
$publicNames = @()
$privateCount = 0
try {
    $nlm = [Activator]::CreateInstance([Type]::GetTypeFromCLSID([Guid]"DCB00C01-570F-4A9B-8D69-199FDBA5723B"))
    foreach ($n in $nlm.GetNetworks(1)) {
        $cat = $n.GetCategory()
        if ($cat -eq 0) { $publicNames += $n.GetName() } else { $privateCount++ }
    }
} catch { Write-Log ("Network list not read: " + $_.Exception.Message) }
if ($publicNames.Count -gt 0 -and $SelfTest) {
    Step-Note ("The network is Public. The self test goes on. The firewall rule does not apply to Public.")
} elseif ($publicNames.Count -gt 0) {
    Step-Fail ("The network '" + ($publicNames -join "', '") + "' is Public. File sharing must not be open on a Public network, so the script does not open port 445 for it.") "Change the network to Private. Windows 10 and 11: Settings, Network and Internet, Properties of the connection, Network profile type: Private. Windows 7, 8.1 and Windows Server: open Network and Sharing Center, click the network name, choose Work network or Home network. Then run the script again."
} elseif ($privateCount -gt 0) {
    Step-Ok "The connected network is Private or Domain."
} else {
    Step-Note "No connected network was found. The firewall rule is made anyway."
}
try {
    $netsh = Sys32 "netsh.exe"
    $null = Invoke-Native $netsh ('advfirewall firewall delete rule name="' + $script:RuleName + '"')
    $res = Invoke-Native $netsh ('advfirewall firewall add rule name="' + $script:RuleName + '" dir=in action=allow protocol=TCP localport=445 profile=private,domain remoteip=' + $ServerIp + ' enable=yes')
    if ($res.ExitCode -ne 0) { throw ("netsh: " + $res.Output.Trim()) }
    $fw = New-Object -ComObject HNetCfg.FwPolicy2
    $count = 0; $ruleOk = $false
    foreach ($r in $fw.Rules) {
        if ($r.Name -eq $script:RuleName) {
            $count++
            if ($r.Enabled -and $r.Direction -eq 1 -and $r.Action -eq 1 -and $r.LocalPorts -eq "445" -and $r.Profiles -eq 3) { $ruleOk = $true }
        }
    }
    if ($count -eq 1 -and $ruleOk) {
        Step-Ok ("Firewall rule '" + $script:RuleName + "': TCP 445 in, for " + $ServerIp + ", on Private and Domain networks only (not Public).")
    } else { throw "The rule is not as planned after it was made." }
} catch {
    Step-Fail ("The firewall rule could not be made. " + $_.Exception.Message) "Start the service Windows Firewall (MpsSvc), then run the script again. If another firewall program is in use, open TCP 445 in that program for the main server only."
}

# ---------- 7. Result ----------
Write-Host ""
if ($script:Failed -gt 0) {
    Write-Host ("Not finished: " + $script:Failed + " step(s) failed. Read the fix lines above. Then run the script again. It is safe to run it again.") -ForegroundColor Red
    Finish 1
}
Write-Host "Done. Type this in AAM Backup Setup, on the NAS page:" -ForegroundColor Green
Say ("  NAS Path:      \\" + $script:Computer + "\" + $Share)
Say ("  NAS User:      " + $script:Computer.ToUpper() + "\" + $User)
Write-Host "  NAS Password:  the password you typed"
Write-Host "Then press Test NAS."
Write-Log "NAS Password line: not logged."
Finish 0
