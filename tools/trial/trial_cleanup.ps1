# trial_cleanup.ps1 - take a finished trial's lab instances OUT OF SERVICE without deleting any data or evidence.
# What it does, per lab instance of the trial: `aam --lab-file <file> uninstall` (keep-data: it removes the lab
# service and the lab watchdog task, nothing else). What it NEVER does: --purge, Remove-Item on home, source,
# destinations, restored data, run logs or evidence. Lab data folders stay for later study.
# It refuses any service whose name does not start with AamLab_.
#   .\trial_cleanup.ps1 -Trial adopt [-Suffix _a]      (shows what it would do)
#   .\trial_cleanup.ps1 -Trial adopt [-Suffix _a] -Go  (does it)
param(
    [Parameter(Mandatory)][ValidateSet('restore', 'adopt')][string]$Trial,
    [string]$Suffix = '', [string]$LabTop = 'C:\aam_lab', [switch]$Go
)
$ErrorActionPreference = 'Stop'
$base = [IO.Path]::Combine($LabTop, "aam_lab_trial_$Trial$Suffix")
if (-not (Test-Path $base)) { throw "no such trial folder: $base" }
if (Test-Path (Join-Path $base 'launcher\launcher.pid')) {
    $p = [int](Get-Content (Join-Path $base 'launcher\launcher.pid') | Select-Object -First 1)
    if (Get-Process -Id $p -ErrorAction SilentlyContinue | Where-Object { $_.ProcessName -like 'powershell*' }) { throw "the trial is still running (pid $p): stop it first" }
}
foreach ($d in Get-ChildItem -LiteralPath $base -Directory) {
    $lab = Join-Path $d.FullName 'lab.toml'
    $aam = Join-Path $d.FullName 'bin\aam.exe'
    if (-not (Test-Path $lab) -or -not (Test-Path $aam)) { continue }
    $svc = ''
    foreach ($l in Get-Content $lab) { if ($l -match '^service_name = "(.+)"$') { $svc = $Matches[1] } }
    if ($svc -notlike 'AamLab_*') { Write-Host "SKIP $($d.Name): service '$svc' is not a lab service"; continue }
    $s = Get-Service -Name $svc -ErrorAction SilentlyContinue
    if (-not $s) { Write-Host "$($d.Name): service $svc is already gone"; continue }
    Write-Host "$($d.Name): would run  aam.exe --lab-file $lab uninstall   (keep-data; service $svc, task ${svc}_wd)"
    if ($Go) {
        $env:AAM_LAB_FILE = $lab
        & $aam --lab-file $lab uninstall
        Write-Host "  exit $LASTEXITCODE"
        Remove-Item Env:\AAM_LAB_FILE
    }
}
Write-Host 'Data, destinations, restored folders, C:\Restored logs and evidence are untouched. Lab NAS folders (aam_lab_trial_*) stay on the share.'
