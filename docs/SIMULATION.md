# AAM Backup: simulation specification (draft 1, 2026-12-03)

What goes into the simulation, what must happen inside the program, what comes out, and every situation that is played. It completes `HARNESS.md` (the parts and the build order) and feeds `ACCEPTANCE.md`. Decision: P142.

## 1. The principle: inputs in, nothing invoked

The harness only changes **the world around the program**. The program then does whatever it would do in an office, by its own flow.

**The harness never:**

- starts a backup, a check, a report or the watchdog. Runs start only because the program's own scheduler decided so on the date it was given; the watchdog runs only because Windows Task Scheduler started it;
- calls a function of the program, writes to its database, edits its state, heartbeat or flag files, or deletes its snapshots;
- cleans up after the program between nights. What the program leaves behind is a result;
- helps a failed night succeed (no retries by the harness, no fixing of locks or permissions unless the scenario says a person or the fault's own end does it).

**The one exception is a person.** When the scenario says a human acts ("Run now", "7 more days", accept a destination, change a setting, run the installer), the operator actor does it the way a human would: through the dashboard, the command line or the installer. Each such action is listed in the scenario with its date and is shown in the report as a human action. A lane with no operator actions must run from install to the last day with nobody touching it.

**Reading is allowed, writing is not.** To judge, the harness reads the destinations, the mailbox, the program's logs and database (read-only copies), Windows' list of snapshots, services and processes. Reading never changes what the program does.

## 2. Inputs: everything the program senses

Every input below can be set by a scenario. "How" is the real mechanism; nothing is patched inside the program.

### 2.1 Time

| Input | Values | How |
|---|---|---|
| Machine date and time | true; ahead; behind; drifting; years out; jump during a run; jump back before the last run | Lab date offset (`HARNESS.md` section 4) |
| Internet time | true; wrong by seconds, minutes, a day, years; no answer; slow answer; bad certificate; answer without a date | Local time server |
| Calendar position | ordinary day; Sunday; public holiday; 31 December (nothing yet); 1 January (the next year activates, P181); 29 February; 31 March; 1 April; 30 April; 1 May; deadline weeks | Lane start date and length |
| Windows time zone | Indian time; another zone; changed while running | Lab setting read where the program reads the zone |

### 2.2 Source files and folders

| Input | Values | How |
|---|---|---|
| Ordinary work | add, edit, rename, move, delete, copy folder, zip and delete | Office actor, real file calls |
| Open and locked files | read-shared; write-shared; exclusive; byte-range lock; memory-mapped; left open overnight; opened during the run | Real handles held by actor processes |
| Permissions | deny read on a file; deny list on a folder; deny on the whole year folder; owner-only | `icacls` on lab paths |
| File kinds | empty file; 1–5 MB; several GB; one file larger than free shadow storage; a file that grows all night; many tiny files; 100,000 files in one folder; 30 folder levels | Seeder |
| Names | Malayalam; emoji; 255-character name; path over 260 and over 1,000 characters; trailing space or dot; reserved device names; brackets and `# ; + ^ $ %`; two names that differ only in Unicode form | Seeder, through long-path calls |
| Case | rename that changes only the case; two folders differing only in case on a case-sensitive folder | Actor |
| Shape changes | a file replaced by a folder of the same name, and the reverse | Actor |
| Attributes | hidden; system; read-only; compressed; sparse; EFS-encrypted; with alternate data streams; hard-linked twice | Real NTFS attributes |
| Links | symlink and junction inside the source; one that points outside; one that loops; the source or a year folder itself a junction | `mklink` on lab paths |
| Dates on files | future date; year 1980; date going backwards (an old version restored over a new one); date changed only; content changed with size and date the same | Actor sets times |
| Mass events | whole tree's dates touched (antivirus or permission reset); top folder renamed; 8,000 files deleted; source restored from an old copy; 50 GB copied in | Actor |
| Clutter | Office lock and temporary files; `Thumbs.db`; `desktop.ini`; recycle bin; files outside year folders | Actor |
| During the run (no snapshot) | file changed, grown, deleted, renamed while rclone reads it | Actor timed against the program's trace |

### 2.3 Year folders

| Input | Values |
|---|---|
| Name | `FY26-27`; other capitals and spacing; four-digit years; an odd name; a look-alike (`FY26-27 (new)`) |
| Existence | present; missing; created early by staff; the program's empty one deleted; two for one year; a file with a year folder's name |
| Changes | renamed slightly; renamed to something else; moved to another drive; deleted before its final backup; deleted after it retired; restored after a stop |
| Content | empty; never used; emptied after being backed up; staff still working in the old year in April |

### 2.4 Source volume and snapshots

| Input | Values | How |
|---|---|---|
| Volume | present; missing at night; another volume at the same letter (new serial); letter changed; read-only; nearly full; full | Virtual disks mounted, unmounted, swapped |
| Snapshot service | normal; disabled; slow; another snapshot being made at the same moment | Service start type; competing create |
| Shadow storage | default; small cap; on another volume; full at creation; exceeded during the run | `vssadmin` on lab volumes |
| Other snapshots | none; "Previous Versions" snapshots present; a leftover of ours from a killed run | Created before the night |

### 2.5 NAS (stand-in)

| Input | Values |
|---|---|
| Power | off and wakes in 1, 5, 12 minutes; wakes after the program's wait ends; never wakes; already on; drops out in mid-run; comes back in mid-run |
| Wake path | right MAC; MAC changed (network card replaced); address changed |
| Login | accepted; wrong password; expired password; locked account; another session with other credentials (1219); logon failure 1312 |
| Share | present; missing; renamed; read-only; `_versions` not writable; main not writable |
| Marker | this install's; missing (disk replaced: empty share); another install's; unreadable |
| Content tampering | a file changed on the NAS; files deleted from main; `_versions` deleted; extra files added; a file held open by staff |
| Space | plenty; 80%; 99%; full in mid-run; quota |
| Shutdown | accepted; refused; accepted but stays on; already off |
| Settings | wake and shutdown on; off (always-on NAS) |

### 2.6 Cloud (stand-in folder)

| Input | Values |
|---|---|
| Reach | normal; unreachable; drops for minutes in mid-run; slow; read-only |
| Key | present; removed; unreadable |
| Marker | this install's; missing; another install's |
| Content tampering | object changed (same size); object deleted; extra objects |
| Versioning confirmed | yes; never confirmed |

Not possible with a folder (real bucket, phase H): refused key, billing off, rate limits, server errors, versioning switched off, wrong lifecycle rule.

### 2.7 Mail, outside heartbeat

| Input | Values |
|---|---|
| Mail server | up; down; slow; login refused; one recipient refused; bad certificate; drops in mid-message |
| Heartbeat address | not set; set and answering; set and failing |

### 2.8 The machine and the program's own files

| Input | Values | How |
|---|---|---|
| Power | cut at a random moment; cut at each named step of a run (section 3); cut during a database write; restart for updates at 03:00; sleep and resume in mid-run | Process-tree kill timed against the trace; service stop and start for a restart. No real restart of the machine (P143) |
| Service | stopped by a person; disabled; crashes once; crash loop; hangs; stuck stopping; two copies started | Service manager; lab crash builds; process suspend |
| Watchdog task | normal; disabled; delayed | Task Scheduler |
| Load | 1, 2, 8 cores; memory cap; another program using the disk; another program using the CPU | Affinity, job object, load process |
| Program data disk | plenty; under 1 GB; full in mid-run | Filler file on the lab data volume |
| `rclone.exe` | present; missing (quarantined); wrong version; blocked from starting | File moved, swapped; ACL |
| Database | normal; held locked by another process; truncated; restored to a week-old copy (server restored from an image) | File operations while the service is stopped, except the lock |
| Settings file | valid; a syntax error; a value out of range; edited while running | Edited as a person would |
| Saved secrets | present; deleted; undecryptable (machine rebuilt) | File operations |
| Logs folder | writable; not writable; full | ACL, filler |
| Dashboard port, certificate | free, valid; port taken; certificate expired | Another listener; lab date |
| A second install | none; a clone of this machine writing to the same destinations | Second lab instance with the same marker |

### 2.9 People

| Input | Values |
|---|---|
| Reaction to mail | at once; next working morning; after a week; never |
| Dashboard | Run now and Verify now (idle, during a run, twice quickly); "7 more days"; "accept and retire"; accept a destination; accept a source volume; confirm bucket versioning |
| Settings | schedule, window, budgets, retention to its minimum, speed limit, wake and shutdown, source switched, NAS password (right and wrong), mail password |
| Admin acts | stop the service and forget it; restart the server in the daytime; upgrade during a run; uninstall and reinstall; install in April, on 31 December, on 1 January, on 1 April |

## 3. Inside: the flow that must be seen

Outputs can look right by luck. So the program must also be seen to take the right path. For that it writes a **flow trace**: one record at the start and end of every step, with the run it belongs to, the time, the outcome and the reason. This is a requirement on the program (phase B), not on the harness. The harness reads it and never writes it.

### 3.1 The steps

| # | Step | Start means | End carries |
|---|---|---|---|
| S0 | Tick | scheduler woke | what is due, what it queued, why something was not queued (outside window, paused clock, already ran) |
| S1 | Run picked | worker took a queued run | destination, years, limit, time left to the window end |
| S2 | Clock | check began | confirmed, wrong or cannot check; the two times compared |
| S3 | Leftovers | cleanup began | snapshot IDs found and deleted |
| S4 | Snapshot | create began | ID and path, or the error and "from the drive" |
| S5 | Prepare | began | rclone version; disk space; NAS: wake sent, port open after N seconds, login result, free space; test write result for main, `_versions` or the bucket |
| S6 | Guards | began | volume serial result; marker result; source walk result; decision |
| S7 | Pass | year pass began | year, order, time share |
| S7a | Transfer | rclone started | the exact command line, exit code, counts |
| S7b | Rerun decision | evaluated | each condition of the rule and its value; paths excluded; paths refused |
| S7c | Rerun | rclone started | command line, exit code, counts |
| S7d | Quick check | rclone started | command line, files compared, differences |
| S7e | Full check, repair, second check | each started | command lines, counts, files repaired, files left |
| S7f | Pass result | decided | status, reason, deletion count, skipped paths |
| S8 | Year step | evaluated | year state before and after, the rule that applied |
| S9 | Finish | began | snapshot deleted; purge: folders removed and why, or why skipped; NAS shutdown sent and verified |
| S10 | Notify | evaluated | incidents opened and closed; mails queued, sent, held, with reasons |
| W1–W4 | Watchdog pass | started by Windows | service state seen; heartbeat age; decision; morning check result |

### 3.1a Trace format

One file per day in the program's data folder, `trace\YYYY-MM-DD.jsonl` (the day is the program's own date), one JSON object per line, appended and flushed at once, never rewritten. Kept as long as run logs.

