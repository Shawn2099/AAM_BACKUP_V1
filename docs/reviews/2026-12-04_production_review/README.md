# Production review, 2026-12-04: all findings

This review checked the 2.0.3 candidate before the pilot (Mon 2026-12-07) and the v1 final (about 2026-12-18).
- Code snapshot: `80e56ae` (`fix-batch-203`). Later commits `573e1d7..f5c161a` fixed UI-M1, L1, L2, L3 and L6.
- Brief given to every reviewer: [BRIEF.md](BRIEF.md).

## Reports

| Report | Reviewer | Scope |
|---|---|---|
| [core.md](core.md) | Opus | `internal/core/*` |
| [io.md](io.md) | Opus | rclone, cloud, nas, source, winsys, paths |
| [data.md](data.md) | Opus | store, notify, report, mail, runlog, applog, config, secrets, clockcheck |
| [surface.md](surface.md) | Opus | web, cli, app, watchdog, doctor, cmd/aam |
| [lifecycle.md](lifecycle.md) | Sonnet | setup, restore, support, buildinfo, password, build scripts |
| `fable_e2e.md` | Fable (lead) | End-to-end flows, and verification of every HIGH/MEDIUM above (added when finished) |
| [user_scenarios.md](user_scenarios.md) | Sonnet | Real-user tests on the real trial install (2.0.2), including weird file names |
| [l53w1_day2_diff.md](l53w1_day2_diff.md) | Sonnet | Lane L53W1 day-2 DIFF root cause |

No area reviewer found a BLOCKER. Status below is "open" until the Fable verification and the fix batch update it.

## Every finding

Severity is the reviewer's own. Verification: V = verified (traced fully or proven by a test), L = likely.

