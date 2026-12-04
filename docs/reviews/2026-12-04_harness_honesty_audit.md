# Harness honesty audit, 2026-12-04

Question from the owner: does the harness do what it claims, is it faking results anywhere, and does it cover enough events? Priorities are P230: the core backup, FY activation and the year rollover must be perfect; late or duplicate mail and a gap of up to 2 runs healed by the weekly check are acceptable.

Audited: `aam-rclone-go` at `1289d2e`. Read only; no code was changed and nothing was run except read-only queries on copies of the evidence.

**The branch moved during the audit.** `sim-h4-h6` (H4, H6) and `sim-h2-mono` (H2) were merged while it was being written; the branch is now at `07b52e3`. Line numbers below are those of `1289d2e`. Section 2.7 says what the merges changed for these findings and what they left open. H1, H3, H7, PB1 and PB2 (`sim-h1-h3-points`, `fix-clock-pb`) are not merged yet. Where a finding overlaps a builder's work, the text says what must also be covered.

How each claim was checked:

- **[evidence]**: the stage 1 evidence in `C:\AAM_NAS\aam_sim_L20_evidence` (day table, day rows, judge results, journal, `aamsim.log`) and the copied lab data (database, run logs). The kit of that run was the old build `lab-750f94f`.
- **[code]**: read in the code at `1289d2e`, or at `07b52e3` where the text says so.
- **[not checked]**: reasoned, not run. No test was run for this audit.

## 1. Verdict

- **Nothing is faked on purpose.** The lane runs the real installed lab service, real rclone 1.76.0, real VSS snapshots, the real SMB share and real SMTP with TLS to a sink. The file judge is independent: it hashes the destination itself and compares with its own journal of what staff wrote. It never asks the product. [code] [evidence]
- **The weak layer is the verdict, not the judge.** A day can read "DAY OK" or "Health ok" when an event did not happen, had no effect, or the product was never judged. Everything except files and mail is either the product's own word or not checked at all.
- **The year rollover, the owner's second priority, has the weakest oracles.** No code reads a year state. The days on which years are held and retired are exactly the days marked "mail not judged" and "status any".
- **The harness cannot see its own failures.** In stage 1 it missed three: an event that failed to play (day 13), an event that played with no effect (day 4), and product timers running 18 hours late from day 1.
- **Coverage of the usual real-life pattern is thin.** The server off overnight or over a weekend (P223) is not in the calendar in its ordinary form, and every return-from-off row is "mail not judged".

So: the two-year lane, as built, can prove "the files at both destinations are right on the nights a run happened". It cannot yet prove the year steps, the off-night rules, or that the planned events were really applied.

## 2. Real or faked, per claimed check

### 2.1 What is real

| Part | Finding |
|---|---|
| Product | The lab build of `aam.exe` installed as a Windows service by the real install path, plus the watchdog task. [code] `cmd/aamsim/install_windows.go`, `run_windows.go:499` |
| rclone, VSS | Real. Every run row in stage 1 has a real snapshot device (`HarddiskVolumeShadowCopy122` ...) and `from_drive:false`. [evidence] lab DB, `runs.detail_json` |
| NAS | The real share `\\DESKTOP-N7II2M6\aam_nas\aam_sim_L20` in L20. The judge reads it through its own logon. [code] `run_windows.go:423-434`, `:1078-1087` |
| Mail | A real SMTP server with STARTTLS and login; every accepted mail is stored. Mail is judged from the sink, not from the product. [code] `internal/sim/mailsink/mailsink.go`, `run_windows.go:1033-1039` |
| File judge | Hashes every destination file every morning and compares with the journal. [code] `judge/judge.go:243-279`, `:436-473` |
| Weekly check and repair (bucket stand-in) | Real. On Sunday 13 December the harness changed two files (same size, same date); the product's check reported `different 2, repaired_paths 2`, and the judge then found the bucket matching. [evidence] run 34, `judge-day10-cloud.json` |

