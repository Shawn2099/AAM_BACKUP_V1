# AAM Backup - Real-life scenarios

Written 2026-12-03, before changing the live harness. Use it to check that the harness tests what really happens in an office. Companion to `FEATURE_CHECKLIST.md`.

## How to read

**Expected** says what the product *should* do. Where today's product differs, it says so.

**Mail** column: `none`, `ACTION` (a person must do something; includes critical), `REPORT`, `INFO`. `RESOLVED` follows only a problem that was mailed. Owner rule (2026-12-03): **warnings show on the dashboard only, no mail.**

**Harness** column, from reading the harness code (not from a fresh run):

- **YES** - the harness creates the situation and checks the result.
- **PART** - it creates only part of it, or checks only part of it.
- **NO** - not simulated yet; can be added.
- **BOX** - the harness cannot prove it; needs real hardware or a hand test.

## Rules every scenario must pass

1. **No lost copies.** A fault never removes a backed-up file from NAS or cloud.
2. **No false success.** A target that was not protected is never shown as successful or green.
3. **Told when needed, silent when not.** A person is mailed only if a person must act.
4. **Recovers by itself.** After the cause is fixed, the next runs succeed and the problem closes.
5. **Old years stay.** Retiring a financial year never deletes its copies.

## A. First setup

| ID | What happens | Expected | Mail | Harness |
|---|---|---|---|---|
| A01 | Fresh install, empty NAS and bucket, source has data | Targets adopted, full first upload, "initial backup complete" once per target | INFO | PART |
| A02 | First upload is too big for one night | Continues next sessions until complete; no false overdue alarm | none | NO |
| A03 | Wrong NAS password or cloud key entered at setup | Setup check fails and says which one; no backup queued for that target | none | BOX |
| A04 | NAS or bucket already holds unknown data | Blocked until the user adopts the target | ACTION | NO |
| A05 | Installed during January to March | Current and next FY handled from day one | INFO | NO |
| A06 | Installed in April when last year's folder exists | Previous FY gets its final good backup, then retires | INFO | NO |
| A07 | Weekly audit day arrives during the first upload | No alarm | none | PART |

## B. Ordinary office life

| ID | What happens | Expected | Mail | Harness |
|---|---|---|---|---|
| B01 | Files added and edited during the day | Both targets match the source that night | none | YES |
| B02 | Nothing changed (Sunday, holiday week) | Run succeeds with zero files copied | none | YES |
| B03 | A few files deleted | Removed from the live copy; NAS keeps them in `_versions` | none | PART (versions placement checked, not file recovery) |
| B04 | Client folder renamed or moved | Copy follows; no false mass-delete alarm for a small folder | none | YES |
| B05 | Very large file appears and is replaced monthly | Copied; old version kept | none | YES |
| B06 | Malayalam, accented and very long file names | Copied and verified | none | YES |
| B07 | Staff keep working while the backup runs | Files changed during the run do not raise a verify alarm | none | NO |
| B08 | Open Excel or Tally file for one night | Everything else copied; copied next time | none | PART (today the harness expects a mail the same day) |
| B09 | Same file stays open for 7 nights | User told which file | ACTION | NO |
| B10 | Windows junk files (temp, `desktop.ini`, `Thumbs.db`) | No false alarm | none | NO |
| B11 | Empty folders created or removed | NAS matches; cloud ignores empty folders | none | PART |
| B12 | 90 days pass | Old NAS versions and old logs purged, nothing newer | none | PART (never reaches a real purge at 730 days retention) |

## C. Mistakes by people

| ID | What happens | Expected | Mail | Harness |
|---|---|---|---|---|
| C01 | Many files deleted by mistake | Copy only, nothing deleted; waits for the user | ACTION | YES |
| C02 | User approves the deletion | Next run deletes within the approved number; problem closes | RESOLVED | YES |
| C03 | User ignores it for weeks | Backups of new files continue; deletions stay held; reminders slow down | ACTION reminders | PART |
| C04 | User restores the files at source instead of approving | Problem closes by itself | RESOLVED | NO |
| C05 | Source folder emptied | Blocked, nothing deleted | ACTION | YES (`wipe`) |
| C06 | Source folder renamed or drive letter changed | Fails clearly, nothing deleted | ACTION | YES (`source_missing`) |
| C07 | Someone deletes the target marker file | Blocked until adopted again | ACTION | PART (adopting by the user is not played) |
| C08 | Someone deletes or edits files directly on NAS or bucket | Next backup or weekly audit repairs or reports it | ACTION if audit finds it | NO |
| C09 | Copy is damaged with the same size | Weekly audit finds it. The after-backup cloud check (size only) cannot | ACTION | NO |
| C10 | Wrong source or target typed in Settings | Blocked, nothing deleted | ACTION | NO |
| C11 | Someone creates the next FY folder early, or deletes it | No crash, no false alarm; folder handled correctly | none | NO |

