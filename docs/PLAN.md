# AAM Backup: build plan (draft 1, 2026-12-03)

How `ARCHITECTURE.md` (draft 6) is built. Decisions are in `DECISIONS.md` (P117–P122 belong to this plan). Paths are under `v2/internal/`.

**Target (P140):** version 1 is built and proven for Windows Server 2016 only. Windows 10 and 11 get no build work, tests or proofs in version 1; on them the program is unsupported, not blocked.

**Fresh install (P148):** old databases and installs are not carried over. No effort goes into converting data from earlier builds; the existing install on the trial box may be removed and replaced. Database changes during the build still go in as numbered migrations, so that upgrades work from version 1 onwards, but they do not have to handle every old state.

**Experiments (P141):** Sonnet or Haiku agents run experiments on the trial box or the development PC; the main session reads and checks their reports.

## 0. Plan from 2026-12-04: remaining work to the v1 release

This section is the current plan. It replaces the order table in section 7 and the phase order in section 2 for what is left. The order is the owner's. Feature freeze is in force (P217): each step is a fix or a proof, never a new feature. State of each step: `STATUS.md`, top section. Findings: `reviews/FINDINGS_TRACKER.md`. Gates: `ACCEPTANCE.md` section 2.

| # | Step | What it is | Gate | Depends on |
|---|---|---|---|---|
| 1 | Review fixes | Merge `p211-p212-fixes` (P211 to P215), `fix-pipeline-r1` (R1-1 to R1-9), `fix-upgrade-path` (R4-1, R4-2, R4-5), `fix-store-growth` (R3-1 to R3-9). Then the held clock and year fixes R2-1 to R2-5, after P215 is merged. Each fix has a test that fails on the old code. Update the tracker at each merge | G8 | — |
| 2 | Night-7 upgrade | Upgrade the running 14-night install once, around night 7, to the build with P211 to P215 (P216). First upgrade over a running service on Server 2016. The nights before and after both count | G4, G6 | 1 (at least `p211-p212-fixes` and `fix-upgrade-path`) |
| 3 | L20: 14-day stage, then two years | The combined lane on the real NAS share (P204). First a 14-day stage; when it judges clean, extend to 731 lab days. It holds at 22:30 until the real 23:00 runs end. Evidence is copied off the box and never cleaned up | G3 | — (branch `l20-two-year`) |
| 4 | Scale test | On the trial box with local stand-ins for NAS and cloud, at the client's file count, about 434,000 files (P210). After L20 is launched. The two speed-ups (partial-file scan only after a crashed run; reuse of destination listings) are decided after it | — (`V1_READINESS.md` gap 6) | 3 launched |
| 5 | Restore and hand-first-upload trials | Restore a whole year folder from the NAS and from the cloud with `aam restore` (P214); one file and one older version by hand. Hand first upload with rclone, then install, then `aam decide adopt_target` (P194, P196) | — (gaps 5, 14) | 1 |
| 6 | Short lanes | L00 (14 lab days, real NAS share), L01 (14), L02 (10), by the pass rule of `ACCEPTANCE.md` section 6a. A denied file must be exercised (P70) | G2 | 1 |
| 7 | Release checks | Release build ignores lab settings; `go vet`, tests with the real rclone, `govulncheck`; licences file regenerated. Running now; rerun on the final build | G7 | 1 for the final run |
| 8 | Domain-controller test | Promote the trial box to a domain controller and test there. Only after the 14 nights and the two-year lane (P209) | — (gap 18) | 2, 3, and the 14 nights ended |
| 9 | Client prerequisites | The follow-up survey (`CLIENT_FOLLOWUP_SURVEY.md`, P172); the client's move to year folders (P173); shadow storage placed on another drive (P175) | — | client |
| 10 | Client install | `RUNBOOK.md` | — | all gates; 9 |

**In parallel:** front-end work with Google Stitch, on the `ui` branch, after the feature-freeze work. It does not block the steps above and is not merged into `aam-rclone-go` before v1 unless the owner says so.

**Running through all of it:** the 14 real nights (G4), started 2026-12-04, to about 2026-12-18. A morning check each day (`experiments/2026-12-04_trial_14night_deploy.md`).

**Not placed in this order:** `V1_READINESS.md` section 6 lists further gaps that block v1 (watchdog proof 15, dashboard checklist, weekly check and repair on the real destinations, offline and NAS-off nights, snapshot trouble, antivirus on the unsigned build). Those that L20 carries are shown by step 3 (P204); the owner has not placed the others.

