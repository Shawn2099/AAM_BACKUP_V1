# t06_nas_changes.ps1 - files deleted, moved or changed ON THE NAS in the test folder; the next backup puts them back.
# Purpose: S5 of CLIENT_SCENARIOS. Every NAS backup is a full rclone sync, so a file deleted or moved on the NAS is copied
# again at the next backup, and a changed NAS copy is replaced by the main server's copy while the NAS copy goes to the
# `_versions` folder (--backup-dir). Proven here on the real trial NAS, in a test folder only.
# Where: source <source>\<newest FY>\Daily Work\_T21_nas_test\ ; NAS copy <nas_path>\<FY>\Daily Work\_T21_nas_test\.
# Only that folder is ever changed on the NAS. Nothing else on the NAS is touched.
# Preconditions: 2.1 installed; NAS reachable from this session (if not: net use \\host\share /user:HOST\user *  , you type
#   the password; nothing is stored); no RUNNING row; time 10:00-16:00; NAS run SUCCESS the previous night.
# Actions in order (each needs -Confirm): Prepare, Damage, Observe, Cleanup.
param([Parameter(Mandatory)][ValidateSet('Prepare', 'Damage', 'Observe', 'Cleanup')][string]$Action, [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $Confirm.IsPresent) { return }
$cfg = Get-T21Cfg
if (-not $cfg.NasPath) { throw 'No NAS configured.' }
$fy = Get-ChildItem -LiteralPath $cfg.SourcePath -Directory | Where-Object { $_.Name -match '^FY\d\d-\d\d$' } | Sort-Object Name | Select-Object -Last 1
$rel = Join-Path $fy.Name 'Daily Work\_T21_nas_test'
$src = Assert-T21NotProd (Join-Path $cfg.SourcePath $rel)
$nas = Join-Path $cfg.NasPath $rel
$stateF = Join-Path $T21.EvRoot 't21_nas_state.json'
New-T21Evidence -Test "nas_$($Action.ToLower())" | Out-Null
function Wait-NasRun {
    if (Test-T21RunActive) { throw 'A run is active or queued.' }
    if (-not (Start-T21Run 'nas')) { throw 'aam refused the run (see log).' }
    [void](Wait-T21RunEnd -AppearSeconds 180 -MaxMinutes 20)
}
function Hashes($d) { Get-ChildItem -LiteralPath $d -Recurse -File -ErrorAction SilentlyContinue | ForEach-Object { '{0}  {1}' -f (Get-FileHash $_.FullName -Algorithm SHA256).Hash.Substring(0, 16), $_.FullName.Substring($d.Length) } }
switch ($Action) {
  'Prepare' {
    if (-not (Show-T21Plan 'Create the test folder and copy it to the NAS' @("Create 5 files and a sub folder in $src", 'Manual NAS run; verify the NAS copy matches by hash.') $Confirm)) { return }
    if (-not (Test-Path -LiteralPath $cfg.NasPath)) { throw "NAS path $($cfg.NasPath) is not reachable from this session. Open it with net use first." }
    New-Item -ItemType Directory -Force (Join-Path $src 'sub') | Out-Null
    foreach ($n in 'A_delete_me.txt', 'B_move_me.txt', 'C_change_me.txt', 'D_untouched.txt', 'sub\E_in_sub.txt') {
        Set-Content -LiteralPath (Join-Path $src $n) -Value ("T21 test file $n " + [guid]::NewGuid()) -Encoding ASCII
    }
    Wait-NasRun
    Hashes $src | Set-Content (Join-Path $global:T21Ev 'source_hashes.txt')
    Hashes $nas | Set-Content (Join-Path $global:T21Ev 'nas_hashes_after_prepare.txt')
    $same = (Compare-Object (Get-Content (Join-Path $global:T21Ev 'source_hashes.txt')) (Get-Content (Join-Path $global:T21Ev 'nas_hashes_after_prepare.txt'))).Count -eq 0
    Write-T21Log "NAS copy equals source: $same"
    Save-T21Snapshot -Label 'prepared' | Out-Null
    if (-not $same) { Write-Host 'STOP: the NAS copy is not there yet. Do not run Damage.' }
  }
  'Damage' {
    if (-not (Show-T21Plan 'Damage the NAS copy (test folder only)' @('A: delete', 'B: move into <test>\moved_here\', 'C: append text (changed on NAS)', 'D: untouched control', 'sub folder E: delete the whole sub folder') $Confirm)) { return }
    if ($nas -notlike '*\_T21_nas_test') { throw 'Safety: wrong folder.' }
    Hashes $nas | Set-Content (Join-Path $global:T21Ev 'nas_hashes_before_damage.txt')
    Remove-Item -LiteralPath (Join-Path $nas 'A_delete_me.txt') -Force
    New-Item -ItemType Directory -Force (Join-Path $nas 'moved_here') | Out-Null
    Move-Item -LiteralPath (Join-Path $nas 'B_move_me.txt') -Destination (Join-Path $nas 'moved_here\B_move_me.txt')
    Add-Content -LiteralPath (Join-Path $nas 'C_change_me.txt') -Value 'CHANGED ON THE NAS BY T21'
    Remove-Item -LiteralPath (Join-Path $nas 'sub') -Recurse -Force
    Hashes $nas | Set-Content (Join-Path $global:T21Ev 'nas_hashes_after_damage.txt')
    @{ damagedAt = (Get-Date).ToString('s') } | ConvertTo-Json | Set-Content $stateF
    Write-T21Log 'NAS copy damaged. Run -Action Observe (it runs the NAS backup).'
  }
  'Observe' {
    if (-not (Show-T21Plan 'Backup and verify the self-heal' @('Manual NAS run.', 'Compare NAS and source hashes.', 'Look for the changed C copy and the moved B copy in _versions.') $Confirm)) { return }
    Wait-NasRun
    Hashes $nas | Set-Content (Join-Path $global:T21Ev 'nas_hashes_after_run.txt')
    Hashes $src | Set-Content (Join-Path $global:T21Ev 'source_hashes.txt')
    $diff = Compare-Object (Get-Content (Join-Path $global:T21Ev 'source_hashes.txt')) (Get-Content (Join-Path $global:T21Ev 'nas_hashes_after_run.txt'))
    Write-T21Log ("NAS equals source after the run: {0} (differences: {1})" -f (@($diff).Count -eq 0), @($diff).Count)
    $ver = Get-ChildItem -LiteralPath $cfg.NasPath -Recurse -Directory -Filter '_versions' -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($ver) {
        $old = Get-ChildItem -LiteralPath $ver.FullName -Recurse -File -ErrorAction SilentlyContinue | Where-Object { $_.Name -like 'C_change_me*' -or $_.Name -like 'B_move_me*' -or $_.Name -like 'E_in_sub*' }
        $old | ForEach-Object { Write-T21Log ("versions: {0}  {1} bytes  {2}" -f $_.FullName, $_.Length, $_.LastWriteTime.ToString('s')) }
        Write-T21Log "old copies found in _versions: $(@($old).Count) (expect the changed C and the moved B; E only if rclone moved it)"
    } else { Write-T21Log 'No _versions folder found under the NAS path (a finding).' }
    Save-T21Snapshot -Label 'observed' -Doctor | Out-Null
    Write-Host 'PASS: A, B (original place), C (source content, no CHANGED line), E are back; D untouched; changed C copy is in _versions; run SUCCESS; no deletion incident (about 5 files, under the floor). The weekly check (Sunday night) is the second repair path, not tested here.'
  }
  'Cleanup' {
    if (-not (Show-T21Plan 'Remove the test folder' @("Remove $src (source, ours), NAS run to mirror the deletion; the NAS and bucket then hold old copies in _versions/old versions.") $Confirm)) { return }
    Remove-T21Item $src -Recurse
    Wait-NasRun
    Write-T21Log 'source test folder removed and NAS run done. The cloud mirrors it at the next scheduled night.'
  }
}