### 2.2 What is substituted, and what that hides

| Substitution | What it cannot show |
|---|---|
| Bucket = a local folder (`cloud.NewLocal`, `app/lab_wiring.go:88-93`) | Everything specific to Google Cloud Storage: checksums, renames, versions and soft delete, a wrong or revoked key, bucket policy or lifecycle changes, rate limits, slow uploads. **No aamsim lane uses a real bucket:** the lane plan always sets `cloud_root` to a local folder (`labfile/plan.go:166`) and the scenario format has no key to choose a real bucket. [code] |
| Install probes | A lab build **skips** the install-time NAS and cloud probes (`setup/install_checks.go:67`) and the removal of old installs (`setup/legacy.go:71`). So the lanes do not show these two install steps. |
| Restore | In a lab build restore reads the stand-in folder (`restore/restore.go:373`). No lane calls restore anyway. |
| Other seams | Lab names, port and data folder (`setup/service.go`, `task.go`, `install.go:191`, `:255`, `upgrade.go:333`); the "NAS may be this machine" address rule (`config/config.go:254`); the shutdown stand-in and wake address (`app/lab_wiring.go:107`, `:130`); the lab CA for mail and internet time. These change names and addresses, not behaviour. [code] |
| The date = an offset file | Files get the box's real dates while the program believes the lab date. Any product rule that compares a file date with "now" sees files two years old. [not checked] which rules do this |
| "Server off", "power cut" = service stop or process kill | The Windows boot identity never changes (`winsys.BootID()` is the real one; there is no boot seam in `internal/lab`). The sweep labels a cut run "reboot" only when the boot differs (`core/runner/sweep.go:36`). **So every simulated power cut is a "crash" to the product.** The P219 and P226(d) rules for reboots are never played in a lane. |
| "Internet down" = firewall rules plus the stand-ins switched off | Fine in principle. It has never played to the end in a remote-NAS lane (H6). |
| NAS wake, shutdown, full disk, password, open file | Not played on the real share (already listed in the README). |

### 2.3 The fourteen checks of HARNESS.md section 5

| Check claimed | State | Detail |
|---|---|---|
| Main copy | **Implemented, independent** | `judge.go:436-473` |
| Deletions | Implemented. On the cloud only "gone from main" is checked | `judge.go:511-529` |
| Nothing lost | NAS only. Not evaluated on the cloud (no `_versions`). A ledger that fails to load silently turns the check off (`run_windows.go:1167-1173`, `judge.go:562-563`) and the ledger file is then overwritten | [code] |
| Never backed up | Implemented | `judge.go:539-558` |
| Closed years | Implemented as an exemption (years before the lane start are ignored both ways) | `judge.go:365-369`, `:542` |
| Skipped files | **Absent.** `Options.Skipped` is never set by `aamsim run`; the judge never reads the journal's denies | `run_windows.go:1092-1094` |
| Honest status | **Absent.** The harness never reads a run row's status | |
| Years (open, final, held, retired) | **Absent.** No code in `internal/sim` or `cmd/aamsim` reads `fy_state` or checks a retirement | grep, [code] |
| Mail | Implemented from the sink. Weakened by `?` and by `~` (section 2.5) | `timeline/verdict.go` |
| Restore drill | **Absent** (no operator action) | |
| Time (nothing ran outside the window) | **Absent** | |
| Leftovers (snapshots, stray rclone, NAS state) | **Absent** in the morning judgment | |
| Told in time | Only through the day's mail list | |
| Safety | The ledger refuses paths outside the lane's folders. That guard works: it is what stopped `internet_down` on day 13. The other half of the claim, "the production service has the same process ID as at the start", is **absent** | `ledger`, [evidence] |

"What only the long lanes can show" (section 7a): Years, Checks ("none falsely VERIFIED, none silently missed"), Reports agreeing with the judge, Growth, Leftovers and Clock ("no backup, purge or year step while the clock is wrong") have no check of their own. Only "Old versions" (kept for 90 days) and "Mail" are judged. Old versions that should be gone after 90 days are not checked either: the judge only stops expecting them (`judge.go:524`, `:568`).