(The harness `ransomware` fault is outside the owner's scope. It is not part of this list.)

## D. Things that break

Each needs two forms: **short** (fixed by next day) and **long** (several days, including a weekend).

| ID | What happens | Expected | Mail | Harness |
|---|---|---|---|---|
| D01 | NAS switched off or does not wake | Retry; other target unaffected | ACTION | PART (short only) |
| D02 | NAS password changed | Fails clearly, recovers after the new password is saved | ACTION | PART (the user saving the password is not played) |
| D03 | NAS full | Stops before copying, says why | ACTION | PART |
| D04 | NAS replaced with a new empty one | Blocked until adopted | ACTION | NO |
| D05 | NAS cannot be shut down after backup | Backup still good; told once after repeated nights | ACTION once | NO |
| D06 | Internet down | NAS unaffected; cloud catches up | ACTION if still failing after retry | PART (short only) |
| D07 | Internet drops in the middle of an upload | Partial, not success; continues next time | none unless it persists | BOX |
| D08 | Cloud key revoked or bucket removed | Fails clearly, no useless retries | ACTION | BOX |
| D09 | Office PC off for a day or more | Missed runs recorded, backup runs on start | ACTION only if overdue | PART (one day; outside ping not tested) |
| D10 | Power cut or Windows restart during a backup | Marked abandoned, retried once, no stuck lock | none | NO |
| D11 | Backup crashes repeatedly | Stops retrying and calls the user | ACTION | NO |
| D12 | Service stopped | Watchdog restarts it | ACTION if it cannot | BOX |
| D13 | PC disk almost full | Fails before copying | ACTION | YES (`disk_low`) |
| D14 | PC clock wrong | One alert; no April actions on a wrong clock | ACTION once | PART |
| D15 | Mail server down or app password expired | Backups continue; dashboard banner; alert delivered later | later | PART (banner not checked) |
| D16 | Two problems at once (NAS off and internet down) | Both reported, not hidden by each other | ACTION | NO |
| D17 | Same problem returns a week after it was fixed | Treated as new and mailed again | ACTION | NO |
| D18 | Backup still running at the next scheduled time or at audit time | One at a time, no duplicate, no loss | none | BOX (simulated time stands still during a run) |

## E. Financial year

| ID | What happens | Expected | Mail | Harness |
|---|---|---|---|---|
| E01 | 31 December | Next FY folder created; empty folder raises no alarm | none | YES |
| E02 | January to March, both years used | Both backed up and verified on both targets | none | YES |
| E03 | Next FY folder left empty until April | No alarm | none | NO |
| E04 | 1 April, backup succeeds | Old FY retired per target; copies kept | none | YES |
| E05 | NAS fails 1-5 April, then works | NAS retires late; cloud already retired | ACTION for the NAS fault only | NO |
| E06 | Cloud never succeeds until 30 April | One critical mail, old FY held | ACTION | NO |
| E07 | User chooses "Try 7 more days", it succeeds | Old FY retired, problem closes | RESOLVED | NO |
| E08 | User chooses "Try 7 more days", it fails again | Asked again | ACTION | NO |
| E09 | User chooses "Accept and retire" | Retired; copies kept as they are | none | NO |
| E10 | User does not answer for weeks | New FY backups continue; old FY stays held | ACTION reminders | NO |
| E11 | PC off over 31 December or over 1 April | Catches up correctly on start | none unless overdue | NO |
| E12 | A late change is made in a retired year | Found by the audit; dashboard warning with option to back it up | none (today: warning mail) | PART (the edit happens on 2 April; the warning is not checked) |
| E13 | A file is open in the old year on 1 April | Not retired; retried nightly for one month; file named | none until the month ends | NO |
| E14 | Old year folder deleted or emptied before its final backup | Never retired by itself; user decides | ACTION | NO |
| E15 | Second year-end (31 December 2027, April 2028, leap day) | Same behaviour again | none | PART (only in a long run) |

## F. User on the dashboard

| ID | What happens | Expected | Mail | Harness |
|---|---|---|---|---|
| F01 | Opens the status page on a healthy day | Green, correct rows | none | YES |
| F02 | Opens it while something is wrong | Not green; says what to do | none | PART (not green is checked; the wording is not) |
| F03 | "Run backup now" | Runs once; second click refused | none | NO |
| F04 | "Run safety audit now" | Runs once, result shown | none | NO |
| F05 | Manual run while a scheduled run is queued or running | Refused or queued; never two together | none | NO |
| F06 | Changes a schedule or a limit in Settings | Takes effect; no duplicate or lost run | none | NO |
| F07 | Tries a risky setting while a backup runs | Refused | none | NO |
| F08 | Wrong password; viewer tries an admin action | Refused | none | NO |
| F09 | Downloads a past report | Same numbers as the mailed one | none | NO |
| F10 | Approves an old, outdated decision | Refused as stale | none | NO |

## G. Verification and reports

| ID | What happens | Expected | Mail | Harness |
|---|---|---|---|---|
| G01 | After every backup | Check runs and is recorded | none | YES |
| G02 | Weekly audit on a healthy week | Verified | none | YES |
| G03 | Weekly audit finds a missing or different file | Reported; closes after repair | ACTION, RESOLVED | NO |
| G04 | Weekly audit cannot finish | Shown on the dashboard | none (today: warning mail) | NO |
| G05 | Weekly audit missed (PC off Sunday) | Runs later or recorded as missed | none | NO |
| G06 | Weekly report on Monday | One mail with CSV and PDF, correct numbers | REPORT | PART (count and recipients; numbers and attachments not checked) |
| G07 | Monthly report on day 1 | Same | REPORT | PART |
| G08 | Report due on a bad week | Says "attention" or "at risk", never "protected" | REPORT | NO |
| G09 | Report due while mail or PC is down | Arrives later, for the right period | REPORT | NO |

## H. Recovery and maintenance

| ID | What happens | Expected | Harness |
|---|---|---|---|
| H01 | Restore one file or folder from NAS, including an old version | Same bytes as before | NO |
| H02 | Restore from cloud to a new folder | Same bytes; nothing overwritten | NO |
| H03 | PC dies; set up a new PC with the same NAS and bucket | User adopts the targets; copies are not wiped | NO |
| H04 | Upgrade while a backup is running; rollback | No data or history lost | BOX |
| H05 | Uninstall and reinstall | Data kept unless asked | BOX |
| H06 | Database lost or damaged | User alerted; copies untouched | NO |

## I. Schedule and manual combinations

**Today:** cloud is always on, NAS is optional, and every enabled target must have a daily, weekly or monthly schedule. "Run backup now" adds a manual run. **There is no manual-only or paused setting** (checked in `config/validate.go`), so I03-I08 cannot be done as written. The expected results below are proposals.

| ID | Setup or action | Expected |
|---|---|---|
| I01 | Cloud scheduled, NAS scheduled | Both run on their own times |
| I02 | Cloud only, no NAS configured | No NAS runs, alerts, report gaps or red status for NAS |
| I03 | Cloud scheduled, NAS manual | NAS runs only on click; dashboard shows its age; reminder when too old; no "missed" alarm every night |
| I04 | Cloud manual, NAS scheduled | Same, reversed |
| I05 | Both manual | Nothing runs by itself; clear reminder when copies are old; reports still sent |
| I06 | NAS only, no cloud | Allowed or clearly refused (today: not possible) |
| I07 | Change scheduled to manual, and back, while a run is queued or running | Running one finishes; queued one handled; no burst of catch-up runs |
| I08 | Pause a target for repair or travel | No alarms while paused; clearly shown; reminder if left paused |
| I09 | Weekly or monthly backup schedule instead of daily | Overdue, reports and "protected" follow that period |
| I10 | Weekly audit turned off, or reports turned off | Nothing sent or run; dashboard says verification is off |
| I11 | Both targets and the audit set to the same time | One after another; all finish |
| I12 | Schedule changed to a time already passed today | Runs once at the right next time, no duplicate |
| I13 | NAS added months after install | First upload and adoption for NAS only; old and current FY handled |
| I14 | NAS removed from settings, added again later | History kept; no stale NAS alarms; adopted again safely |
| I15 | Manual target during 31 December to April | Next FY is included on click; April retirement needs a good manual run, so the user must be reminded before the deadline |
| I16 | Manual audit of a target that was never backed up or is days old | Says so; no false "files missing" alarm |

## J. Locked files and permissions

VSS is out of scope, so a file opened exclusively cannot be copied. **Today (tested, see `LOCKED_FILES_PROOF.md`):** locked and denied files give a PARTIAL run, and on the NAS the older copy leaves the live folder. The service turns on Windows backup privilege so it can read files whose permissions exclude it; this is **not proven** (spike SPK-11).

| ID | What happens | Expected |
|---|---|---|
| J01 | One file open all day | Rest copied; older copy of that file kept, not deleted; named to the user |
| J02 | Hundreds of files locked (accounting software open overnight) | Not reported as fully protected; user told to close the program |
| J03 | A database or Tally data set is locked every night | User told after 7 nights; report always lists it. Without VSS it is **never** backed up, and the user must know |
| J04 | A file locked only some nights | Counted correctly; no false escalation |
| J05 | A file that is written while being copied | Detected; copied again next run; no half file accepted as good |
| J06 | A whole folder is locked by a program | Its existing copies are not deleted |
| J07 | A file's permissions deny the service account | Copied through backup privilege, or reported by name |
| J08 | A folder cannot be listed at all | Run is not successful; **its copies must never be deleted** as if the files were gone |
| J09 | The FY folder or the whole source loses its permissions | Fails clearly; nothing deleted; not treated as an empty source |
| J10 | Backup privilege removed by domain or security policy | Detected and told; not a silent partial every night |
| J11 | Service account password expired, account disabled or locked | Service cannot start; the user is alerted from outside or by the watchdog |
| J12 | Source parent folder is read-only for the service on 31 December | Next FY folder cannot be created: clear message |
| J13 | NAS share allows write but not delete or rename | `_versions` and cleanup fail clearly |
| J14 | NAS share becomes read-only | Fails clearly, nothing lost |
| J15 | Encrypted (EFS) files, antivirus quarantine or blocked files | Reported by name |
| J16 | Junctions, shortcuts, symlinks, cloud placeholder files (OneDrive) | No endless loop, nothing copied from outside the source; placeholders not silently skipped |
| J17 | Path longer than 260 characters, trailing space or dot, reserved name | Copied or reported by name |
| J18 | Rename that only changes letter case | Both targets handle it; no repeated audit difference |

## K. NAS away for a long time

| ID | What happens | Expected |
|---|---|---|
| K01 | NAS off for 3 weeks | Cloud runs normally; first alert, then slower reminders, not a mail every night; dashboard shows the age of the NAS copy |
| K02 | NAS returns after 3 weeks | Catches up with one run, not 21; deletion limit may hold deletions and ask; problem closes |
| K03 | NAS off across 31 December | Next FY started on NAS when it returns |
| K04 | NAS off across 1 April, back before 30 April | Old FY gets its final NAS copy, then retires |
| K05 | NAS off past 30 April | Old FY held for NAS only; user decides; cloud unaffected |
| K06 | NAS off for more than a year-end (two FYs behind) | No FY is silently never copied to NAS; user told which |
| K07 | NAS off during several weekly audits and reports | Reports say NAS is not protected |
| K08 | NAS on only in office hours, schedule at 01:00 | User told the schedule never meets the NAS |
| K09 | NAS goes on and off repeatedly | No flood of problem and "resolved" mails |
| K10 | NAS returns with a new IP, name or MAC | Clear message; works after settings are corrected |
| K11 | NAS returns restored from an old state | Missing files copied again; nothing wrongly deleted |
| K12 | Old versions expire while NAS or PC was away | Purge never removes the only recent versions |

## L. Internet, processor and machine trouble

**Today:** the program does not lower rclone's priority and does not stop Windows from sleeping (neither found in the code).

| ID | What happens | Expected |
|---|---|---|
| L01 | Internet down for days or weeks | Alert then reminders; catch up once; NAS unaffected |
| L02 | Very slow upload; run hits its maximum hours | Partial, continues next run; user told if it can never finish |
| L03 | Connection drops every few minutes | Retries; progress is kept; no flood of mails |
| L04 | Upload fills the office line in working hours | Bandwidth limit is honoured |
| L05 | DNS, proxy, firewall or antivirus blocks Google or the mail server | Says which is blocked |
| L06 | Processor fully busy or starved by other software | Backup is slow but finishes; not wrongly killed as stalled; dashboard still answers |
| L07 | The backup itself slows office work | Staff can keep working |
| L08 | Memory short, or Windows ends a process | Run marked failed or abandoned and retried; no stuck lock |
| L09 | Disk very slow or has bad sectors | Unreadable files named; their old copies kept |
| L10 | Source on a second or external disk that disappears or changes letter | Treated as missing source, never as empty |
| L11 | PC goes to sleep or hibernates during the night | Runs are not silently missed; user told if sleep prevents backups |
| L12 | Windows Update restarts the PC mid-run, or repeatedly at backup time | Retried; no endless abandoned runs without an alert |
| L13 | Antivirus quarantines `rclone.exe` or the program | Alert; not silent |
| L14 | Very large number of files (hundreds of thousands) | Backup, verify, audit and report finish within their time limits |
| L15 | Clock, time zone or daylight setting changed | No duplicate or skipped runs; FY dates stay in Indian time |
| L16 | Dashboard certificate expires, port taken, or PC's IP changes | Dashboard stays reachable or the user is told |
| L17 | Cloud billing stopped or quota reached | Clear message, no endless retries |
| L18 | Log or database disk grows until full | Old logs purged before it matters |

## M. FY rollover (31 December to 31 March)

| ID | What happens | Expected |
|---|---|---|
| M01 | PC off on 31 December and for some days after | Next FY folder created on the first start |
| M02 | Staff already made the next FY folder, with files, before 31 December | Used as it is; files not left unprotected without the user knowing |
| M03 | Folder made with a wrong name (`FY2027-28`, `FY 27-28`, spaces) | User told it is not being backed up |
| M04 | Parent source folder missing or moved on 31 December | Clear alert, retried |
| M05 | Staff move or copy client folders from old to new FY | Deletion limit may trigger; user can understand and approve |
| M06 | Next FY folder deleted or renamed in February | Its copies kept; user told |
| M07 | One target succeeds for the next FY, the other fails | Shown per target and per FY |
| M08 | Next FY works but current FY fails (or reverse) | One does not hide the other |
| M09 | Files placed outside any FY folder | Not backed up in FY mode: the user must be told |

## N. FY retirement (April)

| ID | What happens | Expected |
|---|---|---|
| N01 | A backup that started on 31 March finishes on 1 April | Does not count as the final run |
| N02 | Final run is partial (denied files, some errors) | Not retired |
| N03 | Final run has locked files | Do **not** retire. Retry every night for one month, naming the files. Then ask the user |
| N04 | Final run is copy-only because deletions are held | Counts as good today; the decision must not be lost |
| N05 | Cloud retires, NAS does not | Each target tracked alone and shown clearly |
| N06 | Staff keep entering last year's work after 1 April, before or after retirement | Before: copied. After: warned, with the option to back it up |
| N07 | "Try 7 more days" pressed several times, or on the last day | Deadline moves correctly |
| N08 | Accept and retire pressed by mistake | Can be undone with "back up this FY again" |
| N09 | PC off on 30 April, or clock wrong around April | No early or wrong retirement |
| N10 | Old FY folder renamed or archived by staff on 1 April, before the final run | Not retired by itself; copies kept |
| N11 | Settings changed (source path, dates) during April | Retirement state not lost or reset |
| N12 | Weekly audit and report around 1 April | Old FY reported correctly, before and after retirement |
| N13 | Reinstall or database loss in April or later | Retired years are not wiped or wrongly reopened |

## O. Installing from the EXE (Windows Server 2016, Windows 10, Windows 11)

Owner requirement (2026-12-03): one EXE that installs without trouble whatever the machine's configuration. None of these are proven. The installer script also has wrong file paths (checklist G1).

| ID | Machine situation | Expected |
|---|---|---|
| O01 | Clean Server 2016, Windows 10 and Windows 11, each | Installs and completes a first backup |
| O02 | Old, unpatched OS; missing root certificates; old TLS settings | Works, or says exactly what is missing |
| O03 | Non-English Windows (display language, date format, account and group names) | Works |
| O04 | Several network cards, VPN, Wi-Fi plus cable, virtual adapters, teaming, disabled cards | Right card used for Wake-on-LAN and dashboard address |
| O05 | No static IP; IP changes later; IPv6 only or mixed | Dashboard and NAS still reachable, or user told |
| O06 | NAS on another subnet or VLAN | Wake-on-LAN limit explained |
| O07 | Domain-joined PC, workgroup PC, domain controller | Service account created or a given one used |
| O08 | Policy blocks local account creation, "log on as a service", or sets strict password rules | Clear message before anything is half installed |
| O09 | Policy removes rights later | Detected and told |
| O10 | Antivirus, EDR or SmartScreen blocks the EXE or rclone | Clear message; signed binaries |
| O11 | Firewall or proxy blocks the dashboard, Google or mail ports | Setup test says which |
| O12 | Dashboard port already used | Another port can be chosen |
| O13 | Installer run by a standard user, or over Remote Desktop | Asks for rights; works |
| O14 | User name or paths with spaces or non-English letters | Works |
| O15 | Small system disk, or data on another drive | Space checked; location handled |
| O16 | NAS needs a different login; guest access disabled; old SMB version; existing connection to the NAS under another user | Works or says why |
| O17 | Source on a mapped drive letter or network share | Refused or handled; service cannot see user drive letters |
| O18 | Time zone not India; wrong clock | FY dates still correct; clock warned |
| O19 | Sleep, hibernate or fast startup enabled | Backups not silently missed |
| O20 | Reinstall, repair, upgrade, uninstall; leftovers of an old version | No data or settings lost |
| O21 | Install stopped halfway (power cut, cancel) | Running setup again finishes cleanly |
| O22 | Reboot pending, Windows Update running | Handled or told |

## Combining cases

Each failure (J, K, L) should also be tried at four moments: a normal night, the first upload, the January to March overlap, and 1 April to 30 April; and on a scheduled and a manual target.

## Story runs

Single faults are not enough. These chains run over weeks:

| ID | Story | Scenarios |
|---|---|---|
| S1 | **A quiet month.** Normal work, two Sundays, a holiday week, reports. No problem mail at all. | B01-B06, G01, G02, G06, G07 |
| S2 | **A bad month.** NAS off for a weekend, then internet down, then a big accidental delete approved three days later. | D01, D06, C01, C02, D16 |
| S3 | **Clean year-end.** 25 December to 15 April with nothing broken. | E01-E04, E12 |
| S4 | **Bad year-end.** NAS broken over 1 April, cloud never succeeds until May, user tries 7 more days, then accepts. | E05-E09 |
| S5 | **Absent owner.** Problem raised and nobody answers for a month. | C03, E10, D17 |
| S7 | **Mixed schedules.** Cloud nightly, NAS manual, through year-end. | I03, I15 |
| S8 | **Long NAS absence.** NAS gone from March to May. | K02, K04, K05 |
| S9 | **Busy, restricted office PC.** Locked and denied files, slow line, restarts. | J01-J09, L02, L06, L12 |
| S6 | **Two full years.** Long run with random single faults. | E15, B12 |

## Checking the harness itself

A harness that only passes proves nothing. Before trusting it:

1. **Quiet run:** S1 must give zero FAIL.
2. **Break it on purpose** in a throw-away build or test folder; the harness must report FAIL each time:
   - remove a file from a copy after a good run;
   - change a copied file without changing its size;
   - suppress the problem mail;
   - show the dashboard green during a fault;
   - delete the old FY copy on 1 April;
   - skip one night's run.
3. **Review the excuses.** Today an ordinary FAIL on a fault day, and on the day or days after it, is turned into "KNOWN". Safety checks are exempt. This can hide a real bug, so every KNOWN needs a look, or the rule should be narrower.
4. **Check the expectations.** The harness's own calendar and rules must match this list, not copy the product's behaviour.

## Work needed in the harness

In order of value:

1. Faults lasting several days, and two at once (D01-D06, D16, E05, E06).
2. The user's other actions: adopt target, try 7 more days, accept and retire, save a new password, run now (A04, D02, E07-E09, F03-F05).
3. A restore check (H01, H02).
4. Damage on the copy side (C08, C09, G03).
5. Report content and attachments (G06-G09).
6. Restart in the middle of a run (D10, D11).
7. Update mail expectations to the dashboard-only rule for warnings, and remove the ransomware fault from the standard set.

## Product changes already decided

- **Warnings must stop sending mail** (owner, 2026-12-03). Not yet changed in the code.
- Old-year copies stay (already the behaviour).
- UI redesign: later.