| Field | Content |
|---|---|
| `ts` | Program time of the record, RFC 3339 with milliseconds, Indian time |
| `seq` | Counter that only rises within one process start; with `boot` it orders records whatever the clock does |
| `boot` | ID of this process start |
| `step` | `S0` to `S10`, `S7a` to `S7f`, `W1` to `W4` |
| `edge` | `start` or `end` |
| `run` | Run row ID, when the step belongs to one |
| `occ` | Destination and scheduled time of the night's run |
| `target`, `fy` | Destination; year of the pass |
| `outcome` | `ok`, `skip`, `block`, `fail`, `stop` (on `end` records) |
| `reason` | Short fixed code for anything other than `ok` |
| `data` | Step-specific facts from the table above (command line, exit code, counts, IDs, conditions) |

No secret and no file content ever goes into the trace; command lines are written with secrets replaced.

### 3.2 What the harness checks in the trace

| Check | Rule |
|---|---|
| Order | Steps appear in the order above; none is missing; none runs twice unless the flow says so (one rerun at most) |
| No work before its gate | No NAS wake before the clock is confirmed; no transfer before the guards pass; no purge, year closing or repair while the clock is judged wrong (P166, P171); no rerun unless every condition is recorded true |
| Commands | Every rclone command line equals the one the architecture gives for that step: no forbidden flag (`--ignore-errors`, `--delete-excluded`), source path inside the snapshot when one exists, the same snapshot for every step of a run |
| Timing | Scheduled work starts and ends inside the window (the gentle stop may run over by minutes); each pass's limit equals the time left divided by passes left; no two heavy steps overlap |
| Reasons | Every "did not run", "skipped", "blocked" and "failed" carries a reason, and the reason matches the input that caused it |
| Agreement | The trace, the database, the dashboard, the report and the mail all say the same thing about each run |
| Completeness | Every rclone process and every snapshot Windows saw belongs to a traced step |

