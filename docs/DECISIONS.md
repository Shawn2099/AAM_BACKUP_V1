# Decisions

Newest owner decisions win. Anything under `archive/` is not binding.

## 2026-12-03

| ID | Decision |
|---|---|
| P1 | Documents: `PRD`, `ARCHITECTURE`, `SCENARIOS`, `DECISIONS`, `STATUS`, `REFERENCE`, `RUNBOOK`. All earlier documents are archived. |
| P2 | Architecture is agreed from the PRD before any code is fixed. |
| P3 | One client (one firm) now. Make the product general where possible. |
| P4 | It runs by itself and resolves most problems itself. The client calls us for a restore or when something is broken. |
| P5 | Target machine: Windows Server 2016, normally on 24 hours, sometimes off for a while. |
| P6 | Open files (for example Tally) are possible, but not always. |
| P7 | Keep backups forever, including retired financial-year copies. *Refined by P24 for files deleted or changed at the source.* |
| P8 | Someone must know within 24 hours, sooner if possible, when backups stop. |
| P9 | Ransomware protection is out of scope. |

### Core flow (2026-12-03, later the same day)

| ID | Decision |
|---|---|
| P10 | The core is automatic backup of one source to GCS and NAS with rclone, in whole mode (everything) or FY mode (year folders only). Email, reports and UI are add-ons. |
| P11 | FY mode: current year; from 31 December also the next year; from 1 April a final backup of the old year, retried daily; the old year retires only when it succeeds or the user accepts. **Changed by P181:** the next year from 1 January. |
| P12 | Older years are bulk backed up separately, by hand. The program picks up the current year, and the next year if present, and moves its year pointer automatically. |
| P13 | Retired means no more backups. Watching retired years for later changes is out of scope. |
| P14 | A final backup counts only if it started on or after 1 April, skipped or locked no file, and passed verification. NAS and cloud retire separately. |
| P15 | The old year is retried every day until 30 April. After that it **stops**, and resumes only if the user clicks "7 more days". |
| P16 | FY mode ignores everything outside year folders. Whole mode backs up everything. |
| P17 | Use an existing year folder if there is one, else create it. Tolerate differences in case, spaces and similar. |
| P18 | Verification is selectable in settings. Default: quick check daily, full check weekly. |
| P19 | Everything is configurable, separately for NAS and cloud. |
| P20 | Restore is out of scope for now; to be added later. |
| P21 | Source year folders are picked up where they are. Both destinations start as new, clean locations. |
| P22 | The program always checks that the clock is correct, using internet time, and corrects for or fixes a wrong clock. |
| P23 | Bulk backup of old years may become a separate module later. The core comes first. The program only cares about what it has backed up itself. |
| P24 | Each destination mirrors the source. Cloud keeps older copies through the bucket's lifecycle setting; the NAS keeps deleted files in `_versions` for 90 days. |
| P25 | About 200 GB per year of data. |
| P26 | Open files: retry later and name files that stay uncopied. No VSS for now. |
| P27 | Outside heartbeat service: future scope. |
| P28 | Two mail lists: reports, and alerts. Firm staff receive the mails and tell us. |

| P29 | Wrong clock: send a mail and **pause**. |
| P30 | Retired and year copies are never removed. Only files changed or deleted at the source are set aside, so the backup stays a clone of the source. |
| P31 | Frequencies are fully configurable by the user, from daily to monthly and anything in between. |
| P32 | Unusually many deletions: copy the changed files, hold the deletions, mail for 3 days. The user may approve in the UI, applied at the next or a manual backup. After 3 days they may be applied. |
| P33 | Installed in April: only the current year is tracked. |
| P34 | The bucket lifecycle keeps old versions for 90 days. |
| P35 | Only critical and urgent matters go by mail. Do not spam. |