## 1. Reuse or rewrite

| Code | Choice | Why |
|---|---|---|
| `store`, `config`, `secrets`, `mail`, `applog`, `runlog`, `clockcheck`, `nas`, `cloud`, `report`, `web`, `doctor`, `core/fy` state machine, `core/schedule`, `rclone/exec.go`, the JSON log reader | Keep, patch | The review faults in them are local. |
| Backup path in `core/runner` (`executeBackupRow`, `measure.go`, `decision.go`), `rclone/classify.go` | Rewrite | Built around the dry run, the deletion hold, COPY_ONLY and a deadline counted from the scheduled time. All of these go. |
| `watchdog` | Rewrite | Not working (R1, R2); the rules changed (P102). |
| Dry run, `guard/g3.go`, allow-deletes decisions, `--max-delete`, COPY_ONLY, `verify/retiredwatch.go`, first-upload session and seed speed limit, `watchdog/overdue.go`, `setup/account.go` | Delete | Removed by P43, P13, P52, P58, P102. |

## 2. Phases

Each phase is tested through the real wiring before the next one starts. "Steps" are those of `ARCHITECTURE.md` section 22.

| Phase | Work | Steps | Pass |
|---|---|---|---|
| 0 | Proofs 1, 2, 4, 8, 11, 13. Save real rclone logs as test fixtures. | 1 | Recorded in `experiments/` |
| A | Local System; fourth recovery entry; database migration 002; statuses; delete the code listed above. | 2, part of 6 | `sc qfailure` shows no action after 3; tests pass |
| B | New run pipeline: snapshot, guards, sync, skip rerun, hash check of copied files, deletion count, statuses. | 6, 7, 8 | Experiment cases A10 and B3 pass through the real wiring |
| C | Clock gate by the P166 and P171 rules; night window; budgets from the actual start; time sharing; R3. | 4, 5 | Nothing scheduled outside 23:00–06:00; no run or purge while the clock is judged wrong; on a domain controller no sync |
| D | Year names; remembered names; the P78 stop; final full compare (P84, P186); empty old year held (P185); 1 January activation (P181); folder creation in the client's style (P182); R5. | 9 | Simulator lanes over 31 December (nothing new) and 1 January (next year), 1 April, 30 April to 1 May |
| E | Weekly full check on the backup's snapshot; self-repair; R4. | 10 | Proofs 14, 17; no false VERIFIED |
| F | Watchdog; morning check; mail faults A1–A4; C1; first-upload quiet. | 3, 11 | Proof 15 |
| G | Setup checks; installer; settings without restart (R7). | 12, 13 | Proofs 16, 18 |
| H | Proofs 5, 6, 7, 9, 10; 14 nights unattended. | 14 | Destinations match the source |

Phase F does not depend on B to E and is built alongside them. Pure rules (window, budgets, year names, rerun rule, watchdog decisions) are written and table-tested ahead of the phase that wires them.

### The dashboard is not redesigned (P129)

Something else is planned for the UI. During this build:

- a page is edited only when the build would not compile without it, or when it would show something false;
- each such edit, and every UI change the core makes necessary, is recorded in `UI.md` for the next round;
- any action a user must take (accept a volume, confirm bucket versioning, "7 more days") must also work from the command line, so the core does not wait for a page.

## 3. The run pipeline (phase B)

One run is one destination on one night.

1. Confirm the clock, before the NAS is woken, in both modes.
2. Delete leftover snapshots named in the database. Create one snapshot for the whole run; write its ID to the database before first use. No snapshot: retry once, then run from the drive.
3. Prepare the destination: wake and connect, free space, and a small test write to NAS main, NAS `_versions` or the bucket. Check the source volume serial and the destination marker.
4. For each open year, in alternating order:
   1. source present and not empty (walk the snapshot);
   2. sync, `--retries 1`, limit = time left divided by passes left;
   3. one rerun with an exclude list, only if the rule in `ARCHITECTURE.md` section 6 allows it;
   4. hash check of the files copied by both attempts;
   5. on a check night or for a final year backup: full check, repair, second check.
5. Record status, counts and skipped paths. Delete the snapshot. Purge old versions (confirmed clock only). Shut the NAS down.

A failed pass does not stop the next. Any step that cannot gather a fact it needs ends the pass FAILED.

Every step writes its start, end, outcome and reason to the flow trace (P142, `SIMULATION.md` section 3). The trace is part of phase B, not an afterthought: the simulation checks the path as well as the result.

## 4. Edge cases and their rules