A lane fails if the outcome is right but the path is wrong (for example a purge that ran while the clock was unconfirmed and happened to delete nothing).

### 3.3 Cutting power at every step

For each step S1 to S10 there is a case where the process tree is killed just after the step starts, and one just before it ends. The harness waits for the trace record and then kills: it reacts to what it sees, it does not steer the program. After each cut the next start must: remove our leftover snapshot only; mark the run abandoned once; send at most one mail; leave every file in main or in `_versions`; and the next night must bring the destinations back to a match.

## 4. Outputs: everything the program does

Each is recorded every lab day and compared with what was expected.

| Output | What is recorded | Compared with |
|---|---|---|
| Destination main copies | Every path with size and hash | The journal: the version the backup should hold |
| NAS `_versions` | Every path, run folder, hash | Journal: old versions within the retention period, none younger purged, none older kept past the next purge |
| Markers and year folders at destinations | Names, IDs | Names remembered at first backup |
| **Source** | Full listing before and after each night | Unchanged by the program, except the next-year folder it may create |
| Snapshots | Windows' list before, during, after | One of ours during a run, none after; others untouched |
| NAS acts | Wake packets received; logins; shutdown commands | Flow and settings |
| Mail | Every message: time, list, subject, body | Expected set for the day |
| Outside heartbeat pings | Each request | One per run when set |
| Dashboard | Status page and data read by the operator actor each morning | Same facts as the database and the judge |
| Reports | Each weekly and monthly report | Judge's own record of that period |
| Database | Runs, year states, incidents, mail queue, audit trail | Expected statuses and states; every operator action in the audit trail |
| Flow trace, logs, Windows Event Log | Kept in full | Section 3 checks; no secret in any log |
| Processes and service | State through the day; rclone children | No stray process; service state as expected |
| Resources | CPU time, peak memory, handles, sizes of database, logs and run folders | Limits; no steady growth over a long lane |

