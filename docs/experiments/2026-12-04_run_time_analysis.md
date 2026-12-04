# Run time analysis: is the product slow, or is it the harness? (2026-12-04)

Question from the owner: "Is something wrong? Why does it take so long? Our previous Python version was faster."

Read-only investigation. Nothing on the trial box was started, stopped, written or run, except read-only queries. No secret was read into this note. Repo state: branch `aam-rclone-go` at 45bbd4d.

## Short answer

- The long real time per lab day is the harness, not the product. The time-lapse controller runs at real speed for 5 lab minutes before and 5 after every schedule point and every scenario event (`timelapse.DefaultNear`, `v2/internal/sim/timelapse/timelapse.go` line 33 and `Decide`). That is 10 real minutes per point, whatever the product does inside it. My count of these windows for L00e is 125 min against the 114 min observed. See section 1.
- The product's own run on this small data is seconds, not minutes (estimate, section 2: about 15 to 45 s for the NAS occurrence, 5 to 20 s for the cloud occurrence). This is an estimate. I could not measure it, because the L00d and L00e raw results were purged and no lane was running (section 0).
- Nothing found that is a product bug. Some product costs are real and worth a look at the client's size (section 4).
- Version comparison: the Python version left no run logs on the box, so no duration can be given for it. The pre-v1 Go build did the same kind of night (97 MB, 720 files, same real NAS and a real bucket) in 2.5 s (NAS) and 7 s (cloud). That is a fair upper bound for "fast" on this data. v2 should cost a little more per run (VSS, extra measurements), but it has not been measured on that same data.

## 0. What data exists (and what does not)

| Source | Found | Used for |
|---|---|---|
| L00c/L00d/L00e write-up (`2026-12-04_l00c_trialbox.md`) | Totals and events, no per-step times | wall times of the lanes |
| L00d/L00e raw results on the box | Purged (the write-up says so; `C:\aam_sim` is empty) | not available |
| L20 live lane (`C:\aam_sim\L20`, `C:\aam_labkit_L20`, `AamLab_L20`) | Not there at 07:36 box time. `C:\aam_sim` is empty, `C:\aam_labkit` holds only the old L00c kit. No `AamLab_*` or `AamBackup` process or service running (the `AamBackup` service is Stopped) | no fresh logs to read |
| Real install `C:\ProgramData\AAM` | Folder exists and is empty | none |
| Pre-v1 Go build `C:\ProgramData\AAM_pre_v1_20261204\{logs,run_logs}` | Two full runs with per-command durations (cloud 2026-12-03 18:00, NAS 2026-12-04 01:00) and the service log | version comparison |
| Python v1 `C:\AAMBackup`, `C:\AAMBackup_v113` | No run logs. `C:\AAMBackup\logs` holds only `seed_daily.log`. Code read only (`core/lan_sync.py`, `cloud_sync.py`, `cloud_verify.py`) | flags and method of the old version |
| Local `go test` of the real rclone pipeline on this PC (`TestRealRclone_*`, temp folders, nothing in the repo changed) | Test wall times | rough per-occurrence overhead |
| Read-only box queries (NIC, disk, CPU, ping) | Yes | environment |

Honest limit: the per-step split of the product's run inside a lab night (guard measurement, snapshot, partial cleanup, sync, check, notify) is not in any retained data. The numbers for it below are estimates built from rclone experiments and the pre-v1 logs.

## 1. Where the real time of a lab day goes

### The harness rule (the main cost)

- `Decide` returns "near, run at real speed" whenever a point is within `(-near, +near]` of lab now. `near` is 5 min by default; `aamsim run` has a `--near` flag, and `box_lane_days.ps1` does not pass it.
- Points are the program's schedule times (`nas 21:30`, `cloud 23:30` in L00d and L00e) and every queued item of the controller, except `morning`, `(armed)` triggers and the office actor's own events (`points()` in `v2/cmd/aamsim/run_windows.go`, line 600). A state event also adds a point at its end (mail up, nettime wrong ends).
- Outside the windows, idle time is skipped. So each point costs 10 real minutes even if the product's run takes 1 minute, and the 5 minutes before the point cost real time while nothing happens.
- Other "working" signals (a fresh trace record within 30 s, `rclone.exe` of the lane running, an open run in the trace) also hold real speed, but they only add to the windows when the work runs past them.

