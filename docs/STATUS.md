# Status

As of 2026-12-03, branch `aam-rclone-go`. The code was reviewed at commit `6c73bca`; later commits changed documents only. `go test ./...` passes in `v2/`. The tests mostly use fake rclone, NAS, cloud and mail, so a pass does not prove behaviour on real hardware. Paths below are under `v2/`.

**Confidence** in the review findings:

- **Checked**: the key code was read a second time.
- **Reported**: found by one review agent (by code trace or a small repro), not rechecked.

Nothing was tested against a real NAS, cloud bucket or installed service. The simulator and test helpers were not reviewed. The race detector could not run.

## Update, 2026-12-04: decisions P164 to P186 and how they reach the documents

Sections 0 to 4 below were written on 2026-12-03 and describe the code as reviewed then. Where a later decision changes the wanted behaviour, the decision wins (`DECISIONS.md`); the current build state is in `PROGRESS.md` and `git log`. Points that matter when reading the tables below:

- **Clock (P166, P171):** the wanted design is trust the Windows clock, saved last known good time, jump check, 5 minute internet tolerance, a Windows sync when in doubt on a server that is not a domain controller, pause and mail only when still wrong; on a domain controller never change or resync the time, mail over 5 minutes off, pause only behind the last good time or over 1 hour off. Offline with nothing wrong the backup runs. The pure verdict and the read-only time reader exist (`core/schedule/clock.go`, `winsys/timesvc.go`) but are **not wired** into the scheduler and runner; the older pause (commit 4832856) is still what runs. `ARCHITECTURE.md` section 11 describes the design.
- **Years (P181, P182, P84, P184, P185, P186):** the next year activates on 1 January (default `01-01`; a config saved earlier with `12-31` keeps it). The old year's last chance ends 06:00 on the morning after the deadline. An unfinished final full comparison leaves the year open without a failure mail (P186); an empty old year is held with a mail (P185). Whether P185 and P186 are in the code is not recorded here: check `core/fy` and `core/runner` before relying on it.
- **Mail (P164):** one mail per fault, one when resolved, a 7-day reminder for critical faults only. `PROGRESS.md` records the large-deletion mail as "one mail per night it happens"; P164 text says one mail, retried until sent (the two differ; not settled by the decisions).
- **rclone (P174):** `--check-first` removed; `--track-renames` on the cloud as on the NAS.
- **Snapshot lost (P175):** the pass is retried once from the live drive (built). The shadow-storage placement at install is a manual administrator step (`RUNBOOK.md`).
- **Odd names (P159, P184):** skipped and mailed once per year folder; the weekly check skips them (built).
- **Destination off (P165, P183):** built in part (`PROGRESS.md` item 6); the rest, and the dashboard side, are in `UI.md` rows 18 and 45.

## 0. Build progress (`PLAN.md`)

The build started on 2026-12-03 (P122). Baseline before any change: `go build`, `go vet` and `go test ./...` passed in `v2/`. Finished pieces are committed and pushed as they are verified. Sections 1 to 4 describe the code as reviewed and are updated as each phase is checked.

| Phase | Part | State on 2026-12-03 (night) |
|---|---|---|
| Done | Fix-ups: fresh-checkout line endings, old simulator compiles again, doctor reads the heartbeat (A8), watchdog mail texts | Pushed, `04d6328` |
| Done | rclone rules, phase B part 1: log evidence, rerun rule, exclude list, deletion counts | Pushed, `1747a21` |
| Done | Review report of phase A and the watchdog (`reviews/2026-12-03_phaseA_watchdog_review.md`) | Pushed, `5b86ae3` |
| Done | Snapshot layer; watchdog review fixes A to L and N (M skipped under P148) | Pushed, `a4f4dce` |
| In progress | Run pipeline, phase B part 2: `core/runner`, flow trace, skipped-paths record | Running |
| In progress | Harness H3: actors, time server, controller | Running |
| In progress | Trial-box rclone flag experiments | Running |
| Not started | Trial-box validation of the pipeline | |
| Not started | Lab settings in the product (H2) | |
| Not started | Demo lane L00 | |
| Not started | Year handling | |
| Not started | Weekly check and repair | |
| Not started | Mail and reports | |
| Built, not run | Installer | 2026-12-04, branch `installer-wizard`: wizard writes the answers file and runs `aam install`; upgrades stage the new files; `build.ps1 -Installer` (RUNBOOK s6). Compiles; not yet run on a machine. |
| Not started | `aam survey` | |
| Not started | Lanes, soak, release gates | |

