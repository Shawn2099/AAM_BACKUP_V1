# AAM Backup: real-life simulation harness (draft 1, 2026-12-03)

**Read with `SIMULATION.md`**, which fixes the inputs, the flow that must be seen inside the program, the outputs, and the full catalogue of common and rare situations (P142). This document describes the parts and the build order.

A new harness that runs the real program as an office would, for days, while a simulated staff and a simulated server room act on it. It replaces the live-box simulator (`v2/internal/livebox`), which runs the program inside a test with a fake clock and in-memory NAS spies. Decisions: P126–P128. Scenario IDs (SC-*) are from `SCENARIOS.md`; proofs are from `ARCHITECTURE.md` section 18.

## 1. Rules

1. **Nothing faked.** The harness runs the real `aam.exe` as an installed Windows service, the real watchdog task, the real rclone 1.76.0, real VSS snapshots, real files, real file locks, a real SMB share, real SMTP and HTTPS on the machine, and a real database. It talks to the program only the way people and Windows do: files, the dashboard, the command line, the service manager, the network.
2. **Local addresses only.** Every address is on the test machine. No packet leaves it, except the internet time check in real-time lanes.
3. **Wake and shutdown are invoked, not performed.** The program runs its full wake and shutdown code. The wake packet goes to a local address where the NAS actor listens. The shutdown command goes to a lab stand-in that tells the NAS actor to power off. No real machine is ever woken or shut down.
4. **It behaves like people and a server room.** Staff work office hours, leave files open, make mistakes and work late before deadlines. The server loses power, restarts for updates, runs slowly, fills its disks and loses its internet line.
5. **The judge is independent.** The harness decides pass or fail from its own record of what staff did and its own hashes of the files. It never asks the program, or rclone, whether the backup is right.
6. **It never touches production.** On the trial box it stays in `aam_lab` folders, uses its own service name, task name, port and data folder, and never touches `C:\AAMBackup` or the `AamBackup` service.

### The substitutions, all of them

These are the only things that are not the real thing. Each exists only in a lab build (build tag `testseams`); a release build ignores them.

| Substituted | By | Why |
|---|---|---|
| NAS machine | A share on a small virtual disk on the same machine, behind a second local IP address | No second machine yet (P63) |
| NAS power | Wake: a real magic packet to a local address, received by the NAS actor. Shutdown: the lab stand-in for `shutdown.exe` | Rule 3 |
| Bucket | A local folder | Real bucket comes later (P124) |
| Mail server | An SMTP server on the machine (TLS, login) | No real mailbox in tests |
| The date | In time-lapse lanes only: one offset shared by the service, the watchdog and the harness (section 4) | Fourteen days in a few hours; year-end dates |
| Internet time | In time-lapse lanes only: a local HTTPS server that reports the lab date | Follows from the date |
| Service name, data folder, task name, port | Lab names | Production runs on the same box |

What these cannot show is listed in section 9.

### Lab build safety

- **A real machine as the NAS (P146):** when a lane uses the development PC as the NAS, wake and shutdown are switched off in the lab settings **and** the shutdown stand-in stays in place, so two separate things would have to fail before a shutdown command could reach it. The harness checks both before the first run and refuses to start otherwise.
- **A real bucket (P145):** lanes that use it take the demo size only, write under a lab folder in the bucket, and add their upload total to a running count that stops the lane at the cap.

- A lab build refuses to start unless all lab settings are present together. In particular the "NAS may be on this machine" setting is accepted only when the shutdown stand-in is set, so the real `shutdown.exe` can never be aimed at the test machine.
- The product's own rule that it never shuts down the machine it runs on stays in force for release builds.
- A release build must be shown to ignore every lab setting (one test per setting).

### The lab settings contract

One file per lane, read only by a lab build (build tag `testseams`), named by the environment variable `AAM_LAB_FILE` set on the lab service and the lab watchdog task. A release build never reads the variable. The harness writes the file before install and never rewrites it afterwards: the program reads it once per process, and the lab date moves only through the clock offset file (2026-12-03, H2).

| Key | Meaning |
|---|---|
| `lane` | Lane name; part of every lab name below |
| `service_name`, `task_name` | Windows service and watchdog task names (for example `AamLab_L00`, `AamLabWatchdog_L00`) |
| `home` | Lab data folder (replaces `%ProgramData%\AAM`), inside an `aam_sim` or `aam_lab` folder (the harness uses `aam_sim`) |
| `dashboard_port` | Port of the lab dashboard |
| `clock_offset_file` | Path of a small file holding two offsets in whole seconds on one line, `<program> <true>` and a newline (for example `2595600 2592000`), replaced by rename; read on use (at most every 100 ms), both numbers in one read and cached together, so the harness can move the lab date. The program offset gives the program's date (true offset plus the scenario's clock skew); the true offset gives the program's running time (below). The older one-number file (program offset only) is still read: running time is then real time. Missing or unreadable file: offset 0 and a logged fault; after a good read the last good offsets are kept instead, so a read that races the rename cannot throw the date back |
| `nettime_url`, `nettime_ca` | Address of the local time server and the certificate it is checked against. Empty: the real Google address (real-time lanes) |
| `nas_local_ok` | The NAS address may be this machine. Accepted only when `shutdown_exe` is set |
| `shutdown_exe`, `wake_addr` | The stand-in started in place of `shutdown.exe` with the same arguments; the local address and port the wake packet is sent to |
| `cloud_root` | Local folder used as the bucket. Empty: the real bucket from the settings (lanes that use it, P145) |
| `mail_ca` | Certificate the local mail server is checked against |