### Count for L00e (lab times, windows merged)

| Chunk (lab period) | Points in it | Real minutes in windows | Observed (owner: 20 / 31 / 62) |
|---|---|---|---|
| Day 1 to 2 07:30 | 21:30 nas, 23:30 cloud | 20 | about 20 |
| Day 2 to 3 07:30 | 21:00 mail down, 21:30, 23:30, 03:00 mail up | 40 | about 31 |
| Day 3 to 4 07:30 | 09:50 operator, 12:00 clock jump, 13:00 fix, 21:30, 23:25 nettime, 23:30, 23:55 end | 65 | about 62 |
| Total | | 125 | 113 to 114 (05:27 to 07:21) |

L00d the same way: 20 + 40 + 75 = 135 predicted against 120 observed (03:02 to 05:02). The mapping of the owner's three day figures to chunks is my reading (a chunk ends at the next morning judgment). The totals are from the write-up.

Reading:

- The windows alone explain about 90 to 100 percent of the wall time. The model slightly over-predicts, so it is an upper bound for the windows and leaves almost nothing for anything else.
- The "heavy" day (62 min) is not heavy because of the product. It is the day with six events and three schedule points close together. The two FY passes per destination and the mail backlog cost seconds inside windows that are already running.
- Whatever the product does in a night happens inside these windows. Even a product run that took 3 minutes would not change the total.

### What else the harness spends (small, real)

| Item | Cost | Evidence |
|---|---|---|
| Chunk start (`aamsim run --until-day N --resume`, state restore, offset file) | seconds | code; not logged |
| Lab install and warm-up (once per lane) | L00c day 1 total was 21 min including install and a failed judge, so at most about 1 to 2 min | write-up |
| Office actor real actions (file writes, locks, denies) | seconds per action; actions are inside skipped time | code (`office` uses the lapse clock) |
| Judge per morning | hashes about 100 to 150 MB at the source, the NAS (over SMB) and the cloud folder: about 10 to 30 s | estimate from the link speed in section 2 |
| `check` of the state, the day row and the mail sink | seconds | code |

### What the product waits for on purpose (deliberate waits, seen in the lanes)

| Wait | Size | Where | By design? |
|---|---|---|---|
| Scheduler tick | up to 60 s, 30 s on average. L00c: schedule 21:30:00, snapshot at 21:30:17 | `core/sched/tick.go`, `TickInterval = 60 s` | Yes (ARCHITECTURE: no scheduler library, one tick per minute) |
| Windows service recovery after a kill (L00d/L00e night 2) | about 60 s (21:30:34 to 21:31:34) | service recovery setting | Yes (service install) |
| Clock verdict and pause (day 3) | pause lasts until the fix; detection about 30 to 90 s real | `core/clockwatch`, P188 | Yes |
| Mail hold and retry | mails held until the server is back; the next try came at 07:30 after a lapse skip | `notify` | Yes (SAFE-5). Not run time |
| NAS connect retry | 3 retries, 30 s apart, only for NAS-01 and NAS-07 | `runner.ConnectRetryWait` | Yes. Not hit in the lanes (NAS-03 is not retried) |
| rclone `--retries-sleep` | probes: 3 x 30 s on failure only; transfers: 1 retry, 5 s | `rclone/argv.go` lines 123 and 130 | Yes. Only when a command fails. Locked-file passes cost 5 s, not 90 s, since the 2026-12-03 change (`2026-12-03_local_rclone.md`) |
| Snapshot create retry | 10 s once, only on a busy or similar error | P157 | Yes. Not hit |
| NAS wake poll 5 s, stability wait 10 s | only with wake on; lanes use wake off | `nas/wake.go` | Yes |

None of these makes a normal night longer than a minute or two. The 5-minute window of the harness is 5 to 10 times larger than all of them.

## 2. What the transfers should cost, against what they took

### Environment (read-only, box)

| Item | Value |
|---|---|
| Box NIC | Ethernet 100 Mbps (link speed), so at most about 11 MB/s on the wire to the dev PC |
| Ping box to the NAS (dev PC, 10.10.151.53) | 6, 9, 39, 52 ms (jittery: wireless or power saving on the NAS side is likely) |
| Disks | one physical disk: ST2000DM001 2 TB HDD. C:, E: (source), F: (local bucket stand-in) are partitions of it, so the VSS copy-on-write, the source read and the destination write share one spindle |
| CPU | i7-7700, 4 cores, 8 threads |