| P36 | Source is a local disk (`E:`) on the Windows Server 2016 machine where the program is installed. The NAS is a second Windows server on the same local network. |
| P37 | Keep today's default timings. Schedules, run-time budgets and speed limits (capped or uncapped) are adjustable in settings. |
| P38 | Any user may approve. Every action is kept in an audit trail. |
| P39 | Support is through remote desktop tools. |
| P40 | The client owns the GCS bucket and the sending email account. |
| P41 | The weekly report shows backed up or not per destination and year, deletions, uncopied files and space left. Updates are installed by hand with the new installer. |
| P42 | NAS and cloud hold the same data but never block each other. |
| P43 | Large deletions are **not held** (replaces P32): they are applied, kept 90 days in versions, and reported by a critical mail (3 days, or 1 is acceptable). |
| P44 | Each person has their own login. |
| P45 | The large-deletion mail goes once a day for 3 days and is retried until sent. **Changed by P164:** one mail, retried until sent. |
| P46 | A file is removed from the main folder only after it has been moved to the versions folder. |
| P47 | Other deletions are applied even when a file cannot be read. A folder that cannot be listed keeps its backup copy untouched. |
| P48 | An admin adds and removes the personal logins. |
| P49 | The year and clock behaviour and the critical mail list are approved. |
| P50 | The server's `E:` drive is also a file share used from staff PCs. |
| P51 | Use VSS: back up from a snapshot of the source drive. Replaces "no VSS" in P26 and C4. |
| P52 | The service runs as Local System. |
| P53 | One backup job at a time, in one queue. A failed destination never stops the other, but a long run makes it wait. Refines P42. |
| P54 | If VSS fails, back up from the drive itself. |
| P55 | For now, back up **only when internet time confirms the clock**. To be revisited in a later version. |
| P56 | The next year's folder is created in any case; it is backed up only under P55. |
| P57 | Backups may run any time between 23:00 and 06:00. Replaces the timings in P37. |
| P58 | The large first upload is a separate task, not part of the nightly design. |
| P59 | The NAS is normally off: wake it, work, shut it down. |
| P60 | The server does not usually restart at night; move the update time if it clashes. |
| P61 | Outside heartbeat: leave provision for it now, build it in v2. |
| P62 | All jobs, including the weekly full check, run after hours (P57) on every day of the week. |
| P63 | NAS wake and shutdown are proven on the real servers during testing, after the build. |
| P64 | The application must work on any supported server, not only this client's. Nothing may depend on their drive letters, sizes or hardware; it detects and checks these itself. Strengthens P3. |
| P65 | The client's staff save everything, Indian and US work alike, inside the April–March FY folders. No calendar-year folders. |
| P66 | VSS is added only if experiments show it works and is worth its cost. Until then P51, P52 and P54 are provisional. |
| P67 | If VSS is used, a snapshot exists only while a backup runs and is removed afterwards. |
| P68 | Everything on the table except VSS is approved: without a snapshot, copy only, no deletions, never a final year backup; ignore Office lock and temporary files; NAS at 23:00, then cloud, weekly check on Saturday night; no new year folder when the date is plainly wrong; warn when the NAS is 80% full and never delete to make room; the owner confirms cloud versioning at setup; every "(proposed)" line in the PRD. |
| P69 | **VSS is used**: snapshot first, the drive itself as fallback. Settles P66; P51, P52, P54 and P67 are firm. |
| P70 | Locked or unreadable files are skipped and everything else, deletions included, goes on as normal, with or without a snapshot. Losing the new or the old backup copy of a skipped file is accepted. Replaces P47's untouched-copy rule for files, the fallback rule in P68 and requirement SAFE-8. |
| P71 | A closed year stays closed, even if staff edit it later. |
| P72 | No internet means no backup, NAS included (confirms P55). |
| P73 | Runs do not continue past the window and do not run in the daytime. Anything missed is backed up in the next window. |
| P74 | Cloud rule: old versions kept 90 days, with no limit on their number. |
| P75 | A copy of the cloud key and passwords is kept off the server on a pen drive. |
| P76 | Nightly failure mails stay quiet during the first upload, if that is simple to do. |
| P77 | Keep it simple: make it work first, improve later. |
| P78 | A year folder that has already been backed up is never recreated. If it is renamed or missing, stop that year and send a critical mail. |
| P79 | At the end of the window, leaving the rest for the next night is acceptable; crashes and data loss are not. |
| P80 | Gentle stop at the end of the window: start no new files, let those in progress finish, even if that runs a little over. Refines P73. |
| P81 | Prefer simple logic and architecture. Use existing libraries and tools rather than building our own. Scenarios that could break the design are tested and proven, and patched only if needed. |
| P82 | The service runs as Local System (P52) and connects to the NAS with a saved NAS username and password. |
| P83 | A run made without a snapshot may close a year if nothing was skipped and its check passed. |
| P84 | The old year's final backup includes a full comparison. Its last chance is the night of 30 April, ending 06:00 on 1 May. |
| P85 | A year folder name that differs only in capitals or spaces is the same folder. |
| P86 | "Run now" and "Verify now" are allowed in the daytime. |
| P87 | For a wrong clock the program only asks Windows to resync, and alerts. It does not set the clock itself. |
| P88 | Weekly full checks: NAS on Saturday night, cloud on Sunday night. |
| P89 | First version uses Indian time only. |
| P90 | Keep the program's NAS wake and shutdown; the NAS's own timer is the fallback plan. |
| P91 | Staff must be able to copy files from the NAS backup. Whether they keep full access or become read-only is open. |
| P92 | Staff get read-only access to the NAS backup; they can open and copy. Only the backup user writes. Settles P91. |
| P93 | Mail only on trouble, plus the scheduled reports. |
| P94 | The watchdog gives up after 3 restarts and mails. Its mails go to both the firm's alert list and us. |
| P95 | A backup still running and making progress at the morning check raises no alarm. |
| P96 | The watchdog sends alert mail only. Reports are sent by the main program. |
| P97 | Waiting until the next backup is acceptable: minor files or updates missed between two backups are accepted for now. Do not over-engineer for this. |
| P98 | If the service is proven frozen, the watchdog may kill or restart it. |
| P99 | The program repairs problems itself when it is confident: after a full check, copy again the files whose contents differ. |
| P100 | The outside heartbeat is optional: provision is in the first version, and nothing requires it. Refines P61. |
| P101 | The client stays on Windows Server 2016. |
| P102 | Watchdog as proposed: Windows does the 3 restarts, then the task starts it at most once per 24 hours and otherwise only alerts. Frozen means a heartbeat 30 minutes old on two checks in a row. Missed-backup check after 07:00. |
| P103 | Self-repair as proposed: only differing or missing files, with a readable source, the right destination marker and a confirmed clock; never delete. |
| P104 | The NAS backup user is not an administrator; it is granted the remote-shutdown right. To be proven. |
| P105 | Setup only reports the snapshot storage location, size and existing snapshots; it changes nothing. |
| P106 | On Windows 10 and 11, back up from the drive until snapshots there are proven. |
| P107 | Cloud soft delete stays at Google's default. |
| P108 | Code signing is left to v2; version 1 ships unsigned. |
| P109 | AI access (MCP) is left to v2. |
| P110 | The installer is effortless: the user gives the install location, mail settings and the other required details, and the installer does all the setup. Everything entered can be edited later in the dashboard. |
| P111 | The firm's staff do not use the old year's folder after 1 April. Closing it after the final backup loses nothing. Settles SC-25. |
| P112 | The 90 days of old versions is editable in settings for the NAS. For the cloud it is set in the bucket's lifecycle rule. Settles SC-14; refines P24 and P34. |
| P113 | Two modes only: year folders, or the whole drive. A year folder is `FYxx-yy`, allowing only small variations such as capitals and spaces. Other naming styles are not supported. |
| P114 | In year-folder mode the program backs up only what it creates or picks up in its own format (P113), nothing else. |
| P115 | A small variation of a year folder's name is picked up as it is; the program renames nothing. A backed-up year folder renamed to anything else, or missing, stops that year with a mail (P78); the program does not search or guess, and backup resumes at the next run once staff restore a proper name. There is no screen for pointing it elsewhere. Staff follow the procedure. |
| P116 | If the empty next-year folder the program created is deleted, it is simply created again, with no critical mail. |

