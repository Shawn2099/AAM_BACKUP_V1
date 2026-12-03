# Livebox Go harness: feasibility, Python->Go mapping, test matrix, chunks (2026-11-29)

Companion to `LIVEBOX_GO_PORT_PLAN_2026-11-29.md`. I wrote this from the code read at `6f41e4c` (branch `v3-go`) and from the Python harness at `aam_rclone/tools/livebox` (read only). Rule for this work: no product code changes. Harness code goes in new files behind build tag `livebox`. Fakes stay in the harness.

## 1. Feasibility (no product change)

### 1.1 Composition: where the lane runner must live
- The seams the lane needs (cloud target, mail send, clock checker, NAS deps, disk free) are fields of the unexported `composeSeams` (`v2/internal/app/maint_wiring.go:24`). Only `compose()` takes them (`app.go:83`). `app.New` / `NewWithNASDeps` cover only `nas`. `webDeps()` (`web_wiring.go:19`) is unexported too.
- A package `v2/internal/livebox` therefore **cannot** compose the app with a local cloud target. Decision (logged as a plan change):
  - The pure parts go in `v2/internal/livebox` (package `livebox`, `//go:build livebox`): calendar, churn, oracles, safety, evidence, report, spies, cloud adapter.
  - The lane runner goes in `v2/internal/app/livebox_*_test.go` (package `app`, `//go:build livebox`). It calls `compose(..., composeSeams{...})` and `web.New(a.webDeps())` exactly as the e2e rig does.
  - The box binary is the test binary: `go test -c -tags livebox -o livebox.test.exe ./internal/app`, run with `-test.run ^TestLiveboxLane$ -test.timeout 0 -lb.*` flags. The product binary is unchanged. Guard test LB-GUARD-01 checks that `go list -deps ./cmd/...` never contains `aam/internal/livebox`.
- `tempenv.New` uses `t.TempDir()`, which is outside `C:\AAMLivebox`. The lane needs its own env builder: `paths.New(root, bin)`, `store` open, `secrets` (real DPAPI on the box), and `fakeclock.New(start)`.

### 1.2 What can be driven
| Lever | How | Real product code exercised |
|---|---|---|
| Clock | `fakeclock.Clock.Set/Advance` passed as `nowFn` to `compose`. It reaches notify, rclone tool, NAS deps, maint, audit, report, runner, sched, web (`webDeps.Now = a.Now`) | all time logic in Go |
| Scheduler | `a.Sched.Tick(ctx)` at every calendar instant and at every full hour (hold release, decision expiry). The service ticks every 60 s; `schedule.Latest` makes event-instant ticks equivalent | `sched.Tick`, due/gap/first-sight floors |
| Runner | `a.Runner.Run(ctx)` in a goroutine for the whole lane, as the service does. `a.Runner.Wake()` after each Tick. Drain = poll `runs` until no QUEUED (not_before <= now) / RUNNING row. A retry with a future `not_before` is handled by advancing the clock to it, then Tick and Wake | queue, passes, guards, verify, FY state, notify |
| rclone | real `v2/third_party/rclone/v1.76.0/rclone.exe` copied to `paths.RcloneExe()` | argv, transfer, check, versions (`--backup-dir`) |
| Cloud leg | harness `target.Target`: Kind `gcs`, `Env()` = `RCLONE_CONFIG_AAM_GCS_TYPE=local`, `Remote()` = `aam_gcs:<lane>\bucket\<FY>` | GCS argv branch of the runner and audit, on local disk |
| NAS leg | real `nas.SMB` through `composeSeams.nas`. Path = `\\<box LAN IP>\C$\AAMLivebox\<stamp>\<lane>\nas`. Spies for `RunTool` (shutdown.exe never runs), `SendUDP` (no WoL packet), `Dial` (a port-445 power model like `e2eCNAS`), `WNet` (fakewin), `Sleep` (no-op), and `LocalAddrs`/`LookupIP` (do not list the box IP; otherwise `DestIsLocal` refuses, `nas/smb.go:227-270`) | wake decision, connect, `Finish` shutdown rule, `PurgeVersions`, SMB argv |
| Mail | `composeSeams.mailSend` wraps `mail.SendWith` and points Host/Port/RootCAs at the current `smtpsink` (STARTTLS + AUTH, as the product requires) | notify, incidents, repeat ladder, report mails |
| Clock check | `clockcheck.Checker` on an httptest server that answers `Date: <sim now>` (the `m4Clock` pattern) | maint clock step, FY gates, purge clock gate |
| User (web) | `httptest.NewServer(srv.Handler())` with `srv := web.New(a.webDeps())`: POST /login, GET /status, GET /reports, POST /decisions (allow_deletes) | real handlers, sessions, decisions |
| Disk free | `diskfree.Fake` (or the real call on the box; owner pick, Q3) | G1 disk guard |

