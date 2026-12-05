# UI changes to make in the next round (started 2026-12-03)

The dashboard is not redesigned during the core build: something else is planned for it (P129, C5). This file records every UI change the core build makes necessary, so the next round can take them in one go.

## Rules for the core build

- Change the UI only where the build would otherwise not compile, or where a page would show something false (for example a removed status or a removed button).
- Keep such edits as small as possible and list them under "Done during the core build".
- Everything else goes under "To do in the UI round". The core must still offer the action or the information without the page: through the command line (`aam ...`) or the existing HTTP handlers, and in the run records.
- Anyone adding an entry gives: what the user needs to see or do, where the data or action already exists, and the decision or scenario it comes from.

## Done during the core build

| Date | Change | Why |
|---|---|---|
| 2026-12-03 | Decisions: the "Allow cleanup" and "Allow cleanup and run now" prompts (P1, P1b) and their done messages are removed; `POST /decisions` refuses kind `allow_deletes` and `run_now=true` (400); the form still accepts `run_now=false` (`web/prompts.go`, `web/h_decisions.go`, `web/decision.go`) | The approval no longer exists (P43); the page would offer a button that does nothing |
| 2026-12-03 | Run detail: the "Deletes held back" line is removed (`web/h_runs.go`) | Deletions are never held (P43). It also read a value the runner wrote as true/false, so the detail of new rows did not parse |
| 2026-12-03 | Statuses on every page come from `core/status`: SKIPPED_FILES ("Completed except N skipped files") replaces LOCKED_FILES; COPY_ONLY is gone (old rows become PARTIAL "some files failed" by migration 002). No web code change | Arch. 13 |
| 2026-12-03 | Settings, "Safety limits": hint added under "Max files to delete": not in use yet, deletions are never held or capped (`web/h_settings.go`) | The three limits no longer cap anything until the large-deletion mail is built (P43, P45) |

## To do in the UI round