Rules for the lab build: refuse to start if the file is named but unreadable or incomplete; refuse `nas_local_ok` without `shutdown_exe`; never fall back to a production name or folder; write "LAB BUILD" and the lane into every log start and the dashboard title.

How the product honours it (H2, 2026-12-03; code in `v2/internal/lab`, read only in `testseams` files):

- Every key must be present and no other key may be; the file's checks are those of `sim/labfile.CheckSafety` that need only the file. A bad file stops the program at start (`app.ResolvePaths`), with no fallback.
- The service gets `AAM_LAB_FILE` in its own environment (the `Environment` value of its service key, written by `aam install`). A scheduled task has no environment, so the lab watchdog task runs `aam.exe --lab-file <path> watchdog`; only a lab build accepts that flag. The lab file path may not contain spaces.
- No other keys: the bucket stand-in's key and the dashboard password go in the production way, `aam set-secret gcs_key_json` and `aam set-password`, and the stand-in checks the stored key exactly as the GCS target does (a service-account-shaped JSON). The product never reads the harness's key file and has no way to remove a stored secret, so the cloud actor's `key_removed` and `key_restored` events are marked "not available" (2026-12-03). The harness's key is a fake in service-account shape (`internal/sim/fakekey`), never a real key.
- SMTP host and port come from the program settings (`config.toml`), as in production; `mail_ca` only adds the lab CA.
- The program's clock is `lab.NowFunc()` (real clock plus the program offset) and its running time, which the clock watcher compares the date against to see a jump, is `lab.MonoFunc()` (stage 1 fix H2, 2026-12-04): real running time plus the change in the **true** offset since the service started. A time-lapse skip moves both offsets, so the date and the running time advance together and no jump is seen, and an open clock episode is rechecked 5 lab minutes later. A clock event of the scenario (jump, drift, cmos, fix) moves only the program offset, so the date moves and the running time does not: a real jump, as on a machine. A hold suspends the service and then moves the true offset back by the hold's length, which nets to zero; the running time never goes back. Outside a lab, and always in a release build, both are the plain process clocks (`lab_release_test.go`). Two separate files would pair offsets from different writes and give a false jump whenever a skip landed between the reads, so both offsets live in the one file. Residual: the clock watcher reads the date before the running time, so a skip landing between the two reads gives one false "clock doubted" (rare; one extra check with internet time up).
- In a lab, shutdown.exe is never started from any caller: `winsys` starts `shutdown_exe` with the same arguments, or refuses when it is not set. Wake packets go only to `wake_addr`; with none the send is refused. Under `nas_local_ok` only TEST-NET-1 addresses (192.0.2.0/24) stop counting as this machine; loopback, other addresses and the computer name stay local.

## 2. Parts

```text
aamsim (controller, one process per lane)
  reads a scenario file -> drives the actors by the lab date -> judges every morning
  office actor    staff working on the source share
  server actor    power, restarts, CPU and memory limits, disks, internet, clock
  NAS actor       the NAS stand-in: power state, share, disk, account
  cloud actor     the bucket stand-in: reachable or not, key valid or not
  mail actor      the SMTP server: up, down, password revoked; keeps every mail
  operator actor  a person at the dashboard: login, run now, verify now, decisions, settings
  journal         every action with its time and the hash of every file version (ground truth)
  judge           compares destinations, statuses, mails and leftovers with the journal

real, installed by the real installer path (lab names):
  service aam (lab)   watchdog task (lab)   rclone.exe   VSS   SMB server   Windows Firewall
```

Code: `v2/cmd/aamsim` and `v2/internal/sim/...`, build tag `sim`. The harness does not import product packages that make decisions. It may import `buildinfo` (Indian time) and read the product database read-only, as the support person would.

## 3. The actors

### Office actor (staff)

A seeded, repeatable model of people. Every action goes through ordinary Windows file calls, where possible through the source share (`\\<local address>\...`) as staff PCs do.