### Per-night estimate for the lab data (L00e: 108 seeded files, about 100 MB; FY26-27 holds 61 files, 60 to 100 MB)

| Step | NAS (real SMB, 100 Mbps) | Cloud (local folder on the same HDD) | Basis |
|---|---|---|---|
| VSS create and delete | 1 to 4 s + under 0.4 s | same (one per occurrence) | `2026-12-03_locks_vss.md`: create 0.8 to 4.0 s, delete 22 to 390 ms |
| Guard measurements (probe, marker, size, source walk, test write) | 1 to 3 s | 1 to 3 s | about 6 rclone starts at 0.1 to 0.25 s (box: 90 to 120 ms; this PC: 200 to 240 ms) plus the Go walk |
| Partial cleanup (NAS only) | 0.2 to 0.5 s | none | one more rclone start and a listing |
| Sync, first night, 60 to 100 MB | 6 to 11 s at about 9 to 11 MB/s | 1 to 3 s at 40 to 60 MB/s (same spindle) | link speed, one HDD |
| Quick check (hash of the copied files at both sides) | 6 to 12 s (the destination is read back over SMB) + 1 s local | 2 to 4 s | check re-reads both copies |
| Later nights (a few files changed) | 3 to 8 s | 3 to 8 s | pre-v1 incremental runs: 1.6 s of rclone for the NAS and 5.0 s for the cloud, see section 3 |
| Notify (mail) | about 5 s per mail with Gmail (pre-v1 service log: mails 5 s apart) | same | `aam-2026-12-02.jsonl` |
| Total, first night | about 20 to 45 s | about 8 to 20 s | estimate |
| Total, later nights | about 5 to 15 s plus tick wait | same | estimate |

Reading: a lab night's product work is well under 2 minutes. What took 20 to 60 real minutes per day is the waiting that the harness runs at real speed (section 1).

Cross-checks (measured on this PC, no repo change): `go test` of the real-rclone pipeline (tiny data, fake snapshot lease): `NothingToDo` 3.3 s, `CleanRunReadsSnapshot` (two nights, two files) 9.0 s, `DeletionCounting` 12.9 s. That is the fixed cost of a pass with about 7 to 10 rclone starts on this PC.

## 3. The old versions, read-only

### Pre-v1 Go build, same box, same real NAS (the dev PC share) and the real bucket

Data in both runs: FY26-27 with 720 files, 97 MB (`size` output), 13 files copied (2.6 MB), 1 deleted. Seed test data.

| Run | rclone steps (ms) | Sum | Run wall (log timestamps) |
|---|---|---|---|
| NAS 2026-12-04 01:00 | version 89, probe 93, marker_read 102, size 189, dryrun 259, transfer 521, check 341 | 1.6 s | 01:00:32 to 01:00:34, 2.5 s including purge of versions (`versions_purge`) |
| Cloud 2026-12-03 18:00 (real GCS) | version 123, probe 626, marker_read 741, size 758, dryrun 1090, transfer 1956, check 837 | 5.1 s | 18:00:32 to 18:00:39, about 7 s |

What it did differently from v2:

| Item | Pre-v1 | v2 now |
|---|---|---|
| Source | the live `E:\FY26-27` | a VSS snapshot (P69): +1 to 4 s per occurrence |
| Dry run before the sync | yes (extra pass, 0.26 s NAS, 1.1 s cloud) | no (removed; ARCHITECTURE) |
| Sync flags | `--check-first --transfers 4 --track-renames --delete-after --backup-dir`; GCS `--fast-list` | same minus `--check-first` (P174), plus `--partial-suffix` on the NAS |
| Post check | cloud `--size-only` over all files (the 720 listing); NAS `--files-from-raw` of the copied list | hash check of the copied files only, both destinations (P18) |
| Guard walk of the source, partial cleanup, snapshot ledger | none | yes (extra local walk, extra NAS listing) |

So v2 spends more per run than pre-v1: about +1 to 4 s (VSS), +1 to 3 s (walk and cleanup spawns), minus the dry run. Order of magnitude: from 2.5 s to about 5 to 10 s on the NAS and from 7 s to about 8 to 15 s on the cloud for an incremental night. That is an estimate, not a measurement.

