# t00_preflight.ps1 - READ-ONLY baseline before any 2.1 trial test (and a quick health read between tests).
# Purpose: record version hashes, service, last runs, doctor, clock, free space.
# Run on the box, elevated. Changes nothing (it only writes an evidence folder). Safe at any time. Detached always
# (-Foreground to watch it live); read the result with t21_status.ps1.
#   powershell -NoProfile -ExecutionPolicy Bypass -File t00_preflight.ps1 [-Tag before_upgrade]
param([string]$Tag = 'baseline', [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $true) { return }
New-T21Evidence -Test "preflight_$Tag" | Out-Null
Write-T21Log "service: $(Get-T21Svc)"
Write-T21Log "aam.exe sha256:      $(Get-T21Hash $T21.Aam)"
Write-T21Log "aam.exe.prev sha256: $(Get-T21Hash ($T21.Aam + '.prev'))"
Write-T21Log "config.toml sha256:  $(Get-T21Hash (Join-Path $T21.Root 'config.toml'))"
Write-T21Log "maintenance.flag:    $(Test-Path (Join-Path $T21.Root 'run\maintenance.flag'))"
$cfg = Get-T21Cfg
Write-T21Log "source=$($cfg.SourcePath) nas=$($cfg.NasPath) bucket=$($cfg.Bucket)/$($cfg.Prefix) listen=$($cfg.Listen)"
Write-T21Log "quiet window now: $(Test-T21Quiet)"
$w = Invoke-T21Native -Exe 'w32tm' -ArgList @('/stripchart', '/computer:time.windows.com', '/samples:3', '/dataonly')
Write-T21Log ("clock check (exit $($w.Exit)): " + ($w.Out -replace "\r?\n", ' | '))
Get-PSDrive -PSProvider FileSystem | ForEach-Object { Write-T21Log ("drive {0}: free {1} GB" -f $_.Name, [math]::Round($_.Free / 1GB, 1)) }
try { Write-T21Log "run active or queued now: $(Test-T21RunActive)" } catch { Write-T21Log "run active: UNKNOWN ($($_.Exception.Message))" }
Save-T21Snapshot -Label $Tag -Doctor | Out-Null
Write-Host "PASS criteria: service Running; no RUNNING/QUEUED row; doctor has no new FAIL versus the last night; clock offset under 1 minute; box not in the quiet window. Evidence: $global:T21Ev"