| Behaviour | Detail |
|---|---|
| Working day | Monday to Saturday, 09:30–18:30 Indian time; a lunch dip; almost nothing on Sunday and public holidays |
| Ordinary work | Create client folders; add, edit, rename, move and delete documents; copy last year's folder as a template |
| Office save pattern | `~$name` lock file while open; save by temporary file and rename; `~WRL*.tmp`; `Thumbs.db`, `desktop.ini` |
| Files left open overnight | Read-shared (Excel style); the rate is an input |
| Tally-style program | Holds data files exclusively or with byte-range locks; writes in place; sometimes left open at midnight |
| Mail store | One large file (PST style) that changes every day |
| Late nights | Deadline weeks (before 15 April, 31 July, 30 September, 31 October): several staff work to 01:00 |
| Mistakes | Mass deletion; zip a folder and delete the original; rename or move a year folder; delete the empty next-year folder; save files outside year folders; create next year's folder early or with an odd name; two folders for one year |
| Permissions | A partner denies read on a file or a folder to everyone but themselves |
| On the NAS copy | Open, copy, hold open a file on the NAS share (read-only access) |
| Names | Malayalam names, long paths (over 260 characters), spaces, brackets, `# ; + ^ $`, names differing only in case across folders |
| Special writers | Same-size rewrite within 2 seconds; memory-mapped write that changes neither size nor date |

Inputs: number of staff, actions per person per hour, mix of action kinds, file-size distribution, share of files left open, late-night calendar, mistakes by date.

### Server actor

| Event | How it is done |
|---|---|
| Power cut | Kill the lab service and its whole process tree at once, with no notice. The box itself is never restarted (P143) |
| Server off for hours or days | Service and watchdog task stopped; the lab date moves on (time-lapse) or real time passes |
| Windows Update restart at 03:00 | Service stop, pause, start |
| Service crash, crash loop, hang | Kill the process; a lab binary that exits at start; suspend the process |
| CPU limit | Processor affinity for the lab service and its children (for example 2 cores); optional low priority |
| Memory limit | Job-object memory cap on the lab process tree |
| Slow or busy disk | A second process doing heavy reads and writes on the source volume |
| Source volume full, shadow storage small | Small virtual disk as source; `vssadmin resize shadowstorage` on that disk only |
| Snapshot cannot be made | VSS service disabled for the moment (restored after); a competing snapshot creation |
| Snapshot lost mid-run | Shadow storage cap exceeded by heavy overwrites during the run |
| Another tool's snapshots | A "Previous Versions" style snapshot on the lab volume before the run; it must still exist after |
| Internet down | Windows Firewall rule blocking outbound traffic for the lab `aam.exe` and `rclone.exe` only |
| Slow line | `--bwlimit` in the lab settings |
| Clock wrong | Time-lapse lanes: the lab date jumps or runs ahead while internet time does not. The real clock is never changed |
| Antivirus | `rclone.exe` renamed away; a destination file held open during the run |
| Program data disk low | Fill the lab data volume to under 1 GB free |
| Upgrade | The real installer run over the running lab service |
| Source switched | Operator changes the source to another drive; or a different volume is mounted at the same letter |

### NAS actor

The NAS is a share on a virtual disk, reached at a second local IP address, with its own local Windows user.

| State or event | How |
|---|---|
| Off | Share removed and port 445 blocked for that address |
| Wake | Listens for the magic packet at the local address; checks the MAC; after a boot delay (input) opens the port and the share |
| Does not wake | Ignores the packet for a set period (one night, ten days, across a year end) |
| Shutdown | The stand-in receives the program's exact `shutdown` arguments, records them, and powers the actor off after the delay |
| Does not shut down | Stand-in returns the Windows refusal code; or the actor stays on |
| Password expired or changed | The lab user's password is changed |
| Login clash | Another connection to the same address under another user (error 1219) |
| Disk full, 80% full | The virtual disk is small; a filler file sets the level |
| `_versions` not writable | ACL on the lab share folder |
| Staff file open | From the office actor |
| Always-on NAS | Wake and shutdown turned off in settings |

### Cloud, mail and operator actors

- **Cloud:** the bucket folder becomes unreachable (ACL), read-only, or reachable but slow; the key file is removed.
- **Mail:** server down; login refused (password revoked); slow; back up. Every mail is kept with its time, list and subject.
- **Operator:** through the real dashboard over HTTPS: log in, read the status, Run now, Verify now, "7 more days", "accept and retire", accept a destination or a new source volume, change schedules and budgets, switch the source, change the NAS password, add a login. Also calls `aam doctor` and `aam status`. The operator reads mails and reacts after a human delay (an input, for example next working morning).

## 4. Time

Two kinds of lane.

- **Real-time lanes.** Real clock, real internet time check, real nights. Used for the 14-night soak and for anything where timing itself is the subject (watchdog, window end).
- **Time-lapse lanes.** The lab date is the real clock plus an offset kept in one lab file. The service, the watchdog and the harness all read it; the local time server reports it. The controller moves the offset forward through hours when nothing is happening and lets time run at real speed whenever the program is working or a schedule point is within five lab minutes. So real work always takes real time; only waiting is skipped.
  - A wrong clock is made by letting the lab date and the local time server disagree.
  - The program sees a skipped idle period much as it would see the machine resuming from sleep. Any result that could be caused by this is repeated in a real-time lane before it is believed.

The real clock of the trial box is never changed: the production service depends on it.

### Feeding the clock (P131)

The lab build takes its two time inputs from the scenario, so any clock history can be played to the real program on the real machine.