### 2.4 Oracles that take the product's word

- **Run statuses come from the product's own trace**, step S7f (`run_windows.go:1061-1077`). The vocabulary is `ok`, `skip`, `fail` plus a reason. It cannot tell SUCCESS from SKIPPED_FILES.
- **The judge's time window comes from the same trace.** No trace record for a target means "not judged" (`:1089-1090`).
- **Whether a full check ran**, and what it found, is known only from the product. The damage events are planted on the check day itself, so the harness cannot tell "the weekly check repaired it" from "the nightly sync repaired it" by its own means.
- **Operator actions are not checked for effect.** A refused "Run now" or "Verify now" is written as a note and returns no error (`operator_windows.go:116-122`). The status page is read and logged, never judged. On day 8 it said "Am I protected? No. Action needed" and nothing compared that with the state. [evidence]

Because the file judge is independent, a product that claimed `ok` without copying would be caught. The risk is the reverse: a product outcome that differs from the plan but still copies files is not noticed.

### 2.5 Rows that pass with nothing checked

Counted in the generated `L20_two_year_remote.toml` (185 expectation rows) [code]:

| Kind | Rows | Effect |
|---|---|---|
| status `none` on both destinations | 15 | The three server-off periods. No run expected, the judge writes "not judged" for both, **no destination is looked at**, the day is OK |
| status `none` on one destination | 34 | NAS 27 (schedule manual or off), cloud 7 (schedule off). That destination is not looked at; the other is judged in full |
| status `any` | 24 | Status not judged. Files are still judged whenever a run left a trace |
| mail `?` | 20 | Mail not judged; extra or missing mail is invisible; a carried `~` mail is dropped (`dayverdict_windows.go:135-136`) |
| note only | 7 | The note is printed, never checked. Example: "1 April: final backup of FY26-27 on the cloud, full compare, retired" |
| `~X` late mail | 17 | Sound: a late mail that never comes is reported missing in the next row, unless that row is `?` |

The day verdict is `dayverdict_windows.go:139-151`: OK when the mail matches or is not judged, no status says "diff" and no judge says "fail". **It does not look at** event errors (`row.Notes`), trace findings (`row.Trace`), the overseer's warnings (`row.Health`) or a judge that did not run.

**A day with no backup at all:** with no expectation row it is DIFF ("expected ok passes, none ran", `verdict.go:462`). That default is good. A day is OK with no file check at all on the 15 rows where both destinations are `none`, and on any `any` row where the run left no trace. On 34 more rows one destination goes unlooked-at for up to 14 nights in a row.

### 2.6 Judge exemptions that could hide loss

| Exemption | Risk |
|---|---|
| **P158 stale open file** (`judge.go:413-432`, `:462`) | A file under an exclusive lock since before the run may hold **any version the journal ever knew** (`journal/reader.go:341`), with no age limit. A Tally file left open most nights could stay months old and pass. Only a count is shown. **Real risk.** |
| Changed during the run (`judge.go:468-471`) | Any version between the first and the last trace record of the night for that target. The window grows with retries. Low risk: staff are idle at night. |
| Rename (`keptByRename`, `judge.go:499-509`) | Needs the same hash at the new name in main or `_versions`. Sound. |
| Retention expiry (`judge.go:524`, `:568`) | Counts from the last morning the version was seen in main. Sound for "kept 90 days". An early purge is caught. |
| Closed years | Static: the year before the lane start. Years that retire during the lane stay fully judged, which is right: a retired year must stay intact at the destination. |
| Ignored names (`judge.go:361-371`) | Lock and temporary files, names ending in a dot or space, files outside year folders. As decided. |
| Unknown content | Only after a failed in-place write by the harness itself. Low. |