### Python v1 (`C:\AAMBackup`, `C:\AAMBackup_v113`)

- No run logs exist on the box, so no per-run time can be given.
- Method from the code: NAS by `robocopy /MIR` (`core/lan_sync.py`; compares size and time, no hashing, no snapshot); cloud by `rclone sync --fast-list --check-first --transfers/--checkers` and a `--size-only` check (`cloud_sync.py`, `cloud_verify.py`). A hash check of the whole cloud (no `--size-only`) only in the weekly audit (`integrity.py`). It kept an MD5 manifest (`manifest.py`, `hashing.py`).
- No VSS, no `--track-renames`, no partial cleanup, no guard walk. For the NAS, robocopy skips unchanged files by size and time like rclone does, so the incremental night would be about the same as pre-v1. A Python night on this data is likely similar to the pre-v1 numbers above; the claim "Python was faster" cannot be proved or refuted from the box.
- If the owner's impression comes from the lab days (20 to 62 min per lab day), that is the harness window, which the Python version never had.

## 4. Biggest real costs and what they are

### In v2's own run (at the lab size they are small; at client size they scale with files)

| Cost | Lab size | Expected by design? | Verdict |
|---|---|---|---|
| Scheduler tick wait (avg 30 s) | up to 60 s | Yes (ARCHITECTURE) | fine |
| VSS create/delete per occurrence | 1 to 4 s | Yes (P69, P67) | fine |
| Full listing of the destination tree, three times on the NAS per pass (size measure, partial cleanup, sync) and twice on the cloud (size measure, sync); the source twice (walk, sync) | under 2 s | Size measure and listing are the guard design; the partial cleanup is P202 | Tuning opportunity at 434,000 files (below). Not a bug |
| Quick check re-reads copied bytes at both sides over SMB | 6 to 12 s for 60 to 100 MB | Yes (P18, ARCHITECTURE section 12) | fine. Doubles the wire bytes for copied files on the NAS |
| `--track-renames` hashing | not measurable at 61 files | Yes (P174, 160 renames/s measured on disk, 30,000 renames in 188 s) | fine |
| Mail send about 5 s each | 5 s | n/a | fine |
| Retries (`--retries-sleep`) | 0 in the lanes | Yes | fine (reduced to 5 s on transfers) |
| VSS or snapshot failure paths | not hit | Yes | fine |

No retry storms and no stuck waits were seen in the write-ups of L00c, L00d or L00e. Nothing in the run logs I could read suggests a product bug that slows a night.

### In the harness

| Cost | Size | Verdict |
|---|---|---|
| 10-minute real-speed window per schedule point and per event (`near` = 5 min) | 100 percent of the wall time, 114 to 120 min per 3-day cut | Tuning (harness). Not a bug in the product |
| Lead window of 5 min before each point | 5 of the 10 minutes is pure waiting; the product does nothing before the point except tick | Tuning |
| After-window of 5 min, even when the run ended in 1 minute | 3 to 4 of the 5 minutes | Tuning: the "working" signal already covers a running product |
| Raw results purged before the per-step times were taken | none, but it blocks this analysis | Process gap |
| Single 100 Mbps NIC and a single HDD on the box | slows copies 5 to 10 times against a normal LAN with SSD | Environment, only matters when data grows |

### A real client night, from the per-file costs measured

Client facts: D: holds about 366 GB (418 GB total, 52 GB free), about 434,000 files, 2 cores, 128 GB RAM (the survey). The nightly program backs up only the current year folder or folders (P114), so the real tree per night is the year folder, not the whole drive. I use the worst case, the whole 434,000 files, to show the order of magnitude.