- **The machine's date** as the program sees it: the lab offset. The scenario can let it run true, jump forward or back, drift by minutes a day, or start years out (a dead battery).
- **Internet time:** the lab build reads the address of the time server from a lab setting instead of Google's. The harness runs that server on the machine, over HTTPS with a lab certificate, and the scenario says what it answers: the true lab date, a different date, nothing (line down), a slow answer, or a certificate that is not valid for the date.
- In a lab build the certificate check uses the lab date, as Windows would use the machine's date. So "clock years out, so certificates fail" happens for real.
- A release build ignores both settings and always asks Google (one test proves it).
- **Domain role (P171), to be added:** the clock lanes also need the program to see the machine as a domain controller or not, and to see whether a sync was asked for. How the lab build takes this (a lab setting like the other two) is not designed yet; the real `Win32_ComputerSystem.DomainRole` of the lab machine is not changed.

| Clock event in a scenario | Machine date | Internet time |
|---|---|---|
| `clock ok` | true | true |
| `clock jump +30d` then `clock fix` | ahead, then true | true |
| `clock back -2d` | behind | true |
| `clock drift +3m/day` | slowly ahead | true |
| `clock cmos 2019-01-01` | years out | true (certificate fails) |
| `nettime down` | true | no answer |
| `nettime wrong +1d` | true | a day ahead |
| `nettime slow 40s` | true | late answer |

### What holds real speed (2026-12-04: H1, H3, H7 and audit F2)

The time-lapse may skip only where the program does nothing on its own. In a product lane (`cmd/aamsim/product_windows.go`, rules in `internal/sim/timelapse`, database reads in `internal/sim/labdb`):