| # | What the user needs | Where the core provides it | Source |
|---|---|---|---|
| 1 | Statuses: SKIPPED_FILES replaces LOCKED_FILES; COPY_ONLY is gone; wording and colours | `core/status` | Arch. 13 |
| 2 | Deletion approval pages and prompts removed; instead a notice of a large deletion with count and folders (one mail only, P164) | incidents | P43, P45, P164 |
| 3 | "Backed up without a snapshot" on a run and on the status page; critical after several nights | run detail | P54, Arch. 5 |
| 4 | List of skipped paths per destination and year, with first and last night | skipped-paths record | P70, Arch. 6 |
| 5 | Clock state banner: paused (wrong clock), with since when. Under P166 a clock that only "cannot be checked" no longer pauses backups; items 39 to 42 still describe the older pause and are to be read with P166 and P171 (see item 44) | clock gate state | P29, P55, P166, P171 |
| 6 | Acknowledge a changed source volume (a notice, not a block); switch the source drive or folder, with the checks' results | incident + settings | P147, P123 |
| 7 | Confirm bucket versioning (who, when); cloud blocked until confirmed | settings | P121, Arch. 8 |
| 8 | Year states per destination: open, final due, held, retired; "7 more days" and "accept and retire" (exists; check wording) | `core/fy` state | P15, P84 |
| 9 | Year folder problems: renamed or missing (stopped), two folders for one year, a folder that looks like a year but does not match | year-folder record | P78, P115, FY-4 |
| 10 | Settings: night window, budgets (NAS 3 h default), check nights, NAS versions period (minimum 30 days), wake and shutdown on or off | config | P112, P120, P121 |
| 11 | Verify now result: "changed since backup" listed apart from faults; "nothing to compare" | check result | P118 |
| 12 | Self-repair result: recopied files, files still different, repair not attempted because too many differ | check result | P99, P121 |
| 13 | NAS 80% full warning; space used by old versions | measurements | CAP-1 |
| 14 | First upload in progress, with progress, instead of failure wording | run detail | P76 |
| 15 | Watchdog and mail health: last watchdog pass, "mail is not sending", stored unsent mails | watchdog state, outbox | P94, SC-41 |
| 16 | Setup check results after install and on demand (snapshot test, shadow storage, recovery actions, update restart time, NAS password expiry, pen drive) | `doctor` | Arch. 17 |
| 17 | Per-person logins; an admin adds and removes them; audit trail view | to be built | P44, P48, P38 |
| 18 | Manual-only and off per destination; reminders for a manual-only destination. A destination that is off stays on the dashboard, greyed, as "Off since <date>"; one last mail lists its open problems and the dashboard asks for approval to close them (they stay open until someone approves). The weekly and monthly reports carry the off-since and 14-days-unchecked lines (item 45). The values `manual` and `off` are provisional until settings and wording are standardised (P180) | to be built | C3, CFG-1, P165, P183, P180 |
| 19 | "Send report now" | to be built | STATUS section 1 |
| 20 | Settings take effect without a restart; the page must not say "saved" before they do | R7 | R7 |
| 21 | Whole-drive mode always shows "Action needed"; extra whole-drive row in year mode | `web/view.go:106` | A9 |
| 22 | HTML reports lose their styling in the dashboard | `web/h_report_download.go:66` | A12 |
| 23 | Show files saved outside year folders; say that an early next-year folder is not protected until 1 January (P181). Only if the warning is reliable and accurate (P136): exact name rules, no guessing | year-folder record, source listing | SC-17, SC-18 |
| 24 | Run detail of old rows still shows the "Cleanup plan" section (dry-run figures) and the phase label "Counting changes"; neither occurs for new rows. Drop or mark as history | `web/h_runs.go` `planRows`, `web/view.go` `phaseLabel` | P43 |
| 25 | Remove the leftover `run_now` hidden input and `Button.RunNow` from decision forms | `web/prompts.go`, `web/h_status.go`, templates | P43 |
| 26 | The "changed retired year" prompt (P6) and extend-final on a retired year with an open `retired_changed` incident can no longer appear (the watch is gone, migration 002 closes old incidents); remove them | `web/prompts.go` `changedPrompts`, `web/h_decisions.go` | P13 |
| 27 | Safety limits settings: reword the three deletion limits as the large-deletion mail thresholds once that mail exists; drop the "not in use yet" hint | `web/h_settings.go`, config `guards.*` | P43, P45 |
| 28 | The free-space failure on the NAS (AAM-DST-11) now means "less than 5 GiB free" (the bytes to copy are no longer known before the run); wording | `core/guard/decide.go` | P43 |
| 29 | Settings, Notifications: show and edit the support list (extra recipients of watchdog alerts, empty by default). Until then it is set only in config.toml; the settings save keeps it | config `notifications.support`, `notify.RecipientsFor`, `last_good_alerts.json` `support` | P94, review 2026-12-03 G |
| 31 | Run detail (phase B): the snapshot of the run or "backed up without a snapshot" and why; the rerun decision with each condition; the fine reason of a PARTIAL or FAILED pass (for example "snapshot lost", "rerun failed"), because the stored reason is the coarser one the status table allows; the deletion count with its limit and the large-deletion notice; the quick check and the full check, repair and second check | run `detail_json`: `snapshot`, `without_snapshot`, `rerun`, `pass.reason`, `deletions`, `verify`, `full_check`; flow trace `Root\trace\YYYY-MM-DD.jsonl` | Arch. 5, 6, 9, 12; P142 |
| 32 | One run covers every open year of a destination: while the first year's pass runs, the other years' rows stay QUEUED until their own pass starts. The status page should show them as part of the running night, not as waiting jobs | runs of one occurrence (job, target, scheduled_for) | PLAN s3 |
| 33 | A changed source volume serial is recorded on every row of the run (`detail.source_volume.verdict` = changed) and never blocks; the acknowledge action (item 6) must set the new serial (`store.SetSourceVolumeSerial`) | `detail.source_volume`, setting `source_volume_serial` | P147 |
| 30 | Watchdog alerts: "frozen again, not restarted" (AAM-SVC-03) and "stuck while starting" (AAM-SVC-01) now come from the watchdog; the status page should show the watchdog's last decision (waiting for Windows recovery, stale readings, kill mail pending) | `Root\run\watchdog_state.json` (`stopped_since`, `stale_count`, `last_frozen_kill`, `pending_mail`) | review 2026-12-03 H, I, N |
| 34 | Alerts from the run facts (notify): the acknowledge of a changed source serial (item 33) should also close the open AAM-SRC-05 incident (class `serial`, key `serial:-:-:AAM-SRC-05:<new serial>`; it also closes by itself on the next row whose verdict is `same`). Show open incidents of the new classes: `deletion` (AAM-DEL-01, critical, mailed once a day for 3 days, then closed), `snapshot` (AAM-SNP-01 at 3 nights in a row without a snapshot, per destination), `locked` (AAM-LCK-01 now one incident per destination and year listing every path skipped 3 nights or more; the full list is `skipped_paths` with `streak` >= 3) | incidents; `store.SkippedPaths`; `detail.deletions`, `detail.without_snapshot` | P43, P45, P54, P147, A6 |
| 35 | The weekly check is no longer a Sunday 06:00 job: Settings must drop "Weekly audit schedule" (`jobs.weekly_audit` is ignored, a set value gives the validation warning `ignored`); "Run safety audit now" and the job name "Weekly Safety Audit" become "Verify now"; next-check wording follows the check nights (NAS Saturday, cloud Sunday) | `web/h_settings.go` field `jobs.weekly_audit`, `web/h_trigger.go` `jobDisplayName`, `templates/status.html`; job table `sched.Jobs` (weekly_audit is `ManualOnly`) | P118, P120 |
| 36 | Results of the weekly check come from the backup rows (`detail.full_check`: verified, repaired, differences, incomplete, could not check, or not run with why); status page, run detail and reports should show them. The reports ("Last check" per destination and year, badge rules 4 and 8) and the audit incident closing now read both (2026-12-03) | `detail.full_check`, `verify.ParseFullCheckRecord`, `FullCheckRecord.Clean`; `report/run.go` `lastChecks`, `report/model.go` `newestChecks`; `core/status/closes.go` class `audit` | P118, P120 |
| 37 | "Verify now" reads its own fresh snapshot: show the snapshot or "checked without a snapshot" and why on its run detail | `detail.snapshot`, `detail.without_snapshot` of the weekly_audit row | P118 |
| 38 | Status page: the last weekly check per destination and year (the newer of a "Verify now" row and a check night's backup row), with its result: clean, repaired N files, differences remain, incomplete, could not check; and when the next check night is. Today the page shows no check at all | `report.lastChecks` / `report.newestChecks` (same rule), `verify.FullCheckDue` for the retry night, `verify.IsCheckNight` | P118, P120 |
| 39 | Clock pause banner (refines item 5): wrong clock or cannot check, each in its own words; "paused since" with a readable duration; last check and next check; how many runs wait; after the pause a short "backups resumed at" notice. Today's banner reads `clock_last` only, shows the skew in seconds and shows nothing for "cannot check" | setting `clock_pause` (`guard.ClockPause`: paused, since, kind, reason, last_check, recheck_at, ended_at); `clock_last`; QUEUED rows with `not_before` (`store.EarliestNotBefore`); `web/banners.go` | P29, P55, P72, Arch. 11 |
| 40 | Rows of a run paused by the clock: show "waiting for the clock, next try HH:MM" instead of plain "Waiting"; they end MISSED at the deadline if the clock is still not confirmed | runs QUEUED with `not_before`, while `clock_pause.paused` | P55, Arch. 3 |
| 41 | "Verify now" on an unconfirmed clock does not run: its run detail should say "did not run: the server clock is not confirmed" (wrong, or cannot check), not show a check failure. The Verify now button may show the same reason while backups are paused | weekly_audit row FAILED, fault AAM-CLK-03 or AAM-CLK-02, `detail.audit.not_run` = `clock_not_confirmed`, `detail.audit.reason`, `detail.clock` | P55, P72, P86 |
| 42 | "Run now" while backups are paused: say the run is queued and waits for a confirmed clock | `clock_pause` | P55, P86 |
| 43 | Lab build only (tag `testseams`, lab file active): the dashboard title and every page header must say "LAB BUILD lane <lane>" (HARNESS.md lab rules); the dashboard already listens on the lab port. A release build shows nothing | `lab.Active()`, `Settings.Banner()` (the app logs it at every log start already) | HARNESS.md section 1 |
| 44 | Clock under P166 and P171: a domain controller must show that the program never changes its time and what it does instead (one mail over 5 minutes off; pause only behind the last good time or over 1 hour off); a server that is not a domain controller shows "sync tried" before any pause or mail. A clock that only cannot be checked does not pause backups, so the banner of items 5, 39 and 40 and the refusal of items 41 and 42 apply only to a clock judged wrong (P166). The settings page shows whether Windows time sync is configured | clock verdict, `winsys/timesvc.go` | P166, P171 |
| 45 | Destination switched off (P165, P183): greyed row "Off since <date>"; a prompt to approve closing its open problems (they stay open until approved); report lines for off-since and for 14 days unchecked; no missed-run alarms | destination setting, incidents | P165, P183 |
| 46 | Names ending in a dot or a space (P159, P184): list per year folder, mailed once for NAS and cloud together, with a "resolved" notice when fixed | run detail `detail.unsupported_names`, incident AAM-NAM-01 | P159, P184 |
| 47 | Old year held because its folder is empty at the final backup (P185): say so plainly and offer the existing "7 more days" and "accept and retire" buttons. An unfinished final full comparison (P186) is not a failure: show "comparison will run again tonight" and no failure colour | year state, final-compare result | P185, P186 |
| 48 | Status page: a short list for open dashboard-only faults that have no destination or no year, so they do not show on a destination's year row (AAM-FY-03 next year's folder not found, AAM-NAS-06 NAS not confirmed off; later perhaps AAM-CLK-02). Today such an incident is only in the weekly and monthly reports. Each line: plain words, since when, no mail. For later, after v1 | open incidents with an empty `target` or `fy` and a dashboard-only code (`faults.Mailed` false) | P201, C1 |