### Real install (user scenarios, 2.0.2)
| ID | Sev | Finding | Status |
|---|---|---|---|
| U1 | HIGH | NFC/NFD twin names (`café` twice): only the NFD file reached NAS and cloud. The NFC file is silently missing, with no report or mail. | open |
| U2 | MED | Lone-surrogate names are classed as locked files, not bad names. The run is PARTIAL with no mail, and rclone refuses all deletions that run. | open |
| U3 | LOW | A source file named `NUL` fails on the NAS (access denied) but is copied to the cloud. Reserved names are not in the bad-name classifier. | open |
| U4 | MED | AAM-DEL-01 never closes after the files return and clean runs follow; no RESOLVED mail (P164). | open |
| U5 | ? | Weird-name nights ended PARTIAL (AAM-RUN-02) with no mail. Is that intended? | to check |
| U6 | DOC | Alternate data streams are not backed up; junctions and symlinks are not followed (`--skip-links`). Undocumented. | open |
| U7 | DOC | The report PDF exists only as a mail attachment; there is no reports folder. RUNBOOK should say so. | open |
| U8 | LOW | `aam help` gave "Unknown command" | fixed in 2.0.3 (#7) |
| U9 | LOW | Source file count 284 vs 283 before the weird-names run is unexplained. | to check |

### Core (`core.md`)
| ID | Sev | V | Finding |
|---|---|---|---|
| CORE-1 | MED | V | The deadline is stored before the clock check. A wrong clock at boot (dead CMOS) loses the whole night as MISSED. |
| CORE-2 | MED | V | A clock 5-60 min off ("OFF") still runs backups but turns off next-year folder creation, retirement, the deadline hold and the FY-01 mail. The NAS `_versions` purge never runs under OFF or with no internet time. |
| CORE-3 | MED | L | Tight loop with no pause when store writes keep failing (destoff, maintrow, deferring clock-paused rows). |
| CORE-4 | LOW | L | A Verify now row can stay RUNNING after an error and block later ones. An audit row for a removed target can stay QUEUED and starve the heavy worker. |
| CORE-5 | LOW | L | A year folder created after the snapshot is synced from a path that does not exist; the pass fails that night. |
| CORE-6 | LOW | V | The deadline check looks only at the newest SUCCESS pass, so a year can be held wrongly with an FY-01 mail. |
| CORE-7 | LOW | V | A CHK-01 from the nightly quick check stays open up to 7 days, until the weekly full check. |
| CORE-8 | LOW | V | A manual Run now late at night is cut off at 06:00 (MISSED, RUN-03). Owner policy decision needed. |

### rclone, NAS, cloud, Windows (`io.md`)
| ID | Sev | V | Finding |
|---|---|---|---|
| IO-1 | MED | V | The locked-file probe reads only byte 0, so it misses byte-range locks (Tally). When reading the drive without a snapshot the run ends PARTIAL and deletions are not applied, every night. |
| IO-2 | MED | L | The live-drive retry reuses the first attempt's `_versions` folder and can overwrite the previous night's saved version. P175 decides the same folder, so a change needs the owner's decision. |
| IO-3 | MED | L | The owner of `C:\ProgramData\AAM` is never reset. A non-admin who pre-created the folder can read the secrets (machine-scope DPAPI). |
| IO-4 | LOW | V | A partial-file cleanup whose log cannot be read is recorded as clean. |
| IO-5 | LOW | V/L | rclone's config file is not pinned (`--config`). |
| IO-6 | LOW | L | Probe and marker retries outlast the step limit, so a network outage is reported as a tool hang (TOOL-02; see #33). |
| IO-7 | LOW | L | boot_id comes from the wall clock, so a clock step makes a crash count as a reboot. |
| IO-8 | LOW | V | The unused `postVersionsPurge` has no clock gate and accepts 7-day retention. |

### Data, alerts, reports, config (`data.md`)
| ID | Sev | V | Finding |
|---|---|---|---|
| DATA-01 | MED | V | The weekly report (Mon 08:00, period Tue to Tue) never covers Monday night's backups. |
| DATA-02 | MED | V | A report that fails to send (MAIL-02) is never retried and raises no incident; that week's report is lost. |
| DATA-03 | MED | L | A finished FAILED/BLOCKED/CHECK_FAILED row whose OnRunEnd failed or was cut by a stop gets no incident or mail. The startup sweep only re-raises ABANDONED rows. |
| DATA-04 | LOW | L | The report's "data protected" count adds changed files again. |
| DATA-05 | LOW | V | The report's mail line counts each 30-minute retry as a failed mail. |
| DATA-06 | LOW | V | The incident send claim can be taken over by a process whose clock reads a few seconds older, sending a duplicate mail. |

### Dashboard, CLI, app, doctor (`surface.md`)
| ID | Sev | V | Finding |
|---|---|---|---|
| SURF-01 | HIGH | V | In whole-folder mode the status page always says "No. Action needed." (a phantom FY row). |
| SURF-02 | MED | V | A "manual" destination turns red a few hours after every manual run. |
| SURF-03 | MED | L | Panics in the audit, maintenance, report and notify goroutines are not recovered: exit 2, with no log or Event Log entry. |
| SURF-04 | MED | L | A full `aam doctor` sends HEAD to the healthcheck success URL, which can hide an outage. |
| SURF-10 | MED | V | The doctor's ACL parser misses compound or granular write rights and treats any "*system*" name as SYSTEM. |
| SURF-14 | MED | V | The doctor's `gcs_access` check passes cloud states that the target guard blocks (T6, T7, T9). |
| SURF-15 | MED | V | In FY mode the answer can say "No. Action needed." over an all-green panel. |
| SURF-05 | LOW | V | The restored-DB banner says "save Settings once", but a save with no changes does not clear it. |
| SURF-06 | LOW | V | The rotate-session-key message is wrong (rotation is immediate). |
| SURF-07 | LOW | V | A certificate failure disables the dashboard with only a log line. |
| SURF-08 | LOW | V | Login gate is one global queue; no client IP logged. | 
| SURF-09 | LOW | V | Logout does not revoke the session. |
| SURF-11 | LOW | V | The doctor's `last_good_alerts` check ignores port, user name and sender. |
| SURF-12 | LOW | V | `aam mail-test` stops printing at the first failed mail. |
| SURF-13 | LOW | L | `aam run <light job>` opens the DB in service mode without the lock. |
| SURF-16 | LOW | V | Some startup failures leave no Event Log entry. |

SURF-08 IP logging is fixed (UI-L2), and SURF-09 too (UI-L1), in `29d6bec` and `05c9eaa`.

### Install, upgrade, restore, support (`lifecycle.md`)
| ID | Sev | Finding |
|---|---|---|
| LIFE-001 | MED | Upgrade reports success without checking that the new service runs; no automatic rollback. |
| LIFE-002 | MED | Rollback can leave no `aam.exe` and no recovery message. |
| LIFE-004 | MED | Re-running `install --answers` silently resets dashboard-edited settings (P197); no config_changes row, only one `.bak`. |
| LIFE-003 | LOW | Upgrade moves `rclone.exe` away when the staging folder has none. |
| LIFE-005 | LOW | Inno upgrade mode traps a half-failed first install. |
| LIFE-006 | LOW | The answers file is shredded before parsing; a UTF-8 BOM breaks it. |
| LIFE-007 | LOW | A failed firewall delete is ignored, so an old port can stay open. |
| LIFE-008 | LOW | Install ignores DB errors in the seed step. |
| LIFE-009 | LOW | Uninstall on an absent service reports failure; purge can half-fail without saying why. |
| LIFE-010 | LOW | `build.ps1`: rclone hash not compared, default version 2.0.0, dirty tree builds, signing manual. |
| LIFE-011 | LOW | Restore into an existing empty folder keeps that folder's ACL (by design). |

### Harness
| ID | Sev | Finding |
|---|---|---|
| H-L53W1 | harness | The judge treats ABANDONED-then-SUCCESS as a failed night, so a power cut on a check night gives a false DIFF and skips that night's full comparison. Fix is in `sim/judge/failed.go`, per l53w1_day2_diff.md. |

### Suspect items
Each report lists its SUSPECT items separately. They do not count until verified.

## Decisions needed from the owner
- IO-2: should the live retry use a new `_versions` stamp (changes P175)?
- CORE-8: should a manual Run now be cut off at 06:00?
- U5: should a PARTIAL night from bad names send a mail?