The opposite fault also exists: the judge has **no rule for a file the product could not read**. If a denied, changed file is skipped as designed, the judge reports "wrong content" or "missing from main" every night of the deny [code]. In April 2028 (a file denied for 800 hours) that is a month of false differences, which would bury real ones.

### 2.7 What the merges of today changed (`07b52e3`) [code, not run]

| Merge | Changes for this audit | Still open |
|---|---|---|
| H4 (`judge/failed.go`, `gap.go`, `cmd/aamsim/judge_night_windows.go`) | A run that did not end well is no longer compared with the source. It is judged as "nothing lost since the last good run"; the day's expectation must name the outcome (`ok`, `any`, `?` and no row do not); a counter per destination fails after more than 2 runs without a full match, or when a check night does not end in a full match | A night with **no trace record** is still "not judged" (`run_windows.go:1093-1094`), and the counter ignores such nights. So the 15 + 34 `none` rows of 2.5 are unchanged. The outcome still comes from the trace words. A ledger that cannot be loaded still turns the history off without a word. `IsCheckNight` takes no destination: Saturday and Sunday both count as a check night for both, so a NAS failure on a Sunday may be flagged wrongly |
| H6 (`labfile/plan.go`, `sim/rehearse`) | The cloud folder of a remote lane is now inside the lane's roots, and a test dry-plays every L20 event through the ledger guard | The dry play uses a table that mirrors the actors, not the actors. It finds ledger refusals only. An event that fails at run time for any other reason is still a note with Health "ok" (3.1) |
| H2 (`lab.MonoFunc`, offset file with two values) | The program's running time follows the lab clock | Nothing asserts it during a lane (F3) |

### 2.8 Tests that show a check can fail

HARNESS.md section 8 says every check has a test that feeds it something wrong and expects FAIL. [code, test names read, not run]

| Check | Must-fail test |
|---|---|
| Main copy, deletions, nothing lost, never backed up | Yes: `TestWrongBackupsFail` (same size other bytes, missing file, deleted file left in main, old version gone from `_versions`, lock file at the destination, file that never existed, outside year folders), `TestEndToEndRealRclone` |
| Failed run, gap counter (H4) | Yes: `TestFailedRunVanishedVersionFails`, `TestGapCounter` |
| Status and mail comparison | Yes: `TestCompareStatus`, `TestExpectedAndCompareMails`, `TestCompareMailsLate` |
| Overseer day check | Yes for missing staff work and an event not popped (`TestCheckDayCatchesMissingWorkAndEvents`). **No** test for an event that ran and failed, because the check does not exist |
| A missing mail | Yes, at the comparison level |
| A leftover snapshot, a wrong year state, a wrong skipped-file list, a false VERIFIED, a run outside the window | **No**: the checks do not exist |

## 3. What stage 1 shows about the harness itself

### 3.1 Day 13: an event failed and Health said "ok" [evidence]

- `internet_down` ended with `ledger: path "F:\aam_sim\L20\cloud" is outside the lane's lab folders`. Mail and internet time went down; the bucket stand-in did not.
- The day row carries the error only as text in the Events cell. Health: `ok`. The mail verdict: `match`.
- Cause [code]: the event's name is put on the "fired" list **before** it runs (`run_windows.go:945-953`); an error only writes a note (`eventError`, `:823-836`); the overseer's check is "was it popped from the queue" (`oversee.go:108-116`); and events triggered by a trace step are exempt from even that (`!p.Trig`). A trigger that never fires is reported nowhere.

### 3.2 Day 4: an event played and had no effect [evidence]

