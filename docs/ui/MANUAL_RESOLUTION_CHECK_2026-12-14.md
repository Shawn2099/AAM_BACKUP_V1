# Manual resolution check, 2026-12-14

Question from the owner: do the issues that need manual resolution work after the human input?

Method: `v2/internal/app/e2e_manual_resolution_test.go` (rig in `e2e_manual_rig_test.go`, files-in-use case in
`e2e_manual_locked_windows_test.go`). The composed app runs with a fake rclone, fake NAS and cloud, a fake mail server
and a fake clock. Each test raises the fault the real way, then the person acts through the real web handlers (a
session login and the form of the dashboard, with the confirm page for decisions). The scheduler and the runner make
the next backup. The test reads the run row, the incident, the mails, the dashboard and the audit trail. No build tag.

| Case | Human action | What happened after | Result |
|---|---|---|---|
| Adopt, new empty destination (DST-09) | Use This Destination | Next backup SUCCESS; incident closed; one Fixed mail; headline "safe in 1 place"; audit names the person; decision USED | FIXED (d92e2ece) |
| Adopt, marker changed (DST-08) | Use This Destination | Same as above | FIXED (d92e2ece) |
| Destination with files, no marker (DST-10) | none exists (support only, by design) | No button; backup stays blocked | PASS |
| Adopt with two year folders | Use This Destination | Both passes blocked, then both SUCCESS | FIXED (d92e2ece) |
| Extend final backup (FY-01) | Extend By 7 Days | Year active again; next night old year SUCCESS; incident closed with no Fixed mail (by design); audit and decision | PASS |
| Extend final, expires again | none, wait 7 days | Incident reopens, second CRITICAL mail, buttons back | PASS |
| Retire held folder (FY-01) | Stop Backing Up This Folder | State retired; no rclone call for the year after the decision; no alert after; audit and decision | PASS |
| Retire folder after SRC-03 (G1) | Stop Backing Up This Folder | Pass closed; one Fixed mail (observed, not changed) | PASS |
| Source files back after SRC-03 | files copied back to the source | Next backup SUCCESS; notice closed | PASS |
| NAS off (NAS-01, NAS-02) | switch NAS on, Run Backup Now | SUCCESS (manual); notice closed; one Fixed; audit `run.backup` | PASS |
| NAS password changed (NAS-03) | Save NAS Password (wrong, then right) | Wrong: same fault, no second mail. Right: SUCCESS, Fixed, audit twice | PASS |
| Email broken (MAIL-01 wrong password, MAIL-02 server down) | fix cause, Send Test Email | Test passes; the banner clears | FIXED (be84394c) |
| Files in use (LCK-01) | close the program that holds the file | Next backup SUCCESS; notice closed; one Fixed | PASS |
| Large deletion (DEL-01) | none (no decision exists); Close optional | No decision button. Next night closes the notice with one Fixed | PASS |
| Close button | Close | Hidden; stays open as an incident. Back after the next backup that finds it; back after 24 h with no backup; closed with Fixed when the cause is gone | PASS |
| Destination turned off (DST-14) | set schedule Off in Settings, then Close These Problems | Notice stays open until approved; then closed, decision USED, no Fixed mail (nothing was fixed), audit | PASS |
| Source reconnected (SRC-01) | connect the drive again | Next backup SUCCESS; notice closed; one Fixed | PASS |

## Faults found and fixed

1. d92e2ece, web: the Use This Destination button did not show in year-folder mode. `adoptPrompts` required an empty
   FY on the blocked row, but a blocked year-folder row names its year, so the dashboard said "Contact support".
   Test `d18b_new_destination_year_row` (fails on the old code).
2. 678a0250, notify: a second Fixed mail. `closeIncident` (runner end of run) sent RESOLVED without the claim that
   `flushResolved` (light worker) takes, so both could send it. It now takes the same claim.
   Test `TestR4_6_CloseAndFlushSendResolvedOnce`.
3. be84394c, app: the mail banner stayed after a passed Send Test Email. The test mail used the setup check's own
   sender and never reached the notifier that clears the banner. A passed mail check now calls
   `Notifier.MailWorks`. The test mail uses the notifier's sender.

## Observations (not changed)

- Closing a held-year decision (FY-01) sends no Fixed mail. Closing a G1 notice by Retire does.
- The FY-01 mail comes only after the 06:00 deadline passes (held at the next 05:00 maintenance).
- Run Backup Now is hidden while a retry is queued and comes back after the retry fails.
- DST-10 (files, no marker) has no button by design.
- The rig has no Windows snapshots, so AAM-SNP-01 opens after three nights in long scenarios. Tests assert the codes
  they care about.