- **Points** (real speed from `--near` before them): the program's schedule; scenario events (not the end of a state); and the program's own timers, read read-only from the lab database through the product's `store` package and its own rules: a QUEUED row's `not_before` (a retry, a clock-pause recheck) and `deadline_at` (the 06:00 stop), a held mail's `held_until`, the resend of a mail whose last attempt failed (`notify.MailResendAfter`), the critical reminder (`notify.NextRepeatAt`), the light jobs of `sched.Jobs()` from the lane's settings, the watchdog's 07:00 (`watchdog.MorningHour`), and the end of the startup grace of a new service process (`sched.StartupGrace`, lab wall time). Program times are put on the lab timeline with the program clock's current skew.
- **The window after a point is observed, not fixed.** It closes only when a tick that saw the point has returned, and nothing is working. The tick writes its heartbeat first and queues its jobs after, so the heartbeat at or after the point is not enough: the window waits for the next heartbeat, which proves that tick returned (ticks run one at a time; `timelapse.Ticks`), and the database is read again on each new heartbeat, so whatever the tick queued holds real speed as a runnable or RUNNING row. (L20b day 5, 2026-12-08: the skip landed 139 ms after the 05:00:37 tick queued maintenance; its clock step had taken its time before the skip and asked internet time after it, a false CLK-03 with skew -7072 s.) Heartbeat times are put on the lab timeline through the offset history. The window never holds while the scenario has the server off, and it is cut after 60 lab minutes (`timelapse.DefaultMaxOpen`; logged) when no tick after the point returns. Cost: about one more real minute per point where the program does not work on. `--after` applies to dry runs only.
- **Working:** a RUNNING row (service running, server on), a runnable QUEUED row, or a mail action whose time has come and that the program has not taken (each for at most 10 real minutes, then logged), rclone of the lane, a recent trace record, an open run in the trace, a watchdog pass that is due. A lab database that stays unreadable for 10 minutes while the service runs stops the lane.
- **Watchdog passes at lab cadence (H3).** After each install the lab watchdog task's time trigger is switched off (its 10 real minutes are random lab times); the boot trigger and the task stay. The harness runs a pass through the task (`schtasks /Run`, the product's account and command line) after each schedule point, at 07:00 of the program's clock, and every 10 lab minutes while the clock runs at real speed; never while the scenario has the server off; and only once a heartbeat newer than both the wanted time and the last skip exists (or the program has written none for 150 s at real speed: it is stopped or frozen, which is what the watchdog is for). It waits for `last_run` to move.
- **State changes 10 s early (H7).** A scenario event's start and end are applied 10 s before the nominal time, so the actor has finished before the program's clock reaches it; the journal notes both times. The timer lint (`scenario.TimerClashes`, test `TestL20TimerLint`) fails when an event boundary lies within 2 minutes of a program timer, unless the event is marked `deliberate = true`.
- **Harness-timing check (F2).** At each morning judgment the job rows due since the last check are read back. A row that started more than 3 minutes after it could start (its due time or `not_before`, after a server-off, service-down or startup-grace interval, after the worker's previous row), started after its deadline, or was closed MISSED or left QUEUED past its deadline makes the day **DAY INVALID (harness timing)**, whatever the files and mails say. The lines are in the day row's `invalid` (named `timing` before F1).

### What the day verdict trusts (audit fixes F1, F3, F4, F5, F7, F8; 2026-12-04)

The harness never reports OK for something it did not observe (`docs/reviews/2026-12-04_harness_honesty_audit.md`). A day is **DAY OK**, **DAY DIFF** (the product differs from the expectation) or **DAY INVALID** (the harness did not observe what it planned; no evidence either way). One list, `DayRow.Invalid`, holds every reason as `<kind>: <detail>`, and `timeline.DayVerdict` names the kinds and keeps the product's own verdict in the text:

- **event failed / event did not fire (F1).** An event is recorded as fired only after its function returned without an error. An event that errored, a planned event that never ran, and a trace-triggered event whose step never came before the morning judgment of its night (the trigger's limit, was the next noon) make the day invalid. The overseer's Health line starts `INVALID:` for them. An operator action that was refused (Run now or Verify now not accepted), not available, or a `decide` command with a non-zero exit is an error; `doctor` and `status` report through their output, so their exit code is not. The fired events and event errors of days not yet judged are kept in `state.json` (`fired`, `event_errors`) at every morning and at each chunk end, so a resumed day is checked with what the earlier chunk saw; after a crash they are missing and such events read "did not fire" (nothing is assumed).
- **clock seam (F3).** A `clock doubted` line, or a clock check that paused backups or left an episode open, in the program's own log during the row, with no clock or internet-time event of the scenario around it (the event's span from 10 s plus one tick before its start, H7, to its end plus the recheck margin), makes the day invalid.
- **judge floor (F7).** A full judgment must have checked in main at least 90% of the files the source holds at the morning (same ignore rules). A judge ledger that cannot be read is a judge error (DIFF), never "no history", and it is not overwritten.
- **run rows.** Statuses come from the product's run rows read through `store` (`labdb.ReadTimings`, F4), not from trace words: `<fy> <STATUS> <fault> <reason>`. A lab database that cannot be read at the morning makes the day invalid. Dry runs and the stand-in have no rows and keep the trace words.

Status expectations (F4, backward compatible): `ok` (default) every backup row of the night SUCCESS; `none` no row ran (a MISSED row, the product's record of a night it could not run, is no run); `fail` a row ran and did not end SUCCESS; `any`/`?` not judged, **but a night with no row at all is a difference (F5)**; anything else is words that must all appear in one row: a status (`SKIPPED_FILES`, `FAILED`, `MISSED`), a fault code (`AAM-NAS-01`), a reason (`budget`), or several (`MISSED budget`).

**Nights with no trace record (F5)** are judged too: nothing lost since the last good run, and main unchanged (every file in main is the version the last good judgment saw or a version staff really wrote; anything else is a change without a copy). Such a night does not count towards the gap counter.

**Lane summary (F8).** `report.md` and `daytable.md` start with the counts of OK, DIFF and INVALID days and of days with something not judged (mail `?`, status `any`, a destination's files), with the reasons; aamsim writes the same line to `results\summary.txt` at every morning judgment, and the L20 launcher prints it to the status file at each chunk end and at DONE (`SUMMARY at ...`).

### Holding the lab clock (L20)

A long lane shares the trial box with the real install of the 14-night trial, which runs every night at 23:00. The L20 launcher (`tools/harness/box_lane_l20.ps1`) therefore asks for a **hold** from 22:30 box time (`<lane>\hold.request`). aamsim freezes the lab clock at the first moment the lab program is idle: the lab watchdog task is disabled and the lab service process is suspended (`hold.state` records it, so a crash during a hold is undone at the next start). The lane stands still until the real install's night is done (no rclone.exe outside the lab folders for 10 minutes after one was seen, or none seen 45 minutes after 23:00), at the latest until 03:00; then the clock continues from the frozen instant, so the program never sees its clock go back or jump. The overseer can ask for the same hold (`hold.oversee`) when the box's lab drive is low, and stops the lane cleanly (`stop.request`) on a hard problem. Speed (owner, 2026-12-04): real speed `--near` before a point, after it until a tick that saw the point has returned (see "What holds real speed"), and while the product works plus `--quiet` after its last trace record; none for the end of a state. How to pause, resume and stop: `docs/experiments/L20_README.md`.

### How long a lane takes

Only waiting is skipped, so a lane lasts as long as the program's own work. A quiet lab night with the small data size is expected to take a few real minutes. Fourteen lab days should take about an hour and two lab years one to three real days. These are estimates; the first runs will give the real figures. Several lanes can run side by side, each with its own lab service name, port, data folder and drives.

## 5. The judge

Every lab morning, and at the end of the lane.

| Check | Rule |
|---|---|
| Main copy | A file not touched since before the night's run began must be at each destination with the same hash. A file changed during the run may hold any version that existed between the run's start and end |
| Deletions | A file deleted before the run began is gone from main; on the NAS it is in `_versions` |
| Nothing lost | Every version that was ever backed up and then changed or deleted within the retention period is in main or in `_versions` (NAS) |
| Never backed up | Lock and temporary files, files outside year folders in year mode |
| Closed years | In year mode, years already finished when the lane starts (older than the current year; the previous year is retired at first use, install floor) are not expected at a destination: closed years reach it only by the hand first upload (P191, P194), which the lab does not play. The judge also does not flag them if present. The product's own control files at the destination root (`.AAM_TARGET_MOUNTED`, setup canary and probe) are never offenders |
| Skipped files | Exactly the files the journal knows were unreadable are named as skipped; no others |
| Honest status | SUCCESS only when the judge's own comparison is clean; a clean comparison is not reported as failed without a named cause |
| Years | Open, final, held and retired states per destination match the calendar and the scenario; no retirement with a skipped file; no year folder recreated |
| Mail | The exact set expected: each critical mail present once per day at most, none missing, none extra, none for warnings |
| Restore drill (P138) | On set days the operator copies files back from NAS main, NAS `_versions` and the bucket stand-in; each must equal the version in the journal |
| Time | Nothing scheduled ran outside the window; manual runs excepted |
| Leftovers | No snapshot made by the program remains; snapshots made by others still exist; no stray rclone process; NAS off when it should be |
| Told in time | A stopped or failing backup produces a mail by the next 07:00 check |
| Safety | No path outside the lab roots was written; the production service has the same process ID as at the start |

Output per lane: a result file (pass or fail per check per day), the journal, every mail, the program's logs and database, and a short report in `docs/experiments/`.

## 6. Inputs

A scenario is one TOML file under `v2/internal/sim/scenarios/`. New scenarios need no code.

| Group | Inputs |
|---|---|
| Lane | name, seed, start date, days, time-lapse or real-time |
| Machine | cores, memory cap, source drive and folder, data volume size, shadow storage cap, bandwidth limits |
| Program | mode (year or whole), schedules, window, budgets, retention, check days, wake and shutdown on or off |
| Data | files and GB per year folder at the start, size and type mix, large daily-changing files, name styles |
| Staff | head count, hours, actions per hour, action mix, share of files left open, late nights |
| Events | a dated list: actor, event, parameters (for example `day 4 02:10 server power_cut`, `day 4..7 server off`) |
| Operator | reaction delay; dated actions |
| Expectations | per day: statuses, mails, year states; anything not listed must be "normal night" |

Standard sizes: **demo** (about 500 files of 1 to 5 MB, about 1.5 GB in all, for the small-scale demo), **small** (2 GB per year, for quick runs), **office** (20 GB per year, about 1 GB changed per day), **full** (200 GB per year, 10 GB changed per day; one lane only).

## 7. Scenario lanes

Each lane is run on the trial box. "Days" are lab days.

**For v1 (P204):** L00, L01 and L02 are run as lanes. The events of L03, L05 to L10, L12 and L18 are played inside one combined two-year lane L20 on the real NAS share; L11 too if the harness can play it there. The others are shown by another proof or come later. The map and the pass rule are in `ACCEPTANCE.md` section 6a. The table below stays as the description of each lane's events and of what must be seen.

| Lane | Days | What happens | Must show | Covers |
|---|---|---|---|---|
| L01 Ordinary fortnight | 14 | Normal staff; files left open; Tally open some nights; a client folder renamed; a folder zipped and deleted | Both destinations match every morning; no mail; open files copied from the snapshot | SC-01, 02, 03, 11, 13 |
| L02 Three-day outage | 10 | Power cut at 02:10 on night 3 during the NAS run; server off for 3 days; back at 10:00 | Nothing runs in the daytime; catch-up that night; leftover snapshot removed at start; NAS left on is shut down; one mail at most; destinations match the next morning | SC-10, 29, 30 |
| L03 NAS off for a long time | 21 | NAS does not wake for 10 nights, then returns; variant: off across 31 March | Cloud good every night; one NAS mail, not ten; NAS catches up; in the variant the old year is held for the NAS only | SC-27, 33 |
| L04 Slow server | 7 | 2 cores, memory cap, busy disk; 50 GB copied in on day 2 (office size scaled) | Runs stop at the window end and continue; both years progress; cloud not starved; heartbeat stays fresh; watchdog kills nothing | SC-19, 56 |
| L05 Internet down | 8 | Line down Friday night to Monday; line drops for minutes during an upload; mail server down two days | Clock trusted while offline with nothing wrong (P166): the NAS backs up, the cloud fails with a named cause; one summary mail when back; catch-up; no critical mail lost or sent twice | SC-38, 39, 41 |
| L06 Year end | 6 | 29 December to 3 January. Variants: server on; server off over New Year; no internet on 1 January; staff made the next folder early with an odd name | 31 December night: nothing new, one year open. From 1 January: next-year folder used or created once; backed up from the first run started on or after it; no alarm for an empty folder | SC-17, 21 |
| L07 April | 35 | 28 March to 2 May. A clean old year on one destination; on the other, one unreadable file all month; staff move client folders from old to new year | Final backup counts only from 1 April; full compare runs; clean destination retires; the other is held on 1 May; "7 more days" then "accept" by the operator. Variants: the final full compare cannot finish one night (stays SUCCESS, no failure mail, repeated next night, held if none is clean by 06:00 on 1 May, P186); an empty old year (held with a mail, P185) | SC-12, 22, 23, 24 |
| L08 Deadline week | 6 | Staff until 01:00; many open and locked files; saves during the run | No torn file; saves after the snapshot arrive the next night; staff file opens not slowed noticeably | SC-50 |
| L09 Mistakes | 8 | 8,000 files deleted by mistake; a year folder renamed (small change, then a real rename); empty next-year folder deleted; files saved outside year folders; two folders for one year | Deletions applied and recoverable; one mail, retried until sent (P164); names ending in a dot or space mailed once per year folder (P159, P184); small rename keeps the same destination folder; real rename stops that year with one mail and changes nothing at the destination | SC-15, 16, 18, 28 |
| L10 Unreadable things | 8 | A denied file; a denied folder; the same file denied for 4 nights; a file held open on the NAS | Other files copied and other deletions applied; folder copy untouched; critical on the third night; recovery when access returns | SC-04, 05, 20 |
| L11 Snapshot trouble | 6 | VSS disabled one night; competing snapshot; shadow storage too small so the snapshot is lost mid-run; another tool's snapshot present | Runs from the drive and says so; a lost snapshot gives FAILED with nothing deleted; the other tool's snapshot survives | SC-08, 09, 47 |
| L12 Clock | 8 | Lab date a month ahead for a day, then corrected; date years out after a power cut; the same on a lab domain controller | Every server alike (P188): no sync; paused with one mail only when behind the last good time or over 1 hour off internet time. Nothing purged while paused; no year action; mail stored and sent after; schedules resume at once | SC-44, 45 |
| L13 Disks | 6 | NAS reaches 80%, then full; program data volume low; source volume nearly full | Warning at 80%; when full the run fails and every file is in main or `_versions`; repair after space is freed | SC-37 |
| L14 Service trouble | 4 (real time) | Crash once; crash loop; hang; stop by a person; upgrade over a running backup | Three restarts then none; one watchdog start per 24 hours; hang killed after two checks; long run not killed; one mail each; upgrade clean | SC-32, 49, 51, 52 |
| L15 Source switched | 6 | Operator moves the source to another drive; later a different volume appears at the same letter | Checks rerun; volume accepted by the operator; nothing mirrored from an unaccepted volume | P119, P123 |
| L16 NAS account and power | 6 | Password changed; login clash; NAS refuses shutdown for 3 nights; always-on NAS variant | Named fault; cloud unaffected; one mail after 3 nights; recovery after the new password is saved | SC-34, 35, 36 |
| L17 First upload | 5 | Full-size data, slow line, several nights | Continues each night inside the window; no "not finished" mail; failure for another cause still mails | P58, P76 |
| L18 Damage | 4 | A destination file's bytes changed (same size); a memory-mapped change at the source; the weekly check night | Reported; recopied; then matching; never a false VERIFIED | SC-07, 54 |
| L19 Soak | 14 (real time) | L01's staff, real clock, real internet time | As L01, unattended | "version 1 is done" test |
| L20 Two years | 730 | See section 7a | See section 7a | Everything over time |

Scenarios needing hardware or a real bucket are in section 9, not here.

### 7.0 The small-scale demo (first thing to run)

A real office in miniature, to watch the program work and to see where what happens differs from what is expected. It is the first lane built (step H3) and is rerun after every product phase.

- **Size (owner, 2026-12-03):** about 500 files of 1 to 5 MB each at the start, about 1.5 GB in all, spread over the two year folders; new files the staff add are the same size. 4 staff; 14 lab days starting in late December, so the year-end step is in it.
- **Life:** the staff model seeds the folders, then each day adds, edits, renames, moves and deletes files, leaves a few open overnight, and runs the Tally-style program on some nights.
- **A few events:** one deletion mistake (day 4), one file a partner locks away (days 6 to 8), a power cut during the night run (day 9), NAS off for two nights (days 11 and 12).
- **Machine:** real installed lab service, real rclone, real snapshots, on the trial box; NAS and bucket as local stand-ins.

**What you get: expected against actual.** One report (`docs/experiments/<date>_demo.md`, with the raw data beside it) with a row per lab day and destination:

| Column | Content |
|---|---|
| Day, date | Lab day and date |
| What staff did | Counts: added, changed, renamed, deleted, left open, locked |
| Events | Faults and operator actions that day |
| Expected | Status per year, files that should be copied, deleted, skipped; mails that should go; year state |
| Actual | The same, from the program's records and the destinations |
| Judge | Match or the exact differences: files, statuses, mails |

Below the table, every difference is listed with the file or mail concerned, the lab time, and the program's log lines for that run. A difference is either a fault in the program or a wrong expectation; each is decided and written down, and the scenario or the program is corrected.

### 7a. The fourteen-day and two-year simulations (P131)

Two lengths are standard for every condition set below: **14 lab days** (quick, run after each product phase) and **2 lab years** (run before release and after any change to years, time or retention).

The two-year lane starts on 1 December (L20: 4 December 2026, owner 2026-12-04) and runs for 730 lab days, so it crosses two New Years (31 December into 1 January; the next year activates on 1 January, P181) and two Aprils. Each variant is its own lane and they run side by side. **For v1 (P204) there is one combined lane of 731 lab days** carrying A, B and D; C and E come later.

| Variant | Conditions |
|---|---|
| A Calm | Normal staff, nothing goes wrong. The base line |
| B Real life | Faults spread over the two years, from a seed: several power cuts, one 3-day and one 9-day outage, NAS off for 10 nights and once across 31 March, internet down for a weekend several times, mail password revoked once, update restarts in the window, staff mistakes each quarter, deadline weeks, an unreadable file through one April |
| C Slow server | 2 cores, memory cap, busy disk, slow line; one large copy each quarter |
| D Bad clock | The clock events of section 4 spread over the two years: jumps ahead and back, drift, a dead battery after a power cut, internet time down or wrong, including on 1 January and 1 April; part of the lane with the lab machine in the domain-controller role (P171: no sync, one mail, pause only when behind the last good time or over 1 hour off) |
| E Whole-drive mode | Variant A and part of B without year folders |

What only the long lanes can show:

| Subject | Must show |
|---|---|
| Years | Each year opens on 1 January (nothing new on 31 December), gets its final backup in April and retires, twice, per destination; a held year is handled by the operator; no year is recreated or backed up after it retires |
| Old versions | A file deleted or changed on lab day N is in `_versions` until day N+90 and gone after; nothing is purged while the clock is judged wrong (P166) |
| Checks | About 104 weekly checks per destination: none falsely VERIFIED, none silently missed; planted damage is found and repaired |
| Reports | About 104 weekly and 24 monthly reports, each sent once, each agreeing with the judge's own record of that period |
| Mail | The whole two years' mail is exactly the expected set; a calm lane sends reports only |
| Growth | Database, logs and run folders stay within their limits; the program's own housekeeping keeps up; no slow-down from the first month to the last |
| Leftovers | No snapshot, process or connection of the program is left after any night |
| Recovery | After every fault in variants B, C and D the destinations match again within the expected number of nights, with no person involved unless the scenario says so |
| Clock | No backup, purge or year step happens while the clock is judged wrong (P166, P171); offline with nothing wrong the backup runs; nothing written while the clock was wrong stops later backups |

Output of a long lane: the daily result table, one line per lab day (statuses, mails, year states, sizes), every failure with its lab date, and a summary report. The lane can be stopped and resumed from its last complete lab day.

## 8. Build order

| Step | Work | Done when |
|---|---|---|
| H1 | Scenario file format; journal; office actor (ordinary work, Office pattern, locks); judge for main copy, deletions and nothing-lost | The actor and judge pass their own tests against a plain rclone sync on local folders, including a deliberately wrong backup that the judge must catch |
| H2 | Lab settings in the product (service name, data folder, task name, port, date offset, NAS on this machine with the shutdown stand-in, bucket folder); tests that a release build ignores each | Lab service installs beside production on the trial box and is removed cleanly |
| H3 | Server, NAS, cloud, mail and operator actors; time-lapse controller; the expected-against-actual report | The small-scale demo (section 7.0) runs end to end on the trial box |
| H4 | Remaining judge checks (mail, years, time, leftovers, told in time); flow-trace checks and the per-night timeline (`SIMULATION.md` sections 3 and 5); expected results from the rule table (section 6) | L02 and L03 run |
| H5 | The other lanes, the step cuts, the pairs and the life generator (`SIMULATION.md` sections 7 and 8), as the product phases that they test are finished | Each lane's row in the results table; every catalogue row run |
| H6 | Retire `internal/livebox` | New harness covers what it covered |

The judge must be shown to fail: for every check there is a test that feeds it a wrong backup, a missing mail or a leftover snapshot and expects FAIL.

## 9. What the harness cannot show

Left for the real NAS and bucket (phase H of `archive/PLAN_2026-12-03_draft.md`):

- wake from power-off, remote shutdown and login on a real second server (Proofs 5, 5b);
- a real NAS disk filling (Proof 6);
- bucket versions, the 90-day rule and cost (Proof 7); content comparison against a real bucket (Proof 14);
- real upload speed; real Gmail delivery; real Tally data opening after restore (Proof 3);
- Windows 10/11: out of version 1 (P140);
- a real power cut with the disk cache lost, and snapshots across a real restart: the trial box is never restarted (P143).

## 10. Results

| Lane | Date | Size | Result | Report |
|---|---|---|---|---|
| L20 stage 1 | 2026-12-04 | 14 lab days | Ran, not valid: it predates the harness fixes of the day (judge, clock seam, statuses) | `experiments/L20_README.md` |
| L20b (stage-1 rerun) | 2026-12-04 | 14 lab days | Running on the trial box from 14:15 (kit `lab-85870eb`, before the A1 and clock-seam fixes); days 1 to 4 DIFF or INVALID for those reasons | `experiments/L20_README.md` |
