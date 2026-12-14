# V1 test coverage: what a real user sees

Updated 2026-12-04 22:20; keep this table current: change a cell when a test runs (date, build).

| Area | Unit/component | Simulator lanes | Real trial install | Plan |
|---|---|---|---|---|
| Scheduled backups NAS+cloud | yes | yes | yes (2026-12-04 night, 2.0.2) | - |
| Manual Run now (CLI, dashboard) | yes | yes | CLI yes 12-04; dashboard in progress (ui-flow-findings) | - |
| Quick check + weekly full check | yes | yes | yes 12-04 | - |
| Alert -> heal -> resolved mails | yes | yes | yes 12-04 (AAM-AUD-01 ACTION then RESOLVED) | - |
| Restore (CLI) | yes | - | yes 12-04 NAS and cloud, hashes equal | - |
| Restore (dashboard) | yes | - | in progress | - |
| Settings changes and refusals | yes | - | schedules yes 12-04; refusals in progress | - |
| Dashboard Restart recovery | yes | yes | yes 12-04 2.0.2 (back in 61 s) | - |
| Crash recovery (process killed) | yes | yes | no | Sat 12-05 evening (after the 24 h SCM counter resets) |
| Upgrade | yes | yes (rehearsal) | yes 2.0.0 -> 2.0.2 on 12-04 | 2.0.3 |
| Rollback | yes | yes | no | Sat: 2.0.3 -> 2.0.2 -> 2.0.3 |
| Weekly/monthly report (mail + PDF) | yes | yes | no | Sat by hand |
| FY rollover 1 Jan (next year starts) | yes | L00 (old kit) | no (real clock) | L00 on the 2.0.3 kit |
| FY rollover 1 Apr and 30 Apr old-year cutoff | yes | L20 (old kit) | no | new lane L03 spring rollover on 2.0.3 kit |
| Locked/open files (Tally) | yes (real rclone proof) | yes | no | Sat real-source test |
| Long paths >260 | yes | - | no | Sat real-source test |
| Bad file names | yes | yes | no | Sat real-source test |
| Large deletion -> alert, _versions | yes | yes | no | Sat: move ~30 files out, then back |
| NAS down / internet down / power cut / clock wrong | yes | yes | no (simulator only, by design) | L02 on 2.0.3 kit |
| First upload over several nights (no mail) | yes (TestPilot_FirstUploadNightsQuietThenSuccess) | - | no | the client's first nights |
| Whole-folder mode | yes | L53W1 (2.0.1 kit) | no (client uses FY mode) | - |
| Fresh wizard install; domain controller | - | - | no | after the pilot (P251) |
| Uninstall | yes | - | no | after the pilot |

## Where the evidence is

- `docs/PROGRESS.md` (live status and next steps)
- `docs/reviews/2026-12-04_cli_flow_findings.md` (branch `cli-flow-findings`)
- `docs/reviews/2026-12-04_ui_flow_findings.md` (branch `ui-flow-findings`)
- Trial box: `C:\aam_trial_evidence\`