### 1.3 Real-clock reads in `v2/internal` (non-test `time.Now(` hits)
| Hit | Effect on fast-forward | Handling |
|---|---|---|
| `clockcheck/check.go:94,109` | `t0`/`time.Since` measure the request's elapsed time only. The **default URLs are Google**: a real HEAD there gives SKEWED (sim 2027 vs real 2026), which makes maint fail with AAM-CLK-03, blocks FY actions, and makes the NAS purge skip | inject the checker (1.2). S-GO-NET refuses a non-loopback URL |
| `core/maint/maint.go:194`, `web/decision.go:44`, `web/h_settings.go:534` | fallback only when `Deps.Now` is nil; compose and webDeps wire `nowFn` | none (LB-SAF asserts the web deps' Now is the lane clock) |
| `mail/send.go:38` | Message-ID uses the real Unix time; cosmetic | none |
| `testsupport/smtpsink/sink.go:131-132,559` | the sink's TLS cert is valid for **24 real hours**; `Mail.At` is real time | rotate the sink every 12 real hours (the mailSend seam follows it). Never use `Mail.At` as sim time; join to `notifications.created_at` (sim) by subject and message_id |
| `doctor/*`, `support/bundle.go` | not driven by the lane | none |
| `winsys` BootTime/BootID, `service_windows.go` | constant per process / SCM only | none |
| Real timers (`time.NewTimer`/`Ticker`): `runner.go:222` (capped at 60 s real), `lock.go:53`, `retry` `realSleep`, `rclone/exec.go:280-325,440`, `mail/send.go:140`, `nas/wake.go:245` | waits run in real time; the clock does not move during a run | Wake after each clock move. NAS `Sleep` is a no-op spy. Real waits are bounded (mail backoff, lock). A drain longer than 10 real minutes is a HARNESS FAIL |
| `sched/heartbeat.go:86` | uses the file ModTime only if the maintenance flag JSON has no `created_at` | the harness never writes a maintenance flag |
| rclone itself (not Go) | `--max-duration`, `--bwlimit` timetables and log timestamps use the real wall clock | lane config sets `cloud.seed_bwlimit="off"` and leaves `bwlimit` empty. Budgets cannot be proven (1.4) |

### 1.4 What the harness can and cannot prove
**Can prove (real Go code, real rclone, simulated time):**
- the job table over 2 years: due times, first-sight floors, gap/MISSED rows, the leap day 2028-02-29, weekly and monthly reports
- the FY model: next-FY pass from 31 Dec 00:00, previous-FY pass from 1 Apr until a good run retires it (`fy/final.go`), FY folder creation (`fy.FoldersToCreate`)
- sync/check correctness on both argv branches (GCS and SMB), and that versions go under `_versions` and are never purged early at retention 730
- audit verdicts, incident and mail cadence (`notify.NextRepeatAt`), audiences, the status page as seen by a logged-in user, the approve-deletions flow
- lock hygiene, no orphan rclone, DB and run_logs growth

**Cannot prove:**
- real GCS (auth, bucket policy, AAM-CLD-* transport faults)
- a real NAS (SMB session through WNet, credentials, power state, WoL on the wire, real shutdown)
- Gmail/SMTP
- the service lifecycle (SCM, exit 9 restart, crash loop, the watchdog process, real-time startup grace)
- anything that needs time to pass *during* a run: `max_hours` deadlines, no-output stall, cutoff/PARTIAL. The clock is frozen while a pass runs
- real clock skew against Google
- production-scale data or speed
- locked files
- the CLI running as a separate process

## 2. Mapping: Python check -> Go equivalent

Go data sources:
- `runs` (job, target, fy, pass_order, status, fault_code, files_*, planned_deletes, decision_id, detail_json, run_dir)
- `notifications` (incident_key, kind, audience, subject, outcome, created_at)
- `incidents`, `settings`, `decisions`, `config_changes`
- run dirs `run_logs\<day>\<leaf>\commands.jsonl` (argv, from `runlog.AppendCommand`)
- smtpsink messages, web pages, spy logs

| Python ID / rule | Go equivalent (ID) | Source / rule |
|---|---|---|
| ROWS (`check_run_rows`) | GO-ROWS-01 | `runs` job=backup per target x FY pass (pass_order 0 current, 1 previous, 2 next), keyed by `scheduled_for` IST date. Healthy status SUCCESS. Exact list: count, order, target, fy, status. Go has no NO_CHANGES status: a no-change night is SUCCESS with `files_transferred=0` (GO-ROWS-04) |
| ROWS:AUDIT / AUDIT | GO-ROWS-02 | `runs` job=weekly_audit per target x pass, status in {VERIFIED, PENDING_BACKUP} |
| `check_no_running` | GO-ROWS-03 | 0 rows QUEUED (not_before <= now) or RUNNING after each drain |
| (new) | GO-ROWS-05 | maintenance row daily 05:00 SUCCESS, `detail.clock` OK. weekly_report Mon 08:00 and monthly_report 1st 08:00 SUCCESS |
| METRICS D3-8 counts_source/arrival | GO-MET-01 | SUCCESS: fault_code NULL, errors=0, `detail_json.verify` present and clean when files_transferred>0 (daily verify, `runner.go:757-767`) |
| METRICS deletes_held / copy_only | GO-MET-02 | COPY_ONLY: fault AAM-DEL-01, files_deleted=0, planned_deletes>0 |
| METRICS AAM-DEL-03 / max_delete | GO-MET-03 | BLOCKED with AAM-DEL-03 only when the backstop fired. AAM-DEL-03 never on a non-BLOCKED row |
| METRICS D5 hash check | GO-MET-01 | covered by the daily verify detail (Go has no separate hash step) |
| METRICS killed_after_cutoff, AAM-LAN-04, partial suffix | none | clock frozen during a run, so cutoffs cannot happen (1.4) |
| META (`db_meta overlap:<fy>`) | GO-FY-01 | `settings` `fy_state:<t>:<prevFY>` active from 1 Apr, then `retired` plus `fy_retired_at` after the first good pass. No `fy_state` key for the next FY |
| CONFIG_FY (config paths switched 1 Apr) | GO-FY-02 | Go config has no FY in its paths. Instead: `config.toml` sha256 is unchanged every day, `config_changes` is empty, and `source.path\<FY>` folders exist exactly as `fy.FoldersToCreate` says |
| ARCHIVE / FINAL_ARCHIVE | GO-FY-03 | Go has no archive step. `fy_retired_at:<t>:<FY>` is written once per (target, FY) |
| ROLLOVER_RESULT | none | Go has no rollover job. Covered by GO-ROWS-05 and GO-FY-01 |
| SPY_ROLLOVER_NAS | GO-SPY-04 | maintenance, reports and cloud rows make 0 NAS spy calls |
| STATUS_0900 / STATUS_2330 | GO-STAT-01 | GET /status as viewer at 09:00 and 23:30: HTTP 200, no attention prompt or banner, one strip row per target x expected FY pass (anchors chosen from `web/templates` by the oracle chunk) |
| STATUS_FETCH | GO-STAT-02 | login plus GET /status answer (no 5xx, no program-error page) |
| WATCHDOG (`_check_stale_legs`) | GO-STAT-03 | `watchdog.Overdue(target, now, grace)` per target at both probes is false on a healthy day |
| TREE_CHEAP / TREE_FULL | GO-TREE-01 | after a SUCCESS pass: `source\<FY>` == `bucket\<FY>` and == `nas\<FY>`, ignoring `.AAM_TARGET_MOUNTED`. Full sha256 on special days, count/bytes/newest mtime otherwise |
| `check_tree` empty_dirs (D3-7) | GO-TREE-02 | NAS only (`--create-empty-src-dirs` is on the SMB argv only, `rclone/argv.go:291`). Cloud: no check, since GCS has no empty dirs |
| FROZEN_CHEAP / FROZEN_FULL | GO-TREE-03 | after `fy_state` retired, `bucket\<FY>` and `nas\<FY>` equal their snapshot |
| G5 "AAM_versions never inside a mirror root" | GO-TREE-04 | every stamp folder is under `nas.VersionsRoot(root,"fy")`, never under `nas\<FY>`. Names parse with `nas.ParseStamp` |
| D4-4 / XR4 versions purge | GO-TREE-05 | no stamp folder younger than `versions_retention_days` is gone. At 730 over 728 days nothing is purged (positive purge is not provable in A2R, Q2) |
| RETENTION (run_logs <= 90 d) | GO-RET-01 (FINDING) | `runlog.PurgeOlderThan` and `store.Purge*` exist, but `maint.Run` does not run steps 2-3 (`maint.go:91`). Records the oldest run_logs day, DB size and row counts per day. Expected: grows without bound |
| D4-1/D4-4 approver (`--approve-del-after-days`) | GO-USR-01 | N sim days after the first COPY_ONLY row of (target, FY), the user logs in as admin and POSTs /decisions allow_deletes. Next pass: `decision_id` set, SUCCESS, files_deleted <= `guard.Cap`. Reports "not exercised" if no COPY_ONLY happened |
| MAIL (`check_expected_mails`) | GO-MAIL-01 | per day: REPORT weekly (Mon) = 1, REPORT monthly (1st) = 1, INFO AAM-RUN-07 once per target on its first upload, ACTION/WARNING/RESOLVED = 0. Python mails `activated`, `announce`, `audit`: **no Go equivalent** (Go does not mail on FY activation, switch or a clean audit, `notify.go:819`) |
| M1 (same key once per cooldown) | GO-M1 | per `incident_key`, the spacing between sends >= `notify.NextRepeatAt` (blocked/copy_only/locked 24h, 3d, 7d, ...; others `FailureRepeat`) |
| M2 (no problem mail on a healthy day) | GO-M2 | no ACTION/WARNING/RESOLVED (or critical) mail on a day that is not an injection day and does not follow one |
| M3 (<= 4 problem mails/day) | GO-M3 | same limit over ACTION+WARNING |
| M4 (<= 1 per leg/FY/class after an outage) | GO-M4 | same rule over `incidents.class`. S14 and A2R have no outage, so it is coded but has no data |
| M5 (audiences) | GO-M5 | `notifications.audience` and sink RCPT TO: reports -> `notifications.reports`, alerts -> `notifications.alerts` only |
| SPY (wake 1 per LAN flow, shutdown when complete) | GO-SPY-01 | per nas backup occurrence: 1 wake episode (asleep -> awake in the port model), shutdown spy 1 only if all passes SUCCESS, `shutdown_after_backup`, and AAM woke it (`nas/shutdown.go` skips) |
| SPY_WAKE_PER_PASS | GO-SPY-02 | 1 wake episode per occurrence even with 2 FY passes |
| SPY_AUDIT | GO-SPY-03 | weekly_audit nas: same rule as GO-SPY-01 |
| SPY_UNEXPECTED | GO-SPY-04 | 0 NAS calls outside nas backup and nas audit rows |
| FINAL_NO_REAL_POWER | GO-SPY-05 | real RunTool/SendUDP never reached (spies typed, S-GO-9). No `shutdown.exe` in any commands.jsonl |
| LOCK | GO-LOCK-01 | `paths.Lock()` absent after each drain |
| ARGV (S15) | GO-ARGV-01 | every path token in every `commands.jsonl` argv is under the lane root (UNC to the lane NAS share allowed). `aam_gcs:` tokens are checked as `aam_gcs:<lane>\bucket` |
| orphan_rclone | GO-ORPH-01 | after each drain, no live `rclone.exe` whose command line contains the lane root |
| FLOW_STATE | GO-ROWS-01/02 | Go has no flow exception; the row status is the state |
| HARNESS | LB-HARNESS | panic or error in the harness, or a drain timeout |
| G5 no-change nights transfers == 0 | GO-ROWS-04 | Sunday and 1-7 Aug (idle) nights: SUCCESS, files_transferred=0 |
| E1 Sunday activation audit | none in lanes | 31 Dec 2026 is a Thu, 2027 a Fri. Not hit |

Safety rules:

| Python | Go | Rule |
|---|---|---|
| S1 box HEAD + clean | S-GO-1 | `-lb.expected-commit` equals the `-ldflags -X aam/internal/livebox.BuiltFrom=<sha>` value and `BuiltDirty=0`. Test binaries carry no vcs stamp, so the build sets it |
| S2 paths under `C:\AAMLivebox\<stamp>\<lane>` | S-GO-2 | same, for paths.Root/Bin, source.path, bucket, nas share path (UNC mapped to its drive path), evidence |
| S3 not production | S-GO-3 | not under `C:\AAMBackup`, `%ProgramData%\AAM`, the production source/NAS roots from `-lb.prod-roots` (fail closed if empty) |
| S4 FY leaves | S-GO-4 | FY folders only the start-derived set (`sandbox_leaves_from`) |
| S5 config binding | S-GO-5 | the config the App holds is the lane `config.toml`, and the rclone exe is the lane copy with the v1.76.0 sha256 |
| S6 Prefect URL | none | no Prefect. Replaced by S-GO-6: the `AamBackup` service is not touched (SCM query only, read) |
| S7 SMTP | S-GO-7 | `smtp_host=127.0.0.1`, mailSend seam set, every recipient `*.invalid`, `healthcheck_url` empty |
| S8 rclone remote | S-GO-8 | cloud target is the harness adapter with `TYPE=local` under the lane. No `RCLONE_CONFIG_*_TYPE=google cloud storage` in any env |
| S9 shutdown/WoL raisers | S-GO-9 | every func field of the `nas.Deps` passed in is non-nil and a harness spy. EventLog is the discard writer. Fail closed |
| S10 production lock | S-GO-10 | production lock path exists -> pause (production is the Python service at `C:\AAMBackup`, still live) |
| S11 production schedule window | S-GO-11 | pause 30 min around the production crons (02:01, 06:00, 21:01 per RUN_PROTOCOL) |
| S12 free >= 50 GB, lane <= 20 GB | S-GO-12 | same, checked before day 1 and every day. `-lb.dev` (local PC only) uses min free 0.5 GB and lane <= 0.4 GB |
| S13 <= 3 lane processes | S-GO-13 | count `livebox.test.exe` processes |
| S14 production Prefect slot | none | no Prefect. Covered by S-GO-6 |
| S15 argv | S-GO-15 | the GO-ARGV-01 rule, also run as a refusal |
| (new) | S-GO-NET | clock checker URLs are loopback, the NAS UNC host is the configured box IP, no other outbound dial (Dial spy) |

Calendar events, Python -> Go job table (`core/sched/jobs.go`), with lane config:
- `cloud.schedule = "daily 02:01"`
- `nas.schedule = "daily 21:01"`
- `jobs.weekly_audit = "weekly sun 08:00"`

| Python event | Go |
|---|---|
| cloud 02:01 | backup/cloud 02:01 |
| LAN 21:01 | backup/nas 21:01 |
| rollover_check 06:00 | **none**. maintenance 05:00 daily (fixed, `MaintenanceSchedule`) does the FY folders and deadlines |
| Sunday audit 08:00 | weekly_audit cloud + nas 08:00 Sun |
| weekly report Mon 08:00 | weekly_report Mon 08:00 (fixed) |
| monthly 1st 08:30 | monthly_report 1st **08:00** (fixed, `MonthlyReportSchedule`) |
| status 09:00 / 23:30 | user probes (GO-STAT-*) |
| catchup_* (outage) | gap rows MISSED (sched `HasMissed`). Out of scope for S14/A2R |

FY semantic deltas (they decide the calendar's expected rows):
- **Activation:** Go adds the next pass from 31 Dec 00:00 (`fy.ActivationTime`), the same day as Python.
- **Switch:** Python ends the overlap on 1 Apr at 06:00 with two "final" rows. In Go the current FY becomes the date FY at 00:00 on 1 Apr. Each target then has a previous pass (pass_order 1) on every occurrence until a good run retires it, deadline `old_year_deadline` 04-30. So on a healthy 1 Apr both cloud 02:01 and nas 21:01 have 2 passes, and from 2 Apr 1 pass.
- **31 Dec 02:01:** the next pass runs before the 05:00 maintenance creates `FY<next>` (`fy.FoldersToCreate` only lists it once `NextActive`). The expected status needs spec 05 and the runner's source-missing path (`runner/pass.go`). The calendar chunk must read those first; this is likely a finding.

## 3. Test matrix (harness self-tests, `go test -tags livebox ./internal/livebox/... ./internal/app -run Livebox`)

Goldens: the test agent generates them once from the Python generator and commits them as JSON. The command is run in the `aam_rclone` checkout root; the script lives in the scratchpad and is not committed in either repo:
```python
import sys, json, dataclasses, datetime as dt
sys.path.insert(0, r"C:\Users\malliath\Desktop\aam_rclone")
from tools.livebox import calendar as cal
KEEP = ("index","date","weekday","configured_fy","configured_fy_end","next_fy_end","is_sunday","is_monday",
        "is_first_of_month","is_leap_day","is_activation_day","is_switch_day","overlap_active_end")
def dump(start, n, out):
    days = cal.build_calendar(start, n)
    rows = [{**{k: getattr(d, k) for k in KEEP},
             "backup_rows": [[r.leg, r.fy, r.pass_kind, r.run_suffix] for r in d.rows if r.leg in ("cloud", "lan")],
             "audit_rows": [[r.leg, r.fy, r.pass_kind] for r in d.rows if r.leg.startswith("audit_")],
             "mails": {c: d.mail_count(c) for c in ("weekly", "monthly", "activated", "announce", "problem")}} for d in days]
    json.dump({"generator": "aam_rclone tools/livebox/calendar.py", "start": str(start), "days": n,
               "totals": cal.totals(days), "per_day": rows}, open(out, "w"), default=str, indent=1)
dump(dt.date(2026, 12, 25), 14, "calendar_s14_python.json")
dump(dt.date(2026, 10, 1), 728, "calendar_a2r_python.json")
```
Output goes to `v2/internal/livebox/testdata/`. The test agent records the Python commit sha in the test file header.

| ID | File | Test |
|---|---|---|
| LB-CAL-01 | calendar_test.go | for every day of both goldens, the Go date flags equal Python's: date, weekday, sunday, monday, first-of-month, leap day (A2R has 2028-02-29) |
| LB-CAL-02 | " | the Go activation day (first day with a pass_order 2 pass) equals Python `is_activation_day` (2026-12-31, 2027-12-31) |
| LB-CAL-03 | " | Go days with a next pass equal Python `overlap_active_end` days |
| LB-CAL-04 | " | the Go day the date FY changes equals Python `is_switch_day` (2027-04-01, 2028-04-01) |
| LB-CAL-05 | " | per-day backup pass count Go == Python `backup_rows`, except an explicit exception table keyed by date (1 Apr deltas from section 2; 31 Dec 02:01 pending LB-CAL-10) |
| LB-CAL-06 | " | weekly/monthly mail counts per day equal Python. activated/announce are expected 0 in Go (documented delta) |
| LB-CAL-07 | " | event times equal `schedule.Latest(schedule.Parse(spec), t)` for each Go job spec. Monthly at 08:00 |
| LB-CAL-08 | " | passes per day equal `fy.ExpectedPasses` driven with the calendar's own previous-FY model. A mismatch fails the test and is classified harness or product |
| LB-CAL-09 | " | FY folders per day equal `fy.FoldersToCreate` |
| LB-CAL-10 | " | 31 Dec 02:01 next-pass expected status follows the rule the code chunk documented (spec 05 citation) |
| LB-CAL-11 | " | pure: same input gives the same output; days<0 is an error |
| LB-CHN-01 | churn_test.go | determinism: same (seed, date, tree) gives byte-identical files and the same op list. RNG = `math/rand/v2` ChaCha8 seeded by sha256(`seed:date`). Python byte equality is not possible (different RNG); no churn golden |
| LB-CHN-02 | " | every written file has mtime 00:30 IST of the sim day; seed files 2000-01-01 00:30 |
| LB-CHN-03 | " | the safe-path guard refuses `..`, absolute paths, drive letters and links; nothing is written outside the root |
| LB-CHN-04 | " | idle days (Sunday, 1-7 Aug) give only the dated events |
| LB-CHN-05 | " | dated events: 03 Jan shared add, 15 Feb shared delete (C role), 02 Apr late edit (closed role) |
| LB-CHN-06 | " | op counts are in range per role (C add 3-8 / mod 2-5 / del 0-2; N 2-6/1-3/0-1) |
| LB-CHN-07 | " | first-Wednesday rename only moves a client folder with <= 10 % of the files; skipped in tiny trees |
| LB-CHN-08 | " | large file: from the 15th, once per month, delete last month's file, add a new one of `-lb.large-file-mb` |
| LB-CHN-09 | " | seed tree: scale files, unicode and long names present, deterministic |
| LB-ORA-01..05 | oracles_rows_test.go | GO-ROWS-01..05 on hand-built SQLite fixtures (real `store`): pass, missing row, extra row, wrong status, RUNNING left |
| LB-ORA-06..08 | " | GO-MET-01..03 fixtures |
| LB-ORA-09..11 | " | GO-FY-01..03 fixtures (settings keys) |
| LB-ORA-12..17 | oracles_mail_test.go | GO-MAIL-01, GO-M1..M5: one pass and one fail fixture each. M1 against the `NextRepeatAt` ladder |
| LB-ORA-18..22 | oracles_tree_test.go | GO-TREE-01..05 on temp trees: missing/extra/differing, empty dirs (nas only), frozen, a versions folder inside a mirror root, early purge |
| LB-ORA-23..25 | oracles_status_test.go | GO-STAT-01..03 on saved HTML fixtures from `web` templates plus `watchdog.Overdue` cases |
| LB-ORA-26..28 | oracles_spy_test.go | GO-SPY-01..05, GO-LOCK-01, GO-ARGV-01 (commands.jsonl fixtures), GO-ORPH-01 (process list injected) |
| LB-SAF-01..18 | safety_test.go | one refuse and one ok case per S-GO rule. Fail closed when a fact is missing. Pause for S-GO-10/11. Path normalisation (UNC admin share, `..`, prefix sibling) |
| LB-CLD-01..03 | cloudtarget_test.go | the adapter's Remote, Root and MarkerPath shapes, `TYPE=local` env, refuses a root outside the lane |
| LB-SPY-01..03 | spies_test.go | port-445 power model (asleep -> packet -> awake -> shutdown -> asleep), RunTool records and never execs, every `nas.Deps` field set |
| LB-EVD-01..03 | evidence_test.go | JSONL schema (day, check_id, verdict, expected, observed, evidence), append-only, resume reads the last complete day |
| LB-RPT-01..02 | report_test.go | markdown totals per verdict and per check_id, FINDING/KNOWN listing, exit-code mapping (0 / 3) |
| LB-LANE-01 | app/livebox_lane_selftest_test.go | 3-day lane (2026-12-30 .. 2027-01-01: activation and the 1st) with real rclone under `C:\AAMLivebox\dev\<stamp>` in `-lb.dev`. FAIL == 0 |
| LB-LANE-02 | " | resume: stop after day 1, restart the process, continue. No duplicate rows; first-sight floors hold |
| LB-LANE-03 | " | an injected COPY_ONLY (deleting > guard in the fixture tree) plus `approve-del-after-days 1` gives GO-USR-01 PASS |
| LB-LANE-04 | " | a safety refusal before day 1 leaves no lane files except the evidence refusal record |
| LB-GUARD-01 | livebox/guard_test.go | `go list -deps aam/cmd/...` contains no `aam/internal/livebox` and no `testsupport` |

## 4. Chunks (one file each; code and tests by different agents)

All files start with `//go:build livebox`. Package `livebox` lives under `v2/internal/livebox/`. The two `app` files are `package app` test files.

| # | File | Kind | Agent | Inputs | Outputs |
|---|---|---|---|---|---|
| C1 | `v2/internal/livebox/calendar.go` | code | Haiku A | start, days, lane config (job specs, activate_on, deadline), section 2 FY deltas | `[]Day{Date, Flags, Events[{At, Job, Target}], Passes[{Job, Target, FY, Order, Allowed []status}], Mails[{Kind, Code, Audience, Count}], FYFolders}` |
| T1 | `v2/internal/livebox/calendar_test.go` + `testdata/calendar_{s14,a2r}_python.json` | test | Haiku B | Python script above | LB-CAL-01..11 |
| C2 | `v2/internal/livebox/churn.go` | code | Haiku A | root, date, seed, role, largeMB | ops list; files under root only |
| T2 | `v2/internal/livebox/churn_test.go` | test | Haiku B | temp dirs | LB-CHN-01..09 |
| C3 | `v2/internal/livebox/oracles_rows.go` | code | Haiku A | `*store.DB` (read only), Day | `[]Check` GO-ROWS/MET/FY |
| T3 | `v2/internal/livebox/oracles_rows_test.go` | test | Haiku B | real store fixtures | LB-ORA-01..11 |
| C4 | `v2/internal/livebox/oracles_mail.go` | code | Haiku A | notifications, incidents, sink mails, cfg recipients | GO-MAIL-01, GO-M1..M5 |
| T4 | `v2/internal/livebox/oracles_mail_test.go` | test | Haiku B | fixtures | LB-ORA-12..17 |
| C5 | `v2/internal/livebox/oracles_tree.go` | code | Haiku A | dirs, snapshots, retention | GO-TREE-01..05 |
| T5 | `v2/internal/livebox/oracles_tree_test.go` | test | Haiku B | temp trees | LB-ORA-18..22 |
| C6 | `v2/internal/livebox/oracles_status.go` | code | Haiku A | /status HTML, `watchdog.Overdue` inputs | GO-STAT-01..03 |
| T6 | `v2/internal/livebox/oracles_status_test.go` | test | Haiku B | HTML fixtures | LB-ORA-23..25 |
| C7 | `v2/internal/livebox/oracles_spy.go` | code | Haiku A | spy logs, commands.jsonl, process list | GO-SPY-01..05, GO-LOCK-01, GO-ARGV-01, GO-ORPH-01 |
| T7 | `v2/internal/livebox/oracles_spy_test.go` | test | Haiku B | fixtures | LB-ORA-26..28 |
| C8 | `v2/internal/livebox/safety.go` | code | Haiku A | `SafetyContext` (all facts injected) | `[]Result` ok/refuse/pause for S-GO-* |
| T8 | `v2/internal/livebox/safety_test.go` | test | Haiku B | - | LB-SAF-01..18 |
| C9 | `v2/internal/livebox/spies.go` | code | Haiku A | clock | `nas.Deps` spies (Dial power model, SendUDP, RunTool, Sleep, LocalAddrs, LookupIP; WNet via fakewin), call logs |
| T9 | `v2/internal/livebox/spies_test.go` | test | Haiku B | - | LB-SPY-01..03 |
| C10 | `v2/internal/livebox/cloudtarget.go` | code | Haiku A | lane bucket dir | `target.Target` (Kind gcs, TYPE=local) |
| T10 | `v2/internal/livebox/cloudtarget_test.go` | test | Haiku B | - | LB-CLD-01..03 |
| C11 | `v2/internal/livebox/evidence.go` | code | Haiku A | checks, days | `days.jsonl`, `checks.jsonl`, `mails.jsonl`, `spies.jsonl`, `status/*.html`, `summary.json`, `state.json` |
| T11 | `v2/internal/livebox/evidence_test.go` | test | Haiku B | - | LB-EVD-01..03 |
| C12 | `v2/internal/livebox/report.go` | code | Haiku A | evidence dir | `REPORT.md`, exit code |
| T12 | `v2/internal/livebox/report_test.go` | test | Haiku B | - | LB-RPT-01..02 |
| T13 | `v2/internal/livebox/guard_test.go` | test | Haiku B | `go list` | LB-GUARD-01 |
| C14 | `v2/internal/app/livebox_env_test.go` | code | Sonnet | flags, lane root | paths, store, secrets, config.toml (written and loaded with `config.LoadAndValidate`, Env with the fake LocalIPs), sink, checker, `compose(...)`, web server |
| C15 | `v2/internal/app/livebox_lane_test.go` | code | Sonnet | C1-C14 | `TestLiveboxLane` day loop (1.2), user probes and GO-USR-01, resume, flags `-lb.lane -lb.stamp -lb.start -lb.days -lb.root -lb.expected-commit -lb.retention-days -lb.approve-del-after-days -lb.nas-host -lb.large-file-mb -lb.dev -lb.prod-roots` |
| T15 | `v2/internal/app/livebox_lane_selftest_test.go` | test | Haiku B (not the C15 agent) | - | LB-LANE-01..04 |
| C16 | `tools/livebox_go/box_run.ps1` | code | Sonnet | binary path, flags | start, status, stop, pull evidence (Python `box_run.ps1` equivalent; never touches `C:\AAMBackup`) |

Build order:
1. C1/T1 to C13 can run in parallel pairs.
2. Then C14, C15, T15.
3. Then the local 3-day dry run (LB-LANE-01), S14 on the box, and A2R if S14 has FAIL == 0.

Lane config (written by C14):
- `source.mode="fy"`
- `fy.overlap_activate_on="12-31"`, `fy.old_year_deadline="04-30"`
- `cloud.schedule="daily 02:01"`, `cloud.seed_bwlimit="off"`
- `nas.schedule="daily 21:01"`, `nas.versions_retention_days=-lb.retention-days`, `nas.wol.enabled=true`, `nas.shutdown_after_backup=true`
- `jobs.weekly_audit="weekly sun 08:00"`
- recipients `alerts@aam-lane.invalid` and `reports@aam-lane.invalid`
- `dashboard.public_url="https://livebox.invalid:8443/"`
- `installed_at` = start 00:00 IST (the value setup would write)

## 5. A2R disk estimate

`REPORT_LIVEBOX_A2Y26_2026-11-25.md` (in `aam_baseline_overlap/docs`) gives no lane size. It records only box free space C: ~1.44 TB on 2026-11-25. The estimate below therefore comes from the churn model (defaults: scale 300, large file 50 MB), for A2R from 2026-10-01 to 2028-09-27, with ~307 active days per year:

| Item | Basis | Estimate |
|---|---|---|
| Seed per FY root | 300 files x 77 KB mean (pdf 55 % 117 KB, xlsx 20 % 49 KB, bin 10 % 20 KB, txt 15 % 3 KB) | 23 MB |
| Source, 3 FY roots at end | C role +130 MB/yr adds, -24 MB/yr deletes; N role ~24 MB per overlap; 1 large file of 50 MB per churned root | ~0.5 GB |
| Cloud copy (local bucket) | sync mirror of the source | ~0.5 GB |
| NAS mirror | same | ~0.5 GB |
| NAS `_versions` | ~29 replaced large files x 50 MB plus mods/deletes ~0.2 GB; none purged (730 > 728) | ~1.7 GB |
| run_logs | ~5 rows/day, small INFO logs; weekly audit `diff.txt` lists every file (~200 KB x ~270 audits); never purged (GO-RET-01) | 0.2-0.5 GB |
| aam.db | ~5k runs plus notifications | < 0.05 GB |
| Evidence | JSONL per day; sha256 snapshots on special days only (~200 days x 4 roots x 250 KB) | <= 0.5 GB |
| **Total** | | **~4.3 GB (x2 margin: 9 GB)** |

Recommendation:
- Keep S-GO-12 as in Python: C: free >= 50 GB before start and checked daily, and an abort if the lane root exceeds 20 GB.
- Add a warning if the lane grows by more than 25 MB/day on average.
- S14 (2026-12-25..2027-01-07, no 15th, so no large file) is ~150 MB. The 3-day dev lane is < 100 MB, which fits the dev PC's ~1.1 GB only in `-lb.dev` mode. A2R and S14 never run on the dev PC.

## 6. Open owner questions
1. **NAS leg:** may the lane use the box's own admin share through its LAN IP (`\\<box-ip>\C$\AAMLivebox\...`)? This works around `DestIsLocal` with a faked LocalAddrs (harness only), so the real `nas.SMB` code runs, with spies for WoL and shutdown. The alternative is a harness NAS adapter on a local dir: less product code exercised, and no wake/shutdown decision coverage.
2. **"retention 730" mapping:** Python's 730 was the run_logs/DB/log retention. Go has no such config, and the purge is not wired (GO-RET-01). The only Go knob is `nas.versions_retention_days`. Use 730 there (no purge ever happens in 728 days, which proves only "no early purge")? Or use e.g. 365 so A2R also proves a real purge?
3. **Disk-free guard:** real `DiskFree` on the box, or `diskfree.Fake`? Real is more faithful; the box has ~1.44 TB, so it is safe.
4. **A2R start:** 2026-10-01 (same as Python a2y26, so reports compare), or start at S14's 2026-12-25?
