# t02_smtp_wrong_password.ps1 - wrong Gmail app password: email fails; what the admin sees; restore; self-heal?
# Purpose: row 9 of common_failures_2.1. Mail cannot warn the client about its own failure, so the evidence is the
# dashboard banner, Event Log ids, aam doctor, the outbox, and what happens when the right password returns.
# Preconditions: 2.1 installed and mail working (a mail-test passes); no RUNNING/QUEUED row; time 13:00-16:00 (finish and
#   verify mail BEFORE 22:00 so the night's own mails are meaningful); you have the real app password at hand ONLY if
#   you choose -Retype for the restore (default restore copies the saved encrypted store back, no password needed).
# Actions (run in this order, each needs -Confirm):
#   -Action Break    save secrets.dpapi to C:\ProgramData\AAM\trial21_backup\smtp (encrypted, machine-bound; do not copy it
#                    off the box), set smtp_password to a dummy string, run aam mail-test (expect failure), snapshot.
#                    Refused while an unconsumed saved copy exists (a second Break would save the BROKEN store).
#   -Action Observe  (run 10 and 30 minutes later) snapshot only: outbox, Event Log, dashboard banner (look by hand).
#   -Action Restore  put the real password back (file copy by default, which needs a service restart; -Retype prompts for
#                    it, in memory only, and needs NO restart), run aam mail-test, wait 10 minutes, snapshot; if mail
#                    still fails then restart the service (-RestartIfStuck) and snapshot again. The used copy is renamed
#                    *.consumed. Only copies in the smtp folder are ever used (never another test's copies).
# Detached when it acts (-Confirm), except with -Retype (it prompts: run it in the foreground, -Foreground). Undo = the Restore action. Never writes a password to a file or log.
param([Parameter(Mandatory)][ValidateSet('Break', 'Observe', 'Restore')][string]$Action,
      [switch]$Retype, [switch]$RestartIfStuck, [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
if ($Action -eq 'Break') { Assert-T21NotQuiet }   # the undo (Restore) and Observe are allowed in the quiet window
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters ($Confirm.IsPresent -and -not $Retype.IsPresent)) { return }
$sec = Join-Path $T21.Root 'secrets.dpapi'
New-T21Evidence -Test "smtp_$($Action.ToLower())" | Out-Null
function Get-Pending { param([string]$Dir) Get-ChildItem $Dir -Filter 'secrets.dpapi.*' -ErrorAction SilentlyContinue | Where-Object { $_.Extension -ne '.consumed' } | Sort-Object Name }
switch ($Action) {
  'Break' {
    if (-not (Show-T21Plan 'Break the SMTP password' @(
        'Copy secrets.dpapi to trial21_backup\smtp (ACL: Administrators and SYSTEM only).',
        'aam set-secret smtp_password with the dummy value T21-wrong-password (not a real secret).',
        'aam mail-test: expected to FAIL (AAM-MAIL-01/02 path).',
        'Snapshot: dashboard probe, Event Log, doctor, aam status.',
        'Look by hand at the dashboard: banner or notice? Which words?') $Confirm)) { return }
    if (Test-T21RunActive) { throw 'A run is active or queued. Wait.' }
    $bk = Get-T21Backup 'smtp'
    if (@(Get-Pending $bk).Count -gt 0) { throw "An unconsumed saved copy exists in $bk. Run -Action Restore first (a second Break would save the broken store)." }
    $other = Join-Path (Join-Path $T21.Root 'trial21_backup') 'disk'
    if (Test-Path $other) { if (@(Get-ChildItem $other -Filter 'config.toml.disk_*' | Where-Object { $_.Extension -ne '.consumed' }).Count -gt 0) { throw 'The small-disk test (t04) has an unconsumed saved config/secrets copy: run t04 Restore first. Two tests must not hold copies of the store at once.' } }
    $target = Join-Path $bk ("secrets.dpapi.{0}" -f (Get-Date -Format 'yyyyMMdd_HHmmss'))
    Copy-Item -LiteralPath $sec -Destination $target
    Write-T21Log "secrets store saved to $target"
    $r = Invoke-T21Native -Exe $T21.Aam -ArgList @('set-secret', 'smtp_password') -StdIn 'T21-wrong-password'
    Write-T21Log "set-secret exit $($r.Exit)"
    if ($r.Exit -ne 0) { throw 'set-secret failed; nothing was changed (the saved copy is unconsumed; delete nothing, just re-run Break after reading why).' }
    $m = Invoke-T21Aam @('mail-test'); $m.Out | Set-Content (Join-Path $global:T21Ev 'mail_test_broken.txt')
    Write-T21Log "mail-test exit $($m.Exit) (non-zero expected)"
    Save-T21Snapshot -Label 'broken' -Doctor | Out-Null
    Write-Host "OBSERVE: dashboard banner/incident, Event Log, doctor mail row, outbox count. Then run -Action Observe in 10 and 30 minutes, then -Action Restore."
  }
  'Observe' {
    if (-not (Show-T21Plan 'Observe the broken mail state' @('Snapshot only.') $Confirm)) { return }
    Save-T21Snapshot -Label 'observe' -Doctor | Out-Null
  }
  'Restore' {
    if (-not (Show-T21Plan 'Restore the SMTP password and watch self-heal' @(
        'Put the real password back: copy the newest saved store (default, restarts the service) or -Retype to type it (memory only, no restart).',
        'aam mail-test.',
        'Wait 10 minutes (held mails should leave the outbox, the incident should close with a resolved mail).',
        'If still failing and -RestartIfStuck: restart the service and snapshot again.') $Confirm)) { return }
    if (Test-T21RunActive) { throw 'A run is active or queued. Wait.' }
    $bk = Get-T21Backup 'smtp'
    $newest = Get-Pending $bk | Select-Object -Last 1
    if ($Retype) {
        $p = Read-Host 'Gmail app password (not echoed, not stored)' -AsSecureString
        Invoke-T21SetSecret -Name 'smtp_password' -Value $p
        if ($newest) { Rename-Item $newest.FullName ($newest.Name + '.consumed') }
    } else {
        if (-not $newest) { throw "No saved store in $bk. Use -Retype." }
        # The store holds every secret (NAS, GCS, SMTP); copying it back restores all of them to the saved state.
        try { Stop-T21Svc; Copy-Item -LiteralPath $newest.FullName -Destination $sec -Force }
        finally { Start-T21Svc }
        Rename-Item $newest.FullName ($newest.Name + '.consumed')
        Write-T21Log "store restored from $($newest.Name) (service restarted: a file copy needs it). Self-heal WITHOUT restart is only tested with -Retype."
    }
    $m = Invoke-T21Aam @('mail-test'); $m.Out | Set-Content (Join-Path $global:T21Ev 'mail_test_restored.txt')
    Write-T21Log "mail-test exit $($m.Exit)"
    Save-T21Snapshot -Label 'restored_t0' | Out-Null
    Start-Sleep 600
    Save-T21Snapshot -Label 'restored_t10min' -Doctor | Out-Null
    if ($RestartIfStuck) {
        $m2 = Invoke-T21Aam @('mail-test'); Write-T21Log "mail-test after 10 min: exit $($m2.Exit)"
        if ($m2.Exit -eq 0) { Write-T21Log 'mail works again without a restart: no restart needed (self-healed).' }
        elseif (Test-T21RunActive) { Write-T21Log 'mail still fails but a run is active or queued: NOT restarting now. Restart by hand when it ends.' }
        else {
            try { Stop-T21Svc } finally { Start-T21Svc }
            Write-T21Log 'mail still failed: service restarted (a finding: the password change needed a restart).'
            Save-T21Snapshot -Label 'after_restart' | Out-Null
        }
    }
    Write-Host 'PASS: mail-test succeeds; outbox empty; the mail incident closed (resolved mail received); dashboard banner gone.'
  }
}