- `deny_file` at 11:15 saved a new version of `FY26-27/മാത്യു ആൻഡ് സൺസ്/Bank Statements/Statement Apr.jpg` (sha256 `4de27873...`) and put a deny-read entry for Everyone on it until 07:15 the next morning (journal seq 887–889, 945).
- The night's runs 11 (NAS) and 12 (cloud) ended **SUCCESS**, `locked_count 0`; the table `skipped_paths` is empty; `copied.txt` and `transfer.rclone.jsonl` of both runs name the file as copied; the judge's ledger holds the new hash at the cloud from 23:00:46.
- The row's note expects "both SKIPPED_FILES naming only the denied file". The harness said status `match`, because the default expectation is `ok` and the trace says `ok`.
- **The deny did not stop the product, and nothing noticed.** The cause is not established. `STATUS.md` already lists "whether an enabled backup privilege lets rclone read such files" as not settled, and "a denied file in a lane (P70)" as not shown.
- Consequence: every L20 row that depends on a denied file cannot happen as planned: AAM-LCK-01 on the third night (February 2027) and the whole "year held by an unreadable file" variant of April 2028. This must be settled before the rerun reaches those days, and it is also a product question: is P70 reachable at all for the service account?

### 3.3 Days 1–14: product timers ran late and no verdict showed it [evidence]

- Maintenance is due at 05:00 and the weekly report at 08:00. They started at 22:58 (rows 3, 6, 9, 10), 19:58, 09:48, 14:58 and 11:59: up to 18 hours late, from day 1.
- This is H1 and H3. It was visible in the database on the first morning. No check reads it. One read-only lateness check would have stopped the lane on day 1 instead of after 14.

### 3.4 Other points

- Days 11–14 had no run at all (H2). The verdicts were DIFF, correctly, through the default "expected ok passes, none ran". Good.
- Days 2–10 were DIFF on the NAS because of the judge's rename fault (fixed in c069ec2). Thirteen of fourteen days were DIFF. With that much noise a real difference is easy to miss.
- The detached overseer loop reports `NAS free -1` (unknown) and treats unknown as fine (`oversee.go:245`); from 10:01 it could not measure the share. Only the morning check measured it. [evidence] `overseer.log`

## 4. Coverage

### 4.1 Core backup

| Risk | State |
|---|---|
| Create, modify, delete, rename, move | **Covered**, judged every night |
| In-place write (Tally), Office save pattern | Covered. Stale copies are excused without limit (2.6) |
| Odd names (Malayalam, long, special, case) | Covered by the seed. Names ending in a dot or space: covered by events and mail |
| Open files, snapshot | Share-read and exclusive locks covered with real VSS. **No snapshot trouble** (L11 is its own cut, not run) |
| Unreadable file or folder (P70) | **Vacuous** (3.2), and the judge has no rule for it |
| Big files, long runs | **Missing.** Files are 24–256 KB; a good run lasts 3 to 21 seconds. Nothing is saved during a run, no run meets the 06:00 stop with data, and a power cut cannot land inside a transfer (H5). The scale run (P210) is separate and not yet done |
| Mass delete limit | Covered by mail and by files |
| Real bucket | **Missing** in every lane |

### 4.2 Financial years

| Risk | State |
|---|---|
| 1 January, year 1 | Staff make `FY 27-28` on 29 December, so the program **creating** the folder is not shown in year 1. Files in the new folder are judged from the first night. Weak |
| 1 January, year 2 | The server is off from 30 December to 2 January and the return row is `?`. If the program failed to make `FY28-29`, the office actor would simply not work in it (`office/actor.go:267-272`, `:313-325`) and nothing would be judged. **No assertion that the folder exists, once** |
| Odd folder name and `_versions` | The judge maps a `_versions` stamp only from the form `_FYnn-nn` (`judge.go:286`) and puts that in front of the path, while the journal's paths start with the staff's name `FY 27-28`. [code, not run] From January 2027 this may give false "nothing lost" failures on the NAS. Stage 1 never reached 1 January |
| 1 April, final backup, full compare | Note only (row 2027-04-01). No check that the final backup or the compare ran |
| Retire | **No oracle.** The files of a retired year stay judged, so "retire deleted something" would be caught. "Never retired", "retired early" or "retired with a skipped file" would not |
| Held year, operator decision | 1–12 May 2027 and 1–4 May 2028 are `?` with status `any`. The `aam decide` commands are run; a non-zero exit is only a note. Year 2 depends on the deny that does not work (3.2) |
| A late file in the old year (April, and after retirement) | **Missing.** The office actor never touches the old year after 1 April (`office/actor.go:301-310`) |
| Year folder renamed, two folders for one year | Covered by mail and status words (AAM-FY-05, AAM-FY-06) |

