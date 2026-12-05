# t02_smtp_wrong_password.ps1 - wrong Gmail app password: email fails; what the admin sees; restore; self-heal?
# Purpose: row 9 of common_failures_2.1. Mail cannot warn the client about its own failure, so the evidence is the
# dashboard banner, Event Log ids, aam doctor, the outbox, and what happens when the right password returns.
# Preconditions: 2.1 installed and mail working (a mail-test passes); no RUNNING row; time 13:00-16:00 (finish and
#   verify mail BEFORE 22:00 so the night's own mails are meaningful); you have the real app password at hand ONLY if
#   you choose -Retype for the restore (default restore copies the saved encrypted store back, no password needed).
# Actions (run in this order, each needs -Confirm):
#   -Action Break    save secrets.dpapi to C:\ProgramData\AAM\trial21_backup (encrypted, machine-bound; do not copy it off the
#                    box), set smtp_password to a dummy string, run aam mail-test (expect failure), snapshot.
#   -Action Observe  (run 10 and 30 minutes later) snapshot only: outbox, Event Log, dashboard banner (look by hand).
#   -Action Restore  put the real password back (file copy by default; -Retype prompts for it, in memory only), run aam
#                    mail-test WITHOUT restarting the service, wait 10 minutes, snapshot; if mail still fails then
#                    restart the service (-RestartIfStuck) and snapshot again. Records whether it self-healed.
# Undo = the Restore action. Never writes a password to a file or log.
param([Parameter(Mandatory)][ValidateSet('Break', 'Observe', 'Restore')][string]$Action,
      [switch]$Retype, [switch]$RestartIfStuck, [switch]$Confirm)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
$bk = Join-Path $T21.Root 'trial21_backup'
$sec = Join-Path $T21.Root 'secrets.dpapi'
New-T21Evidence -Test "smtp_$($Action.ToLower())" | Out-Null
switch ($Action) {
  'Break' {
    if (-not (Show-T21Plan 'Break the SMTP password' @(
        "Copy $sec to $bk (ACL: Administrators and SYSTEM only).",
        'aam set-secret smtp_password with the dummy value T21-wrong-password (not a real secret).',
        'aam mail-test: expected to FAIL (AAM-MAIL-01/02 path).',
        'Snapshot: dashboard probe, Event Log, doctor, aam status.',
        'Look by hand at the dashboard: banner or notice? Which words?') $Confirm)) { return }
    if (Test-T21RunActive) { throw 'A run is active. Wait.' }
    New-Item -ItemType Directory -Force $bk | Out-Null
    & icacls $bk /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' | Out-Null
    $target = Join-Path $bk ("secrets.dpapi.{0}" -f (Get-Date -Format 'yyyyMMdd_HHmmss'))
    Copy-Item -LiteralPath $sec -Destination $target
    Write-T21Log "secrets store saved to $target"
    'T21-wrong-password' | & $T21.Aam set-secret smtp_password
    Write-T21Log "set-secret exit $LASTEXITCODE"
    & $T21.Aam mail-test 2>&1 | Tee-Object (Join-Path $global:T21Ev 'mail_test_broken.txt')
    Save-T21Snapshot -Label 'broken' -Doctor | Out-Null
    Write-Host "OBSERVE: dashboard banner/incident, Event Log, doctor mail row, outbox count. Then run -Action Observe in 10 and 30 minutes, then -Action Restore."
  }
  'Observe' {
    if (-not (Show-T21Plan 'Observe the broken mail state' @('Snapshot only.') $Confirm)) { return }
    Save-T21Snapshot -Label 'observe' -Doctor | Out-Null
  }
  'Restore' {
    if (-not (Show-T21Plan 'Restore the SMTP password and watch self-heal' @(
        'Put the real password back: copy the newest saved store (default) or -Retype to type it (memory only).',
        'aam mail-test without restarting the service.',
        'Wait 10 minutes (held mails should leave the outbox, the incident should close with a resolved mail).',
        'If still failing and -RestartIfStuck: restart the service and snapshot again.') $Confirm)) { return }
    if ($Retype) {
        $p = Read-Host 'Gmail app password (not echoed, not stored)' -AsSecureString
        Invoke-T21SetSecret -Name 'smtp_password' -Value $p
    } else {
        $newest = Get-ChildItem $bk -Filter 'secrets.dpapi.*' | Sort-Object Name | Select-Object -Last 1
        if (-not $newest) { throw "No saved store in $bk. Use -Retype." }
        # The store holds every secret (NAS, GCS, SMTP); copying it back restores all of them to the saved state.
        Stop-Service $T21.Service -Force; Wait-T21Svc 'Stopped' 120 | Out-Null
        Copy-Item -LiteralPath $newest.FullName -Destination $sec -Force
        Start-Service $T21.Service; Wait-T21Svc 'Running' 120 | Out-Null
        Write-T21Log "store restored from $($newest.Name) (service restarted: file copy needs it). Self-heal WITHOUT restart is only tested with -Retype."
    }
    & $T21.Aam mail-test 2>&1 | Tee-Object (Join-Path $global:T21Ev 'mail_test_restored.txt')
    Save-T21Snapshot -Label 'restored_t0' | Out-Null
    Start-Sleep 600
    Save-T21Snapshot -Label 'restored_t10min' -Doctor | Out-Null
    if ($RestartIfStuck) {
        Restart-Service $T21.Service -Force; Wait-T21Svc 'Running' 120 | Out-Null
        Save-T21Snapshot -Label 'after_restart' | Out-Null
    }
    Write-Host 'PASS: mail-test succeeds; outbox empty; the mail incident closed (resolved mail received); dashboard banner gone.'
  }
}