| Case | Rule | Where |
|---|---|---|
| Another disk appears at the source drive letter, or the disk is replaced | Volume serial recorded at setup; a change is reported by critical mail and the run goes on (P147). An empty source or a missing year folder still blocks | Arch. 4 |
| Empty next-year folder | Passes if it never held a backed-up file; blocks if it did | Arch. 4 |
| Unknown rclone error text on the first attempt | No rerun; PARTIAL | Arch. 6 |
| A destination error that reads like a locked source file | The program opens the path at the source itself; a path it can open is never excluded | Arch. 6 |
| Snapshot dropped during the run | Exit 3 or snapshot ID no longer listed: FAILED, no rerun | Arch. 5, 6 |
| More than 200 unreadable paths | No rerun; PARTIAL; treated as a broken source | Arch. 6 |
| NAS night cut off at 06:00 | Queued changed files look like deletions; count may be high, never low; settled by Proof 8 | Arch. 9 |
| Year folder renamed with other capitals or spacing | Same destination folder as before (P117) | Arch. 10 |
| Retention period typed too small | Minimum 30 days | Arch. 7 |
| Bucket versioning never confirmed | Cloud run BLOCKED | Arch. 8 |
| Clock years out | Certificate-date error counts as verified wrong; critical mail stored | Arch. 11 |
| Clock corrected during a run | Limits use the monotonic clock | Arch. 3 |
| Internet back after several nights | One summary mail | Arch. 11 |
| Files changed between the backup and the weekly check | Check reads the backup's snapshot, so there are none (P118) | Arch. 12 |
| Check compared nothing | Never VERIFIED; "nothing to compare" for an empty folder | Arch. 12 |
| Many files differ in a full check | Over 1% (at least 50): report, no repair | Arch. 12 |
| A database call blocks the scheduler tick | Time limit on every tick database call; no transaction held across rclone | Arch. 14 |
| Watchdog state file unreadable | Write a fresh one; if that fails, alert only, start nothing | Arch. 14 |
| Heartbeat dated in the future | Not stale | Arch. 14 |
| Service and watchdog send the same mail | Mail is claimed in the stored queue before sending | Arch. 14 |
| NAS, cloud and a full check do not fit one night | Backups first; the check gets what is left and resumes the next night (P120) | Arch. 3 |
| NAS left on after a crash | Already handled: the `nas_woken_by_us` flag (`nas/shutdown.go`) | — |

## 5. Testing (P124, P125)

- **Real rclone.** Every test of the run pipeline, the checks and the repair uses the real rclone 1.76.0, started from the composed app. Only the clock, mail and install paths are substituted.
- **Real VSS.** Snapshot tests create, read and delete real snapshots. They need administrator or SYSTEM rights, so they run on the trial box (and on a Windows 10/11 machine for Proof 1).
- **Destinations.** Day-to-day lanes use stand-ins: the NAS is a share on the same machine and the cloud is a local folder, through test-only settings that release builds ignore.
- **Real destinations are now available for tests (P145, P146):**
  - **Real bucket:** the existing install's bucket and key. Lab data only, in its own folder in the bucket, small sizes (the demo size, about 1.5 GB; never the office or full size; a running total of what the lab has uploaded is kept and capped at 20 GB). The lab never touches the existing backup data in the bucket. Old versions and soft delete are billed for days after deletion, which is why the cap counts uploads, not what is stored.
  - **Real NAS over the network:** the development PC, as in the existing install. It gives a real second machine for login as Local System (error 1312 and 1219 questions). **Wake and shutdown are off for it and must never be sent to it.** The lab uses its own folder on that share and leaves the existing backup data alone.
  - **Real mail:** the existing install's SMTP login, for delivery tests to the configured lists only; few messages.
- **Facts from the survey of the existing install (2026-12-03; the full report is kept on the development PC and not committed, because it names accounts and addresses):**
  - The service on the trial box is the Go build 2.0.0 running as the old service account, with its data in `C:\ProgramData\AAM`. The Python version in `C:\AAMBackup` is stopped and disabled.
  - It backs up `E:\FY26-27` to the bucket root (no folder prefix) at 18:00 and to a share on the development PC at 01:00; maintenance at 05:00; a scheduled task changes `E:\FY26-27` daily from 12:00. Lab runs avoid these folders and times, or the old service is stopped for the test (P144).
  - Wake and shutdown are off in that install. The lab keeps them off for the development PC.
  - The three secrets are in one machine-protected file on the trial box. A lab install on the same box can be given a copy of that file, so no secret passes through a transcript or a document.
  - The lab needs its own folder in the bucket and its own folder on the NAS share, so that it never syncs over the existing backup data. The lab build must therefore accept a folder inside the bucket; to check in step H2.
  - The share on the development PC is on its `C:` drive, which is nearly full.