### 4.3 Destination failures

| Risk | State |
|---|---|
| NAS unreachable (3 nights, 41 nights across April, 3 weeks) | Played by a firewall rule. In stage 1 the judge compared the NAS with today's source (H4). Since the H4 merge a failed run is judged as "nothing lost" with a gap counter (2.7) |
| NAS full, wrong password, login clash, open file, wake, shutdown | Not played on a real share (README) |
| NAS damage | Same-size change, three times. **A deleted file on the NAS is never played** |
| Cloud unreachable | Only inside `internet_down`, which has never played (H6). It is done with a deny entry on the folder; given 3.2, check that this stops the lab service at all |
| Cloud damage | Same-size change, three times. `object_deleted`, `marker_removed`, `marker_replaced`, `read_only` exist in the catalogue and are **not in the calendar** |
| Bucket changes, key trouble | Missing (no real bucket; `key_removed` not available) |

### 4.4 Mail, restarts, clock, the rest

| Risk | State |
|---|---|
| Mail down, login refused | Covered. `bad_cert`, `rcpt_refused`, `drop_mid`, `slow` exist and are not used |
| Power cut during a run | Six in the calendar. All are "crash" to the product (2.2); with small data the cut cannot land inside a transfer (H5) |
| Server off overnight (after 5 pm to 9 am), one night (P223, P225: no mail) | **Missing in its ordinary form.** The only single night is the 05:58 budget case |
| Server off Friday evening to Monday morning (P225: one mail) | **Missing.** The 72-hour and 9-day periods are there, but each return row is `?` |
| Check night missed, check on the next night (P224) | Missing: no check of whether a full check ran |
| Clock forward +30 d | Twice, at noon for one hour with the service running |
| Clock back | Once, −2 d at noon, service running, internet up. **No `cmos` event, no boot with a wrong clock, no offline case** (the fix-plan review asks for these; P231 makes them a must) |
| Internet time down or wrong | Covered, including 1 January and 1 April |
| Weekly check self-healing | Real for same-size damage on the bucket stand-in. Not shown: a missing file, healing after a real gap of 1 or 2 runs (the P230 rule), the NAS (the first NAS damage is on day 23, after stage 1) |
| Upgrade | Not available (proofs 15 and 16) |
| Restore | Not played anywhere |

### 4.5 The other lanes

- **L01:** no expectation rows, so every night must be a normal night with ok passes and only the due reports. That is the strict default. Good.
- **L00 family (L00, L00c, L00d, L00e):** their expectation rows are **notes only** (for example "the denied file is named as skipped each night", "power cut on night 9: ... at most one mail"), plus one status in L00 in the old word `SUCCESS`, which can never match. Notes are printed, not judged. So these lanes too are judged by the default rule: a night that is meant to fail or to skip reads DIFF, and a person decides from the write-up. Gate G2 (P204) rests on L00, L01 and L02; for L00 and L02 "pass" is therefore a reading by hand, not the harness's verdict. [code] `scenarios/L00*.toml`
- **L02:** its expectations use `MISSED`, `SUCCESS` and `server_was_off`. `CompareStatus` looks for these words in trace statuses such as `FY26-27 ok`, where they never appear, so L02's verdict can only be DIFF and must be read by hand [code] `scenarios/L02_three_day_outage.toml`, `verdict.go:477-482`. Its power cut at 02:10 probably hits an idle service with small data [not checked].
- **livebox** (`internal/livebox`, `app/livebox_*_test.go`): the real composed app inside a test process, real rclone, a fake clock, local folders, NAS spies. It is not the installed service. Its tree check runs "after a SUCCESS pass" against the source as it is then, so it leans on the product's status. It does have three checks aamsim lacks: a retired tree stays unchanged (`CheckFrozen`), `_versions` placement, and no early purge. [code, not run]
- **Release safety of the seams:** `lab_release_test.go` checks that a release build ignores the lab file. Not re-run here.

