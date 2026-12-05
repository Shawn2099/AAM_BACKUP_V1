# t04_small_disk.ps1 - small full disk: a small VHDX holds a local SMB share that becomes the NAS destination for the
# test; the disk is filled below the 5 GiB free-space floor (AAM-DST-11), the fault is observed, space is freed, the
# next run recovers. The system drive and the real NAS are never filled.
# Why this form: it tests the real guard (the NAS refusal under 5 GiB free) on real SMB without touching C: or the
# dev-PC NAS. A full SOURCE or program-data volume is not played here (would need C: or the data drive): it stays UNIT-only.
# Preconditions: 2.1 installed, last night clean, no RUNNING row; host folder on a NON-system drive with 14 GB free;
#   time 10:00-14:00 so the restore is done before 18:00; owner knows the NAS destination is repointed during the test.
# Actions in order (each needs -Confirm; plan printed without it):
#   Create   VHDX 8 GB (expandable) at <TestRoot>\disk\t21small.vhdx, drive letter, local user t21nas (random password,
#            memory only), SMB share t21_small on V:\nasdest. Saves state in C:\aam_trial_evidence\t21_disk_state.json.
#   Repoint  saves config.toml + secrets.dpapi to C:\ProgramData\AAM\trial21_backup, stops the service, sets [nas] path and
#            username to the local share, stores the nas password (stdin), starts the service.
#   Run1     manual NAS backup with ample space: expect SUCCESS (and a first run on a clean destination).
#   Fill     leaves about 3 GB free on the VHDX (below the 5 GiB floor).
#   Run2     manual NAS backup: expect refused AAM-DST-11 for NAS only; cloud unaffected; one mail; nothing deleted.
#   Free     removes the filler; Run3 = same Run action again: expect SUCCESS (self-heal after the space returns).
#   Restore  stops the service, puts the saved config and secrets back, starts it, compares hashes to the saved ones.
#   Destroy  removes share, user, detaches and deletes the VHDX (only objects this script created).
param([Parameter(Mandatory)][ValidateSet('Create', 'Repoint', 'Run', 'Fill', 'Free', 'Restore', 'Destroy')][string]$Action,
      [string]$Letter = 'V', [string]$HostDir = '', [switch]$Confirm)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