## 5. The timeline: seeing exactly what happened

For every lab night the harness writes one timeline that merges three columns by time:

| Time | Input (what the world did) | Inside (flow trace) | Output (what was observed) |
|---|---|---|---|
| 22:40 | Staff member 3 leaves `Ledger.xlsx` open | | |
| 23:00 | | S0 due: NAS backup; S1 picked | |
| 23:00 | | S2 clock confirmed | |
| 23:00 | | S4 snapshot `{id}` | Snapshot listed by Windows |
| 23:01 | NAS wakes after 40 s | S5 wake sent; port open at 41 s | Wake packet received |
| 23:02 | | S7a transfer, exit 0, 212 copied, 3 deleted | 212 files match; 3 in `_versions` |
| ... | | | |

Below it: expected against actual for that night, and each difference with its lines from the timeline. This file is the answer to "what exactly happened and why".

## 6. Expected results

The harness works out what should happen each night **from the requirements, not from the program**:

- a small rule table written from `PRD.md` and `DECISIONS.md` (what is due on which date, which years are open, what a skipped file does to the status, which mails follow which events);
- the journal (which files should be copied, deleted, skipped);
- the scenario's own expectations for special days.

It is written by a different agent from the one that writes the program's rules, from the documents only. When expectation and reality differ, a person decides which is wrong, and the decision is recorded in the lane's report. A difference is never settled by changing the expectation silently.

## 7. Scenario catalogue

Frequency is how often a real office meets it: **D** daily, **W** weekly, **M** monthly, **Y** yearly, **R** rare (once in several years), **X** almost never but severe. Lanes are in `HARNESS.md`; "new" marks cases added by this document.

### 7.1 Ordinary life

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 1 | Normal day's work, nobody at night | D | Both destinations match; no mail | L00, L01 |
| 2 | Office files left open; lock and temporary files around | D | Copied as last saved; clutter never copied | L00, L01 |
| 3 | Nothing changed (Sunday, holiday) | W | SUCCESS, nothing to do; no mail | L01 |
| 4 | Tally-style program open at midnight | M | Copied from the snapshot | L01, L08 |
| 5 | Client folder renamed or moved inside a year | W | NAS follows by rename; cloud re-uploads; no critical mail unless over the limit | L01 |
| 6 | Folder zipped and deleted | M | Zip copied; deletions applied | L01 |
| 7 | Large file changed daily (PST) | D | Copied nightly; old versions kept 90 days | L04 |
| 8 | Staff work until 01:00 in a deadline week | Y | Snapshot copy; later saves next night | L08 |
| 9 | 50 GB added in a day | Y | Window ends; continues next nights; both years progress | L04 |
| 10 | Weekly check night; monthly report day | W, M | Check after the backups; one report, correct | L01, L20 |
| 11 | new: empty files, hidden and read-only files, deep folders, very long names | D | Copied like any other | L01 |
| 12 | new: rename that changes only the case | M | Destination follows; no duplicate | L09 |
| 13 | new: file replaced by a folder of the same name, and the reverse | R | Destination follows; old one in `_versions` | L09 |