### 4.6 The README's "not covered" list

The list is honest but incomplete. Add: no real bucket; reboot against crash (boot identity); big files and long runs; the ordinary off-night patterns; a late file in the old year; a deleted file at a destination; year states not judged; denied files not effective; `cmos`.

### 4.7 Gaps ranked by real-world risk

| Rank | Gap | Why |
|---|---|---|
| 1 | No year-state oracle; rollover days are `?` and `any` | P230 "must be perfect"; a wrong year step is silent |
| 2 | Events not verified (failed, or no effect) | Every other result rests on the event having happened |
| 3 | Ordinary off nights and reboot identity | The client's daily pattern (P219, P223) |
| 4 | Nights with no run are not looked at (the rest of H4) | A loss can hide behind "not judged" |
| 5 | Backward clock at boot (`cmos`) | Expected on the client (P231) |
| 6 | Unreadable files: not effective, and no judge rule | P70, AAM-LCK-01, the held year |
| 7 | P158 excuse without limit | Tally data is the firm's books |
| 8 | Big files, long runs, a cut inside a transfer | Real nights move about 10 GB |
| 9 | Real bucket | Half of the product's destinations |
| 10 | Restore | A backup nobody has restored |
| 11 | Late file in the old year; deleted file at a destination | Narrow, but on the priority list |

## 5. Self-consistency

| Question | Answer |
|---|---|
| Can the harness detect that it failed to play an event? | **No.** Section 3.1. Trace-triggered events are not even counted |
| Can it detect an event that had no effect? | **No.** Section 3.2 |
| Can it detect skipped product timers (H1)? | **No.** Section 3.3 |
| Can it detect a wrong clock seam (H2)? | **No.** The product logged `clock doubted drift_s 46519` on days with no clock event; nothing reads it |
| At least one run per scheduled night? | **Yes**, by the default status `ok`, which needs at least one pass (`verdict.go:459-463`). Not when the row says `none` or `any` |
| Every armed event fired? | No |
| The judge evaluated at least N files? | No. The counts are stored (104 to 148 files per night in stage 1) but there is no floor |
| Is the lane's end result summed up? | No. The launcher writes `DONE` whatever the verdicts were (`box_lane_l20.ps1:225-226`). P204's pass rule ("every lab day is judged") is not computed |

## 6. Fixes, in priority order

Each is the smallest change at the root cause. Product data is read only through the `store` package opened read-only, as the fix-plan review already requires.

### Must have before the L20 rerun

| # | Fix | Overlap |
|---|---|---|
| F1 | **A third verdict, DAY INVALID.** A day is INVALID, never OK or DIFF, when an event returned an error, an armed trigger did not fire by its limit, or a check below fails. Record "fired" only after the event's function returned without error. | `sim-h4-h6` (merged) fixed the one ledger refusal and added a dry play of ledger intents (H6). This rule is still missing: the dry play cannot see an event that fails at run time |
| F2 | **A lateness check.** Every job row (backup, retry, maintenance, reports) started within a few lab minutes of its due time or `not_before`, unless the scenario has the server off or a clock episode open. Otherwise INVALID: "the harness skipped a product timer". | `sim-h1-h3-points` must add this assertion, not only the new points. Without it the next H1-type regression is again found after the fact |
| F3 | **A clock-seam check.** A clock doubt or episode on a day with no clock or internet-time event makes the day INVALID. | `sim-h2-mono` (merged) changed the seam; the check is still to be added |
| F4 | **Run-row statuses.** Compare the row's status and fault code (SUCCESS, SKIPPED_FILES, FAILED, MISSED, code) with the expectation, in place of the trace word. Turn the notes that state a status into checkable statuses (row 2026-12-07: `SKIPPED_FILES`). | New |
| F5 | **Finish H4** (merged at `1e60534` for runs that left a trace): a night with no trace record must also run "nothing lost, nothing deleted" on each destination, so that no target is ever "not judged" on an OK day (the 15 + 34 `none` rows). Give `IsCheckNight` the destination. | `sim-h4-h6`, merged; this is the rest |
| F6 | **Settle the denied file** (3.2): find why the lab service read it. Then either make the event effective and add an effect probe, or record that P70 cannot occur for the service account and take the LCK-01 and held-year rows out of the calendar. | New; also a product question |
| F7 | **Judge floors.** A ledger that cannot be loaded is a judge error. `main_copy` must have checked at least the number of live journal files in open years; fewer is INVALID. | New |
| F8 | **A lane summary** at each chunk end and at DONE: days OK, DIFF, INVALID; days with a full file check per destination; days not judged, with the reason. | New |