if (-not $HostDir) { $HostDir = Join-Path $T21.TestRoot 'disk' }
$HostDir = Assert-T21NotProd $HostDir
if ($HostDir -match '^(?i)C:') { throw 'Refused: the host folder must not be on the system drive.' }
$stateF = Join-Path $T21.EvRoot 't21_disk_state.json'
$bk = Join-Path $T21.Root 'trial21_backup'
$vhd = Join-Path $HostDir 't21small.vhdx'
$user = 't21nas'; $share = 't21_small'
New-T21Evidence -Test "disk_$($Action.ToLower())" | Out-Null
function Get-State { if (Test-Path $stateF) { Get-Content $stateF -Raw | ConvertFrom-Json } else { $null } }
function Save-State($o) { $o | ConvertTo-Json | Set-Content $stateF -Encoding ASCII }
function Wait-Run {
    param([string]$Target)
    & $T21.Aam run backup --target $Target 2>&1 | Tee-Object (Join-Path $global:T21Ev "run_$Target.txt")
    $end = (Get-Date).AddMinutes(12); Start-Sleep 70
    while ((Get-Date) -lt $end) { if (-not (Test-T21RunActive)) { break }; Start-Sleep 20 }
}
switch ($Action) {
  'Create' {
    if (-not (Show-T21Plan 'Create the small VHDX and the local share' @("VHDX $vhd 8 GB as ${Letter}:", "local user $user (random password, in memory)", "SMB share $share on ${Letter}:\nasdest") $Confirm)) { return }
    if (Test-Path "${Letter}:\") { throw "Drive letter $Letter is in use." }
    $free = (Get-PSDrive -Name $HostDir.Substring(0, 1)).Free / 1GB
    if ($free -lt 14) { throw "Host drive has only $([math]::Round($free,1)) GB free (14 needed)." }
    New-Item -ItemType Directory -Force $HostDir | Out-Null
    $dp = Join-Path $global:T21Ev 'diskpart_create.txt'
    @("create vdisk file=`"$vhd`" maximum=8192 type=expandable", 'attach vdisk', 'create partition primary', 'format fs=ntfs quick label=T21SMALL', "assign letter=$Letter") | Set-Content $dp -Encoding ASCII
    & diskpart /s $dp | Tee-Object (Join-Path $global:T21Ev 'diskpart_out.txt')
    New-Item -ItemType Directory -Force "${Letter}:\nasdest" | Out-Null
    $pw = -join ((48..57) + (65..90) + (97..122) | Get-Random -Count 24 | ForEach-Object { [char]$_ }) + 'a1!'
    $sp = ConvertTo-SecureString $pw -AsPlainText -Force
    if (-not (Get-LocalUser -Name $user -ErrorAction SilentlyContinue)) { New-LocalUser -Name $user -Password $sp -PasswordNeverExpires -Description 'AAM trial 2.1 disk test (temporary)' | Out-Null }
    New-SmbShare -Name $share -Path "${Letter}:\nasdest" -FullAccess "$env:COMPUTERNAME\$user" | Out-Null
    & icacls "${Letter}:\nasdest" /grant "${user}:(OI)(CI)F" | Out-Null
    # The password is kept only in a DPAPI-protected user file for the Repoint step, then removed.
    $protected = ConvertFrom-SecureString $sp
    Save-State @{ letter = $Letter; vhd = $vhd; share = $share; user = $user; pwProtected = $protected; created = (Get-Date).ToString('s') }
    Write-T21Log "created. share \\$env:COMPUTERNAME\$share ; state $stateF"
  }
  'Repoint' {
    if (-not (Show-T21Plan 'Point the NAS destination at the test share' @('Save config.toml and secrets.dpapi to trial21_backup with their hashes.', 'Stop service; edit [nas] path and username only; set nas_password by stdin; start service.') $Confirm)) { return }
    $st = Get-State; if (-not $st) { throw 'Run -Action Create first.' }
    if (Test-T21RunActive) { throw 'A run is active.' }
    New-Item -ItemType Directory -Force $bk | Out-Null
    & icacls $bk /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' | Out-Null
    $cfgP = Join-Path $T21.Root 'config.toml'; $secP = Join-Path $T21.Root 'secrets.dpapi'
    $stamp = Get-Date -Format 'yyyyMMdd_HHmmss'
    Copy-Item $cfgP (Join-Path $bk "config.toml.disk_$stamp"); Copy-Item $secP (Join-Path $bk "secrets.dpapi.disk_$stamp")
    $st | Add-Member -NotePropertyName origConfigHash -NotePropertyValue (Get-T21Hash $cfgP) -Force
    $st | Add-Member -NotePropertyName origSecretsHash -NotePropertyValue (Get-T21Hash $secP) -Force
    $st | Add-Member -NotePropertyName backupStamp -NotePropertyValue $stamp -Force
    Save-State $st
    Stop-Service $T21.Service -Force; Wait-T21Svc 'Stopped' 120 | Out-Null
    $t = Get-Content $cfgP -Raw
    $newPath = '\\' + $env:COMPUTERNAME + '\' + $st.share + '\box'
    $t = [regex]::Replace($t, "(?ms)(^\[nas\]\s*.*?^path\s*=\s*)('[^']*'|`"[^`"]*`")", { param($m) $m.Groups[1].Value + "'" + $newPath + "'" })
    $t = [regex]::Replace($t, "(?ms)(^\[nas\]\s*.*?^username\s*=\s*)('[^']*'|`"[^`"]*`")", { param($m) $m.Groups[1].Value + "'" + $env:COMPUTERNAME + '\' + $st.user + "'" })
    [IO.File]::WriteAllText($cfgP, $t, (New-Object Text.UTF8Encoding($false)))
    $sp = ConvertTo-SecureString $st.pwProtected
    Invoke-T21SetSecret -Name 'nas_password' -Value $sp
    Start-Service $T21.Service; Wait-T21Svc 'Running' 120 | Out-Null
    Write-T21Log "service $(Get-T21Svc); NAS now $newPath"
    Save-T21Snapshot -Label 'repointed' -Doctor | Out-Null
  }
  'Run' {
    if (-not (Show-T21Plan 'Manual NAS backup and read the result' @('aam run backup --target nas, wait up to 12 minutes, snapshot (runs, incidents, mail).') $Confirm)) { return }
    Wait-Run 'nas'
    Save-T21Snapshot -Label 'after_run' -Doctor | Out-Null
    Write-Host 'OBSERVE: run row state; incident code (expect AAM-DST-11 only after Fill); mail received; if BLOCKED with a target-identity code, record it and use: aam decide adopt_target --target nas (type ADOPT), then Run again.'
  }
  'Fill' {
    if (-not (Show-T21Plan 'Fill the VHDX to about 3 GB free' @('fsutil file createnew in ' + $Letter + ':\_T21_filler\fill.bin') $Confirm)) { return }
    $st = Get-State; if (-not $st) { throw 'No state.' }
    $L = $st.letter; $freeB = (Get-PSDrive -Name $L).Free
    $fill = [int64]($freeB - 3GB)
    if ($fill -le 0) { throw 'Already under 3 GB free.' }
    New-Item -ItemType Directory -Force "${L}:\_T21_filler" | Out-Null
    & fsutil file createnew "${L}:\_T21_filler\fill.bin" $fill | Out-Null
    Write-T21Log ("filler {0:N1} GB; free now {1:N2} GB" -f ($fill / 1GB), ((Get-PSDrive -Name $L).Free / 1GB))
  }
  'Free' {
    if (-not (Show-T21Plan 'Free the space' @('Remove the filler folder (a _T21_ folder, ours).') $Confirm)) { return }
    $st = Get-State; Remove-T21Item "$($st.letter):\_T21_filler" -Recurse
    Write-T21Log ("free now {0:N2} GB. Now run -Action Run again: expect SUCCESS without any other action." -f ((Get-PSDrive -Name $st.letter).Free / 1GB))
  }
  'Restore' {
    if (-not (Show-T21Plan 'Restore the original NAS destination' @('Stop service, copy back the saved config.toml and secrets.dpapi, start service, compare hashes.') $Confirm)) { return }
    $st = Get-State; if (-not $st.backupStamp) { throw 'No saved config in the state file.' }
    Stop-Service $T21.Service -Force; Wait-T21Svc 'Stopped' 120 | Out-Null
    Copy-Item (Join-Path $bk "config.toml.disk_$($st.backupStamp)") (Join-Path $T21.Root 'config.toml') -Force
    Copy-Item (Join-Path $bk "secrets.dpapi.disk_$($st.backupStamp)") (Join-Path $T21.Root 'secrets.dpapi') -Force
    Start-Service $T21.Service; Wait-T21Svc 'Running' 120 | Out-Null
    Write-T21Log "config hash restored: $((Get-T21Hash (Join-Path $T21.Root 'config.toml')) -eq $st.origConfigHash); secrets hash restored: $((Get-T21Hash (Join-Path $T21.Root 'secrets.dpapi')) -eq $st.origSecretsHash)"
    Save-T21Snapshot -Label 'restored' -Doctor | Out-Null
    Write-Host 'Then run t00_preflight.ps1 and one manual NAS run against the ORIGINAL NAS (expect SUCCESS) before leaving the test.'
  }
  'Destroy' {
    if (-not (Show-T21Plan 'Remove the test objects' @('Remove share, local user t21nas, detach and delete the VHDX.') $Confirm)) { return }
    $st = Get-State; if (-not $st) { throw 'No state.' }
    if ((Get-T21Cfg).NasPath -like "*$($st.share)*") { throw 'The service still points at the test share. Run -Action Restore first.' }
    Remove-SmbShare -Name $st.share -Force -ErrorAction SilentlyContinue
    Remove-LocalUser -Name $st.user -ErrorAction SilentlyContinue
    $dp = Join-Path $global:T21Ev 'diskpart_detach.txt'
    @("select vdisk file=`"$($st.vhd)`"", 'detach vdisk') | Set-Content $dp -Encoding ASCII
    & diskpart /s $dp | Out-Null
    Remove-T21Item $st.vhd
    Write-T21Log 'test objects removed.'
  }
}