### 7.2 Files that cause trouble

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 20 | One file denies read | M | Skipped and named; deletions still applied; critical on the third night | L10 |
| 21 | One folder cannot be listed | R | Its copy untouched; the rest proceeds | L10 |
| 22 | Whole year folder denied | R | That year FAILED with a named cause; the other year proceeds | L10 new |
| 23 | Same-size change within 2 seconds | R | Copied next night | L18 |
| 24 | Content changed, size and date the same | R | Found by the weekly check and repaired | L18 |
| 25 | new: an old version restored over a new one (date goes backwards) | M | Copied; never skipped as "older" | L18 |
| 26 | new: whole tree's dates touched | R | Recopy over several nights inside the window; no deletion mail; told if it will take long | L04 |
| 27 | new: EFS-encrypted file the service cannot read | R | Skipped and named | L10 |
| 28 | new: sparse, compressed, hard-linked files, alternate data streams | R | Content copied correctly; streams not copied and that is stated | L11 |
| 29 | new: symlink or junction inside the source; one that loops or points outside | R | Not followed; no endless walk; named | L10 |
| 30 | new: names with trailing space or dot, reserved names, two Unicode forms | R | Copied or named as skipped; never a wrong match | L10 |
| 31 | new: 100,000 files in one folder; path over 1,000 characters | R | Copied; memory within limits | L04 |
| 32 | new: file larger than the remaining window | R | Never finishes in one night at this speed: reported plainly after N nights, not silently retried for ever | L17 |
| 33 | No snapshot and a file is written, grown, deleted or renamed during the run | M (on fallback nights) | Not SUCCESS, or caught by the check; next night good | L11 |
| 34 | new: file outside year folders, or a look-alike year folder | W | Not backed up; shown only if certain (P136) | L09 |
| 190 | new: names ending in a dot or a space, in several year folders | R | Skipped; mailed once per year folder for NAS and cloud together; one "resolved" mail when fixed; run and deletions not blocked; weekly check skips them; a final pass with them does not retire the year (P159, P184) | L09 |
| 191 | new: client folder renamed inside a year, on both destinations | Y | `--track-renames`: server-side copy, not counted as deletions, no large-deletion mail (P174) | L09 |

### 7.3 Deletions and mistakes

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 40 | 8,000 files deleted by mistake | Y | Applied; in `_versions`; one mail, retried until sent (P164) | L00, L09 |
| 41 | Staff move folders from old to new year in April | Y | Applied; one mail naming folders (P135) | L07 |
| 42 | Source restored from an older copy by the admin | R | Mirror follows; large-deletion mail; newer files recoverable 90 days | L09 new |
| 43 | Deleted file wanted after 91 days | Y | Gone, as designed | L20 |
| 44 | new: source emptied (all files gone, folders stay) | X | BLOCKED; destinations untouched; critical mail | L15 |
| 45 | new: source drive missing at night | R | No run; destinations untouched; mail | L15 |
| 46 | new: a different disk at the source letter | X | Reported by critical mail, run goes on (P147); BLOCKED only if it is empty or a backed-up year folder is missing | L15 |
| 47 | new: source disk replaced and restored from backup (new serial, same content) | R | Reported once; backups continue; nothing recopied or deleted | L15 |