Earlier work (committed before today's pushes): phase A removals and SKIPPED_FILES (`8f7cf73`), Local System service (`8488aff`), watchdog rewrite (`94dcdf4`), pure rules for the night window and year folder names (`19a0623`), harness H1 (`4514be6`). Proofs 4, 8, 13 are done on local folders; Proofs 2 and 11 on the trial box are not started.

**Known follow-ups:**

- A third heartbeat reader in `web/h_health.go` (it should follow the same freshness rule as the watchdog, P152).
- `min_reader_version` is not raised for migration 004.
- The AAM-SVC-01 text only roughly fits a stuck start.

**The tree is between designs until phase B is wired in:** deletions are applied with no large-deletion mail; a run with locked files still skips all its deletions; first upload has no speed limit. It is a base to build on, not an installable product.

Committed so far: pure rules (`19a0623`), Local System service (`8488aff`). Both were checked alone on a clean checkout: build, vet and the full suite.

**Found by the harness (to settle on the trial box):** a Tally-style program that writes in place through an exclusive handle left the folder listing showing the old size, so rclone saw nothing to copy and logged nothing; the destination kept the old content. Cause not established. Open question: does a VSS snapshot show the new content? Until tested, "Tally open at midnight is copied from the snapshot" (SC-03) is not established.

**The development PC's `C:` drive is 99% full (2.5 GB free on 2026-12-03).** The full demo size cannot run here, and one agent filled the disk for about a minute at 17:56, which may have failed other agents' builds at that moment. Lab data goes to the trial box's `E:` and `F:`. This also limits using this PC as the NAS destination (P146) until space is freed.

**Found while checking (new, not from the review):** on a fresh Windows checkout with `core.autocrlf=true`, `TestRPT017_WeeklyHTMLGolden` in `internal/report` fails, because the report text is produced with CRLF line ends while the golden file has LF. It passes in the long-lived working tree. It is not caused by the build work. To fix in phase A's review round: pin the report templates and golden files to LF in `.gitattributes`, and make the test independent of the checkout's line ends. Until then a fresh clone does not pass the suite.

## 1. What exists

| Area | State |
|---|---|
| NAS and cloud backup with rclone 1.76.0, scheduled and manual runs, catch-up, retry, crash recovery | Built |
| After-backup check (cloud: sizes only; NAS: checksums of copied files) and weekly full audit | Built, see R4 |
| Weekly and monthly reports, mailed and downloadable | Built, see R8 |
| Financial-year folders, overlap, retirement, April deadline | Built, see R5 |
| Dashboard, settings, decisions | Built, see R7 and A9 |
| Restore (NAS by copy, cloud by `aam restore`, current versions only) | Built, see A10 |
| Safety guards: mass deletion, empty source, unknown destination | Built |
| Watchdog | Built but not working, see R1 and R2 |
| Installer, upgrade, rollback | Not usable, see I1 to I6 |
| Manual-only or off per target | Missing |
| "Send report now" | Missing |

## 2. Gaps against decisions

| Gap | Decision |
|---|---|
| Older cloud copies depend on bucket versioning and lifecycle settings made by hand; the program does not enforce them. | P24 |
| `healthcheck_url` is empty by default and the watchdog does not work, so a stopped or powered-off server may tell nobody. | P8, P27 |
| The overdue alert fires only after 24 hours plus the maximum run hours plus 2 hours without a good run, about 30 hours or more. The period is fixed at 24 hours whatever the schedule (`internal/watchdog/overdue.go:32`, `watchdog.go:252`; checked). | P8 |
| Windows service recovery restarts the service every 15 minutes for ever after the third failure. Microsoft documents that the last action repeats (`internal/setup/service.go:23`; checked). The watchdog also allows 3 starts per rolling hour (`internal/watchdog/watchdog.go:61`). | P94 |
| Warnings are still mailed. Fixed on branch `mail-c1` (not merged): per-code policy `faults.Mailed` (`core/faults/mailpolicy.go`); warnings are recorded and shown, not mailed. | C1 |
| No VSS snapshot; the service runs as a limited account, not Local System. | P51, P52 |
| On the NAS, a changed file that is locked or denied leaves the main folder (moved to `_versions`) before the new copy can be read. Confirmed on the trial box (`experiments/2026-12-03_locks_vss.md`, A1). | P46 |
| Same test: while any file is unreadable, no deletions are applied, so the copy stops matching the source. | P30, P43 |
| A run's time budget counts from its scheduled time, so waiting in the queue can turn it into MISSED. | P53 |
| Large deletions are held for approval instead of applied and reported. | P43 |
| Only shared admin and viewer passwords; no per-person login. | P44 |
| A wrong clock does not pause backups. (Superseded in design by P166 and P171; the new verdict is not wired yet.) | P29, P166, P171 |
| No manual-only setting. | C3 |
| Old NAS versions are purged when the clock cannot be checked, so a forward date jump could delete all of them (code read, `internal/nas/versions.go:136`; not run). | P55, P166 |
| Locked files give a PARTIAL run and the older NAS copy leaves the live folder into `_versions`, where the 90-day purge applies. | P26 |
| Fixed 2026-12-04 (branch `fy-resolution`): year folders are resolved by name in any small variation (`fy.PlanPass`); the destination name is fixed at the first copy (P117); a backed-up year whose folder is gone stops with AAM-FY-05 and is never recreated (P78, P191); two folders for one year stop with AAM-FY-06 (P192). Tests: `core/runner/p182_names_test.go` (2 January, `Archive`, `FY 26-27`, `FY 27-28`, NAS and cloud). Not run on the trial box yet. | P17, P78, P115, P116, P117, P182, P191, P192 |
| Fixed 2026-12-04 (branch `installer-wizard`): the installer script's file paths are corrected and it compiles (`build.ps1 -Installer`). Not run yet. | C6 |
| Fixed 2026-12-04 (branch `installer-wizard`): on an upgrade the installer stages the new files in its temporary folder and the installed `aam.exe install --upgrade` stops the service before swapping them. Not run yet. | C6 |
| The daily cloud check compares sizes only (`internal/rclone/argv.go:333`; checked). | P18 |
| All rclone commands use `--modify-window 2s` (`internal/rclone/argv.go:120`), which can hide a same-size change made within 2 seconds. | CORE-5 |
| `go.mod` marks direct imports (`x/sys`, `go-mail`, `go-toml`, `maroto`, `sqlite`) as `// indirect` (checked). | — |

## 3. Review findings

### Most serious

| ID | Finding | Where | Confidence |
|---|---|---|---|
| R1 | `aam watchdog` is started without the Windows interface, so it never restarts or kills a dead or hung service. | `internal/cli/cmd_watchdog.go:25`, `internal/watchdog/watchdog.go:133` | Checked |
| R2 | The watchdog's notifier has no secrets, so its alerts are never mailed. A failed service start raises nothing. | `internal/watchdog/watchdog.go:216`, `:150` | Checked |
| R3 | After the clock has been ahead and is corrected, scheduled jobs stop silently until real time catches up. | `internal/core/sched/tick.go:264` | Checked |
| R4 | The weekly audit reports VERIFIED without comparing when the last *good* backup had nothing to copy, even if later backups failed. | `internal/core/audit/audit.go:263` | Checked |
| R5 | A copy-only run with locked files can retire the old financial year. | `internal/core/runner/runner.go:723`, `fystate.go:34` | Checked |
| R6 | One source folder that cannot be listed fails the dry run, so nothing is copied. | `internal/core/runner/measure.go:715` | Reported |
| R7 | Changed bucket, share and other destination settings do not reach the running service until a restart, although the page says saved. | `internal/app/app.go:129`, `internal/web/h_settings.go:549` | Checked |
| R8 | A report can show PROTECTED for a week with missed nights, because a gap is dated at its first night. | `internal/core/runner/occurrence.go:309`, `internal/report/run.go` | Reported |

### Install and upgrade

| ID | Finding | Where | Confidence |
|---|---|---|---|
| I1 | The installer passes the install folder as the new-binaries folder, so every upgrade fails after stopping the service. The fresh-install step passes no answers file. | `installer/aam.iss:37`, `internal/setup/upgrade.go:209` | Fixed in the script 2026-12-04 (branch `installer-wizard`: staging folder as `--new-bin`, wizard answers file); not run yet |
| I2 | A failed upgrade does not restart the service or restore the old binary. | `internal/setup/upgrade.go:264` | Reported |
| I3 | Rollback and upgrade abort when the service is already stopped. | `internal/winsys/service_windows.go:234` | Reported |
| I4 | Upgrade does not wait for a running backup or run the follow-up check. | `internal/cli/cmd_install.go:28` | Reported |
| I5 | Upgrade overwrites a custom service account. | `internal/setup/upgrade.go:264` | Reported |
| I6 | The service path may be written unquoted; a source-parent permission is inherited by subfolders. | `internal/winsys`, `internal/setup` | Reported |

### Backup behaviour

| ID | Finding | Where | Confidence |
|---|---|---|---|
| B1 | NAS restore is likely to hang when `nas.path` is a bare share (`\\host\share`). | `internal/rclone/argv.go:402` | Code checked; hang not reproduced |
| B2 | File and folder names in error text select the cloud fault code (a folder named `Billing` reads as a billing fault). | `internal/rclone/transport.go:44` | Reported |
| B3 | `$Recycle.Bin` is not excluded when its letter case differs. The recycle bin names are also missing from the empty-source ignore list. | `internal/rclone/argv.go:45`, `internal/core/runner/measure.go:37` | Reported |
| B4 | A source or year folder that is a junction is reported unreadable. | `internal/source/walk.go:46` | Reported |
| B5 | Unreadable subfolders can produce a successful "nothing to back up". | `internal/core/runner/measure.go:664` | Reported |
| B6 | Guard inputs read as "fine" when a database read fails. | `internal/core/runner/measure.go:452`, `:123`, `:146` | Reported |
| B7 | Stopping the service during early phases records a crash. | `internal/core/runner/runner.go:565` | Reported |
| B8 | The worker retries with no delay when a run cannot be started. | `internal/core/runner/runner.go:190` | Reported |
| B9 | A failed `copied.txt` write still allows SUCCESS. | `internal/core/runner/runner.go:683` | Reported |
| B10 | A failed final write leaves a run RUNNING until restart. | `internal/core/runner/terminal.go:35` | Reported, plausible |
| B11 | A running run can be reported as superseded. | `internal/core/runner/occurrence.go:327` | Reported, plausible |
| B12 | System tools are started by bare name; a stray `rclone.conf` would be read. | `internal/winsys/systool_windows.go:25`, `internal/rclone/exec.go` | Reported, plausible |

### Alerts, dashboard, diagnostics

| ID | Finding | Where | Confidence |
|---|---|---|---|
| A1 | Old crash alerts are mailed again after every restart. Confirmed by test, fixed on branch `mail-c1`: the sweep raises an older abandoned row only when its run end is not on record. | `internal/core/runner/sweep.go:48` | Fixed (branch) |
| A2 | Failed reminders are retried about every minute. Fixed on branch `mail-c1`: 30-minute cooldown after a failed attempt. | `internal/notify/notify.go:1043` | Fixed (branch) |
| A3 | The same alert can be mailed twice. | `internal/notify/notify.go:341`, `:862` | Reported |
| A4 | A lost report or one-off warning is never retried. | `internal/core/runner/maintrow.go:77` | Reported |
| A5 | After an SMTP password change the fallback mail still uses the old one. | `internal/web/h_secrets.go:113` | Reported |
| A6 | Locked files send one mail per file with no limit. | `internal/notify/locked_io.go:136` | Reported |
| A7 | `last_good_alerts.json` is not access-restricted. | `internal/notify/lastgood.go:93` | Reported |
| A8 | `aam doctor` cannot read the real heartbeat file, so it never flags a hung service. | `internal/doctor/checks_service.go:126` | Reported, reproduced |
| A9 | In whole-drive mode the status page always says "Action needed"; in year mode an extra whole-drive row appears. | `internal/web/view.go:106` | Checked |
| A10 | `support-bundle --no-filenames` still includes client file names. | `internal/support/bundle.go:207`, `:702` | Reported |
| A11 | Unauthenticated requests can probably tie up memory and block login. | `internal/web/server.go`, `login.go:81` | Reported, plausible |
| A12 | HTML reports lose their styling in the dashboard. | `internal/web/h_report_download.go:66` | Reported |

## 4. Not proven in real conditions

No record found that these passed:

- NAS backup end to end against a real remote NAS (an unresolved Windows error 1312 was seen on the test server).
- Wake-on-LAN and NAS shutdown on real hardware.
- Reading files the service account is denied. On the trial box rclone as SYSTEM failed on a deny-read file where `robocopy /B` worked (experiment A9). In that test the backup privilege was disabled in the starting process, so whether an enabled privilege lets rclone read such files is **not settled**; trial-box experiment E17 tests it.
- Installer on a clean machine; upgrade then rollback.
- Code signing.
- Real Gmail delivery of reports.
- Cloud restore with real rclone and a real bucket.
- A two-week unattended run.
- A real April rollover (simulated only).

`internal/rclone/locked_proof_windows_test.go` fails on purpose when `AAM_TEST_RCLONE` is set (see `archive/LOCKED_FILES_PROOF.md`).