- **Secrets** are read on the machine that holds them and saved only into the lab install's own protected store. They are never printed, logged, committed or put in a document.
- **What still cannot be shown:** NAS wake and shutdown on real hardware (the development PC is never woken or shut down), a full NAS disk on real hardware (Proof 6), the 90-day bucket rule over real time (Proof 7), the client's upload speed. Login to a real NAS as Local System (part of Proof 5) and content comparison against a real bucket (Proof 14) can now be shown.
- **The fake rclone** is kept only for what the real one cannot be made to do on demand: a hang with no output, and a kill at an exact moment.
- Pure rules are table-tested in the L0 packages.
- **The real-life harness (`HARNESS.md`, P127)** runs the installed program for days with simulated staff and a simulated server room. Date edges, outages and slow-server cases run as its lanes. It replaces the live-box simulator.
- **Any source path.** The suites run with the source on at least two different drives and once as a sub-folder, and once with the source switched between runs (P123).

### Trial box validation (Windows Server 2016)

Each phase is finished only when its suite passes on the trial box, not only on the development machine.

- The box has no Go. Test binaries are built here (`go test -c`, tags `testseams` and `integration` as needed), copied to `C:am_lab` with `rclone.exe`, and run there as SYSTEM through a temporary scheduled task, as the earlier experiments did.
- Sources are `aam_lab` folders on `E:` and `F:`; destinations are `aam_lab` folders on the other drive.
- **Never restart the trial box or the development PC (P143).** Nothing that needs a restart is installed or changed.
- Never touch `C:\AAMBackup` or the `AamBackup` service. A lab copy of the service uses its own name and folder.
- Only snapshots whose IDs the test recorded are deleted. Every run ends by listing snapshots, tasks, shares and lab folders to confirm nothing is left.
- Results go to `docs/experiments/` with the date, and into the table below.

| Phase | Trial box result |
|---|---|
| Baseline (before the build) | Not yet run |

## 6. Acceptance

What must be shown before release, at which level, and its state: `ACCEPTANCE.md`. A phase is finished when its rows there are shown on the trial box, not when its code is written.

## 7. How the work is split and checked (P126)

- The main session plans, gives each agent its own packages, and checks every result. Opus agents take the hard or risky parts (run pipeline, watchdog, harness); Sonnet agents take bounded parts (pure rules, setup, experiments).
- Agents working at the same time never share a package. Work on the same package is done one agent after another.
- An agent's report is a claim. Before a piece counts as built, the main session reruns format, vet and tests for its packages, then the whole suite once the tree is whole, and reads the parts that carry risk (anything that deletes, purges, kills or sends).
- A second agent reviews each rewritten part (run pipeline, watchdog, harness judge) before it is run on the trial box.
- Each verified piece is committed and pushed on its own (P133).

### Order of the remaining agent work

**Superseded on 2026-12-04 by section 0.** Kept as the record of the build order.

| Order | Work | Agent | Depends on |
|---|---|---|---|
| 1 | Phase A deletions; watchdog; local proofs; harness H1 | Opus, Opus, Sonnet, Opus | running |
| 2 | Review of phase A and the watchdog; whole suite; trial-box unit run | Opus (review), Sonnet (trial-box runner) | 1 |
| 3 | Phase B, part 1: snapshot create, delete, list and ledger (`winsys`, `store`); exclude-list builder and log rules from the local proofs (`rclone`) | Opus, Sonnet | 1, proofs 4 and 8 |
| 4 | Phase B, part 2: the new run pipeline in `core/runner`, with the real-rclone component suite | Opus | 3 |
| 5 | Harness H2 (lab settings in the product) and H3 (other actors, time-lapse, demo report) | Opus, Sonnet | 1; owner's answer on trial-box changes |
| 6 | Demo L00 on the trial box; proofs 2 and 11 | Sonnet runs, main session reads | 4, 5 |
| 7 | Phase C (clock gate, window, budgets), then D (years), then E (checks, repair) | Opus each, one after another: all touch `core/runner` and `core/sched` | 4 |
| 8 | Phase F remainder (mail faults, morning check wiring), phase G (setup checks, installer, client survey) | Sonnet, Opus | 7 |
| 9 | Remaining lanes, two-year lanes, soak, hardware proofs | Sonnet runs, main session reads | 8; owner's NAS and bucket |