### Before stage 2 (lab days 15–731)

| # | Fix |
|---|---|
| F9 | **Year-state oracle.** Read the year states read-only and, independently, list the year folders at the source and at both destinations. Expect per calendar: the next folder exists exactly once on 1 January (both years); final backup and full compare in April; retired or held on 1 May; the state after each operator decision. Replace the `?` and `any` rows of May 2027 and May 2028 with real expectations once the stage 1 rerun is clean. |
| F10 | **Unreadable files in the judge.** Take the denied paths from the journal: such a file is excused from main copy only if the product named it as skipped, its last backed-up version is still in main or `_versions`, and no other file is named. |
| F11 | **Bound the P158 excuse.** Accept only the last backed-up version or the version at the time of the lock, and fail when the copy is still stale after the first night the file was closed. |
| F12 | **`_versions` with odd year names.** A judge test with the product's real naming for `FY 27-28`; fix the mapping if it fails. |
| F13 | **Calendar additions:** one night off 18:00 to 09:00 (no mail, P225); Friday evening to Monday morning (one mail); `cmos` while off with the internet down, then fixed a day later (the review's item); a late file in the old year in April and one after retirement; a deleted file at each destination before its check; damage planted two nights before the check, with the nights between expected to fail and the check night expected to heal (the P230 gap rule, and proof that the judge sees the damage); a Saturday off, then the catch-up check (P224); one file of some tens of MB each quarter so that a run lasts long enough to be cut. |
| F14 | **Remove `?` from the return-from-off rows** once the rerun shows the real mails, and do not drop a carried `~` mail on a `?` row. |
| F15 | **A boot seam** for the lab build (the boot identity from a lab file), so that "server off" and "power cut" are reboots to the product (P219, P226(d)). It is a test seam in the product, so it goes through review and gets a release-ignores-it test. |
| F16 | **L00 and L02:** rewrite their expectations in the current vocabulary (F4), so that gate G2 is the harness's verdict and not a reading by hand. |

### Later (before release, not before stage 2)

| # | Fix |
|---|---|
| F17 | A short lane on a real bucket (P145), small data, with damage, a deleted object and a marker change. |
| F18 | A restore action for the operator and a restore day in a lane (P138). |
| F19 | The remaining section 5 checks: leftovers, nothing outside the window, reports against the judge's record, versions gone after 90 days. Port `CheckFrozen` and the purge check from livebox. |
| F20 | The overseer loop: treat an unmeasured NAS share as a warning, not as fine. |
| F21 | Update the README's "not covered" list (4.6). |

## 7. What can be trusted today

- A night whose row says `judge pass` on both destinations, with a normal run: the files at both destinations were right that morning. This holds for the cloud side of stage 1 days 1–5 and 7–10. [evidence]
- The bucket stand-in's weekly check found and repaired planted damage once. [evidence]
- Mail counts on days with a plain expectation.

Not to be trusted until the fixes above: any "DAY OK" on a `none`, `any` or `?` row; any Health "ok"; any statement about year states, off nights, denied files or reboots.