### Build plan (2026-12-03, evening)

The plan in `PLAN.md` listed these as recommendations. The owner replied "fix the edge cases we missed and add that to the architecture and plan", which is recorded here as accepting them. Any of them can be reversed before its phase is built.

| ID | Decision |
|---|---|
| P117 | A year's destination folder name is fixed at its first backup. A later change of capitals or spacing at the source uses the same destination folder. Refines P115. |
| P118 | The weekly full check follows that destination's backup and reads the same snapshot. "Verify now" uses a fresh snapshot and lists files changed since the last backup separately. Refines P88. |
| P119 | The source volume's serial number is recorded at setup. A different volume at the source path blocks the backup, with a critical mail, until a user accepts it. |
| P120 | Default budgets: NAS 3 hours, the cloud the rest of the window. On check nights both backups run before the check. |
| P121 | Edge-case rules of architecture draft 6: when the skip rerun is allowed (at most 200 paths, known errors only); NAS versions period at least 30 days; a cloud run is blocked until bucket versioning is confirmed; a certificate-date error counts as a wrong clock; no self-repair when over 1% of files differ; time limits on the scheduler's database calls; VERIFIED needs at least one compared file. |
| P122 | The build follows the phases in `PLAN.md`: the run pipeline and the watchdog are rewritten, the rest of the code is kept and patched. Opus and Sonnet subagents may be used to build. |
| P123 | The source drive or folder can be switched. `E:` was only an example: the source is whatever is set at install, on any drive, and can be changed later in the dashboard. Strengthens P64. |
| P124 | Tests use the real rclone and real VSS snapshots, not fakes. During development and first testing the NAS and the cloud bucket are local folders; the owner will provide the real NAS and bucket for the final tests. |
| P125 | Everything must be shown to work on the trial box (Windows Server 2016) and validated there. |
| P126 | Roles: the main session (Fable) only plans, orchestrates and verifies. Opus and Sonnet subagents do the building, the tests and the experiments. Refines P122. |
| P127 | The live harness is rebuilt (`HARNESS.md`): the real installed program, real rclone, real VSS, real files and locks, with simulated staff and a simulated server room. Nothing is faked; only local addresses are used. NAS wake and shutdown are invoked through the program's real code but never reach a real machine. It replaces the live-box simulator. |
| P128 | The harness must cover real-life cases such as a 3-day outage, a NAS off for a long time and a server limited to 2 cores. The scenarios, inputs and pass rules are kept in `HARNESS.md`. |
| P129 | The dashboard is not redesigned in this build; something else is planned for it. A UI edit is made now only when the build needs it. Every UI change the core makes necessary is recorded in `UI.md` and done in the next round. Confirms C5. |
| P130 | Known fault, accepted: a two-digit year from 70 to 99 in a year folder name is read as 19xx by the new name matching and as 20xx by the older parser. It has no effect before 2070. |
| P131 | Simulations run for 14 days and for 2 years, under different conditions, with the real program on the real machine. The harness feeds the clock: the lab build takes the machine date and the internet-time address from the scenario, so wrong, jumping or unreachable clocks can be played. A release build ignores these settings. Refines P127. |
| P132 | Full freedom on the trial box: settings may be changed, data added or deleted, whatever the tests need. *Main session's reading, to be confirmed: the existing `AamBackup` service and `C:\AAMBackup` are still left alone, because the project rules say never to touch them.* |
| P133 | Commit and push regularly on `aam-rclone-go`, without asking each time. Each commit is a verified piece. Replaces "commit when the owner asks". |
| P134 | Version 1 is deliverable software: installable and usable by the client, not a prototype. Everything must work on Windows Server 2016 first; Windows 10 and 11 follow. The release gates in `ACCEPTANCE.md` section 2 apply. Refines C6. |
| P135 | SC-12: when staff move client folders from the old year to the new one in April, the large-deletion mail is acceptable. It names the folders. |
| P136 | SC-17, SC-18: warn about an early or oddly named next-year folder, and about files outside year folders, only if the warning is reliable and accurate. A warning that can be wrong is not shown. |
| P137 | SC-43: large files that change every day (PST, Tally data) are backed up as they are. |
| P138 | Everything listed in `ACCEPTANCE.md` section 8 is accepted as recommended: the release gates, and a restore drill in the harness (files copied back from NAS main, `_versions` and the bucket stand-in and compared). |
| P139 | SC-27: any year left unfinished on a destination is treated like the previous year. It stays held for that destination; "7 more days" backs it up nightly again until its final backup succeeds; "accept and retire" closes it. No separate manual sync. |
| P140 | Version 1 is built for Windows Server 2016 only. Windows 10 and 11 are out of version 1: no build work, tests or proofs for them now. Replaces C6 for version 1; refines P134. |
| P141 | Sonnet or Haiku subagents may be used to run experiments, on the trial box or on the development PC. Refines P126. |
| P142 | The simulation only fakes the program's inputs and watches what happens (`SIMULATION.md`). It never starts a backup or any other work by hand: the program follows its own flow. A person's action is played only where the scenario says a person acts, through the dashboard, command line or installer. The inputs, the flow that must be seen inside, the outputs and the catalogue of common and rare situations are fixed in that document. The program writes a flow trace of every step so the path can be checked, not only the result. |
| P143 | The build runs end to end without waiting for the owner. Anything may be done on the trial box **except restarting it**; the development PC is not restarted either. Power cuts and restarts are simulated by killing or stopping the lab service. Refines P132. |
| P144 | On the trial box the old `AamBackup` service and other services may be stopped or killed when the tests need it. Replaces the "never touch" rule for that service; the no-restart rule (P143) stays. |
| P145 | The real mail (SMTP) login and the real Google Cloud Storage key of the existing install on the trial box (also present on the development PC) may be used for tests. Uploads to the bucket stay small, so no large bill is created: lab data only, under its own folder in the bucket, never the full-size data. Secrets are never written to the repository, the documents, logs kept in the repository, or chat. Refines P124. |
| P146 | The development PC may be used as the real NAS destination for tests, as in the existing install's settings (the login may be in Windows Credential Manager). It is **never woken or shut down**: wake and shutdown are off for it. Refines P124 and P63. |
| P147 | A changed source volume serial number does **not** block the backup. It is reported: one critical mail and a dashboard notice until a user acknowledges it. The run goes on. Blocking stays only for what already blocks: a missing or empty source (SAFE-1) and a backed-up year folder that is missing (P78). Replaces the blocking part of P119. Reason: a disk replaced and restored from backup gets a new serial number, and stopping every backup until someone clicks would do more harm. |
| P148 | Old databases and old installs need not be carried over. Version 1 may be a fresh install: the existing install on the trial box, its database and its settings can be removed and replaced. No work goes into reading or converting data from earlier builds. Upgrade and rollback (OPS-1) apply from version 1 onwards. |
| P149 | Confirmed: every run makes a small test write to NAS main, NAS `_versions` and the bucket before copying (owner, 2026-12-03). |
| P150 | Only the SMTP password and the GCS key must be kept out of the repository, documents and chat. Other trial data (user names in paths, trial folder names) may stay in the repository: it is trial material and will be discarded (owner, 2026-12-03). |
| P151 | Snapshots: delete only what the program created or has a record of. At each start and before each run, check Windows' list against the program's own record and delete those that match. A snapshot with no record is reported and never deleted (owner, 2026-12-03; confirms P67). |
| P152 | Watchdog kill rules after the review of 2026-12-03 (build lead, unattended build, 2026-12-03; the owner may overrule): a kill needs two stale heartbeat readings at least 5 minutes apart with the heartbeat value unchanged. A pass more than 15 minutes after the previous pass only starts a new count. At most one frozen kill per 24 hours; a second freeze in that window raises AAM-SVC-03 and is not killed. A heartbeat more than 30 minutes in the future and unchanged since the last pass counts as stale. This replaces the earlier rule that a future-dated heartbeat is never stale. |
| P153 | Watchdog start rules (build lead, unattended build, 2026-12-03; the owner may overrule): the watchdog starts the service, or raises "stopped again", only after the service has been seen stopped for 16 minutes (Windows recovery goes first). A service in START_PENDING for over 30 minutes raises AAM-SVC-01 as an alert only; it is never killed. |
| P154 | Watchdog state file (build lead, unattended build, 2026-12-03; the owner may overrule): a read error means that pass starts nothing, kills nothing and saves nothing, and raises AAM-SYS-15. A parse error writes a fresh state with last start = now. An unreadable maintenance flag counts as present unless its file time is more than 2 hours old. |
| P155 | Mail (build lead, unattended build, 2026-12-03; the owner may overrule): an incident is claimed in the database before each send (15 minute claim) so two processes do not mail the same alert. When notify cannot send, the watchdog falls back to direct mail. A kill mail is kept pending and retried each pass for up to 24 hours. A duplicate mail is preferred over no mail. |
| P156 | Watchdog mail also goes to a support list, config key `notifications.support`, empty by default (P94). The settings page field is deferred to the UI round (`UI.md` row 29). Decided by the build lead during the unattended build, 2026-12-03; the owner may overrule. |
| P157 | Snapshot creation retry (build lead, unattended build, 2026-12-03; the owner may overrule): busy, no space, unavailable, other and no-device errors are retried once after 10 seconds; timeout, unreadable output and cancel are not retried, because Windows may still have made a snapshot. If no snapshot can be made, the run reads from the drive and is marked "backed up without a snapshot". |
| P158 | 2026-12-03, owner. Files held open and grown in place (Tally-style) can be stale even in a snapshot (experiment E16). Accepted: the backup holds the data as of the program's last save. Staff are asked to close Tally at night but this is not always possible. Real Tally data for a test will come later. |
| P159 | 2026-12-03, owner. File or folder names ending in a dot or a space cannot be copied: skip them, and mail the list so someone can rename them. They must not fail the run or block that night's deletions. |
| P160 | 2026-12-03, owner. A repeated weekly report, monthly report or maintenance run after a backward clock correction is acceptable. The owner asked for a better way using the Windows clock against internet time: proposed by the build lead, not yet confirmed: the scheduler queues nothing (backups, reports, maintenance) while the clock is not confirmed, so no rows are written under a wrong clock; the clock-ahead rules (commit 901602f) stay as a safety net. Owner, same day: when in doubt, try triggering a Windows time sync; trusting the system time is acceptable; the method must be an industry-accepted one, to be researched before it is fixed. |
| P161 | 2026-12-03, owner. Year-folder mode first. Whole-drive mode comes later and may wait if it is hard now. |
| P162 | 2026-12-03, owner. The real NAS is not available soon: wake and shutdown tests on the real NAS are the last step. |
| P163 | 2026-12-03, owner. For tests against the real bucket use the GCS key from the existing Python deployment on the trial box, small data only, own lab prefix (P146, P150 still hold). |
| P164 | 2026-12-03, owner. Mail: one fault, one mail. Do not spam the user. This replaces the repeated mails (for example large deletion once a day for 3 days, reminders while an incident is open). If the behaviour continues, further mail is allowed, but at a slow pace. Owner, same day: one mail per critical issue is also allowed (each critical issue gets its own mail). Confirmed by the owner the same day: one mail when a fault starts, one when it is resolved, open faults listed in the weekly report, and for a critical fault only, a reminder every 7 days while it stays open. |
| P165 | 2026-12-03, owner asked what happens to the weekly check when a destination's schedule is off or the destination is disabled. Accepted by the owner the same day: a disabled destination has no backups, no checks and no missed mails, and the weekly report says it is off and since when; a manual-only destination gets its full check with the first manual run when the last full check is 7 or more days old (this changes the rule that Run now is never a check night), Verify now stays available, and the weekly report warns when a destination has not been checked for 14 days. The same for NAS and cloud. |
| P166 | 2026-12-03, owner accepted the build lead's clock design after web research (summary in `PROGRESS.md`). It replaces the rule that a run pauses whenever the clock cannot be checked (P29, P55, and the pause in commit 4832856). (1) Trust the Windows clock by default. (2) Keep a saved last known good time; a clock earlier than it is wrong (catches a dead battery with no internet). (3) While running, compare the clock with the machine's running time about every minute to detect a jump. (4) When internet time is reachable, compare with it, tolerance 5 minutes. (5) When in doubt, start the Windows Time service if needed and trigger a sync (`w32tm /resync`), then check again; if it is now right, carry on with no mail. (6) Pause and mail only when the clock is behind the last good time, or still disagrees with internet time after the sync. Windows does not correct an error above its limit (15 hours in one Microsoft table, 48 in another) by itself. (7) Offline with nothing wrong: the backup runs. The scheduler queues nothing while the clock is judged wrong (P160). The setup check reports when Windows time sync is not configured. |
| P167 | 2026-12-03, owner. The client's server survey and D: drive listing (`docs/client server evidance/`, kept out of the repo) show today's data organised by department and client, with year folders deep inside and named in many ways. The owner confirmed: the top-level financial-year folder structure is the proposed new layout and the client will move to it from now on. Year-folder mode stays the first mode (P161). Facts from the survey to plan for: the server is a domain controller on Server 2016 with 2 cores; D: is 418 GB with about 52 GB free, which is tight for snapshot storage; about 434,000 files in 41,000 folders; Tally, Winman and Access data are present; long paths are disabled in Windows; a SQL Server VSS writer is present. Open: how the existing data gets into the year folders (a large one-time move looks like a large deletion plus a new copy on each destination), and care with a time sync on a domain controller (P166). |
| P168 | 2026-12-03, owner. The surveyed server is the real machine where version 1 will be deployed. Nothing the program does may crash or destabilise it; it is a production domain controller. Risks of time sync, snapshots and shadow storage on a domain controller are to be researched on the web before those parts are final. Installation happens after the client has moved to the new folder layout. The survey files are never committed. |
| P169 | 2026-12-03, owner. Old financial years: the client moves them into one archive folder. The archive is not part of the nightly or weekly backup; it is uploaded once in bulk. (To design: how the bulk upload is run and checked, where it goes on the NAS and in the bucket, and that the nightly run never deletes it.) **Superseded by P178.** |
| P170 | 2026-12-03, owner. Year folders on the server: only the current financial year's folder until 31 December; from 1 January there are two folders (the current year and the next). Rename tracking and the tight free space on D: are to be planned for (owner: yes to both). |
| P171 | 2026-12-03, owner, after web research (`research/2026-12-03_domain_controller.md`). On a domain controller the program never changes the time: it does not start the Windows Time service and does not run `w32tm /resync`; it only reads the time status and the event log. One mail (P164) when the clock is more than 5 minutes off internet time. Backups pause only when the clock is behind the last known good time or more than 1 hour off internet time. Detection by `Win32_ComputerSystem.DomainRole` 4 or 5. Other servers keep P166 unchanged. If the domain's time server has no external source, a person sets one at install; the program never does. |
| P172 | 2026-12-03, owner. A short read-only follow-up survey goes to the client: time source and configuration, which server holds the PDC emulator role, physical or virtual machine, existing shadow copies and shadow storage, where the AD database and SYSVOL live, and which drive holds the data (the drive listing is of D:, earlier notes say E:). |
| P173 | 2026-12-03, owner. Installation happens after the client has moved to the year-folder layout, so the move never reaches our NAS or bucket; the first run is a fresh upload. No migration work on the destinations. Rename tracking (P170) is for staff renames inside year folders. The first-upload time over the office link must be planned. |
| P174 | 2026-12-03, owner. rclone flags: adopt `--track-renames` (default hash strategy) after one small test against the real bucket with the lab key; do not use `--check-first`. Evidence: `experiments/2026-12-03_track_renames_backupdir.md` (1,200 renames, nothing copied, `_versions` empty) and E1 in `experiments/2026-12-03_rclone_flags_trialbox.md` (a cut-off run left changed files missing from main). Bucket test passed the same day (`experiments/2026-12-03_track_renames_gcs.md`); owner: adopt now, test at full scale later. In code: `--check-first` removed for both targets, `--track-renames` added for GCS (NAS already had it). |
| P175 | 2026-12-03, owner. Snapshot lost mid-run: at install an administrator places the shadow storage for the source drive on another drive with a size cap (on a drive other than the configured source drive; the source is chosen in config, P123; the client's data drive is to be confirmed by the survey, P172), after checking that no existing shadow copies would be lost. The program retries the pass once reading the live drive (P69 fallback); files still locked are skipped (P70). |
| P176 | 2026-12-03, owner. The one-time archive upload (P169) goes to the bucket in the Archive storage class (365-day minimum; reading it back costs more). Its own path, never touched by the nightly sync. **Superseded by P178** (the upload is manual, outside the program). |
| P177 | 2026-12-03, owner. The first full upload (about 400 GB) is one continuous run, done separately by us, not by the nightly schedule. |
| P178 | 2026-12-03, owner. The archive of old years is entirely manual and outside the program: the client dumps old years into one archive folder and we upload it once by hand. From the current year on, year folders sit at the source root next to it (for example `E:\Archive`, `E:\FY 26-27`, `E:\FY 27-28`); nothing is moved later. The program handles only the year folders and must leave every other folder alone. This replaces the design questions of P169 and P176. |
| P179 | 2026-12-03, owner. Nothing is ever deleted at the destinations for a finished year: the old year is left alone and work moves on to the next one. The NAS and the cloud hold the year's final state; changes made to an old year after its final backup are not backed up. (Confirms the retire rule, P13, P30, P71.) |
| P180 | 2026-12-03, owner. Settings, statuses and wording are too complicated and must be standardised. To be discussed before more settings are added; the values `manual` and `off` for `nas.schedule` and `cloud.schedule` (built for P165) are provisional until then. |
| P181 | 2026-12-03, owner. The next year becomes active on 1 January (one year folder until 31 December, two from 1 January). Replaces "from 31 December" in P11 and the default `fy.overlap_activate_on = 12-31`, which activated one day early. |
| P182 | 2026-12-03, owner. Before creating a year folder the program looks for any folder that already matches that year (P17, P85, small variations of capitals and spaces). Only if none exists does it create one, in the naming style of the current year's folder (for example `FY 26-27` gives `FY 27-28`). Fixes a found bug: creation checked only the exact name `FY27-28` and would have made a second folder for the same year next to `FY 27-28`. Rollover rules stay as decided (P11, P14, P15, P84, P179); files outside year folders are ignored silently (P16). |
| P183 | 2026-12-03, owner. Refines P165. When a destination is switched off, its open problems are reported one last time (one email listing them), and the dashboard asks for approval to close them; until someone approves, they stay open. A switched-off destination stays on the dashboard, greyed, as "Off since <date>". The monthly report carries the same lines as the weekly one (off since, 14 days unchecked). *Derived from P165, not asked:* a run queued for a destination when it is switched off does not run (P165: no backups when off). |
| P184 | 2026-12-03, owner. Refines P159. Names ending in a dot or space are mailed once per year folder, covering NAS and cloud together, with one "resolved" mail when they are fixed. Wording and settings standardisation (P180) is discussed after the year work. *Derived, not asked:* the weekly full check skips the same names, so it does not fail every week because of them (from P159: they must not fail the run); a final pass with such names is still SKIPPED_FILES, so it does not retire the year (P83). A deadline extended with "7 more days" also ends at 06:00 the morning after the new last day (from P84). |
| P185 | 2026-12-04, owner. An old year whose folder is empty at its final backup is unusual: it is not retired automatically. It is held like a year whose final backup did not succeed, with a mail, and someone decides with the existing buttons ("7 more days" or "accept and retire"). *Interpretation:* the hold and mail happen when the empty final pass is seen, not only after 1 May. |
| P186 | 2026-12-04, owner. If the old year's final full comparison cannot finish one night (window or budget ran out, or it could not check), that night stays SUCCESS with no failure mail; the year stays open and the comparison runs again the next night. If no clean comparison is made by 06:00 on 1 May, the year is held (P84). |
| P187 | 2026-12-04, owner, after a review (v1 must stay simple and be proven first). `--order-by modtime,descending` is not used in v1. Revisit in v1.1 after one cut-off test on the trial box with the product flags, more than 10,000 pending files (new and changed), and a slow destination. |
| P188 | 2026-12-04, owner. Version 1 uses one read-only clock rule on every server, domain controller or not. The program never changes the time: it does not start the Windows Time service and does not run `w32tm /resync`. Backups pause, with one mail (P164), only when the clock is behind the last known good time or more than 1 hour off internet time. There is no separate 5-minute mail. This replaces the resync part of P166 and the 5-minute mail of P171 for v1; resync for ordinary servers may come in v1.1. |
| P189 | 2026-12-04, owner. Work already built and tested for things the first install does not need (P183 switched-off destination workflow, P84/P185/P186 final comparison) is merged and kept. Nothing more is built in those areas until v1 is proven; the final-year parts are proven on the trial box before 1 April 2027. Nothing built is discarded. |
| P190 | 2026-12-04, owner. A night that stops at the time limit (partial, time limit) is shown on the dashboard only, with no mail. It is mailed only if it keeps happening (3 nights in a row for the same destination and year; the number is adjustable). Matches C1 (warnings on the dashboard only). |
| P191 | 2026-12-04, owner. Year folders are never moved into the archive folder. Finished years stay at the source root, retired (P179). So a backed-up year folder that goes missing is always the P78 stop. |
| P192 | 2026-12-04, owner. Replaces "back up both" in FY-4 for v1: when two folders match one year, that year is stopped on both destinations with one mail naming the folders, and resumes by itself once only one matching folder remains. Other years keep running. |
| P193 | 2026-12-04, owner. The default schedule is NAS at 23:00, then the cloud straight after, both stopping at 06:00 (P57, CFG-3). Nothing runs in office hours by default; times stay adjustable. Replaces the code defaults cloud 18:00 and NAS 01:00. |
| P194 | 2026-12-04, owner. The first full upload (P58, P177) is done by hand with rclone, not by the program. Nothing new is needed afterwards: the destination is accepted through the existing marker flow (SAFE-2), and the first nightly run is a normal sync that finds the files already there. |
| P195 | 2026-12-04, *derived from P159, not asked.* Names ending in a dot or space do not count toward the 200-path rerun limit (P121); the limit stays for locked and unreadable files only. Otherwise more than 200 such names would block deletions every night, which P159 forbids. |
| P196 | 2026-12-04, *derived from P78, P192, FY-3 and P117, not asked.* (1) Two folders for one year (AAM-FY-06) is a critical mail like the P78 stop (AAM-FY-05), because that year is not backed up while it lasts; so P164's 7-day reminder applies. (2) The hand first upload (P194) must use each source year folder's exact name at the destination, or the first nightly run copies the year again under its source name. (3) "Backed up" for P78 means backed up to either destination, so a cloud pass never recreates a folder copied only to the NAS. |
| P197 | 2026-12-04, owner. A failed install check never stops the install (as ARCHITECTURE s17): if the cloud check fails (key, bucket, no internet, TLS, missing rclone), the service is still installed, the failure is shown clearly in the install report and on the dashboard, and it is fixed later. A re-run of install with an answers file rewrites the settings from those answers, so a wrong bucket or key can be corrected by running install again. NAS check results stay warnings. |
| P198 | 2026-12-04, *derived (P110, P105, Fable review), not asked.* `admin_password` is required in the answers file on a first install (otherwise the dashboard has no login to fix anything); optional on re-runs. Install checks run as the administrator running install, not as the service; the report says so, and `aam doctor` is the check as the service. Check results are never written into config (for example a detected wake-on-LAN MAC is printed for the admin to enter). |
| P199 | 2026-12-04, owner. On the trial box the old AAM Backup versions are stopped and disabled (not removed) until v2 has passed its 14-day unattended test; after that v2 is used. The Gmail app password the owner supplied on 2026-12-04 is used for the trial-box tests (set on the box with `aam set-secret smtp_password`, never in the repository, documents or logs); the owner rotates it afterwards. |
| P200 | 2026-12-04, owner. For the 14-night test the NAS destination stays this development PC's `aam_nas` share (P146), so the test source is kept small (under about 2 GB of lab data) because the PC's C: drive has little free space. The development PC stays on and is not restarted for those 14 nights. The trial dashboard's admin password is a test password the owner chose (kept out of the repository; set at install). |
| P201 | 2026-12-04, *derived (FY-11, ARCHITECTURE s13, P8, P49, P93, P190, Fable review), not asked.* The morning check is per open year: a destination is fine only if every open year progressed. A time-limit night (AAM-RUN-01) and a budget-missed night (AAM-RUN-03, same cause) count as progress for the morning check and are mailed only after 3 nights in a row for the same destination and year (P190). A night that ends partial with errors (AAM-RUN-02) is caught by the next morning check (P49 backups failing). "Initial backup complete" (AAM-RUN-07) is not mailed (mail is for trouble and reports, P93). Dashboard-only faults without a destination or year (AAM-FY-03, AAM-NAS-06) are shown in the weekly and monthly reports; a status-page list is UI work for later (UI.md). |
| P202 | 2026-12-04, *derived (SIMULATION row 80 "leftovers removed; next night good", P79, P81), not asked.* A power cut during a NAS transfer leaves rclone's partial files in NAS main; the next sync then ended PARTIAL with errors (lane L00d, night 2). The NAS sync and repair copy use the partial suffix `.aampartial`, and before each NAS sync the program deletes only files named `<name>.<8 hex>.aampartial` in that year's folder (rclone's own delete and filter), after the marker check. A failed cleanup is recorded and the sync still runs. Old `.partial` leftovers from earlier builds are not deleted: the next sync moves them to `_versions` once. Accepted risk: a client file really named `<x>.<8 lowercase hex>.aampartial` would be removed from the NAS copy each night. Evidence: `experiments/2026-12-04_partial_leftovers.md`. |
| P203 | 2026-12-04, Fable on owner's delegation. Bucket versioning: the P121 gate is built for v1, as a **stored confirmation**, not a measurement. A cloud backup run is BLOCKED (new fault AAM-CLD-08, one critical mail, P164, like AAM-DST-09) until a person has confirmed, for the bucket named in the settings, that object versioning is on and old versions are deleted 90 days after they become noncurrent. The confirmation is kept in the database (who, when, which bucket), never in config (P198). It is given by the answers-file key `cloud_versioning_confirmed` or by `aam decide confirm_versioning --target cloud`. A changed bucket name is unconfirmed again. A confirmation that cannot be read never counts as given. Without it the install still completes (P197) and the install report and `aam doctor` say that cloud backups are blocked. Only backup runs are gated; the NAS, the install probe and the weekly check are not. The program does not read the bucket's settings in v1: the key is refused `storage.buckets.get`, and rclone 1.76.0 has no flag that lists object versions (flag list read on 2026-12-04), so a measured check needs new Google API code in the nightly path. That, and re-checking from time to time, are for v1.1. Not chosen: "the RUNBOOK step and the doctor warning are enough". In production the doctor row is always SKIPPED (`cli/doctor_live.go` answers "denied"), so only a tick box would stand between a forgotten step and deletions that cannot be undone. The dashboard button waits for the UI round (`UI.md` row 7, P129); until then the fault text names the command. Every lab install (lanes, L20, the 14 nights) must give the confirmation once this is merged. Build spec: `V1_READINESS.md` section 6a. Refines P68, P74 and P121. |
| P204 | 2026-12-04, Fable on owner's delegation. The v1 lane set; replaces "L00 and L01 to L18 at 14 lab days" (G2) and "L20 A to E" (G3). **G2:** L00 (14 lab days, real NAS share), L01 (14) and L02 (10) pass on the trial box. **G3:** one combined two-year lane, L20, passes: 731 lab days from 1 December, year mode, real NAS share (P146, P200), bucket stand-in, small data. L20 must carry the events of L03, L05 to L10, L12, L18 and of L20 A, B and D; separate 14-day lanes for these are not required. L11 is in L20 if the harness can play it there, otherwise it is a short cut of its own under G2. Shown by another proof, not a lane: L14 (proofs 15 and 16), L17 (the hand first upload and adopt check, P194), L19 (it is G4), L04 and L20-C (one budget-stop night in L20, and the scale run), L13 (a "NAS full" night in L20 where playable, and proof 6). Later, after v1: L15, L16 except a NAS password change where playable, the "staff not slowed" measurement of L08, L20-C as a lane, L20-E (P161), and the domain-controller part of L12 and L20-D (P188: one rule on every server). **Pass** means: every lab day is judged; each day passes, or its failure is ruled in writing as a harness, scenario or environment fault and that day is run again; a product fault is fixed and the lane is run again (L20 from day 1, unless the main session records why the days already judged cannot be affected). The full map, line by line, with what is "must" and what is "where playable", is `ACCEPTANCE.md` section 6a. This waives lanes, not requirements: CAP-1, VER-1, the domain-controller risk and the P199 conflict stay with the owner. Refines P128, P131 and P138. |

## Carried over from the archived feature checklist

Recorded there as decided on 2026-12-03. To be confirmed when `PRD.md` is written.

| ID | Decision |
|---|---|
| C1 | Warnings show on the dashboard only, with no mail. |
| C2 | Locked files on 1 April: do not retire the old year. Retry every night for one month, then ask the user. |
| C3 | A manual-only target still reminds the user when its copy is old, and before the April deadline. |
| C4 | VSS is out of scope for now. See P26. |
| C5 | UI improvements come later. |
| C6 | Install is by EXE and must work on Windows Server 2016, Windows 10 and Windows 11. |

## Open questions

The open items are listed in `PRD.md`, section 9.