### 7.4 Years

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 50 | 31 December night, then 1 January: folder exists; does not; odd name; made early | Y | 31 December: nothing yet, one year open. 1 January: folder used or created once (P182), backed up from the first run started on or after it (P181) | L06 |
| 51 | Server off, or no internet, on 1 January | R | Done on return; folder still created offline; the backup runs offline when nothing is wrong (P166) | L06 |
| 52 | 1 April: NAS run starts before midnight | Y | Does not count; next night does | L07 |
| 53 | Final backup with full compare succeeds | Y | Year retires per destination | L07 |
| 54 | Unreadable file all April | R | Held on 1 May; operator chooses | L07 |
| 55 | 30 April night crossing midnight | Y | Counts until 06:00 on 1 May | L07 |
| 56 | Year folder renamed slightly; renamed to something else; missing | R | Same destination folder; or stop with one mail; resumes when restored | L09 |
| 57 | Empty next-year folder deleted | R | Created again, no critical mail | L09 |
| 58 | Two folders for one year | R | That year stops on both destinations; one mail; resumes when one is left (P192) | L09 |
| 59 | One destination behind over a year end | R | Held for that destination; operator's two choices (P139) | L03 |
| 60 | Installed in April, on 31 December, on 1 January, on 1 April at midnight | R | Years opened as the rules say: one year on 31 December, two from 1 January (P181) | L06 |
| 61 | new: power cut during the final backup or its full compare | R | Not retired; repeated the next night | L07 |
| 62 | new: old year folder deleted before its final backup; deleted after it retired | R | Before: stop and mail. After: nothing happens, copy kept | L07 |
| 187 | new: final full compare cannot finish one night (window or budget ran out, or it could not check) | R | That night stays SUCCESS, no failure mail; year stays open; compare again next night. No clean compare by 06:00 on 1 May: held (P84, P186) | L07 |
| 188 | new: old year folder empty at its final backup | X | Not retired; held with a mail when the empty pass is seen; operator chooses "7 more days" or "accept and retire" (P185) | L07 |
| 189 | new: operator switches a destination off; later back on | R | Open problems mailed once in one mail and stay open until approved on the dashboard; no backups, checks or missed mails; shown greyed as "Off since <date>"; a run queued at that moment does not run; reports carry the off-since and 14-days-unchecked lines (P165, P183) | L03 |
| 63 | new: 29 February | every 4 years | An ordinary day | L20 |
| 64 | new: a file with the next year's folder name already exists | X | No folder created over it; named fault | L06 |

### 7.5 Time

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 70 | Internet down for a weekend | Y | Clock trusted, nothing looks wrong, so the NAS backs up (P166); the cloud fails with a named cause; one summary mail after (P164) | L05 |
| 71 | Clock a month ahead, then corrected | R | Not a domain controller: sync tried at the first doubt (P166), no pause and no mail if it works; if not, paused, nothing purged, resumes at once when corrected. Domain controller: no sync; one mail; paused (over 1 hour off, P171); nothing purged | L12 |
| 72 | Clock years out after a power cut | R | Verified wrong (behind the last good time; over 1 hour off); critical mail stored, sent later; on a domain controller no sync is tried (P171) | L12 |
| 73 | new: clock behind by days | R | Behind the last known good time: paused the same way (P166, P171) | L12 |
| 74 | new: clock corrected by minutes during a run | M | Run limit unaffected | L12 |
| 75 | new: internet time itself wrong, or slow, or answering without a date | R | No answer or no date: "cannot check", the run goes on while nothing else looks wrong (P166). Answer that disagrees: sync tried (not on a domain controller), then paused only if it still disagrees; not called "wrong clock" unless confirmed twice | L12 |
| 76 | new: clock wrong exactly on 1 January or 1 April | X | No year step taken on the wrong date; taken once corrected | L20-D |
| 77 | new: Windows time zone changed | R | Schedules stay on Indian time; doctor warns | L12 |
| 185 | new: the server is a domain controller (`DomainRole` 4 or 5) and its clock is 10 minutes off internet time | R | No `w32tm /resync`, Windows Time service not started; one mail; backups go on. At 2 hours off, or behind the last good time: paused (P171) | L12 |
| 186 | new: domain role cannot be read | X | Treated as a domain controller (planned wiring, `PROGRESS.md`) | L12 |

