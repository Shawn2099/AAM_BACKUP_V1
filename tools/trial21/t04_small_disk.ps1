# t04_small_disk.ps1 - small full disk: a small VHDX holds a local SMB share that becomes the NAS destination for the
# test; the disk is filled below the 5 GiB free-space floor (AAM-DST-11), the fault is observed, space is freed, the
# next run recovers. The system drive and the real NAS are never filled.
# Why this form: it tests the real guard (the NAS refusal under 5 GiB free) on real SMB without touching C: or the
# dev-PC NAS. A full SOURCE or program-data volume is not played here (would need C: or the data drive): UNIT-only.
# Preconditions: 2.1 installed, last night clean, no RUNNING/QUEUED row; host folder on a NON-system drive with 14 GB free;
#   start 13:30 or earlier so the restore is done before 17:30; owner knows the NAS destination is repointed meanwhile.
# Actions in order (each needs -Confirm; plan printed without it; each acting call detaches, read it with t21_status.ps1):
#   Create   VHDX 8 GB (expandable) at <TestRoot>\disk\t21small.vhdx, drive letter, local user t21nas (random password,
#            held only DPAPI-protected in <TestRoot>\disk_state\, removed by Destroy), SMB share t21_small on V:\nasdest.
#   Repoint  saves config.toml + secrets.dpapi to C:\ProgramData\AAM\trial21_backup\disk (refused while an unconsumed
#            copy exists), then, with the nas password decrypted FIRST, stops the service, sets [nas] path and username
#            to the local share, stores the nas password (stdin) and starts the service (in a finally block).
#   Run      manual NAS backup (Run1 ample space: SUCCESS; after Fill: refused AAM-DST-11; after Free: SUCCESS again).
#   Fill     leaves about 3 GB free on the VHDX (below the 5 GiB floor).
#   Free     removes the filler; then Run again: expect SUCCESS (self-heal after the space returns).
#   Restore  stops the service, puts the saved config and secrets back (finally: start), compares hashes, marks the copy used.
#   Destroy  removes share, user, detaches and deletes the VHDX (only objects this script created).
param([Parameter(Mandatory)][ValidateSet('Create', 'Repoint', 'Run', 'Fill', 'Free', 'Restore', 'Destroy')][string]$Action,
      [string]$Letter = 'V', [string]$HostDir = '', [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
if ($Action -notin 'Restore', 'Destroy', 'Free') { Assert-T21NotQuiet }   # undo actions are allowed in the quiet window
if (-not $HostDir) { $HostDir = Join-Path $T21.TestRoot 'disk' }
$HostDir = Assert-T21NotProd $HostDir
if ($HostDir -match '^(?i)C:') { throw 'Refused: the host folder must not be on the system drive.' }
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $Confirm.IsPresent) { return }
$stateDir = Join-Path $T21.TestRoot 'disk_state'      # holds the DPAPI-protected test-user password, NOT the evidence folder
$stateF = Join-Path $stateDir 't21_disk_state.json'
$vhd = Join-Path $HostDir 't21small.vhdx'
$user = 't21nas'; $share = 't21_small'
New-T21Evidence -Test "disk_$($Action.ToLower())" | Out-Null
function Get-State { if (Test-Path $stateF) { Get-Content $stateF -Raw | ConvertFrom-Json } else { $null } }
function Save-State($o) { New-Item -ItemType Directory -Force $stateDir | Out-Null; $o | ConvertTo-Json | Set-Content $stateF -Encoding ASCII }
function Invoke-Dp { param([string]$File, [string[]]$Lines) $Lines | Set-Content $File -Encoding ASCII; $r = Invoke-T21Native -Exe 'diskpart.exe' -ArgList @('/s', $File); $r.Out | Add-Content (Join-Path $global:T21Ev 'diskpart_out.txt'); if ($r.Exit -ne 0) { throw "diskpart exit $($r.Exit): $($r.Out)" } }
function Get-Pending { param([string]$Dir) Get-ChildItem $Dir -Filter 'config.toml.disk_*' -ErrorAction SilentlyContinue | Where-Object { $_.Extension -ne '.consumed' } }
switch ($Action) {
  'Create' {
    if (-not (Show-T21Plan 'Create the small VHDX and the local share' @("VHDX $vhd 8 GB as ${Letter}:", "local user $user (random password, DPAPI-protected in $stateDir)", "SMB share $share on ${Letter}:\nasdest") $Confirm)) { return }
    if (Get-State) { throw "State file $stateF exists: a disk test is already created. Run Destroy first." }
    if (Test-Path "${Letter}:\") { throw "Drive letter $Letter is in use." }
    $free = (Get-PSDrive -Name $HostDir.Substring(0, 1)).Free / 1GB
    if ($free -lt 14) { throw "Host drive has only $([math]::Round($free,1)) GB free (14 needed)." }
    New-Item -ItemType Directory -Force $HostDir | Out-Null
    Invoke-Dp (Join-Path $global:T21Ev 'diskpart_create.txt') @("create vdisk file=`"$vhd`" maximum=8192 type=expandable", 'attach vdisk', 'create partition primary', 'format fs=ntfs quick label=T21SMALL', "assign letter=$Letter")
    New-Item -ItemType Directory -Force "${Letter}:\nasdest" | Out-Null
    $pw = -join ((48..57) + (65..90) + (97..122) | Get-Random -Count 24 | ForEach-Object { [char]$_ }) + 'a1!'
    $sp = ConvertTo-SecureString $pw -AsPlainText -Force; $pw = $null
    if (-not (Get-LocalUser -Name $user -ErrorAction SilentlyContinue)) { New-LocalUser -Name $user -Password $sp -PasswordNeverExpires -Description 'AAM trial 2.1 disk test (temporary)' | Out-Null }
    New-SmbShare -Name $share -Path "${Letter}:\nasdest" -FullAccess "$env:COMPUTERNAME\$user" | Out-Null
    [void](Invoke-T21Native -Exe 'icacls.exe' -ArgList @("${Letter}:\nasdest", '/grant', "${user}:(OI)(CI)F"))
    Save-State @{ letter = $Letter; vhd = $vhd; share = $share; user = $user; pwProtected = (ConvertFrom-SecureString $sp); created = (Get-Date).ToString('s') }
    Write-T21Log "created. share \\$env:COMPUTERNAME\$share ; state $stateF"
  }
  'Repoint' {
    if (-not (Show-T21Plan 'Point the NAS destination at the test share' @('Save config.toml and secrets.dpapi to trial21_backup\disk with their hashes.', 'Decrypt the test password first; stop service; edit [nas] path and username only; set nas_password by stdin; start service (finally).') $Confirm)) { return }
    $st = Get-State; if (-not $st) { throw 'Run -Action Create first.' }
    $bk = Get-T21Backup 'disk'
    if (@(Get-Pending $bk).Count -gt 0) { throw "An unconsumed saved copy exists in $bk (already repointed?). Run -Action Restore first." }
    $other = Join-Path (Join-Path $T21.Root 'trial21_backup') 'smtp'
    if (Test-Path $other) { if (@(Get-ChildItem $other -Filter 'secrets.dpapi.*' | Where-Object { $_.Extension -ne '.consumed' }).Count -gt 0) { throw 'The SMTP test (t02) has an unconsumed saved store: run t02 Restore first. Two tests must not hold copies of the store at once.' } }
    if (Test-T21RunActive) { throw 'A run is active or queued.' }
    $sp = ConvertTo-SecureString $st.pwProtected          # decrypt BEFORE touching the service or the config
    $cfgP = Join-Path $T21.Root 'config.toml'; $secP = Join-Path $T21.Root 'secrets.dpapi'
    $stamp = Get-Date -Format 'yyyyMMdd_HHmmss'
    Copy-Item $cfgP (Join-Path $bk "config.toml.disk_$stamp"); Copy-Item $secP (Join-Path $bk "secrets.dpapi.disk_$stamp")
    $st | Add-Member -NotePropertyName origConfigHash -NotePropertyValue (Get-T21Hash $cfgP) -Force
    $st | Add-Member -NotePropertyName origSecretsHash -NotePropertyValue (Get-T21Hash $secP) -Force
    $st | Add-Member -NotePropertyName backupStamp -NotePropertyValue $stamp -Force
    Save-State $st
    $newPath = '\\' + $env:COMPUTERNAME + '\' + $st.share + '\box'
    $utf8 = New-Object Text.UTF8Encoding($false)
    $t = [IO.File]::ReadAllText($cfgP, $utf8)
    $t = [regex]::Replace($t, "(?ms)(^\[nas\]\s*.*?^path\s*=\s*)('[^']*'|`"[^`"]*`")", { param($m) $m.Groups[1].Value + "'" + $newPath + "'" })
    $t = [regex]::Replace($t, "(?ms)(^\[nas\]\s*.*?^username\s*=\s*)('[^']*'|`"[^`"]*`")", { param($m) $m.Groups[1].Value + "'" + $env:COMPUTERNAME + '\' + $st.user + "'" })
    try {
        Stop-T21Svc
        [IO.File]::WriteAllText($cfgP, $t, $utf8)
        Invoke-T21SetSecret -Name 'nas_password' -Value $sp
    } finally { Start-T21Svc }
    Write-T21Log "service $(Get-T21Svc); NAS now $newPath"
    Save-T21Snapshot -Label 'repointed' -Doctor | Out-Null
  }
  'Run' {
    if (-not (Show-T21Plan 'Manual NAS backup and read the result' @('aam run backup --target nas, wait up to 12 minutes, snapshot (runs, incidents, mail).') $Confirm)) { return }
    if (Test-T21RunActive) { throw 'A run is already active or queued.' }
    if (-not (Start-T21Run 'nas')) { throw 'aam refused the run (see log).' }
    [void](Wait-T21RunEnd -AppearSeconds 180 -MaxMinutes 12)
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
    $f = Invoke-T21Native -Exe 'fsutil.exe' -ArgList @('file', 'createnew', "${L}:\_T21_filler\fill.bin", "$fill")
    if ($f.Exit -ne 0) { throw "fsutil failed: $($f.Out)" }
    Write-T21Log ("filler {0:N1} GB; free now {1:N2} GB" -f ($fill / 1GB), ((Get-PSDrive -Name $L).Free / 1GB))
  }
  'Free' {
    if (-not (Show-T21Plan 'Free the space' @('Remove the filler folder (a _T21_ folder, ours).') $Confirm)) { return }
    $st = Get-State; Remove-T21Item "$($st.letter):\_T21_filler" -Recurse
    Write-T21Log ("free now {0:N2} GB. Now run -Action Run again: expect SUCCESS without any other action." -f ((Get-PSDrive -Name $st.letter).Free / 1GB))
  }
  'Restore' {
    if (-not (Show-T21Plan 'Restore the original NAS destination' @('Stop service, copy back the saved config.toml and secrets.dpapi, start service (finally), compare hashes.') $Confirm)) { return }
    $st = Get-State; if (-not $st.backupStamp) { throw 'No saved config in the state file.' }
    $bk = Get-T21Backup 'disk'
    $c = Join-Path $bk "config.toml.disk_$($st.backupStamp)"; $s = Join-Path $bk "secrets.dpapi.disk_$($st.backupStamp)"
    if (-not (Test-Path $c) -or -not (Test-Path $s)) { throw "Saved copies for stamp $($st.backupStamp) not found in $bk." }
    try {
        Stop-T21Svc
        Copy-Item $c (Join-Path $T21.Root 'config.toml') -Force
        Copy-Item $s (Join-Path $T21.Root 'secrets.dpapi') -Force
    } finally { Start-T21Svc }
    $okC = ((Get-T21Hash (Join-Path $T21.Root 'config.toml')) -eq $st.origConfigHash); $okS = ((Get-T21Hash (Join-Path $T21.Root 'secrets.dpapi')) -eq $st.origSecretsHash)
    Write-T21Log "config hash restored: $okC; secrets hash restored: $okS"
    if ($okC -and $okS) { Rename-Item $c ($c + '.consumed'); Rename-Item $s ($s + '.consumed') }
    Save-T21Snapshot -Label 'restored' -Doctor | Out-Null
    Write-Host 'Then run t00_preflight.ps1 and one manual NAS run against the ORIGINAL NAS (expect SUCCESS) before leaving the test.'
  }
  'Destroy' {
    if (-not (Show-T21Plan 'Remove the test objects' @('Remove share, local user t21nas, detach and delete the VHDX, remove the protected password state.') $Confirm)) { return }
    $st = Get-State; if (-not $st) { throw 'No state.' }
    if ((Get-T21Cfg).NasPath -like "*$($st.share)*") { throw 'The service still points at the test share. Run -Action Restore first.' }
    Remove-SmbShare -Name $st.share -Force -ErrorAction SilentlyContinue
    Remove-LocalUser -Name $st.user -ErrorAction SilentlyContinue
    Invoke-Dp (Join-Path $global:T21Ev 'diskpart_detach.txt') @("select vdisk file=`"$($st.vhd)`"", 'detach vdisk')
    Remove-T21Item $st.vhd
    Remove-T21Item $stateF
    Write-T21Log 'test objects removed.'
  }
}
