<#
Prepares the wizard rehearsal of 2.1 plan 5.4 inside a THROWAWAY VM. It never starts the installer: it stages the
inputs, checks the machine is fit, and writes the walk-through sheet (results-<time>.txt) for the person at the screen.

  .\prepare_rehearsal.ps1 -Installer C:\aam_stage\AAMBackupSetup-2.1.0.exe -Hash <sha256> [-StageDir C:\aam_stage]

Refuses to run on the dev PC (AAM_DEV_PC=1, a git checkout, or the C:\Users\malliath profile), the trial box or any machine that already has an AAM Backup install (it would turn the first
install into an upgrade and show no pages). Values are placeholders; no secret is written anywhere.
Scenario list and expected results: docs/WIZARD_REHEARSAL.md, section 6.
#>
param(
    [Parameter(Mandatory = $true)][string]$Installer,
    [Parameter(Mandatory = $true)][string]$Hash,
    [string]$StageDir = "C:\aam_stage"
)
$ErrorActionPreference = "Stop"

$refuse = @()
if ($env:COMPUTERNAME -match "innoviztawinserver2016") { $refuse += "this is the trial box" }
if (Test-Path "C:\AAMBackup") { $refuse += "C:\AAMBackup exists (production)" }
if (Test-Path (Join-Path $env:ProgramData "AAM\config.toml")) { $refuse += "an AAM Backup install is already here (config.toml)" }
if (Get-Service -Name AamBackup -ErrorAction SilentlyContinue) { $refuse += "the AamBackup service exists" }
# Dev PC marker: AAM_DEV_PC=1 in the environment, this script runs from a git checkout, or the user profile is C:\Users\malliath.
if (($env:AAM_DEV_PC -eq "1") -or (Test-Path (Join-Path $PSScriptRoot "..\..\.git")) -or ($env:USERPROFILE -like "C:\Users\malliath*")) { $refuse += "this looks like the dev PC" }
if ($refuse) { throw "Not a rehearsal machine: $($refuse -join '; '). Use a clean VM." }

if (-not (Test-Path $Installer)) { throw "Installer not found: $Installer" }
$got = (Get-FileHash $Installer -Algorithm SHA256).Hash
if ($got -ne $Hash.ToUpper()) { throw "SHA256 differs: got $got, expected $($Hash.ToUpper())" }
Unblock-File $Installer

New-Item -ItemType Directory -Force -Path $StageDir | Out-Null
# A small two-year source: two FY folders with a few files each.
foreach ($fy in "FY 26-27", "FY 27-28") {
    $d = Join-Path $StageDir "source\$fy\Clients"
    New-Item -ItemType Directory -Force -Path $d | Out-Null
    1..3 | ForEach-Object { Set-Content -Path (Join-Path $d "file$_.txt") -Value "rehearsal $fy $_" }
}
# The NAS stand-in: a local folder to share as \\<this VM>\aam_nas (the VM is a second machine for the NAS test).
New-Item -ItemType Directory -Force -Path (Join-Path $StageDir "nas_share") | Out-Null

$sheet = Join-Path $StageDir ("results-" + (Get-Date -Format "yyyyMMdd-HHmmss") + ".txt")
@"
AAM Backup 2.1 wizard rehearsal sheet. Installer: $Installer  SHA256: $got
Machine: $env:COMPUTERNAME   Staged: $StageDir
Source folder for the Source page: $StageDir\source        Test NAS share folder: $StageDir\nas_share
Needed from the owner, typed by hand at the screen (never written here): test bucket and prefix, key file copy at
$StageDir\gcs-key.json, Gmail test account and app password, a second machine acting as the NAS.

For each line write PASS or FAIL and a note. Plan and expected results: docs/WIZARD_REHEARSAL.md section 6.

A  First install, everything good
   A1 check page shows 8 rows, no FAIL                          :
   A2 Test cloud: Passed                                        :
   A3 Send trial mail: Passed (mail arrived)                    :
   A4 Test NAS: Passed                                          :
   A5 Test wake-up: NAS switched off first, Passed, seconds shown, progress bar moves, Cancel stops the wait only :
   A6 Test shutdown: button off until BOTH boxes ticked; warning shown; Passed; later pages still work :
   A7 report page and the saved install-report file are identical, and list every test + What to do next :
   A8 answers folder gone from %TEMP%\is-*\aam-answers (and from {tmp} listing)  :
B  Each Skip: press Skip on all five; report says NOT TESTED (skipped); What to do next names each :
C  Wrong NAS password: Test NAS Failed with the plain message; Next still allowed; report says FAILED, continued :
D  Wrong bucket name: Test cloud Failed (bucket not found); report says FAILED, continued :
E  Check page blocks: occupy port 8443 (listener), press Next -> refused; free it, Check again -> passes :
F  Values changed after a test: edit the NAS path after Test NAS -> result becomes "values changed"; report agrees :
G  Upgrade from the 2.0.3 setup: install 2.0.3 first, then run this exe: only the check page shows (port row N/A), no other pages, settings kept :
H  Uninstall (keep data), then run the exe again: Earlier-settings page, then check page, service back, history there :
I  Silent install: AAMBackupSetup.exe /VERYSILENT /ANSWERS=<file>: no pages, report says checks not run, service runs :
J  ExtractTemporaryFile works: during the check page, %TEMP%\is-*\aam.exe and rclone.exe sit side by side :
K  Wizard height: no control cut off on Key, Recipients, NAS and Wake-up pages at 100% and 150% display scaling :
"@ | Set-Content -Path $sheet -Encoding UTF8
"Staged. Fill in: $sheet"
"The installer was NOT started. Start it yourself, as administrator, in this VM."