## 8. Tasks outside the phases

Planned here so they are not forgotten. None changes the core.

### First upload of the existing data (P58)

The first copy of a year of about 200 GB cannot fit one night on an office line.

- **NAS:** the nightly run is enough. On the local network 200 GB takes a few nights; each night continues where the last stopped. No separate tool.
- **Cloud:** the same nightly runs continue it (section 15 of the architecture), and "not finished" stays quiet. How many nights depends on the upload speed, which is not known. At 10 Mbit/s, 200 GB takes about 45 hours of transfer, so about a week of 7-hour nights; at 2 Mbit/s over a month.
- **If that is too slow:** a person starts "Run now" for the cloud in the daytime or over a weekend with a speed limit, which is already allowed (P86). The run has no window limit and can be stopped and resumed.
- **To decide after the client survey:** whether the nightly path is enough or a weekend run is planned at install.
- **Test:** lane L17.

### Older years (P23)

Years before the current one are copied once, by hand, with rclone, into the same destinations beside the program's folders. They carry no program marker of their own, and the program never touches a year it did not back up (CORE-12). `RUNBOOK.md` gets the exact commands and a check command; a test confirms a hand-copied old year is never changed or reported by the program.

### Client survey before install

We have no access to the client's server. A read-only command, `aam survey`, run once by the firm's staff, writes one text file to send to us:

- Windows version, time zone, clock against internet time;
- drives, free space, the source folder's size and file count, year folder names found;
- existing snapshots and shadow storage settings; other backup software services;
- Windows Update restart time; power plan; uptime history;
- upload speed to Google (a short timed upload to nowhere is not possible without the bucket, so: a download and upload test against the bucket once the key exists, else skipped);
- NAS: reachable, share readable, wake-on-LAN settings of the network card if readable.

It changes nothing and contains no file names unless asked. It reuses the doctor's checks. Built in phase G.

### Restore drill

Accepted (P138): on set days the harness operator copies files back from NAS main, NAS `_versions` and the bucket stand-in and the judge compares them with the journal.

### Changes made to the trial box by the lab

Only these, all removed at the end of each run, all listed in the run's report: a lab service and watchdog task with lab names; lab folders `aam_lab` on `C:`, `E:`, `F:`; virtual disk files and their volumes; one extra local IP address; firewall rules naming only lab programs or that address; one local user for the NAS stand-in; shares named `aam_lab*`; snapshots of lab volumes only. The owner allows anything on this box (P132) **except a restart (P143)**; the development PC is not restarted either. The old `AamBackup` service may be stopped or killed when a test needs it (P144); its data folder `C:\AAMBackup` is read for its settings and otherwise left as it is. The real clock is not moved, because the internet time check and that service depend on it; lab dates are used instead.

## 9. Risks to the plan

| Risk | Effect | Answer |
|---|---|---|
| The expected results repeat the program's own mistake | A fault passes unnoticed | Expectations are written from the documents by a different agent; every difference is decided by a person and recorded |
| The rclone log cannot tell deletions from changes on a cut-off night | Large-deletion mail may over-count | Proof 8 first; the rule "may be high, never low" |
| Go file calls cannot read the snapshot path | Guard cannot walk the snapshot | Shown on the trial box at the start of phase B; else the guard uses rclone's own listing |
| Snapshots unsupported on Windows 10/11 | No snapshot there | Already decided: run from the drive (P106) |
| Error 1312 for Local System on the real NAS | NAS login fails | rclone's own SMB backend (proof 5b) |
| The time-lapse clock hides or invents a fault | Wrong conclusions | Repeat on the real clock before believing; the 14 real nights |
| Two years of lab time takes too long | Late feedback | Run variants side by side; resume after a stop; 14-day lanes after each phase |
| Agents' work in one tree collides | Broken builds, lost edits | One package, one agent; commits per verified piece |
| The trial box also runs production | Harm to the running service | Lab names everywhere; safety check in the judge every morning |
| Server 2016 support ends 13 January 2027 | Certificates, Defender | Doctor's certificate check; accepted (P101) |

## 10. Progress

| Date | Done |
|---|---|
| 2026-12-03 | Plan written; architecture draft 6. Build started: see `STATUS.md`. |
| 2026-12-04 | Phases A to G built and merged (state per row: `ACCEPTANCE.md`). L00d and L00e 3-day cuts passed on the real NAS share. First silent install on the trial box; 14-night test started. Code reviews 1 to 4 done. Section 0 added: the order to release. |