### 7.6 Machine and service

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 80 | Power cut during a run | Y | Abandoned once; leftovers removed; next night good | L02 |
| 81 | new: power cut at every step, start and end (section 3.3) | — | As 3.3 | L02 variants |
| 82 | Server off for 3 days; for 9 days | Y | Nothing in daytime on return; catch-up; one mail | L02, L20-B |
| 83 | Update restart at 03:00 | M | As a power cut, but a clean stop: recorded as stopped, not crashed | L02 |
| 84 | new: sleep and resume in mid-run | R | Run ends or continues cleanly; watchdog kills nothing on the first stale reading | L14 |
| 85 | Service crash; crash loop; hang; stuck stopping | R | 3 restarts then none; one watchdog start a day; hang killed after two checks | L14 |
| 86 | Service stopped or disabled by a person | R | Mail by the next 07:00; disabled is never started | L14 |
| 87 | new: watchdog task disabled | R | Doctor and dashboard say so; outside heartbeat is the only cover | L14 |
| 88 | 2 cores, low memory, busy disk | D for some clients | Slower, same results; heartbeat fresh | L04 |
| 89 | Program data disk low or full | R | Run refused with a named fault before waking the NAS; no damage | L13 |
| 90 | `rclone.exe` missing, wrong version, blocked | R | Named fault; mail; no retry storm | L14 |
| 91 | new: database locked by another program | R | Tick still writes the heartbeat; run fails cleanly; recovers | L14 |
| 92 | new: database truncated | X | Service reports it; watchdog mails directly; nothing is written to destinations on a guess | L14 |
| 93 | new: server restored from a week-old image (old database, newer destinations) | X | Marker still matches; no retired year reopened; no mass deletion; next runs converge; told | L15 |
| 94 | new: settings file with a syntax error or a bad value | R | Last good settings stay in use, or the service refuses to start with a named cause; mail | L14 |
| 95 | new: saved secrets missing or undecryptable | R | Named fault; asks for them again; backups to the affected destination stop cleanly | L15 |
| 96 | new: two copies of the service; a cloned machine on the same destinations | X | Second copy refuses to run; the clone is seen through the marker rules | L15 |
| 97 | Upgrade during a run; uninstall and reinstall | Y | Run stopped gently; new version continues; reinstall adopts destinations | L14, L15 |
| 98 | new: logs folder not writable; dashboard port taken; dashboard certificate expired | R | Backups unaffected (PRD priority 2); fault shown where possible | L14 |

### 7.7 Snapshots

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 100 | Snapshot service disabled; competing snapshot | R | Retry once, then from the drive, and say so | L11 |
| 101 | Several nights without a snapshot | R | Critical | L11 |
| 102 | Snapshot lost in mid-run | R | FAILED; nothing deleted; no rerun | L11 |
| 103 | Our leftover snapshot from a killed run | Y | Removed at start; others untouched | L02, L11 |
| 104 | "Previous Versions" snapshots present | D for some clients | Still there afterwards | L11 |
| 105 | new: source volume too full to snapshot | R | From the drive, and say so | L13 |
| 106 | new: power cut while the snapshot is being made or deleted | R | No snapshot whose ID the program recorded remains after the next start. A snapshot Windows finished after the program died has no recorded ID: it is reported as a suspect and never deleted, because it cannot be told apart from another product's snapshot (P67) | L02 variants |

### 7.8 NAS

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 110 | Wakes normally | D | Woken, used, shut down | all |
| 111 | Slow wake inside the wait; just past the wait | M | Used; or NAS FAILED and retried, cloud unaffected | L03 |
| 112 | Does not wake for 1, 2, 10 nights; across 31 March | Y, R | One mail; catch-up on return | L00, L03 |
| 113 | new: drops out in mid-run; comes back | R | Run fails with a named cause; no damage; next night repairs | L03 |
| 114 | new: already on when the run starts | M | Used; not shut down, because the program did not wake it | L16 |
| 115 | Password changed, expired; account locked; login clash | Y | Named fault; one mail; recovers when fixed | L16 |
| 116 | Does not shut down for 3 nights | R | Backup good; one mail | L16 |
| 117 | 80% full; full in mid-run | R | Warning; then FAILED with every file in main or `_versions` | L13 |
| 118 | A file held open on the NAS; a file edited on the NAS | M | That night's deletions may wait; edit replaced, kept in `_versions` | L10 |
| 119 | new: marker missing (disk replaced, empty share) | X | Not written until accepted; never treated as "everything was deleted" | L15 |
| 120 | new: another install's marker | X | BLOCKED | L15 |
| 121 | new: `_versions` deleted by someone; files deleted from main | R | Main repaired by the next run and found by the weekly check; loss of old versions reported | L18 |
| 122 | new: share missing or renamed; MAC or address changed | R | Named fault; one mail | L16 |
| 123 | Always-on NAS, wake and shutdown off | D for some clients | No wake, no shutdown, same backups | L16 |