## 2.1 dashboard changes (wave 2)

Recorded from the wave 2 pull requests (U1 #91, U2 #107, T1 #95, K1 #87). The CSP is unchanged and the pages use no JavaScript: every control is a plain HTML form or link.

| Change | What it does | PR |
|---|---|---|
| Guided settings page | Field kinds: number (min and max), pick list, time (30-minute steps), calendar date, schedule (how often, day, time, composed into the stored text such as `daily 23:00`), check box, lines, text. A plain hint under every field; an error under the field in its own words; nothing half-saved (one bad field gives HTTP 422 and the file, the running settings and the change log are untouched). | U1 #91 |
| New fields | Night window start (18:00 to 23:30) and end (03:00 to 07:00), time-limit nights (1 to 14), proxy (`network.proxy`, a restart key; the restart notice carries a Restart button), SMTP port as a 587 or 465 pick list (an odd saved port stays visible). The `outside_window` warning shows next to the schedule field. | U1 #91, K1 #87 |
| Dead controls removed | `guards.*` and `jobs.weekly_audit` are no longer on the page; posted values are ignored and the file keeps its value. | U1 #91 |
| Folder browser | `GET /settings/folder[?p=X:\path]` lists drives, then folders only (no files; skips `$*` and System Volume Information; sorted; 1000 cap). Only `X:\...` paths are accepted; UNC, device, relative, `..` and bad characters give 400. "Use this folder" only prefills `source.path` with a "not saved yet" notice; the normal Save and its checks decide. | U2 #107 |
| Check now | `POST /settings/check` runs the nas and gcs checks and shows a result table. Nothing is saved. | U2 #107 |
| Send test mail | `POST /settings/testmail` runs the mail check. | U2 #107 |
| Supplied certificate banner | An amber banner on the status page when a supplied certificate is not used: "The supplied certificate is not used: <reason>. The built-in certificate is used instead." | T1 #95 |
| Restore page | Names the derived restore folder (`%SystemDrive%\Restored`). | T1 #95 |

Admin-only routes (a viewer gets 403; no login or a stale login is redirected to the login page): `/settings`, `/settings/folder`, `/settings/check`, `/settings/testmail`, `/settings/restart`. The buttons are POSTs behind the existing cross-origin protection, one check at a time (409 while another runs), 20 seconds per group and 45 seconds per press. Wake-up, NAS reach and shutdown checks cannot be started from the web.

Not done: the Browse link drops unsaved edits on the settings page (U2 #107).
