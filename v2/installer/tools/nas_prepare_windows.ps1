# =======================================================================
# Prepare a Windows PC as the NAS for AAM Backup.
# Run it ON THE NAS PC, as administrator:
#   right-click this file > "Run with PowerShell", accept the administrator prompt.
# Parameters (all have a default):
#   -User   the backup user to make       (default aambackup)
#   -Share  the name of the shared folder (default aam_backup)
#   -Folder the folder to share           (asked if you do not give it)
# What it does, and nothing else:
#   1. Sets the active network to Private. File sharing is allowed on Private networks only.
#   2. Adds one firewall rule: SMB (TCP 445) in, on Private networks only. Built-in rules are not changed.
#   3. Makes a local user. You type the password (10 characters at least). The script never saves it.
#   4. Shares the folder. Only this user can change files in it (Modify).
# Then type in AAM Backup Setup (NAS page):
#   NAS Path      \\<this PC>\<share>
#   NAS User      <this PC>\<user>
#   NAS Password  the password you chose
# AAM Backup Setup does not make accounts on the NAS. You do it here, by hand.
# =======================================================================
param(
    [string]$User = "aambackup",
    [string]$Share = "aam_backup",
    [string]$Folder = ""
)
if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    $argList = "-NoProfile -ExecutionPolicy Bypass -File `"$PSCommandPath`" -User `"$User`" -Share `"$Share`""
    if ($Folder) { $argList += " -Folder `"$Folder`"" }
    Start-Process powershell.exe -ArgumentList $argList -Verb RunAs
    exit
}
$ErrorActionPreference = "Stop"

Write-Host ""
Write-Host "=== Prepare this PC as the NAS for AAM Backup ===" -ForegroundColor Cyan

if ($User -notmatch '^[A-Za-z0-9._-]{1,20}$') { Write-Host "The user name must have 1 to 20 letters, digits, dots, dashes or underscores." -ForegroundColor Red; Read-Host "Press Enter to close"; exit 1 }
if ($Share -notmatch '^[A-Za-z0-9._-]{1,80}$') { Write-Host "The share name must have letters, digits, dots, dashes or underscores only." -ForegroundColor Red; Read-Host "Press Enter to close"; exit 1 }
if (-not $Folder) { $Folder = Read-Host "Folder to share (for example D:\aam_backup)" }
if (-not $Folder -or $Folder -notmatch '^[A-Za-z]:\\') { Write-Host "Type a full folder path with a drive letter, for example D:\aam_backup." -ForegroundColor Red; Read-Host "Press Enter to close"; exit 1 }

# 1 + 2: Private network and file sharing for Private only
$profile = Get-NetConnectionProfile | Where-Object { $_.IPv4Connectivity -ne "Disconnected" } | Select-Object -First 1
Set-NetConnectionProfile -InterfaceIndex $profile.InterfaceIndex -NetworkCategory Private
# Our own rule: SMB (TCP 445) in, Private profile only. The built-in "File and Printer Sharing" rules are not changed:
# several of them cover Private AND Public in one rule, so enabling the group would open port 445 on Public networks.
$ruleName = "AAM Backup NAS SMB-In (Private)"
Get-NetFirewallRule -DisplayName $ruleName -ErrorAction SilentlyContinue | Remove-NetFirewallRule
New-NetFirewallRule -DisplayName $ruleName -Direction Inbound -Protocol TCP -LocalPort 445 -Profile Private -Action Allow | Out-Null
Write-Host "[OK] Network '$($profile.Name)' is Private. File sharing is allowed on Private networks only."

# 3: the backup user. The password is typed here and never saved.
$pw1 = Read-Host -AsSecureString "Choose a password for '$User' (10 characters at least)"
$pw2 = Read-Host -AsSecureString "Type it again"
$p1 = [Runtime.InteropServices.Marshal]::PtrToStringAuto([Runtime.InteropServices.Marshal]::SecureStringToBSTR($pw1))
$p2 = [Runtime.InteropServices.Marshal]::PtrToStringAuto([Runtime.InteropServices.Marshal]::SecureStringToBSTR($pw2))
if ($p1 -ne $p2 -or $p1.Length -lt 10) {
    Write-Host "The passwords are not the same, or they have less than 10 characters. Nothing else was changed." -ForegroundColor Red
    Read-Host "Press Enter to close"
    exit 1
}
$p1 = $null; $p2 = $null
[GC]::Collect()
if (Get-LocalUser -Name $User -ErrorAction SilentlyContinue) {
    Set-LocalUser -Name $User -Password $pw1 -PasswordNeverExpires $true
    Write-Host "[OK] User $User existed. The password is changed."
} else {
    New-LocalUser -Name $User -Password $pw1 -PasswordNeverExpires -UserMayNotChangePassword `
        -Description "AAM Backup account" | Out-Null
    Write-Host "[OK] User $User is made."
}

# 4: the shared folder. Only this user can change files in it.
New-Item -ItemType Directory -Force -Path $Folder | Out-Null
icacls $Folder /grant "${env:COMPUTERNAME}\${User}:(OI)(CI)M" | Out-Null
if (-not (Get-SmbShare -Name $Share -ErrorAction SilentlyContinue)) {
    New-SmbShare -Name $Share -Path $Folder -ChangeAccess "${env:COMPUTERNAME}\$User" | Out-Null
}
Write-Host "[OK] $Folder is shared as \\$env:COMPUTERNAME\$Share. $User has Modify."

$ip = (Get-NetIPAddress -AddressFamily IPv4 -InterfaceIndex $profile.InterfaceIndex).IPAddress
Write-Host ""
Write-Host "Done. Type this in AAM Backup Setup, on the NAS page:" -ForegroundColor Green
Write-Host "  NAS Path:      \\$env:COMPUTERNAME\$Share   (or \\$ip\$Share)"
Write-Host "  NAS User:      $env:COMPUTERNAME\$User"
Write-Host "  NAS Password:  the password you typed"
Write-Host "Then press Test NAS."
Read-Host "Press Enter to close"