| Part | Basis | Estimate |
|---|---|---|
| Source walk and rclone listing, both local NTFS | 100,000 files compared in 1 to 2 s, 5 s CPU (local, `2026-12-03_flags_tuning_nas.md`), so 10 to 20 microseconds per file per side | 5 to 10 s CPU per pass, more on a cold HDD |
| Listing of the NAS tree over SMB (three times a pass) | not measured over SMB. Assumption 0.1 to 0.3 ms per file | 45 to 130 s per listing, so 2 to 6 min per NAS pass |
| Listing of the bucket (two times a pass) | not measured at scale. GCS lists 1,000 objects a call | 1 to 4 min per cloud pass |
| No-change night, per destination | sum of the above | 3 to 8 min. Far inside the 7 h window |
| A busy day: 2,000 files, 5 GB changed | NAS 1 GbE about 100 MB/s: about 1 min; cloud at 2 to 5 MB/s: 17 to 42 min; quick check re-read 5 GB locally about 35 s (HDD) | NAS 3 to 5 min, cloud 20 to 45 min |
| Two FY passes (Apr to Dec) | one more listing set per pass | doubles the listing part |
| Hash check on check nights (full compare of the year, `check_days`) | reads both sides: at 60 MB/s over SMB 366 GB is about 100 min each side | 2 to 3 h. This is the long one. It gets the time left (P120) |
| First full upload, about 400 GB | separate manual task (P177, P178) | not nightly |

Reading: the client's night is dominated by the cloud upload speed and by the weekly full check, not by the guard measurements. The listings add minutes, not hours. The SMB listing figure is an assumption, not a measurement.

## 5. Recommendations, ranked by gain

| # | Change | Gain | Product or harness | Safe or owner decision |
|---|---|---|---|---|
| 1 | Run the next lane with `--near 2m` (the flag exists, `box_lane_days.ps1` needs a `-Near` pass-through). Each point costs 4 real minutes, not 10 | 114 min to about 50 min for a 3-day cut; a 14-day lane from about 9 h (38 min per lab day) to about 3.5 h (estimate) | harness | Safe. Check once that clock events are still seen (detection takes 30 to 90 s real, so the after-window must stay at 2 min or more) |
| 2 | Change `Decide`: lead window 90 s (one tick plus margin), after-window only while "working" plus 90 s. A one-minute run then costs about 4 min | 114 to about 40 min for 3 days (estimate) | harness | Safe. Re-run L00e once and compare the day rows, as the HARNESS rule for lapse artifacts says |
| 3 | Do not give state-end items (mail up, nettime end, deny end) a window unless the product acts at that time | 10 to 20 min per heavy day | harness | Safe. Product reactions at those times (mail retry) show up in the next window anyway |
| 4 | Keep the lane's raw trace and `run_logs` (or at least the S-step start and end times and rclone `commands.jsonl`) before purging. Add per-chunk real seconds and per-occurrence S-step durations to the day row | Makes this question answerable from data next time. The L20 lane is the first chance | harness | Safe |
| 5 | Partial cleanup (P202): list the NAS year folder only after an abandoned run, a crash sweep or a non-clean last pass of that target and year, not every pass | One full SMB listing per NAS pass: 45 to 130 s per night at 434,000 files (assumption), and one rclone start at lab size | product | Owner decision: P202 chose "every pass" for simplicity and safety. Measure the listing on the real NAS at size first |
| 6 | Measure `rclone size` on the destination and the sync's own listing: fuse or reuse one listing per pass, or count from a single `lsf` | One of the two or three listings per pass; minutes per night at client size | product | Owner decision (guard design, AAM-DST measurements). Needs a real-NAS and real-bucket timing at 100,000 or more files first |
| 7 | Measure first: one SMB listing speed on the real NAS and one GCS listing speed, with 100,000 synthetic files | Turns my assumption (0.1 to 0.3 ms per file) into a number; decides 5 and 6 | harness | Safe (lab folders only, small bucket cost per P145) |
| 8 | Test the harness on a faster setup if lanes grow: second NIC at 1 Gbps or the NAS stand-in on the box | Copies 5 to 10 times faster | environment | Owner decision (hardware) |
| 9 | Leave as they are: VSS, quick check, tick, `--track-renames`, mail | n/a | product | By design (P69, P18, P174, ARCHITECTURE) |

## 6. Open points

- The per-step product timing inside a lab night is not measured. The raw data are gone. Ask the L20 agent to keep `C:\aam_sim\L20\home\trace\*.jsonl` and `home\run_logs` until this is checked, or copy them at the end of the lane.
- The three per-day figures (20, 31, 62 min) are the owner's. My window count (20, 40, 65) fits them, but I did not see the launcher status file.
- The Python version cannot be timed from the box. If a Python run log exists elsewhere (the client or an old backup), compare it with the pre-v1 table in section 3.
- The SMB and GCS listing speeds at 434,000 files are assumptions (section 4).