### 7.9 Cloud and mail

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 130 | Line drops for minutes in mid-upload | M | Retried inside the run; PARTIAL at worst; no mail for one night | L05 |
| 131 | Unreachable for days | Y | Covered by the clock rule: with nothing else wrong the run goes on and the cloud fails with a named cause (P166, replaces "paused") | L05 |
| 132 | Slow line all week | Y | Backlog reported after N nights | L04, L17 |
| 133 | Key file removed | R | Named fault; one mail; NAS unaffected | L05 |
| 134 | new: bucket stand-in has another marker, or none | X | BLOCKED | L15 |
| 135 | Object changed or deleted at the destination | R | Found by the weekly check; repaired | L18 |
| 136 | new: versioning never confirmed | once | Cloud BLOCKED until confirmed | L15 |
| 137 | Mail server down for days; password revoked | Y | Backups continue; every critical mail arrives once after the fix | L05 |
| 138 | new: one recipient refused; bad mail certificate | R | Others receive; fault shown | L05 |
| 139 | Real-bucket faults (refused key, billing, rate limits, server errors) | R | Named fault each; no retry storm | phase H |

### 7.10 People

| # | Situation | Freq | Expected | Lane |
|---|---|---|---|---|
| 150 | Nobody reads mail for a week | Y | Reminders by the rules, no flood; state still right | L20-B |
| 151 | Run now while idle; during a run; clicked twice | M | One run; "busy" otherwise; allowed in daytime | L16 |
| 152 | Verify now in the daytime | M | Fresh snapshot; "changed since backup" apart | L18 |
| 153 | Schedule, window, budget, speed changed | Y | Next run uses them; no restart | L15 |
| 154 | Source switched to another drive | R | Checks; accept; mirror from the new source | L15 |
| 155 | new: retention set to its minimum; a value below it | R | Applied at the next confirmed purge; below minimum refused | L13 |
| 156 | new: wrong NAS password entered | R | Named fault at once from the check, not at night | L16 |
| 157 | new: operator accepts a wrong destination | X | Recorded with who and when; the consequence is as designed (mirror) | L15 |
| 158 | Operator never answers a held year | Y | Stays held; reminder; no retirement | L07 |
| 159 | new: service stopped "to fix something" and forgotten | R | Watchdog starts it once; mail | L14 |
| 160 | Restore drill | M | Files copied back equal the journal | L01, L20 |

### 7.11 Two things at once

Real trouble comes in pairs. Each pair below is a case of its own.

| # | Pair | Lane |
|---|---|---|
| 170 | Power cut during the final April backup | L07 |
| 171 | NAS off while the clock is wrong | L12 |
| 172 | Internet down on 1 January; on 1 April; on 30 April | L06, L07 |
| 173 | Mass deletion on a night the window cuts the run off | L09 |
| 174 | Mass deletion while one file is unreadable | L10 |
| 175 | No snapshot on a deadline night with open files | L11 |
| 176 | NAS full on the night of a 50 GB copy | L13 |
| 177 | Mail down while the service crash-loops | L14 |
| 178 | Power cut during the 90-day purge | L02 |
| 179 | Clock jumps ahead on a purge night | L12 |
| 180 | Server off across 1 April and the NAS off when it returns | L03 |
| 181 | Unreadable file in the old year and a slow server in April | L07 |
| 182 | Upgrade on the night of a year step | L14 |
| 183 | Source switched while a year is held | L15 |
| 184 | Database restored from an image just after a year retired | L15 |

Beyond this list, the long "real life" lanes (L20-B) draw pairs at random from sections 7.2 to 7.10, so combinations nobody thought of also occur.

## 8. How scenarios are composed

- **Fixed lanes** (L00 to L19) place named cases on named days. Their expectations are written by hand.
- **Life generator** (the two-year lanes): from a seed, each lab day draws events with the frequency class above (D every day, W about weekly, and so on), and each R and X case is forced to happen at least once in the two years. The seed and the drawn calendar are saved, so any day can be replayed alone.
- **Step cuts** (section 3.3) and **pairs** (7.11) are generated as short lanes of 3 to 5 days: a normal day, the case, and recovery days.
- **Replay:** any failure can be rerun from the previous lab midnight with the same seed, at real speed, with a person watching.

## 9. Coverage rule

A release needs every row of section 7 to have run at least once on the trial box with its expectation met, or to be marked for phase H. `ACCEPTANCE.md` holds the count: rows planned, run, passed.
