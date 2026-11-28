# 03 - Data, formats and catalogues (THE single source of names)

Every name a builder may use is defined here. Specs, flows, tests and milestones reference these
sections by number (e.g. "03 s6 `AAM-DST-10`"). Anything not here does not exist; ask Opus to add it.
Corrections against the architecture are marked **[E-nn]** and explained in `ERRATA.md`.

Contents: s1 conventions - s2 frozen formats - s3 SQLite schema - s4 status taxonomy - s5 rclone result
classifier - s6 fault catalogue - s7 notifications - s8 config.toml - s9 constants - s10 files and paths -
s11 run folder and logs - s12 Event Log - s13 rclone argv - s14 HTTP routes - s15 CLI - s16 fakerclone
script - s17 spikes - s18 cross-module rules (normative).

---

## s1. Conventions

| Item | Rule |
|---|---|
| Time zone | All business time is IST, `Asia/Kolkata` (UTC+05:30, no DST), loaded from embedded tzdata. |
| Stored timestamps | RFC 3339 with offset, second precision, IST: `2026-11-27T18:00:00+05:30`. Stored as TEXT. Comparisons are done after parsing, never as strings, except where a query says "string order is valid because all values share the +05:30 offset" (true for every value this program writes). |
| Dates | `YYYY-MM-DD` (IST calendar date). |
| MM-DD config values | `"MM-DD"`, two digits each. |
| FY names | `FYyy-yy`, regex `^FY([0-9]{2})-([0-9]{2})$`, second number = first + 1 mod 100. FY `FY26-27` = 2026-04-01 00:00 IST .. 2027-03-31 23:59:59 IST. |
| Target names | exactly `cloud` and `nas`. Non-target jobs use target `""`. |
| Job names | `backup`, `weekly_audit`, `weekly_report`, `monthly_report`, `maintenance`. |
| IDs | `runs.id`, `decisions.id`, `notifications.id`, `config_changes.id`: SQLite INTEGER PRIMARY KEY. Marker ids: UUID v4, lowercase, 36 chars. |
| Booleans in TEXT settings | `"true"` / `"false"`. |
| Money of bytes | integers (bytes). Display uses binary units (KiB, MiB, GiB) with one decimal. |
| "now" | Every pure function receives `now time.Time`; only `core/sched`, `core/runner`, `watchdog`, `web`, `cli` read the clock (through one `func Now() time.Time` in each composition graph, overridable with `AAM_FAKE_NOW` in testseams builds). |

---

## s2. Frozen formats (change only additively, only with Opus approval)

1. DB tables, columns and settings keys (s3). Columns/keys may be added; never renamed, retyped or removed.
2. Config key names of schema 1 (s8).
3. The marker file name `.AAM_TARGET_MOUNTED` and its JSON fields (s10.2).
4. The run-folder layout and file names (s11).
5. The status enum and status reasons (s4).
6. Fault codes (s6): a code's meaning never changes; retired codes stay in the catalogue.
7. Event Log IDs (s12).
8. HTTP paths `/health`, `/login`, `/status`, `/runs/{id}`, `/decisions`, `/trigger/{job}` (s14).
9. CLI verbs `install`, `uninstall`, `watchdog`, `run`, `doctor`, `status` (s15).
10. `last_good_alerts.json`, `maintenance.flag`, `heartbeat`, `secrets.dpapi` (s10).

Internal Go types, function names and package APIs are **not** frozen (but are Opus-owned within this plan).

---

## s3. SQLite schema (`internal/store/migrations/001_init.sql`)

### s3.1 Connection settings

| Pool | DSN pragmas | Pool size |
|---|---|---|
| writer | `_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=foreign_keys(1)&_txlock=immediate` | `SetMaxOpenConns(1)` |
| reader | `_pragma=busy_timeout(10000)&_pragma=query_only(1)&_pragma=foreign_keys(1)&mode=ro` | `SetMaxOpenConns(4)` |

`synchronous=FULL` on the writer **[E-03]** (R3: GO_ARCHITECTURE_V3 rev 3 s9/s10 also says FULL; the power-loss row needs it).
Every multi-row change is one writer transaction. The watchdog and the CLI open the same file; WAL + busy timeout make that safe.
No CHECK constraints on enum columns (adding a status must stay an additive change); enums are enforced in Go.

### s3.2 Table `runs` (one row per pass, or per run of a non-backup job)

| Column | Type | Null | Meaning |
|---|---|---|---|
| `id` | INTEGER PRIMARY KEY | no | row id; also the FIFO order of the queue |
| `job` | TEXT | no | s1 job name |
| `target` | TEXT | no, default `''` | `cloud`, `nas`, or `''` |
| `fy` | TEXT | no, default `''` | FY name, `''` in whole_drive mode and for non-backup jobs |
| `pass_order` | INTEGER | no, default 0 | **[E-04]** 0 = current FY (or whole_drive / only pass), 1 = previous FY, 2 = next FY |
| `trigger` | TEXT | no | `scheduled`, `manual`, `retry` |
| `reason` | TEXT | yes | trigger reason, only for `retry`: `transport`, `after_crash`, `upgrade`, `first_upload` |
| `scheduled_for` | TEXT | no | occurrence identity (s18.1); for manual runs the enqueue time |
| `enqueued_at` | TEXT | no | **[E-04]** when the row was written |
| `not_before` | TEXT | yes | **[E-04]** earliest start (transport retry = end + `RetryAfter`); NULL = immediately |
| `deadline_at` | TEXT | yes | **[E-04]** occurrence budget end (s18.4); NULL for jobs without a budget |
| `status` | TEXT | no | s4 status |
| `status_reason` | TEXT | yes | **[E-05]** s4.3 reason of the status |
| `phase` | TEXT | no, default `''` | s4.4 phase, written **before** the phase acts |
| `mode` | TEXT | yes | `SYNC` or `COPY_ONLY` once G3 decided; NULL before |
| `started_at` | TEXT | yes | set when the row becomes RUNNING |
| `sync_started_at` | TEXT | yes | set when phase becomes `transfer` (AF-12 boundary) |
| `ended_at` | TEXT | yes | set with the terminal status |
| `boot_id` | TEXT | yes | system boot time (RFC 3339) of the process that ran it |
| `pid` | INTEGER | yes | process id that ran it |
| `app_version` | TEXT | no | `buildinfo.Version` of the writer |
| `rclone_version` | TEXT | yes | e.g. `v1.76.0` |
| `files_transferred` | INTEGER | yes | final stats `transfers` |
| `bytes_transferred` | INTEGER | yes | final stats `bytes` |
| `files_deleted` | INTEGER | yes | final stats `deletes` |
| `planned_deletes` | INTEGER | yes | G3 real planned deletes (after rename pairing) |
| `dest_files` | INTEGER | yes | destination file count used by G3 |
| `errors` | INTEGER | yes | final stats `errors` |
| `fault_code` | TEXT | yes | s6 code of a non-good outcome (or of an attention status) |
| `decision_id` | INTEGER | yes | **[E-06]** the `allow_deletes` decision this run used |
| `run_dir` | TEXT | yes | absolute run folder path (s11) |
| `detail_json` | TEXT | no, default `'{}'` | s3.6 |

Indexes:
```text
CREATE INDEX runs_occ   ON runs(job, target, scheduled_for);
CREATE INDEX runs_good  ON runs(target, fy, status, started_at);
CREATE INDEX runs_open  ON runs(status, not_before, id) WHERE status IN ('QUEUED','RUNNING');
```

### s3.3 Table `decisions`

| Column | Type | Null | Meaning |
|---|---|---|---|
| `id` | INTEGER PRIMARY KEY | no | |
| `kind` | TEXT | no | `allow_deletes`, `adopt_target`, `retire_folder`, `extend_final` |
| `target` | TEXT | no | `cloud` / `nas` |
| `fy` | TEXT | no, default `''` | scope FY (`''` for `adopt_target` and whole_drive) |
| `params_json` | TEXT | no | per kind, below |
| `created_by` | TEXT | no | `web:admin` or `cli:<DOMAIN\user>` |
| `created_at` | TEXT | no | |
| `expires_at` | TEXT | yes | `allow_deletes`: created_at + `DecisionTTL`; others NULL |
| `state` | TEXT | no | `OPEN`, `USED`, `EXPIRED`, `CANCELLED` |
| `used_run_id` | INTEGER | yes | run that consumed it |

Index: `CREATE INDEX decisions_open ON decisions(target, fy, kind, state);`

`params_json` per kind (all fields required unless marked optional):

| Kind | params_json | Effect and lifetime |
|---|---|---|
| `allow_deletes` | `{"planned_real":N,"planned_raw":R,"cap":C,"from_run_id":id,"run_now":bool}` | Valid while `state=OPEN` and `now < expires_at`. A pass of (target, fy) whose real planned deletes are > allowance and <= remaining cap runs SYNC with `--max-delete` = remaining cap (s18.6). Set USED by the first SYNC-mode run that used it and ended good. Set CANCELLED if a run using it hit the backstop (`AAM-DEL-03`). Set EXPIRED by maintenance after `expires_at`. |
| `adopt_target` | `{"action":"write"|"read","seen_marker_id":"<uuid>|''","from_run_id":id}` | One use. Executed by the **next pass of that target** in phase `guards` (s18.5): `write` writes a new marker and adopts its id; `read` adopts `seen_marker_id` after re-reading the marker and confirming it still equals that id. Then USED. |
| `retire_folder` | `{"why":"g1"|"final_deadline"|"manual","from_run_id":id|null}` | Accepted only for `fy == Prev(fy.Of(now))`, else refused with no row (web 4xx, CLI exit 1) [ER-13]; same for `extend_final`. Effects of every decision kind are applied by ONE L3 function `runner.ApplyDecision` that web and CLI call; the store only inserts rows [ER-09]. Applied at creation in the same transaction: writes a RETIRED run row (s18.8), sets `fy_state=retired`, `fy_retired_at=now`; state USED. Never deletes anything. |
| `extend_final` | `{"days":7,"new_deadline":"YYYY-MM-DD"}` | Applied at creation: `final_deadline = max(old_deadline, today) + ExtendFinalDays`, `fy_state=active`, `fy_active_since=now`; state USED. Closes incident class `final` and `retired_changed` for (target, fy) without RESOLVED mail **[E-07]**. |

### s3.4 Table `incidents`

| Column | Type | Null | Meaning |
|---|---|---|---|
| `key` | TEXT PRIMARY KEY | no | s7.2 |
| `class` | TEXT | no | **[E-08]** s7.3 incident class |
| `kind` | TEXT | no | `ACTION`, `WARNING`, `INFO` (current severity) |
| `critical` | INTEGER | no, default 0 | 1 = subject prefix `[AAM CRITICAL]` |
| `fault_code` | TEXT | no | s6 code |
| `target` | TEXT | no, default `''` | **[E-08]** |
| `fy` | TEXT | no, default `''` | **[E-08]** |
| `job` | TEXT | no, default `''` | [ER-10] job of the raising run (needed when `target` is empty: reports, maintenance) |
| `guard` | TEXT | yes | for class `blocked`: `G1`, `TARGET`, `BACKSTOP` |
| `opened_at` | TEXT | no | |
| `last_run_id` | INTEGER | yes | newest run that (re)raised it |
| `first_mailed_at` | TEXT | yes | NULL = never mailed (no RESOLVED will be sent) |
| `last_sent_at` | TEXT | yes | |
| `sends` | INTEGER | no, default 0 | mails sent for it |
| `held_until` | TEXT | yes | deferral end (s18.10); NULL = not held |
| `followup_run_id` | INTEGER | yes | **[E-08]** the queued follow-up row whose outcome releases the hold |
| `closed_at` | TEXT | yes | NULL = open |
| `close_note` | TEXT | yes | why it closed (`good_run`, `guard_passed`, `sync_good`, `decision`, `file_copied`, `clock_ok`, ...) |
| `root_message_id` | TEXT | yes | Message-ID of its first mail (RESOLVED threads with In-Reply-To) |
| `detail_json` | TEXT | no, default `'{}'` | template variables of the newest raise |

A closed incident is re-opened (same key) only by deleting nothing: a new raise after `closed_at` sets
`closed_at=NULL`, `opened_at=now`, `sends=0`, `first_mailed_at=NULL`, `held_until=NULL` (a fresh lifecycle on the same key).
Index: `CREATE INDEX incidents_open ON incidents(target, closed_at);`

### s3.5 Tables `notifications`, `settings`, `config_changes`

`notifications` (one row per delivery attempt outcome):

| Column | Type | Null | Meaning |
|---|---|---|---|
| `id` | INTEGER PRIMARY KEY | no | |
| `incident_key` | TEXT | yes | NULL for reports and one-off INFO |
| `kind` | TEXT | no | `ACTION`, `WARNING`, `RESOLVED`, `REPORT`, `INFO`, and `EVENTLOG` (NOT a mail: the per-run Event Log marker of 14 s6.1 step 0/1; `audience='alerts'`, `subject='eventlog'`, `incident_key` NULL, `run_id` set; every mail list, count and "last mail" read excludes it, 02 s3.6) |
| `audience` | TEXT | no | `alerts` or `reports` |
| `subject` | TEXT | no | |
| `outcome` | TEXT | no | `SENT`, `HELD`, `FAILED_TEMP`, `FAILED_PERM`, `NO_RECIPIENTS`, `SUPPRESSED`; for `kind=EVENTLOG` only `WRITTEN` or `WRITE_ERROR` |
| `error` | TEXT | yes | short error text (never a password) |
| `smtp_code` | INTEGER | yes | SMTP reply code when known |
| `message_id` | TEXT | yes | |
| `run_id` | INTEGER | yes | |
| `created_at` | TEXT | no | |

`NO_RECIPIENTS` (R3, decided once): the audience list is empty, nothing is sent; the row is written with `outcome=NO_RECIPIENTS`, it is NOT a delivery failure (no `AAM-MAIL-01/02`, no `mail_banner`), it does NOT count as a send (`incidents.sends` and `first_mailed_at` unchanged, so no RESOLVED is ever owed) and the dashboard shows a one-line "no recipients configured" notice. The `smtp_code` column carries the reply code of the last attempt for `FAILED_TEMP`/`FAILED_PERM` (mapping to `AAM-MAIL-01` by the mail module).

`settings`: `key TEXT PRIMARY KEY, value TEXT NOT NULL`. Keys in s3.7.

`config_changes`: `id INTEGER PRIMARY KEY, at TEXT NOT NULL, actor TEXT NOT NULL, diff_json TEXT NOT NULL`
(`diff_json` = `[{"key":"nas.max_hours","old":"4","new":"5"}]`; secrets never appear).

### s3.6 `runs.detail_json` (all fields optional; readers ignore unknown fields)

| Field | Type | Written by | Meaning |
|---|---|---|---|
| `verdicts` | `[{"guard":"G1|TARGET|G3|BACKSTOP","verdict":"PASS|BLOCK|COPY_ONLY|ADOPTED|FAIL","code":"AAM-..","metrics":{...}}]` | runner (guards, plan) | guard outcomes |
| `plan` | `{"planned_deletes_raw":n,"planned_moves":n,"planned_real":n,"planned_uploads":n,"planned_bytes":n,"allowance":n,"already_deleted":n,"max_delete":n,"decision_cap":n,"top_folders":[{"path":"..","deletes":n,"bytes":n}]}` | runner (plan) | G3 numbers; `top_folders` max `DiffTopFolders` |
| `deletes_held` | bool | runner (post) | true for every run except mode SYNC with status SUCCESS and stats errors = 0 [ER-12] |
| `locked_paths` | `[string]` max `LockedPathsCap` | runner | relative paths locked in this run |
| `locked_count` | int | runner | full count (may exceed the cap) |
| `progress` | `{"bytes":n,"total_bytes":n,"transfers":n,"total_transfers":n,"deletes":n,"at":"ts"}` | runner (every stats line, throttled to 1 write per 60 s) | dashboard progress |
| `dest_size` | `{"files":n,"bytes":n}` | runner (guards) | destination count and size for reports |
| `first_upload` | `{"session":k,"bytes_done":n,"bytes_total":n}` | runner | first-upload sessions |
| `missed_count` | int | tick | number of occurrences a MISSED gap row stands for |
| `superseded_by` | int | tick | id of the newer QUEUED row |
| `verify` | `{"diff_total":n,"excused_af12":n,"excused_locked":n,"failing":n,"skipped":"reason|''"}` | runner (verify) | |
| `audit` | `{"verdict":"..","differences":n,"pending":n,"one_way":bool,"retired_changed":["FY.."]}` | audit | |
| `clock` | `{"result":"OK|SKEWED|UNVERIFIED","skew_s":n,"source":"google|offline"}` | runner (prepare), maint | |
| `exit_code` | int | runner | exit of the transfer step |
| `killed` | `"stall"|"wall"|"deadline"|"stop"` | runner | |
| `transport` | `{"fault":"AAM-..","retryable":bool,"phrase":".."}` | runner | transport classifier output |
| `shutdown` | `{"attempted":bool,"verified":bool,"error":".."}` | runner (finish) | NAS shutdown of the occurrence (on the last pass row) |
| `actor` | string | web/cli | who triggered a manual run |
| `nothing_to_do` | bool | runner | G1: empty source and empty destination |

### s3.7 Settings keys (frozen names; values are TEXT)

| Key | Value | Written by | Meaning |
|---|---|---|---|
| `admin_hash` | PHC argon2id string | setup, `set-password`, web Settings | required; missing = "not set up" page |
| `viewer_hash` | PHC string or `''` | same | optional |
| `installed_at` | timestamp | setup (first install only) | tick floor (F04), install floor of the previous-FY rule |
| `schedule_changed_at:<job>:<target>` | timestamp | config save | tick floor for that (job, target) (F35) |
| `adopted_marker_id:<target>` | UUID | runner (adopt) | target guard identity |
| `first_run:<target>` | `1` or absent | setup (only for a target the owner explicitly confirmed as NEW and empty); runner clears it on adoption | **(R3)** the ONLY condition under which an empty or missing target root may be adopted silently (H7). Absent and no adopted id: BLOCKED `AAM-DST-09`, decision `adopt_target write` (s18.5 step 3) |
| `baseline_since:<target>` | timestamp | setup, runner (adopt `write` on an empty target) | **[E-09]** first-upload state = no good backup run of the target with `started_at >= baseline_since` |
| `nas_woken_by_us` | timestamp or `''` | nas (wake), runner (finish) | set when our WoL woke the NAS; cleared after a verified shutdown or when the NAS is seen down before a wake. (R3) It **expires**: a value older than `NasWokenMaxAge` is treated as `''` (a NAS a person powered on later must not be shut down by us) |
| `nas_shutdown_fail_nights` | integer | runner (finish) | consecutive occurrences whose shutdown failed |
| `min_reader_version` | integer (migration number) | migrate | **[E-10]** binary refuses to start if this > its newest embedded migration number |
| `fy_state:<target>:<fy>` | `active`, `held`, `retired` | runner, maint, decisions | previous-FY final-run state (s18.7). (R3) Written on FIRST USE of the effective state, including the implicit `retired` of the install floor |
| `final_deadline:<target>:<fy>` | `YYYY-MM-DD` | maint, decisions | current deadline (default from `fy.old_year_deadline`) |
| `fy_active_since:<target>:<fy>` | timestamp | runner (init), `extend_final` | **[E-07]** good runs count toward retirement only if `started_at >= fy_active_since` |
| `fy_retired_at:<target>:<fy>` | timestamp | runner, `retire_folder`, first use of the install floor (= `installed_at`) | retired-FY watch boundary (H18) |
| `mail_banner` | JSON `{"code":"AAM-MAIL-01","since":"ts"}` or `''` | notify | dashboard banner; cleared by the next SENT |
| `clock_last` | JSON `{"result":"..","at":"ts","skew_s":n}` | clockcheck callers | dashboard + doctor |
| `db_restored_from` | file name or `''` | store auto-restore | shown on dashboard until acknowledged by a config save |

### s3.8 Migrations and versions

- Embedded `migrations/NNN_<name>.sql`, NNN from `001`, applied in order inside one writer transaction each.
  `PRAGMA user_version` = number of the last applied migration.
- Before applying any migration to an existing DB: `VACUUM INTO 'aam.pre-<NNN>.db'` (NNN = first migration to apply).
- Each migration file ends with `INSERT OR REPLACE INTO settings(key,value) VALUES('min_reader_version', '<k>')`
  where k is the lowest migration number whose binary can still read this schema. An additive migration
  keeps k unchanged; only a non-additive one raises it. `001_init.sql` sets `min_reader_version = 1`.
-Startup refuses (Event Log 191, exit code 6 [ER-03]) if `min_reader_version` > the binary's newest migration number.
- A binary whose newest migration is lower than `user_version` (rollback case) starts normally when
  `min_reader_version` <= its newest number, and applies nothing.

---

## s4. Status taxonomy (frozen)

### s4.1 Statuses

| Status | Jobs | Category | Good (`IsGood`) | Label (dashboard and mail) | Event Log ID at run end |
|---|---|---|---|---|---|
| `QUEUED` | all | running | no | Waiting | - |
| `RUNNING` | all | running | no | Running | - |
| `SUCCESS` | all | ok | yes (backup) / n.a. | Completed (reason `no_changes`: "No changes"; `nothing_to_do`: "Nothing to back up yet") | 200 |
| `COPY_ONLY` | backup | attention | yes (deletions held) | Protected, cleanup waiting | 201 |
| `LOCKED_FILES` | backup | attention | yes | Completed except N open files | 201 |
| `PARTIAL` | backup | attention | no | Partly done (time limit / first upload / some files failed) | 201 |
| `BLOCKED` | backup | action | no | Safety stop: decision needed | 203 |
| `FAILED` | all | action | no | Failed | 202 |
| `CHECK_FAILED` | backup | action | no | Copied, daily check failed | 202 |
| `MISSED` | backup, weekly_audit | action | no | Did not run | 202 |
| `ABANDONED` | all | action | no | Interrupted | 202 |
| `RETIRED` | backup | idle | no | FY retired, backup kept | - |
| `VERIFIED` | weekly_audit | ok | n.a. | Verified | 200 |
| `PENDING_BACKUP` | weekly_audit | ok | n.a. | Verified, newer files wait for tonight | 200 |
| `AUDIT_INCOMPLETE` | weekly_audit | attention | n.a. | Audit could not finish | 201 |
| `AUDIT_FAILED` | weekly_audit | action | n.a. | Audit found differences | 202 |

- `IsGood(s)` is true only for `SUCCESS`, `COPY_ONLY`, `LOCKED_FILES`, and only for job `backup`
  (a non-backup job's SUCCESS is "ok" but never resets data age). Data age, overdue, first-upload state,
  previous-FY retirement and NAS shutdown all use `IsGood`.
- Reports and maintenance end `SUCCESS` or `FAILED` only.
- Categories are rendered: running = grey, ok = green, attention = amber, action = red, idle = grey.

### s4.2 Terminal and non-terminal

Non-terminal: `QUEUED`, `RUNNING`. All others are terminal. A terminal row is never changed again, except
`detail_json.shutdown` on the last pass row of an occurrence (written by Finish) and `decision_id`.

### s4.3 Status reasons (`runs.status_reason`) [E-05]

| Status | Allowed reasons | Meaning |
|---|---|---|
| SUCCESS | `''`, `no_changes`, `nothing_to_do` | `no_changes`: transfers = deletes = renames = 0 and bytes = 0; `nothing_to_do`: G1 empty source and empty destination |
| PARTIAL | `time_limit`, `first_upload`, `errors` | exit 10 normally / exit 10 while in first-upload state / some files failed |
| FAILED | `fault`, `unproven` | normal failure with `fault_code` / exit 0 with error lines (v1 SUSPECT) |
| BLOCKED | `g1`, `target`, `backstop` | which guard |
| COPY_ONLY | `g3` | |
| MISSED | `gap`, `budget`, `superseded` | occurrences not run / no time left in the budget for this pass / a newer occurrence replaced a waiting one |
| ABANDONED | `crash`, `stop`, `upgrade` | found RUNNING at startup / service stop or shutdown / stop during `install --upgrade` |
| RETIRED | `accepted`, `folder_retired` | H19 accept / G1 "Retire this folder" or manual |
| CHECK_FAILED | `differences`, `could_not_check` | |
| others | `''` | |

### s4.4 Phases (`runs.phase`)

Backup: `''` (queued) -> `prepare` -> `guards` -> `plan` -> `transfer` -> `verify` -> `post`.
weekly_audit: `''` -> `prepare` -> `check` -> `post`. Reports and maintenance: `''` -> `run`.
An ABANDONED row with phase before `transfer` (i.e. `''`, `prepare`, `guards`, `plan`) means nothing on the target changed.

### s4.5 Modes, triggers

`mode`: `SYNC` (`rclone sync`) or `COPY_ONLY` (`rclone copy`). `trigger`: `scheduled`, `manual`, `retry`.
"Catch-up" is not stored: a row is a catch-up when `trigger=scheduled` and `started_at - scheduled_for > CatchupThreshold`.

---

## s5. rclone transfer result classifier (normative; first matching row wins) [E-11]

Input (`rclone.Result`): `SpawnErr`, `Killed` (`stall|wall|deadline|stop|''`), `Exit` (int), `Stats`
(final stats object or nil), `FinalAttemptErrors` (error/critical lines of the final attempt, s13.5),
`MaxDeleteHit` (any log line whose `msg` contains `MaxDeleteText`), `FatalError` (`Stats.fatalError`),
`Transport` (output of the transport classifier over `FinalAttemptErrors`), `FirstUpload` (bool, from runner).

| # | Condition | Status | Reason | Fault | Retry row? |
|---|---|---|---|---|---|
| 1 | `SpawnErr != nil` | FAILED | fault | `AAM-TOOL-03` | no |
| 2 | `Killed == stop` | ABANDONED | stop (or upgrade, s18.3) | - | per s18.3 |
| 3 | `Killed` in (stall, wall, deadline) | FAILED | fault | `AAM-TOOL-02` | yes (transport kind) |
| 4 | `MaxDeleteHit` | BLOCKED | backstop | `AAM-DEL-03` | no |
| 5 | `Exit == 10` | PARTIAL | `first_upload` if FirstUpload else `time_limit` | `AAM-RUN-01` (none if first_upload) | no |
| 6 | `Exit` not in {0, 7, 10}, `FinalAttemptErrors` non-empty, every line in it is a locked-file line (s13.5), `FatalError` false | LOCKED_FILES | '' | - | no |
| 7 | `Exit == 0`, `Stats != nil`, `Stats.errors == 0`, `FinalAttemptErrors` empty | SUCCESS | `no_changes` when transfers+deletes+renames == 0 and bytes == 0, else '' | - | no |
| 8 | `Exit == 0` (otherwise) | FAILED | unproven | `AAM-TOOL-04` | no |
| 9 | `Exit == 3` | FAILED | fault | `AAM-SRC-01` | no |
| 10 | `Exit == 7` | FAILED | fault | `Transport.Fault` if it names a fatal class (`AAM-CLD-03`, `-05`, `-06`, `-07`, `AAM-NAS-03`), else `AAM-TOOL-04` | no |
| 11 | `Exit` in {1,2,4,5,6,8} and `Transport.Retryable` | FAILED | fault | `Transport.Fault` | yes |
| 11a | `Exit` in {1,6} and `Transport.Fault` names a fatal class (`AAM-CLD-03`..`-07`, `AAM-NAS-03`, `AAM-DST-11`) [ER-04] | FAILED | fault | `Transport.Fault` | no |
| 12 | `Exit` in {4,5}, or (`Exit` in {1,6} and `Stats != nil` and `Stats.errors > 0` and not `FatalError`) | PARTIAL | errors | `AAM-RUN-02` | no |
| 13 | anything else (exit 2, 8, 1/6 without stats, unknown codes) | FAILED | fault | `AAM-TOOL-04` | no |

Notes:
- Row 6 before the exit rows because a locked source file gives **exit 1** (M0 spike step 3) while other files still copy.
- Row 4 before row 10 because the backstop gives **exit 7** (M0 spike 5a). Exit 7 without the text is fatal (F07).
- Row 11 exists because a network or SMB drop mid-transfer also ends with exit 1 + errors; the architecture's
  "exit 4/5 or errors > 0 = PARTIAL" would never retry an SMB flap (contradiction with architecture s9 "SMB flap"
  row) **[E-11]**.
- Measurement steps (probe, marker read, size, dry-run, check, audit) do not use this table; see s18.5, s18.6, s18.9.

---

## s6. Fault catalogue (`internal/core/faults`)

Columns: code - title (plain English, shown as mail subject tail and dashboard heading) - kind of the
notification it raises - status it accompanies - retryable (gets a transport retry row) - incident class (s7.3).
The full 4-part texts (what happened, is data at risk, 1-2 steps, link) are written in spec `02/04_faults.md`
from these rows. `{target}` renders as "online backup (Google Cloud)" or "office NAS backup".

| Code | Title | Kind | Status | Retry | Class |
|---|---|---|---|---|---|
| AAM-SRC-01 | Source folder not found | ACTION | FAILED | no | run_failed |
| AAM-SRC-02 | Source folder cannot be read | ACTION | FAILED | no | run_failed |
| AAM-SRC-03 | Source looks empty but the backup has files | ACTION | BLOCKED g1 | no | blocked (G1) |
| AAM-SRC-04 | Financial-year folder could not be created | ACTION | FAILED | no | run_failed |
| AAM-DST-07 | Backup target is this server | ACTION | BLOCKED target | no | blocked (TARGET) |
| AAM-DST-08 | Backup target is a different disk or bucket | ACTION | BLOCKED target | no | blocked (TARGET) |
| AAM-DST-09 | New empty backup target | ACTION | BLOCKED target | no | blocked (TARGET) |
| AAM-DST-10 | Backup target has files but no backup marker | ACTION | BLOCKED target | no | blocked (TARGET) |
| AAM-DST-11 | NAS is full | ACTION | FAILED | no | run_failed |
| AAM-DST-12 | Backup target could not be checked | ACTION | FAILED | no | run_failed |
| AAM-DST-13 | Backup marker file is unreadable | ACTION | FAILED | no | run_failed |
| AAM-NAS-01 | NAS not reachable | ACTION | FAILED | yes | run_failed |
| AAM-NAS-02 | NAS did not wake up | ACTION | FAILED | yes | run_failed |
| AAM-NAS-03 | NAS refused the login | ACTION | FAILED | no | run_failed |
| AAM-NAS-04 | NAS connection conflict (error 1219) | ACTION | FAILED | no | run_failed |
| AAM-NAS-05 | NAS free space could not be measured | ACTION | FAILED | yes | run_failed |
| AAM-NAS-06 | NAS was not confirmed switched off | WARNING | (none; finish) | no | shutdown |
| AAM-NAS-07 | Network or share error on the NAS | ACTION | FAILED | yes | run_failed |
| AAM-CLD-01 | Cannot reach Google Cloud | ACTION | FAILED | yes | run_failed |
| AAM-CLD-02 | Secure connection to Google blocked (firewall/antivirus) | ACTION | FAILED | yes | run_failed |
| AAM-CLD-03 | Google Cloud refused the login | ACTION | FAILED | no | run_failed |
| AAM-CLD-04 | Cloud key missing or invalid | ACTION | FAILED | no | run_failed |
| AAM-CLD-05 | Not allowed to save in the bucket | ACTION | FAILED | no | run_failed |
| AAM-CLD-06 | Bucket not found | ACTION | FAILED | no | run_failed |
| AAM-CLD-07 | Google Cloud account or quota problem | ACTION | FAILED | no | run_failed |
| AAM-DEL-01 | Deletions held: more files deleted than the safety limit | ACTION | COPY_ONLY | no | copy_only |
| AAM-DEL-02 | Planned deletions could not be counted | ACTION | FAILED | if transport | run_failed |
| AAM-DEL-03 | Stopped at the delete limit during the backup | ACTION | BLOCKED backstop | no | blocked (BACKSTOP) |
| AAM-CHK-01 | Daily check found differences after the copy | ACTION | CHECK_FAILED | no | run_failed |
| AAM-CHK-02 | Daily check could not run | ACTION | CHECK_FAILED | no | run_failed |
| AAM-CLK-02 | Server clock could not be checked (offline) | INFO (detail only, no mail) | - | - | - |
| AAM-CLK-03 | Server clock is wrong | ACTION | FAILED | no | clock |
| AAM-FY-01 | Final backup of the previous financial year never succeeded | ACTION, critical | (maintenance) | no | final |
| AAM-FY-02 | A retired financial-year folder changed | WARNING | (weekly_audit) | no | retired_changed |
| AAM-FY-03 | Next financial-year folder could not be created | WARNING | (maintenance) | no | system |
| AAM-AUD-01 | Weekly safety audit found differences | ACTION | AUDIT_FAILED | no | audit |
| AAM-AUD-02 | Weekly safety audit could not finish | WARNING | AUDIT_INCOMPLETE | no | audit |
| AAM-LCK-01 | A file has not been backed up because it is always open | ACTION | (LOCKED_FILES) | no | locked |
| AAM-RUN-01 | Backup reached its time limit | WARNING | PARTIAL time_limit | no | run_failed |
| AAM-RUN-02 | Some files could not be copied | WARNING | PARTIAL errors | no | run_failed |
| AAM-RUN-03 | A financial year was skipped: no time left tonight | WARNING | MISSED budget | no | run_failed |
| AAM-RUN-04 | Backup was interrupted | ACTION | ABANDONED | after_crash row | run_failed |
| AAM-RUN-05 | Backup was interrupted twice and was stopped | ACTION, critical | ABANDONED | no | crash_loop |
| AAM-RUN-06 | Scheduled backup did not run | WARNING | MISSED gap/superseded | no | run_failed |
| AAM-RUN-07 | Initial backup complete: nightly protection active | INFO | SUCCESS | - | - |
| AAM-SYS-03 | Backup overdue | ACTION | (watchdog) | no | stale |
| AAM-SYS-05 | Server disk almost full | ACTION | FAILED | no | run_failed |
| AAM-SYS-10 | Backup database was restored from last night's copy | WARNING | (startup) | - | - |
| AAM-SYS-11 | Backup database is damaged and could not be restored | ACTION, critical | (watchdog fallback) | no | system |
| AAM-SYS-12 | Settings file is invalid: backups stopped | ACTION, critical | (watchdog fallback) | no | system |
| AAM-SYS-13 | Unexpected program error | ACTION | FAILED | no | run_failed |
| AAM-SYS-14 | Stored passwords cannot be read | ACTION | FAILED | no | run_failed |
| AAM-SVC-01 | Backup service stopped and could not be restarted | ACTION, critical | (watchdog) | no | service |
| AAM-SVC-02 | Backup service hung while stopping and was killed | WARNING | (watchdog) | no | service |
| AAM-SVC-03 | Automatic restarts paused (too many in one hour) | ACTION, critical | (watchdog) | no | service |
| AAM-SVC-04 | Backup service stopped responding and was restarted | WARNING | (watchdog) | no | service |
| AAM-TOOL-01 | Backup tool version mismatch | ACTION | FAILED | no | run_failed |
| AAM-TOOL-02 | Backup tool stopped making progress and was stopped | ACTION | FAILED | yes | run_failed |
| AAM-TOOL-03 | Backup tool missing or cannot start | ACTION | FAILED | no | run_failed |
| AAM-TOOL-04 | Backup tool result could not be trusted | ACTION | FAILED | no | run_failed |
| AAM-MAIL-01 | Gmail rejected the app password | (banner + Event Log 2100; cannot mail) | - | no | mail |
| AAM-MAIL-02 | Mail could not be sent | (banner + Event Log 2100) | - | no | mail |
| AAM-RPT-01 | No backups recorded in this period | (line in the report, report subject gets "ATTENTION") | - | - | - |

Fault-code renames from v1 are in `08_TRACEABILITY.md` s4 (NAS-07..10 -> DST-07..10, NAS-04 -> DST-11, LAN-* -> NAS-07/RUN-*, SYS-02 -> RUN-04, SYS-07 -> RUN-06, CLD-09 -> CHK-01, CLK-01 -> CLK-03, SYS-04 -> TOOL-03).
Critical set (subject `[AAM CRITICAL]`): `AAM-FY-01`, `AAM-RUN-05`, `AAM-SYS-11`, `AAM-SYS-12`, `AAM-SVC-01`, `AAM-SVC-03`.

---

## s7. Notifications

### s7.0 Naming contract (DD-1.7.5, GAP-5 fix; the only vocabulary table)

Internal keys never change; these display names are used verbatim by the dashboard (17 web), mail subjects/bodies and reports (16 report, 14 notify), the CLI and the Event Log. A golden test per surface (FLT-*, NTF-*, RPT-*, WEB-*) asserts the strings; no other file may spell a different name.

| Internal key | Display name | Where |
|---|---|---|
| target `cloud` | Cloud Backup | status cards, run list, mail titles, reports |
| target `nas` | Office NAS Backup | same |
| job `backup` | Backup (the target name is the label) | run list |
| job `daily_check` (verify phase) | Daily Check | status labels (s4.1 `CHECK_FAILED`), faults AAM-CHK-* |
| job `weekly_audit` | Weekly Safety Audit | run list, faults AAM-AUD-*, report section |
| FY wording | "FY26-27" (name), "this year" / "last year" / "next year" in the UI, "previous financial year" in mails | status table (17 web), faults AAM-FY-*, AAM-RUN-03 |

### s7.1 Kinds and subjects

| Kind | Subject | Audience | Attachments |
|---|---|---|---|
| ACTION | `[AAM ACTION] <firm_name> - <title>` (critical: `[AAM CRITICAL] ...`) | alerts | none |
| WARNING | `[AAM WARNING] <firm_name> - <title>` | alerts | none |
| RESOLVED | `[AAM RESOLVED] <firm_name> - <title>` (title of the incident), `In-Reply-To`/`References` = `root_message_id` | alerts | none |
| REPORT | `[AAM REPORT] <firm_name> - Weekly backup report <from>..<to>` / `Monthly backup report <Mon YYYY>`; prefix word `ATTENTION:` before "Weekly" when the report model's badge is not PROTECTED | reports | CSV (PDF from M7) |
| INFO | `[AAM INFO] <firm_name> - <title>` | reports | none |

Recipients: `notifications.alerts`; if empty, `notifications.reports`; and the reverse for the reports audience.
Both empty is a config validation error. Body = 4-part template + dashboard link `<public_url>/runs/<id>` (or `/status`).

### s7.2 Incident keys

`<class>:<target or ->:<fy or ->:<code>[:<extra>]`. Examples:
`run_failed:cloud:FY26-27:AAM-CLD-01`, `blocked:nas:-:AAM-DST-10` (TARGET guards always use fy `-` [ER-08]), `copy_only:cloud:-:AAM-DEL-01`,
`locked:nas:FY26-27:AAM-LCK-01:<first 12 hex of sha1(lower(path))>`, `stale:cloud:-:AAM-SYS-03`,
`final:nas:FY25-26:AAM-FY-01`, `crash_loop:cloud:FY26-27:AAM-RUN-05`, `clock:-:-:AAM-CLK-03`,
`service:-:-:AAM-SVC-01`, `audit:nas:-:AAM-AUD-01`, `retired_changed:cloud:FY25-26:AAM-FY-02`,
`shutdown:nas:-:AAM-NAS-06`, `system:-:-:AAM-FY-03`.
The incident row also stores class, target, fy, guard as columns; nothing parses the key.

### s7.3 Incident classes: repeats and closing

| Class | Raised by | Repeat cadence | Closes when (`close_note`) | RESOLVED mail |
|---|---|---|---|---|
| `run_failed` | FAILED, CHECK_FAILED, PARTIAL (not first_upload), MISSED, ABANDONED | `FailureRepeat` (12 h) for ACTION; WARNING never repeats | any good backup run of the same (target, fy) (`good_run`) | if mailed |
| `blocked` | BLOCKED (guard G1, TARGET or BACKSTOP; TARGET incidents use fy `-`) | decision cadence (s9 `DecisionReminders`) | a backup run of the same (target, fy) whose verdicts contain the same guard with `PASS` or `ADOPTED` (`guard_passed`); TARGET incidents ignore fy (target-wide); also `retire_folder` for G1 (`decision`) | if mailed |
| `copy_only` | COPY_ONLY | decision cadence | a good run of the same (target, fy) with `mode=SYNC` (`sync_good`) | if mailed |
| `locked` | locked escalation (s18.12) | decision cadence | the path appears copied (not locked) in a later good run, or the file no longer exists in the source (`file_copied`) | if mailed |
| `crash_loop` | second ABANDONED of an (occurrence, fy) | `FailureRepeat` | any good backup run of the same (target, fy) | if mailed |
| `stale` | watchdog overdue | `FailureRepeat` | any good backup run of the target | if mailed |
| `clock` | AAM-CLK-03 | `FailureRepeat` | a clock check returns OK (`clock_ok`) | if mailed |
| `final` | AAM-FY-01 (maintenance) | never repeats | fy_state becomes `retired` by a good run (`good_run`, RESOLVED sent) or by `retire_folder`/`extend_final` (`decision`, no RESOLVED) [E-07] | good run only |
| `retired_changed` | AAM-FY-02 (audit) | never repeats | `extend_final` or `retire_folder` for that (target, fy) (`decision`) | no |
| `audit` | AUDIT_FAILED / AUDIT_INCOMPLETE | ACTION: `FailureRepeat`; WARNING never | next audit of the target ends VERIFIED or PENDING_BACKUP (`audit_ok`) | if mailed |
| `shutdown` | AAM-NAS-06 after `ShutdownFailNightsBeforeMail` | never repeats | a verified shutdown (`shutdown_ok`) | no |
| `service` | watchdog SVC-* | ACTION: `FailureRepeat`; WARNING never | heartbeat fresh again (`service_ok`) | if mailed |
| `system` | FY-03, SYS-11, SYS-12 | never repeats | the condition is gone at the next check (`condition_gone`) | no |
| `mail` | MAIL-01/02 | (no mail possible) | next SENT | no |

**Overdue suppression (R3, E-12 accepted).** The watchdog's overdue alert (`AAM-SYS-03`, class `stale`) for a target is suppressed only while an OPEN incident of that target with `kind=ACTION` AND a repeat cadence (`run_failed`, `blocked`, `copy_only`, `locked`, `crash_loop`, `audit`, `service`, `clock` rows above; not `final`, `retired_changed`, `shutdown`, `system`, `mail`) exists. WARNING incidents (`AAM-RUN-06`, `AAM-RUN-01/02`, `AAM-NAS-06`, `AAM-FY-02`) and never-repeating incidents never suppress it, so a stale WARNING cannot silence overdue for months.

`status.ClosesIncident(class, guard, outcome)` implements the run-based rows (`run_failed`, `blocked`,
`copy_only`, `crash_loop`, `stale`, `audit`) as a pure function; the others are closed by their owner module.
A run never closes an incident of another FY (except TARGET-guard incidents, which are per target). [ER-15] A `run_failed` incident with `fy=''` (gap/superseded MISSED) closes on any good backup row of the target; a held incident whose follow-up ended without closing it is mailed now; the follow-up of a superseded row is the new occurrence's row of the same fy, else no deferral; all incidents of a (target, fy) retired by a decision close with `close_note=decision` (`superseded_by_final` for a held FY). An audit incident closes per audit occurrence (evaluate once: FAILED > INCOMPLETE > close). The audit Finish shuts the NAS down if `shutdown_after_backup` and `nas_woken_by_us`, independent of verdicts [ER-12].

### s7.4 Which run outcomes raise what

| Outcome (terminal row) | Raise | Deferred? |
|---|---|---|
| SUCCESS / COPY_ONLY / LOCKED_FILES (good) | close incidents (s7.3); first good backup run of a target in first-upload state raises INFO `AAM-RUN-07`; LOCKED_FILES evaluates s18.12 | - |
| COPY_ONLY | additionally ACTION `AAM-DEL-01` class copy_only | no |
| PARTIAL first_upload | nothing | - |
| PARTIAL time_limit / errors | WARNING `AAM-RUN-01` / `AAM-RUN-02` | no |
| BLOCKED | ACTION with the guard's code | no |
| FAILED | ACTION with fault_code | yes, when a retry row was written (s18.10) |
| CHECK_FAILED | ACTION `AAM-CHK-01/02` | no |
| MISSED gap / superseded | WARNING `AAM-RUN-06` | yes, when the newer occurrence's rows exist (follow-up = its first row) |
| MISSED budget | WARNING `AAM-RUN-03` | no |
| ABANDONED (with an after_crash/upgrade row) | ACTION `AAM-RUN-04` | yes |
| ABANDONED (crash-loop guard tripped) | ACTION critical `AAM-RUN-05`; releases any held incident of that (occurrence, fy) at once | no |
| RETIRED | nothing | - |
| VERIFIED / PENDING_BACKUP | close class audit | - |
| AUDIT_INCOMPLETE / AUDIT_FAILED | WARNING `AAM-AUD-02` / ACTION `AAM-AUD-01` | no |

Every backup run end also: writes Event Log (s12), pings `healthcheck_url` (s18.13).

---

## s8. `config.toml` schema (schema_version 1)

Decoded with go-toml/v2 `DisallowUnknownFields`. An unknown key fails with its name and line.
Keys `password`, `smtp_password`, `nas_password`, `gcs_key`, `gcs_key_json`, `session_key` anywhere give the
specific error "a secret must not be in config.toml; use aam set-secret" (exit 5, Event Log 190).

### s8.1 Keys

| Key | Type | Default | Bounds / validation | Hot or restart | Risky (refused while a heavy job runs) |
|---|---|---|---|---|---|
| `schema_version` | int | required | must equal 1 | - | - |
| `firm_name` | string | required | 1..80 chars, no control chars | next mail | no |
| `source.mode` | string | required | `fy` or `whole_drive` | next job | yes |
| `source.path` | string | required | absolute local path `X:\...` (drive letter, no UNC), exists at validation time (warning only if not), not inside `nas.path` | next job | yes |
| `fy.overlap_activate_on` | MM-DD | `12-31` | valid date in 10-01..12-31 or 01-01..03-31 | next job | no |
| `fy.old_year_deadline` | MM-DD | `04-30` | 04-02..06-30 | next maintenance | no |
| `cloud.bucket` | string | required | GCS bucket rules: 3..63 chars, `[a-z0-9._-]`, starts and ends with letter/digit, no `..`, not an IP | next job | yes |
| `cloud.prefix` | string | `""` | no leading/trailing `/`, no `..`, no `\`, max 200 chars | next job | yes |
| `cloud.schedule` | schedule | `daily 18:00` | s9 grammar `ScheduleGrammar` | tick (writes `schedule_changed_at`) | no |
| `cloud.max_hours` | int | 6 | 1..23 | next job | no |
| `cloud.bwlimit` | string | `""` | s8.3 | next job | no |
| `rclone.no_output_minutes` | int | 45 | 10..240 | next job | no |
| `cloud.seed_bwlimit` | string | `08:00,2M 20:00,off` | s8.3 | next job | no |
| `nas` table | table | absent = NAS leg off | - | restart | yes |
| `nas.path` | string | required if `[nas]` | UNC `\\host\share[\folder...]`; host not this machine (name, FQDN, any local IPv4, 127.0.0.0/8, ::1); in `whole_drive` mode at least one folder below the share (for the `_versions` sibling) | next job | yes |
| `nas.username` | string | `""` | `""` = the service account (OD3); else `DOMAIN\user`, `HOST\user` or `user` | next job | yes |
| `nas.schedule` | schedule | `daily 01:00` | grammar | tick | no |
| `nas.max_hours` | int | 4 | 1..23 | next job | no |
| `nas.bwlimit` | string | `""` | s8.3 | next job | no |
| `nas.versions_retention_days` | int | 90 | 7..3650 | next post | no |
| `nas.wol.enabled` | bool | false | - | next job | no |
| `nas.wol.mac` | string | `""` | required when enabled: `XX:XX:XX:XX:XX:XX` or `XX-XX-...` hex, not all-zero, not broadcast | next job | no |
| `nas.wol.broadcast` | string | `""` | required when enabled: IPv4 | next job | no |
| `nas.shutdown_after_backup` | bool | false | only effective if `nas_woken_by_us` (always only-if-woken) | next job | no |
| `guards.max_delete_files` | int | 500 | 0..100000000 | next job | yes |
| `guards.max_delete_percent` | number | 10 | 0..100, at most 2 decimals (stored as hundredths, exact) | next job | yes |
| `guards.min_delete_floor_files` | int | 20 | 0..100000 | next job | yes |
| `jobs.weekly_audit` | schedule | `weekly sun 06:00` | grammar | tick | no |
| `jobs.audit_max_hours` | int | 8 | 1..23 | next audit | no |
| `jobs.weekly_report` | bool | true | - | tick | no |
| `jobs.monthly_report` | bool | true | - | tick | no |
| `notifications.smtp_host` | string | `smtp.gmail.com` | hostname | next mail | no |
| `notifications.smtp_port` | int | 587 | 1..65535, not 465 (STARTTLS always) | next mail | no |
| `notifications.smtp_username` | string | required | email address | next mail | no |
| `notifications.sender` | string | required | email; **must equal `smtp_username`** | next mail | no |
| `notifications.alerts` | []string | `[]` | each an email, max 20 | next mail | no |
| `notifications.reports` | []string | `[]` | each an email, max 20; `alerts` and `reports` not both empty | next mail | no |
| `notifications.healthcheck_url` | string | `""` | `""` or `https://` URL | next job | no |
| `dashboard.listen` | string | `0.0.0.0:8443` | `host:port`, port 1..65535 | restart (Settings shows a restart button) | no |
| `dashboard.public_url` | string | `""` | `""` (= `https://<MACHINE>:<port>`, IP if the name does not resolve) or `https://` URL | next mail | no |

Validation warnings (logged, shown in doctor and Settings, never refuse): heavy-job windows overlap
(`schedule` + `max_hours` of cloud, nas and `jobs.weekly_audit` + `audit_max_hours`, s9 `ScheduleGrammar`);
`source.path` missing now; `nas.wol.enabled` with `shutdown_after_backup=false` (fine) or the reverse
(shutdown never happens without wake).

### s8.2 Schedule grammar

`daily HH:MM` | `weekly <mon|tue|wed|thu|fri|sat|sun> HH:MM` | `monthly <1..28> HH:MM`. Lowercase, single
spaces, HH 00..23, MM 00..59. All in IST.

### s8.3 bwlimit

`""` (unlimited), `off`, a rate, or a timetable: space-separated `HH:MM,<rate>` entries in increasing time
order (rclone timetable syntax), where rate = `off` or `^[0-9]+(\.[0-9]+)?[KMGkmg]?$`. Passed to rclone unchanged
as one `--bwlimit` argument.

### s8.4 Versioning

`schema_version` must be 1. A future schema 2 ships with a migration function; removing or renaming a key
is a schema change. Saves are atomic: write `config.toml.tmp`, fsync, copy the old file to `config.toml.bak`
(one copy), rename tmp over `config.toml`, insert one `config_changes` row. (R3, ER-06: the `config_changes` row is written FIRST, then the atomic rename; if the rename fails a second row with `actor` unchanged and `diff_json = [{"key":"rename_failed",...}]` (kind `rename_failed`) is appended, so history may show an unapplied change but never hides an applied one.) Saves of a schedule key write
`schedule_changed_at:<job>:<target>` = now.

---

## s9. Code constants (`internal/core/...` and owning packages; not config)

| Constant | Value | Owner package |
|---|---|---|
| `RcloneVersion` | `v1.76.0` | rclone |
| `Zone` | `Asia/Kolkata` | buildinfo |
| `TickInterval` | 60 s | sched |
| `StartupGrace` | 3 min (no enqueue after service start) | sched |
| `CatchupThreshold` | 5 min | status (label) |
| `TransfersCloud` / `CheckersCloud` | 4 / 8 | rclone |
| `TransfersNAS` / `CheckersNAS` | 4 / 4 | rclone |
| `StatsInterval` | 1 min (`--stats 1m`) | rclone |
| `StallLines` | 30 consecutive stats lines with no progress (= `StallMinutes` 30) | rclone |
| `NoOutputStall` | config `rclone.no_output_minutes` (default 45, bounds 10..240) (R3): if rclone writes NO line at all to its `--log-file` and stdout/stderr for this long, the step is killed (`Killed=stall`) even if no stats line ever arrived; independent of `StallLines` | rclone |
| `NasWokenMaxAge` | 18 h (R3: older `nas_woken_by_us` is ignored) | nas |
| `LightJobWindow` | 12 h (R3: `deadline_at` of a report or maintenance row = `scheduled_for` + this; a retry row is written only inside it) | runner |
| `StepLimitProbe`, `StepLimitMarker` | 5 min | rclone |
| `StepLimitSize`, `StepLimitDryRun` | 60 min | rclone |
| `StepLimitCheck` | `max(remaining budget, StepLimitCheckMin)` capped at `deadline_at + HardKillGrace` [ER-12] | runner |
| `StepLimitCheckMin` | 10 min | runner |
| `HardKillGrace` | 30 min after `deadline_at` | runner |
| `StopGrace` | 20 s (rclone time before Job Object close on service stop) | app |
| `StopWriteSlack` | 10 s (admin Stop budget = `StopGrace` + `StopWriteSlack` = 30 s; time to write the terminal row) | app (26) |
| `ShutdownStopGrace` | 10 s (rclone stop wait on machine shutdown, `CmdShutdown`) | app (26) |
| `ShutdownSlack` | 5 s (`ShutdownStopGrace` + `ShutdownSlack` = 15 s, must stay <= the 20 s OS limit; test APP-024) | app (26) |
| `RestartExitCode` | 9 (service exit code for a restart request; only SCM recovery sees it) | app (26) |
| `FirstUploadSessionHours` | 10 h | runner |
| `MinFreeNASBytes` | 5 GiB | runner |
| `MinFreeRuntimeBytes` | 1 GiB | runner |
| `WakeTimeout` / `WakePoll` / `StabilityWait` | 900 s / 3 s / 90 s | nas |
| `Port445DialTimeout` | 3 s | nas |
| `ConnectRetries` / `ConnectRetryWait` | 3 / 30 s | runner (prepare) |
| `ShutdownDelay` | 60 s (`shutdown /t 60`) | nas |
| `ShutdownVerifyTimeout` | 10 min | nas |
| `ShutdownFailNightsBeforeMail` | 3 | runner |
| `RetryAfter` | 30 min | runner |
| `FollowupGrace` | 2 h (hold ends `RetryAfter` + 2 h after the follow-up was queued) | notify |
| `CrashLoopAbandons` | 2 (ABANDONED rows per (occurrence, fy), reason `upgrade` excluded) | runner |
| `DecisionTTL` | 48 h | guard |
| `DecisionToleranceFloor` / `DecisionTolerancePercent` | 20 files / 20 % | guard |
| `FailureRepeat` | 12 h | notify |
| `DecisionReminders` | 1 d, 3 d, 7 d after the first mail, then every 7 d | notify |
| `LockedEscalationRuns` | 7 consecutive runs of the same (target, fy) | notify |
| `LockedPathsCap` | 200 paths stored in `detail_json` | runner |
| `DiffTopFolders` | 10 | runner |
| `WeeklyReportSchedule` / `MonthlyReportSchedule` | `weekly mon 08:00` / `monthly 1 08:30` | sched |
| `MaintenanceSchedule` | `daily 06:00` | sched |
| `RetentionDays` | 90 (runs rows, logs, run_logs, notifications; never the newest good row per (target, fy)); also closed incidents, terminal decisions and `config_changes` older than this; open incidents and OPEN decisions are never purged [ER-10] | maint |
| `DBBackupsKept` | 7 | maint |
| `OverdueGrace` | 2 h | watchdog |
| `HeartbeatStaleKill` | 30 min (OD4) | watchdog |
| `WatchdogEvery` / `WatchdogBootDelay` | 10 min / 5 min | setup (task) |
| `WatchdogMaxRuntime` | 60 s | watchdog |
| `ServiceStartsPerHour` | 3 | watchdog |
| `StopPendingKill` | 10 min | watchdog |
| `MaintenanceFlagMaxAge` | 2 h | watchdog, sched |
| `SessionMaxAge` / `AdminFreshness` | 12 h / 30 min | web |
| `LoginFailDelay` | 1 s (global mutex) | web |
| `Argon2` | m = 64 MiB, t = 3, p = 2, salt 16 B, key 32 B | password |
| `CertValidity` | 10 years; ECDSA P-256 | web |
| `ClockCheckURL` | `https://storage.googleapis.com` (HEAD, `Date` header) | clockcheck |
| `ClockCheckURLFallback` | `https://www.googleapis.com` (HEAD, `Date` header; second HTTPS Date source, config-free constant, owner decision 2026-11-28) | clockcheck |
| `ClockCheckTimeout` | 10 s | clockcheck |
| `ClockSkewLimit` | 10 min | clockcheck |
| `ClockBehindSlack` | 5 min (offline: now < max(started_at) - 5 min = behind) | clockcheck |
| `ClockForwardOfflineLimit` | 8 days (offline: now > max(started_at) + 8 d = suspect for FY actions; also limit (b) of the plausibility check, 27 s6.1 step 6) | clockcheck |
| `ExtendFinalDays` | 7 | guard (decisions) |
| `SMTPTimeout` | 60 s per attempt | mail |
| `MailAttempts` / `MailBackoff` | 3 / 30 s, 2 min | mail |
| `HealthcheckTimeout` | 10 s | notify |
| `HTTPReadHeaderTimeout` / `HTTPWriteTimeout` | 10 s / 60 s | web |
| `SupportBundleDays` / `SupportBundleRunFolders` | 7 / 10 | support |
| `RestoreRoot` | `C:\Restored` | restore |
| `WholeDriveExcludes` | `/$RECYCLE.BIN/**`, `/System Volume Information/**`, `/pagefile.sys`, `/hiberfil.sys`, `/swapfile.sys`, `/DumpStack.log.tmp` | rclone |
| `G1IgnoreNames` | (case-insensitive) `system volume information`, `$recycle.bin`, `recycler`, `recycled`, `desktop.ini`, `thumbs.db`, `.aam_target_mounted`, `readme_fy.txt` (v1 list + placeholder) | source |
| `MaxDeleteText` | `--max-delete threshold reached` (v1 `_MAX_DELETE_MSG`, M0 spike 5a) | rclone |
| `LockedTexts` | `being used by another process`, `another process has locked a portion of the file` (Win32 32 / 33 message texts; SPK-02) | rclone |
| `MarkerName` | `.AAM_TARGET_MOUNTED` | target |
| `ReadmeFYName` | `README_FY.txt` | source |
| `EventSource` | `AamBackup` | winsys |
| `ServiceName` / `ServiceDisplay` | `AamBackup` / `AAM Backup` | setup |
| `ServiceAccount` | `.\AamBackupSvc` | setup |
| `TaskName` | `\AAM\Watchdog` | setup |
| `FirewallRule` | `AAM Dashboard (TCP <port>)`, `remoteip=localsubnet` | setup |

---

## s10. Files and paths

### s10.1 Path registry (`internal/paths`)

`Bin` = `C:\Program Files\AAM` (install dir; read-only for the service). `Root` = `C:\ProgramData\AAM`.

| Path | Owner (writer) | Format |
|---|---|---|
| `Bin\aam.exe`, `Bin\rclone.exe` | installer | binaries |
| `Bin\aam.exe.prev`, `Bin\rclone.exe.prev` | `install --upgrade` | previous binaries for `aam rollback` |
| `Bin\THIRD_PARTY_LICENSES.txt` | installer | text |
| `Root\config.toml` / `config.toml.bak` / `config.toml.tmp` | config.Save, setup | s8 |
| `Root\secrets.dpapi` | secrets | s10.5 |
| `Root\aam.db` (+ `-wal`, `-shm`) | store | s3 |
| `Root\aam.db.bak-YYYY-MM-DD` | maint (daily `VACUUM INTO`), keep `DBBackupsKept` | SQLite |
| `Root\aam.pre-NNN.db` | store (before migration NNN) | SQLite |
| `Root\aam.db.corrupt-YYYYMMDD-HHmmss` | store auto-restore (the bad file moved aside) | SQLite |
| `Root\run\backup.lock` | runner (flock; never deleted) | empty file |
| `Root\run\heartbeat` | sched tick | s10.3 |
| `Root\run\maintenance.flag` | setup (upgrade, rollback, uninstall) | s10.4 |
| `Root\run\watchdog_state.json` | watchdog | s10.6 |
| `Root\logs\aam-YYYY-MM-DD.jsonl` | applog (service + CLI) | s11.3 |
| `Root\logs\watchdog-YYYY-MM-DD.jsonl` | applog (watchdog process) | s11.3 |
| `Root\run_logs\...` | runlog | s11 |
| `Root\tls\server.crt`, `Root\tls\server.key` | web (first start) | PEM; key PKCS#8 EC; key ACL: SYSTEM + Administrators + service identity read |
| `Root\last_good_alerts.json` | notify (each valid config load) | s10.7 |
| `Root\support\aam-support-YYYYMMDD-HHmmss.zip` | support | zip |
| `RestoreRoot\YYYYMMDD-HHmmss\...` | restore | restored files |

ACLs (setup): `Root` - inheritance removed; Full: SYSTEM, Administrators; Modify: service identity.
`Bin` - default Program Files ACL (service identity read + execute). Source parent: service identity gets
"create folders / append data" on the parent folder only (this folder only, no inheritance) for FY folder creation (F34).

### s10.2 Marker file `.AAM_TARGET_MOUNTED` (target root; frozen)

```json
{"marker_id":"6f1c2c1e-3b7a-4d7e-9f3a-2f9d1d0a5b11","created":"2026-11-27T18:00:00+05:30","target":"cloud","app_version":"2.0.0"}
```
Required: `marker_id` (UUID v4). Optional: `created`, `target`, `app_version`. Readers ignore unknown fields.
A file that is not valid JSON or lacks a valid `marker_id` = `AAM-DST-13` (fail closed). Excluded from every
sync/copy/check/size/dry-run (s13). Written only by the runner (adopt) through `rclone copyto` (s13 row 8).

### s10.3 `run\heartbeat`

One JSON line, rewritten every tick: `{"at":"<ts>","pid":1234,"version":"2.0.0","boot_id":"<ts>"}`.
Watchdog age = now - `at` (falls back to file mtime if unparsable).

### s10.4 `run\maintenance.flag`

`{"purpose":"upgrade|rollback|uninstall","created_at":"<ts>","by":"<user>"}`. While it exists and
`created_at` (else mtime) is younger than `MaintenanceFlagMaxAge`: the tick enqueues nothing and the
watchdog does nothing. The service deletes it at the end of a successful startup (step 7). An older flag is ignored and logged.

### s10.5 `secrets.dpapi`

Machine-scope DPAPI blob (`CRYPTPROTECT_LOCAL_MACHINE | CRYPTPROTECT_UI_FORBIDDEN`) of UTF-8 JSON. (R3) A machine-scope blob can be decrypted by ANY local account that can read the file: DPAPI is not the access control, the **ACL on `secrets.dpapi`** is (it inherits the `Root` ACL: SYSTEM and Administrators Full, service identity Modify, nobody else). Test: a standard (non-admin) local user cannot open the file (s10.1 ACL test, M1):
`{"version":1,"smtp_password":"","gcs_key_json":"","nas_password":"","session_key":"<base64 32 bytes>"}`.
Names for `aam set-secret`: `smtp_password` (spaces stripped), `gcs_key_json` (from a file path; must parse
as a service-account JSON with `type=service_account`, `client_email`, `private_key`), `nas_password`.
`session_key` is generated by setup and on `set-secret --rotate-session-key`.
Unreadable or undecryptable file = `AAM-SYS-14` (fail closed).

### s10.6 `run\watchdog_state.json`

`{"starts":["<ts>",...],"fallback_sent":{"AAM-SYS-12":"<ts>"},"last_run":"<ts>","kills":["<ts>"]}`.
`starts` keeps the last hour only. Fallback mails repeat at most every `FailureRepeat`.

### s10.7 `last_good_alerts.json`

`{"written_at":"<ts>","firm_name":"..","smtp_host":"..","smtp_port":587,"smtp_username":"..","sender":"..","alerts":[..],"reports":[..],"public_url":"..","smtp_password_dpapi":"<base64 DPAPI machine blob>"}`.
Rewritten (atomically) after every successful config load by the service. Read only by the watchdog.

### s10.8 Setup answers file (Inno -> `aam install --answers <file>`)

UTF-8 JSON (R3: BOM-free) written by the installer into its own temp folder; `aam install` reads it, then overwrites it with
zeros and deletes it before doing anything else. Fields: `firm_name`, `source_mode`, `source_path`,
`gcs_key_path`, `bucket`, `prefix`, `nas_enabled`, `nas_path`, `nas_username`, `nas_password`,
`gmail_address`, `gmail_app_password`, `alerts`, `reports`, `admin_password`, `healthcheck_url`,
`service_account` (`""` = create `.\AamBackupSvc`; else `DOMAIN\user`), `service_account_password`
(only for an existing account), `cloud_schedule`, `nas_schedule`.

### s10.9 Session cookie (D7)

Name `aam_s`; attributes `Secure; HttpOnly; SameSite=Lax; Path=/`; no Max-Age (session cookie).
Value `v1.<role>.<issued_unix>.<admin_unix>.<fp>.<mac>`: role `admin`|`viewer`; `admin_unix` = last admin
password entry (0 for viewer); `fp` = hex of the first 8 bytes of SHA-256(`admin_hash` + "\n" + `viewer_hash`);
`mac` = base64url(HMAC-SHA256(session_key, everything before `.<mac>`)). Valid if MAC ok, `fp` matches the
current hashes and now - issued < `SessionMaxAge`. Admin actions also need now - admin_unix < `AdminFreshness`.

---

## s11. Run folder and logs

### s11.1 Run folder (frozen)

`Root\run_logs\<YYYY-MM-DD>\<HHmm>_<job>_<target>[_<fy>]_<id>\` (date and time = `started_at` IST;
non-target jobs: `<HHmm>_<job>_<id>`). Created when the row becomes RUNNING; path stored in `runs.run_dir`.

| File | Written by | Content |
|---|---|---|
| `run.jsonl` | runner | the run's own slog events (same fields as s11.3) |
| `commands.jsonl` | runlog | one line per external command (s11.2) |
| `<step>.rclone.jsonl` | rclone (`--log-file`) | rclone JSON log of that step |
| `<step>.stdout`, `<step>.stderr` | rclone exec | captured output (lsjson/cat/size JSON, early errors), capped at 64 MiB each |
| `diff.txt` | rclone check `--combined` | check result lines |
| `copied.txt` | runner | relative paths copied in this run (from INFO `Copied` lines), one per line, UTF-8 |
| `locked.txt` | runner | all locked relative paths (uncapped) |
| `marker.json` | runner (adopt write) | marker content copied to the target |

Step names (frozen): `version`, `probe`, `marker_read`, `marker_write`, `size`, `dryrun`, `transfer`, `check`, `audit`.
Retention: `PurgeOlderThan(run_logs, RetentionDays)` removes whole day folders older than 90 days.

### s11.2 `commands.jsonl` line

`{"time":"<ts>","step":"transfer","argv":["rclone.exe","sync",...],"env":["RCLONE_CONFIG_AAM_GCS_TYPE",...],"exit":0,"spawn_error":"","killed":"","limit_s":21600,"duration_ms":12345}`
`env` lists names only. Any argv element equal to a secret value is replaced by `<redacted>` (defence in depth;
secrets are never placed in argv by design).

### s11.3 App log (`logs\aam-YYYY-MM-DD.jsonl`, slog JSON)

Fields: `time`, `level` (`DEBUG|INFO|WARN|ERROR`), `msg`, `event`, and when known `run_id`, `job`, `target`,
`fy`, `phase`, `code`. Event names (not frozen): `service_start`, `service_stop`, `startup_step`, `tick`,
`enqueue`, `missed`, `superseded`, `run_start`, `phase`, `run_end`, `guard`, `decision`, `incident`,
`mail`, `healthcheck`, `eventlog`, `watchdog`, `config_saved`, `migration`, `db_restore`, `clock`,
`nas_wake`, `nas_connect`, `nas_shutdown`, `retention`, `panic`. Files older than `RetentionDays` are purged by maintenance.

---

## s12. Event Log (Application log, source `AamBackup`; frozen; 1..1000 per `EventCreate.exe` in spec 21)

| ID | Type | Meaning | Written by |
|---|---|---|---|
| 100 | Information | service started (version) | app |
| 101 | Information | service stopped | app |
| 102 | Error | service panic | winsys / app |
| 190 | Error | config invalid (message = first problem) | app, cli |
| 191 | Error | reader version refused (exit 6) | app |
| 192 | Error | DB unrecoverable after auto-restore failed (exit 7) (R3) | app |
| 200 | Information | run good (SUCCESS, VERIFIED, PENDING_BACKUP) | runner |
| 201 | Warning | attention (COPY_ONLY, LOCKED_FILES, PARTIAL, AUDIT_INCOMPLETE) | runner |
| 202 | Error | failed (FAILED, CHECK_FAILED, MISSED, ABANDONED, AUDIT_FAILED) | runner |
| 203 | Error | blocked (BLOCKED) | runner |
| 210 | Error | mail failed (code MAIL-01/02) | notify |
| 300 | Warning | watchdog action (start, kill, fallback mail) | watchdog |

Every ACTION notification also writes 202 or 203 (already covered by the run end); watchdog ACTIONs write 300.

---

## s13. rclone argv catalogue (normative; `internal/rclone/argv.go`)

### s13.1 Common groups

- `LOG(step)` = `--use-json-log --log-file <run_dir>\<step>.rclone.jsonl --log-level INFO`
- `STATS` = `--stats 1m --stats-log-level NOTICE`
- `NET` = `--retries 3 --retries-sleep 30s --low-level-retries 10 --timeout 5m --contimeout 60s`
- `TREE` = `--modify-window 2s --skip-links --exclude /.AAM_TARGET_MOUNTED` + (whole_drive) one `--exclude <p>` per `WholeDriveExcludes`
- `CLOUDX` = `--fast-list --checkers 8`
- `NASX` = `--ignore-case-sync --checkers 4` (R3: `--ignore-case` is a FILTER flag and does not change sync/check case handling; the sync/check flag is `--ignore-case-sync`. M0 confirms the exact name with `rclone help flags` and SPK-03 re-tests a case-only rename on a real SMB share. If the marker `--exclude` must also be case-insensitive on the NAS, M0 decides whether the filter flag `--ignore-case` is added as well)
- `<src(p)>` = `source.path` (whole_drive) or `source.path\<fy>`; `<root>` = Target.Root(); `<remote(p)>` = Target.Remote(p).
- Cloud root = `aam_gcs:<bucket>` + (`/<prefix>` if prefix not empty); NAS root = `nas.path`.
- NAS versions dir (`--backup-dir`): fy mode `<nas.path>\_versions\<YYYY-MM-DD_HHmm>_<fy>`; whole_drive
  `<parent of nas.path>\_versions\<YYYY-MM-DD_HHmm>` (stamp = `sync_started_at` IST) (F12).

### s13.2 Commands

| # | Step | argv after `rclone.exe` | Limit | Exit handling (owner) |
|---|---|---|---|---|
| 1 | `version` | `version` | 30 s | first line must equal `rclone v1.76.0`, else `AAM-TOOL-01` (rclone) |
| 2 | `probe` | `lsjson <root> --max-depth 1 --no-mimetype` + LOG + NET | `StepLimitProbe` | 0 = parse array (marker present? any other entry = root populated); 3 = root missing = empty; other = measurement failure (s18.5) |
| 3 | `marker_read` | `cat <root>/.AAM_TARGET_MOUNTED` + LOG + NET | `StepLimitMarker` | 0 = parse s10.2; 3 or "object not found" = missing; other = measurement failure |
| 4 | `size` | `size --json <remote(p)>` + LOG + NET + TREE (+ CLOUDX for cloud, NASX for nas) | `StepLimitSize` | 0 = `{"count":n,"bytes":b}`; 3 + verified marker = 0 (F17); other = measurement failure |
| 5 | `dryrun` | `sync <src(p)> <remote(p)> --dry-run --track-renames` + LOG + STATS + NET + TREE + (CLOUDX or NASX) | `StepLimitDryRun` | s18.6 |
| 6 | `transfer` SYNC cloud | `sync <src(p)> <remote(p)> --max-delete <N> --max-duration <S>s --cutoff-mode SOFT --check-first --transfers 4 --gcs-no-check-bucket --gcs-storage-class STANDARD --buffer-size 64M [--bwlimit <tt>]` + LOG + STATS + NET + TREE + CLOUDX | until `deadline_at` + `HardKillGrace` | classifier s5 |
| 7 | `transfer` COPY_ONLY cloud | as 6 with `copy` and without `--max-delete` | same | s5 |
| 8 | `transfer` SYNC nas | `sync <src(p)> <remote(p)> --max-delete <N> --max-duration <S>s --cutoff-mode SOFT --check-first --transfers 4 --track-renames --delete-after --create-empty-src-dirs --backup-dir <versions> [--bwlimit <tt>]` + LOG + STATS + NET + TREE + NASX | same | s5 |
| 9 | `transfer` COPY_ONLY nas | `copy <src(p)> <remote(p)> --max-duration <S>s --cutoff-mode SOFT --check-first --transfers 4 --create-empty-src-dirs --backup-dir <versions> [--bwlimit <tt>]` + LOG + STATS + NET + TREE + NASX | same | s5 |
| 10 | `check` cloud (daily) | `check <src(p)> <remote(p)> --one-way --size-only --combined <run_dir>\diff.txt` + LOG + STATS + NET + TREE + CLOUDX | `StepLimitCheck` | s18.9 |
| 11 | `check` nas (daily) | `check <src(p)> <remote(p)> --one-way --files-from-raw <run_dir>\copied.txt --combined <run_dir>\diff.txt` + LOG + STATS + NET + TREE + NASX | `StepLimitCheck` | s18.9 |
| 12 | `audit` cloud | `check <src(p)> <remote(p)> --combined <run_dir>\diff.txt [--one-way]` + LOG + STATS + NET + TREE + CLOUDX | remaining audit budget | s18.11 |
| 13 | `audit` nas | as 12 + NASX instead of CLOUDX | same | s18.11 |
| 14 | `marker_write` | `copyto <run_dir>\marker.json <MarkerPath(kind, root)>` [gcs only: `--gcs-no-check-bucket`; separator `/` for gcs, `\` for the NAS path; one function builds it] [ER-05] + LOG + NET | `StepLimitMarker` | 0 = written, then re-read with row 3 and compare id; other = FAILED `AAM-DST-12` (or transport fault) |
| 15 | restore | `copy <remote(p)>[/<folder>] <RestoreRoot>\<stamp>[\<folder>] --ignore-existing` + LOG + STATS + NET + TREE + (CLOUDX or NASX) | none (interactive) | exit 0 = done; else show the rclone error |

Never passed (decisions F21/F30/R15): `--error-on-no-transfer`, `--partial-suffix`, `--track-renames` on cloud
transfers (Copy+Delete trips `--max-delete`) or on any `copy`, `--backup-dir` on cloud, `--ignore-errors`, `--config` with a file path.
`--track-renames` IS passed to the cloud **dry-run** (row 5) so renames are counted as moves, not deletes [E-12].

### s13.3 Environment (cloud only)

`RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage`, `RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_CREDENTIALS=<gcs_key_json>`,
`RCLONE_CONFIG_AAM_GCS_BUCKET_POLICY_ONLY=true` (SPK-08 confirms names and whether bucket_policy_only is needed).
The child process environment = the service environment minus any `RCLONE_*` variables, plus these.
NAS: no env; the SMB session comes from `WNetAddConnection2W` in the service's logon session.

### s13.4 Parsed JSON log fields (v1.76.0, M0 spike step 6)

Line keys used: `time`, `level` (`debug|info|notice|warning|error|critical`), `msg`, `object`, `objectType`,
`size`, `source`, `stats`. Stats keys used: `bytes`, `checks`, `deletes`, `deletedDirs`, `errors`,
`fatalError`, `listed`, `renames`, `retryError`, `totalBytes`, `totalChecks`, `totalTransfers`, `transfers`,
`transferring`, `elapsedTime`. Progress tuple for the stall detector: (`bytes`, `checks`, `transfers`,
`deletes`, `renames`, `listed`).

### s13.5 Line classes (pure, `internal/rclone/lines.go`)

| Class | Rule |
|---|---|
| attempt marker | `msg` matches `^Attempt (\d+)/(\d+) (failed|succeeded)` |
| final attempt | the lines after the second-to-last attempt marker up to and including the last marker; the whole log if there is at most one marker |
| final-attempt error | level `error` or `critical` in the final attempt, excluding attempt markers |
| locked-file line | final-attempt error whose `msg` contains any `LockedTexts` (case-insensitive) and which has an `object` |
| copied line | level `info`, `msg` starts with `Copied (new)` or `Copied (replaced existing)`; path = `object` |
| planned delete (dry-run) | level `notice`, `msg` starts with `Skipped delete as --dry-run is set` (SPK-09) |
| planned move (dry-run) | level `notice`, `msg` starts with `Skipped move as --dry-run is set` (SPK-09) |
| planned copy (dry-run) | level `notice`, `msg` starts with `Skipped copy as --dry-run is set`; bytes from `size` |
| max-delete hit | any line whose `msg` contains `MaxDeleteText` |

---

## s14. HTTP routes (`internal/web`)

| Method + path | Role | Frozen | Behaviour |
|---|---|---|---|
| GET `/health` | none | yes | `{"service":"ok","heartbeat_age_s":N,"db":"ok|error"}`; 200 if heartbeat age < 5 min and DB ok, else 503 |
| GET `/` | viewer | no | 303 to `/status` |
| GET `/login`, POST `/login` | none | yes | password form; success sets cookie, 303 to `next` (same-origin path only) |
| POST `/logout` | viewer | no | clears cookie |
| GET `/status` | viewer | yes | hero per target + FY, 30-night strip, open decisions, running progress, banners; `<meta http-equiv="refresh" content="30">` |
| GET `/runs` | viewer | no | last 200 rows, filter by target |
| GET `/runs/{id}` | viewer | yes | run detail; refresh 15 s only while RUNNING/QUEUED |
| GET `/decisions` | viewer | yes | open decision prompts with numbers |
| POST `/decisions` | admin (fresh) | yes | form `kind`, `target`, `fy`, `from_run_id`, `run_now`; creates a decision (s3.3) |
| POST `/trigger/{job}` | admin (fresh) | yes | `job` = `backup` (form `target`) or `weekly_audit`; enqueues a manual occurrence; 409 if one is QUEUED/RUNNING for that (job, target) |
| GET `/settings`, POST `/settings` | admin (fresh) | no | edits s8 keys (risky keys refused with 409 while a heavy job runs) |
| POST `/settings/secret` | admin (fresh) | no | `name` + value (Gmail app password, NAS password, GCS key upload) |
| POST `/settings/password` | admin (fresh) | no | change admin or viewer password (ends all sessions) |
| POST `/settings/restart` | admin (fresh) | no | service restart (for `dashboard.listen`) via SCM |
| GET `/restore` | viewer | no | UNC paths of the NAS mirror and `_versions`; how to run "Restore from cloud" |
| GET `/reports`, GET `/reports/{kind}/{period}.{html|csv|pdf}` | viewer | no | report downloads |
| GET `/static/app.css` | none | no | the stylesheet |

No admin hash in settings: every route except `/health` and `/static/` renders the "not set up" page (fail closed).
Forms never auto-refresh. `http.CrossOriginProtection` wraps all non-GET routes. No HSTS header.

---

## s15. CLI (`aam.exe`)

| Verb | Flags | Needs elevation | Exit codes | Frozen |
|---|---|---|---|---|
| `install` | `--answers <file>`, `--upgrade`, `--quiet` | yes | 0 ok, 1 failed step, 3 not elevated | yes |
| `uninstall` | `--keep-data` (default true), `--purge` | yes | 0, 1, 3 | yes |
| `watchdog` | none | yes (runs as SYSTEM) | always 0 (errors are logged) | yes |
| `run` | `<job>` (`backup`, `weekly_audit`, `weekly_report`, `monthly_report`, `maintenance`), `--target cloud|nas` | yes | 0 enqueued or good, 1 not good or "already queued" (R3: a QUEUED/RUNNING row of that (job, target) exists; nothing is enqueued, message says so), 3 not elevated, 4 lock held (foreground, service stopped but lock busy) | yes |
| `doctor` | `--quick`, `--json` | yes (R3, ER-02) | 0 all pass, 1 a check failed, 3 not elevated | yes |
| `status` | `--busy`, `--json` | yes (R3, ER-02) | `--busy`: 10 busy (prints "busy until about HH:MM"), 0 idle, 1 cannot tell (installer treats as busy); otherwise 0, 3 not elevated | yes |
| `restore` | none (interactive) | yes (R3, ER-02) | 0, 1, 3 | no |
| `rollback` | none | yes | 0, 1, 3 | no |
| `set-secret` | `<name>` (s10.5), `--from-file <path>` (gcs_key_json), `--rotate-session-key`; value read hidden from the console | yes | 0, 1, 3 | no |
| `set-password` | `admin` or `viewer` (`--clear` for viewer) | yes | 0, 1, 3 | no |
| `decide` | `<kind>` `--target`, `--fy`, `--from-run <id>`, `--yes` | yes | 0, 1, 3 | no |
| `support-bundle` | `--out <dir>` | yes (R3, ER-02) | 0, 1, 3 | no |
| `mail-test` | `--samples` | yes (R3, ER-02) | 0 sent, 1 failed, 3 not elevated | no |
| `version` | none | no | 0 | no |

General: exit 2 = usage error; exit 3 = not elevated (every verb except `version` needs elevation because Root ACL is Administrators/SYSTEM only: `status`, `restore`, `doctor`, `support-bundle`, `mail-test` included; R3: the table cells above now say so) [ER-02]; exit 5 = config invalid; exit 6 = database newer than this binary (reader-version refusal) [ER-03]; the service process on a refused or unrecoverable database exits 6 (reader-version refusal, Event Log 191) or 7 (R3: database unrecoverable after auto-restore failed, Event Log 192; ER-03 follow-up: `26_app` needs its own code, 7). `run` while the service is running inserts manual
QUEUED rows (the service picks them up within one tick) and returns 0; while the service is stopped it takes
`backup.lock` and runs in the foreground.

Service exit codes (26_app, Stopped code; Event Log id in brackets): 5 config invalid (190); 6 database newer than this program, reader-version refusal (191); 7 database unrecoverable or migration failed (192); 8 goroutine panic (102); 9 restart request (`RestartExitCode`, 101).

---

## s16. fakerclone script format (`internal/testsupport/fakerclone`)

Selected by the testseams tool-path override `AAM_TOOL_RCLONE=<path to fakerclone.exe>`; script file in
env `AAM_FAKERCLONE_SCRIPT`; call log in env `AAM_FAKERCLONE_CALLS` (one JSON line per invocation:
`{"argv":[...],"env":[names]}`).
Script = JSON `{"rules":[Rule,...]}`; the first rule whose `cmd` equals argv[1] and whose `args_contain`
are all present (and whose `times` is not exhausted) applies. Rule fields:
`cmd`, `args_contain` ([]string), `times` (int, 0 = unlimited), `exit` (int), `stdout` (string),
`stderr` (string), `log` ([]object: JSON lines written to the `--log-file` path), `stats` (object:
`{"every_ms":n,"count":n,"bytes_step":n}` emits stats lines), `sleep_ms` (int), `hang` (bool: sleep until killed),
`write_files` ([{"path":"<dest-relative>","content":".."}] written under the destination argument when it
is a local path), `delete_files` ([]string), `golden` (string: a file under `testdata/rclone/v1.76.0/`
whose lines are written as the log).

---

## s17. Spike catalogue (UNVERIFIED facts that must be proven)

| ID | Question | Milestone | How | Spec that depends on it |
|---|---|---|---|---|
| SPK-01 | rclone v1.76.0 windows-amd64 zip SHA256 matches the published `SHA256SUMS` (recorded: `8B4FD273...A1DC`) | M0 | fetch the signed SHA256SUMS from the GitHub release assets | 09, tools/fetch-rclone |
| SPK-02 | locked file log text for Win32 error 33 (lock region) in addition to 32 | M0 | lock a byte range with `LockFileEx`, run copy | 10 s13.5 |
| SPK-03 | case-only rename on a **real SMB share** (Windows NAS) with `--ignore-case-sync --track-renames` (R3: not `--ignore-case`, a filter flag; confirm the name with `rclone help flags` at M0): mirror keeps the file, no `_versions` churn | **M3 acceptance** | VM share + trial box NAS share | 12, E2E |
| SPK-04 | rclone documented exit table vs observed 3 / 7 / 10 | M0 | read `rclone docs` for v1.76.0 | 10 |
| SPK-05 | whether a final stats line is written when the process is killed | M0 | kill during transfer | 10 stall |
| SPK-06 | `check --combined` symbols `-` (dest only) and `!` (error) | M0 | two-way check with dest-only file and an unreadable file | 13 |
| SPK-07 | `size --json` and `lsjson` on a missing GCS prefix: exit 3 or exit 0 with empty result | M0 (trial box, test bucket prefix) | real GCS test prefix | 11, s18.5 |
| SPK-08 | named-remote env `RCLONE_CONFIG_AAM_GCS_*` works with the service-account JSON in env; `bucket_policy_only` need; no config file read | M0 | trial box, test prefix | 11 |
| SPK-09 | dry-run JSON lines for delete, move (`--track-renames`), copy; whether stats `deletes`/`renames`/`totalBytes` are filled in a dry-run; `--backup-dir` variant | M0 | local + GCS test prefix | 09, 10 |
| SPK-10 | `--track-renames` together with `--backup-dir` and `--delete-after` on the NAS leg; whether moves count toward `--max-delete` | M0 (local), M3 (SMB) | local -> local, then SMB | 10, 12 |
| SPK-11 | rclone reads ACL-denied files with backup semantics **as `.\AamBackupSvc`** (R3: NOT proven; GO spike 9 ran as an administrator with v1.74.2. rclone does not enable `SeBackupPrivilege` itself, so the service calls `winsys.EnablePrivilege("SeBackupPrivilege")` (AdjustTokenPrivileges) before it spawns rclone and the child inherits the enabled privilege; this spike must pass as the service account) | M3 (mandatory, OD2) | trial box test folder with a DENY ACE | 20, 12 |
| SPK-12 | `--gcs-no-check-bucket` needed with `roles/storage.objectAdmin` on the bucket | M2 | test bucket | 11 |
| SPK-13 | restore of a GCS noncurrent version (rclone cannot list versions - GO spike); prove the Cloud Console path and write the runbook | M2 | test prefix | 23, runbook |
| SPK-14 | can `doctor` read bucket versioning/soft-delete with an objectAdmin key (needs `storage.buckets.get`; R3: expected NO, so doctor row 22 is an INFO "cannot verify with this key; check in the Cloud Console" and `cloud.BucketSettings` is not used) | M2 | test bucket | 19 |
| SPK-15 | browser memory of a self-signed cert exception (Chrome, Edge, Firefox) | M5 | manual | 17 |
| SPK-16 | Gmail: 535 reply text for a revoked app password; app password needs 2-step verification; Workspace policy | M1 | test Gmail account | 15 |
| SPK-17 | `check --files-from-raw` with `--ignore-case-sync` (R3) on a UNC path; paths in `copied.txt` must be relative to `<src(p)>` | M3 | SMB | 13 |
| SPK-18 | `shutdown /m \\<nas> /s /t 60 /f` as the service identity against a Windows NAS; 445 closes within 10 min | M3 (owner present; never this PC) | VM | 12 |
| SPK-19 | `HEAD https://storage.googleapis.com` `Date` header through a TLS-inspecting firewall | M2 | trial box | 27 |
| SPK-20 | `SendARP` from the elevated installer returns the NAS MAC; broadcast from NIC mask | M7 | VM | 20 |
| SPK-21 | gofrs/flock on Windows: lock held by a crashed process is released by the OS | M1 | kill -9 test | 07 |
| SPK-22 | maroto/v2 transitive gofpdf fork: licence, maintenance; vendoring works with `-mod=vendor` | M7 | | 16, 09 |
| SPK-23 | `--max-duration` + `--cutoff-mode SOFT` gives exit 10 and a final stats line | M0 | throttled copy | 10 |
| SPK-24 | stats lines keep coming every `--stats` interval when nothing progresses (owner states yes; prove on v1.76.0) | M0 | `--bwlimit 1` stall | 10 |
| SPK-25 | `rclone lsjson --max-depth 1` lists the marker file at the root and returns exit 3 for a missing NAS folder | M0 | local + UNC | 11, 12 |
| SPK-26 | `WNetAddConnection2W` session is inherited by the rclone child (same logon session) when the service runs as `.\AamBackupSvc` | M3 | VM | 12, 21 |
| SPK-27 | (R3) `--max-delete 0` on v1.76.0 means "no deletes allowed", not "unlimited" (G3 passes `--max-delete <N>` with N = 0 when the allowance is spent) | M0 | local sync with one planned delete | 09, 10 |
| SPK-28 | (R3) README write by `.\AamBackupSvc` inside an FY folder it created with only "create folders / append data" on the parent (s10.1 ACL) | M4 | trial box | 09 |
| SPK-29 | (R3) `shutdown /m \\<nas> /a` (abort) exit codes against a Windows and a non-Windows NAS, as the service identity (setup shutdown probe; formerly cited as SPK-27 in 20) | M3 (with SPK-18) | VM | 20 |
| SPK-30 | (R3) Start-menu restore shortcut with self-elevation (`RunElevated`) on Server 2016 (formerly cited as SPK-27 in 21 and 23) | M7 | VM | 21, 23 |
| SPK-31 | (R3) `GetDiskFreeSpaceExW` on a UNC path under an FSRM hard quota returns the quota-limited free bytes for the calling user (formerly SPK-27 in 07 P-05) | M3 | VM | 12, 07 |
| SPK-32 | (R3) `rclone help flags` lists `--ignore-case-sync`; with it a case-only rename on a local NTFS target and on SMB keeps one file (see SPK-03) | M0 | local | 10, 12 |

R3 note: the ids SPK-27 and SPK-28 were used in several specs for different questions; 03 s17 is the owner: SPK-27 = max-delete 0, SPK-28 = README write, SPK-29 = shutdown abort probe, SPK-30 = Start-menu elevation, SPK-31 = FSRM quota, SPK-32 = `--ignore-case-sync`. Specs 20, 21 and 23 must cite the new ids.

A spike result that differs from what this plan assumes is recorded in the session doc and Opus updates
`03` and the affected specs before dependent chunks start.

---

## s18. Cross-module rules (normative; specs implement, flows reference)

### s18.1 Occurrence identity
An occurrence = (`job`, `target`, `scheduled_for`). All rows of an occurrence share `scheduled_for` and
`deadline_at`. Retry rows (transport, after_crash, upgrade) keep the original `scheduled_for`. A manual
occurrence and a first-upload continuation use their enqueue time as `scheduled_for`.
(R3) **Occurrence good**: for each (occurrence, fy) take the NEWEST row (highest `id`); the occurrence is good when every such newest row is good (`IsGood`, RETIRED rows excluded). A FAILED or ABANDONED row healed by a later good retry row therefore counts as good. Healthcheck (s18.13) and NAS Finish (s18.14) use this definition.

### s18.2 Tick (every `TickInterval`)
1. Write heartbeat. If uptime < `StartupGrace` or a fresh `maintenance.flag` exists: stop here.
2. Expire OPEN `allow_deletes` decisions past `expires_at` (state EXPIRED). Release due incident holds (s18.10).
3. For each enabled (job, target) of the job table: `due = schedule.Latest(spec, now)`;
   `floor = max(installed_at, schedule_changed_at:<job>:<target>)`. If `due <= floor`: next.
4. If any row with (`job`, `target`, `scheduled_for = due`, `trigger = 'scheduled'`) exists, or `due <=` the newest `scheduled_for` of a scheduled row of this (job, target): next (recovery of an existing occurrence is the sweep's and retry's job) [ER-11]. `weekly_audit` is one job per enabled target (cloud, then nas) [ER-07]. The gap rule (step 5) applies only to `backup` and `weekly_audit`; light jobs write no MISSED rows [ER-11].
5. `last` = newest `scheduled_for` of a row with this (job, target) and `trigger=scheduled` (or floor if none).
   Count occurrences of the spec strictly between `max(last, floor)` and `due` that have no rows; if > 0 write
   ONE row `status=MISSED, status_reason=gap, scheduled_for=<oldest>, detail.missed_count=<n>` (fy `''`).
6. Supersede: QUEUED rows of this (job, target) with `trigger=scheduled` and older `scheduled_for` become
   `MISSED/superseded` (`detail.superseded_by`); QUEUED rows of this (job, target) with `trigger=retry` are
   deleted (they never ran; the new occurrence does the same work).
7. Compute the expected passes (s18.7) and write one QUEUED row per pass in ONE transaction
   (`trigger=scheduled`, `deadline_at` per s18.4). An empty pass set writes nothing (logged).
8. Wake the heavy or light worker.

### s18.3 Startup sweep (after `backup.lock` is acquired)
1. Read `maintenance.flag` purpose (before step 7 of startup deletes it).
2. Every RUNNING row -> ABANDONED, `status_reason = upgrade` if the flag purpose is `upgrade` **or `rollback`** (R3: a rollback stop is expected and never counts toward the crash-loop guard; E-19/G-19 accepted), else `crash`. A row ended by a service stop (`Killed=stop`, s5 row 2) is `stop`.
3. For every ABANDONED row that has no later row for the same (occurrence, fy):
   - count ABANDONED rows of that (occurrence, fy) with `status_reason = crash` (R3: only unexpected exits count; `upgrade` and `stop` do not);
   - if count >= `CrashLoopAbandons`: no new row; raise `AAM-RUN-05` (critical);
   - else if `deadline_at` is in the future (R3: report and maintenance rows have `deadline_at = scheduled_for + LightJobWindow`, so an ABANDONED `weekly_report`, `monthly_report` or `maintenance` row is retried once the same way; E-18 accepted): write a QUEUED `retry` row (reason `upgrade` if the ABANDONED reason
     is upgrade, else `after_crash`), same scheduled_for/deadline/fy/pass_order, `not_before` NULL;
   - else (budget gone): no row; the ABANDONED stands (its incident is not deferred).
   First-upload continuations follow the same rule (their deadline is their own session cap).
4. QUEUED rows stay QUEUED and are run in id order. They are never ABANDONED.

### s18.4 Budget
`deadline_at` = `scheduled_for` + `max_hours` of the target (`jobs.audit_max_hours` for the audit; `LightJobWindow` for report and maintenance rows (R3);
`FirstUploadSessionHours` when the target is in first-upload state at enqueue time). For manual occurrences
`scheduled_for` = enqueue time. Each pass gets `--max-duration` = `deadline_at - now` (whole seconds) at the
moment its transfer starts. A pass that reaches the head of the queue with `deadline_at - now <= 60 s`
ends `MISSED/budget` without running any phase. Hard kill at `deadline_at + HardKillGrace` (`Killed=deadline`).
A failed pass never stops the next pass of the same occurrence.

### s18.5 Guards phase (per pass; any missing measurement = FAILED, fail closed)
1. `probe` (s13 row 2) on the target root -> `MarkerPresent`, `RootEmpty` (no entries other than the marker).
   Exit 3 = root missing = (`MarkerPresent=false`, `RootEmpty=true`, `RootMissing=true`). Other non-zero: FAILED with the
   transport fault the classifier names: a fatal class (`AAM-CLD-03`, `-05`, `-06`, `-07`, `AAM-NAS-03`) reports its OWN code, not generic `AAM-DST-12`, and is never retried; a retryable transport fault reports it and writes the retry row; only an unclassified failure is `AAM-DST-12` (R3, 04 s29 E-22).
2. If `MarkerPresent`: `marker_read` -> `MarkerID` (invalid = FAILED `AAM-DST-13`).
3. Target guard (pure, `guard.TargetGuard`): destination resolves to this machine -> BLOCKED `AAM-DST-07`;
   an OPEN `adopt_target` decision exists -> execute it (`write` when the marker is missing, `read` when the
   ids differ) and treat the result as ADOPTED; marker missing + root empty (or missing, probe exit 3) + no adopted id
   + `first_run:<target>` set by setup -> ADOPTED by writing a new marker (H7), setting `adopted_marker_id` and
   `baseline_since` and clearing `first_run`; (R3) the same situation WITHOUT `first_run:<target>` (the folder name came
   from config and the target never had a baseline: a typo, a renamed share, a wrong bucket prefix) -> BLOCKED
   `AAM-DST-09`, the owner approves with `adopt_target write`, never a silent adopt; marker missing + root
   empty + adopted id exists -> BLOCKED `AAM-DST-09`; marker missing + root populated -> BLOCKED `AAM-DST-10`;
   marker id != adopted id -> BLOCKED `AAM-DST-08` (an install with no adopted id and a present marker adopts
   it: ADOPTED, `read`); ids equal -> PASS.
4. `size` on `<remote(p)>` -> `DestFiles` (exit 3 + PASS/ADOPTED marker = 0, F17). Other failure: FAILED
   (the fault the classifier names, fatal or retryable, else `AAM-DST-12`; R3 as step 1).
5. G1 (pure over the walk result): walk `<src(p)>` with `source.FirstRegularFile` (junctions skipped,
   `G1IgnoreNames` ignored). Missing source folder -> FAILED `AAM-SRC-01` (but see s18.6 step 1: current/next
   FY folders are created first when the parent exists, so the order inside the phase is: create-if-allowed,
   then walk); unlistable -> FAILED `AAM-SRC-02`. No file + `DestFiles > 0` -> BLOCKED `AAM-SRC-03`.
   No file + `DestFiles == 0` -> SUCCESS `nothing_to_do` (no transfer, no verify).
Order of evaluation inside `guards`: 1 probe, 2 marker, 3 target guard, 4 size, 5 G1. The first BLOCK/FAIL ends the pass.

### s18.6 Plan phase and G3
1. Folder creation [E-13] (executed at the **start of G1, inside the `guards` phase**, so G1 never fails on a
   folder we are allowed to create): if mode `fy`, the pass is current or next, `<src(p)>` is missing and
   `source.path` exists: create it + `README_FY.txt` (failure = FAILED `AAM-SRC-04`). Previous-FY folders are
   never created. A missing `source.path` = FAILED `AAM-SRC-01`. A just-created folder has no real file, so G1
   then gives `nothing_to_do` (empty destination) or BLOCKED (destination has files).
2. `dryrun` (s13 row 5). Measurement failure (FAILED `AAM-DEL-02`, retryable only if the transport classifier
   says so) when: exit != 0; any final-attempt error; stats errors > 0; or the count of planned-delete lines !=
   stats `deletes` when stats carries it (SPK-09).
3. Numbers: `raw` = planned delete lines; `moves` = planned move lines; `real` = `CountRealDeletes(raw lines, move lines)`
   = `raw` (rclone already pairs renames as moves because `--track-renames` is on the dry-run) [E-12];
   `uploads`, `bytes` = planned copy lines and their sizes.
4. `already` = sum of `files_deleted` of earlier rows of the same (occurrence, fy) (cumulative across retries, v1 XR-1).
5. `allowance` = `min(max_delete_files, max(min_delete_floor_files, floor((DestFiles + already) * percent / 100))) - already`, floored at 0.
6. `backstop` = deletes the real command will make beyond the measurement: cloud transfers do not track renames,
   so cloud `expected = real + moves`; NAS `expected = real`. `--max-delete N` = `allowance + (expected - real)` = `allowance + moves` (cloud) / `allowance` (NAS), so the real command can never delete more real files than G3 allowed [ER-01, DECIDED 2026-11-28 (OWNER_DECISIONS #1; final value after T-ER01)].
7. Mode: `real <= allowance` -> SYNC with N from step 6. Else, if an OPEN valid `allow_deletes` decision for
   (target, fy) has `remaining_cap = cap - sum(files_deleted of runs that used it) >= real`: SYNC with
   `--max-delete = remaining_cap + (moves if cloud)` [ER-01], `runs.decision_id` set. Else COPY_ONLY.
8. NAS only: free space via `FreeBytes` must be >= `bytes + MinFreeNASBytes`, else FAILED `AAM-DST-11`
   (unmeasurable: `AAM-NAS-05`).
9. Decision cap at click time (web): `cap = N + max(DecisionToleranceFloor, ceil(N * DecisionTolerancePercent / 100))`
   where N = `planned_real` of the newest COPY_ONLY row of (target, fy).

### s18.7 Expected passes and the previous-FY rule (OD1)
- `whole_drive`: one pass, fy `''`, order 0.
- `fy` (at enqueue time `now`, IST): current = `fy.Of(now)` (order 0); previous = `prev(current)` (order 1)
  only if its effective state for the target is `active`; next = `next(current)` (order 2) only if
  `now >= <overlap_activate_on>` in the current FY and `now <= 03-31 23:59:59` of the current FY.
- Effective previous-FY state = settings `fy_state:<t>:<fy>` if present, else: `retired` if
  `installed_at >= April 1 00:00 IST of the current FY` (R3: written on first use: `fy_state=retired`, `fy_retired_at=installed_at`, so the retired-FY watch (s18.11) and the dashboard see it; earlier text said "not written"), else `active` with `fy_active_since` = April 1 00:00 IST
  of the current FY and `final_deadline` = `<current FY start year>-<old_year_deadline>` (written on first use).
- On every good backup run (IsGood) of a previous-FY pass with `started_at >= fy_active_since`: state ->
  `retired`, `fy_retired_at` = now. No mail. Closes class `final` with RESOLVED if it was mailed.
- Maintenance (deadline action only when `clockAllows = AllowsDeadlineAction()` (27 s3): clock `OK`, or `UNVERIFIED` with the plausibility check passed and not forward-suspect; SKEWED, and UNVERIFIED that fails the check, give NO deadline action, fail closed [ER-11, EC-CLK-1 DECIDED 2026-11-28, OWNER_DECISIONS_2026-11-28.md decision 2]; creating the next-FY folder is harmless and may also run on UNVERIFIED when `AllowsFYActions()`, 04 s15 step 4): for each target and previous FY with state `active`, if today (IST date) >
  `final_deadline` and no qualifying good run: state -> `held`, raise `AAM-FY-01` (critical, once).
- `held` and `retired` give no pass row. Decisions `extend_final` / `retire_folder` per s3.3.
- A previous-FY source folder that is missing or empty gives G1 (BLOCKED or FAILED); never auto-retired (R13 rejected).
- The weekly audit uses the same pass set computed at its enqueue time.

### s18.8 RETIRED rows
`retire_folder` writes one row: `job=backup, target, fy, trigger=manual, scheduled_for=now, status=RETIRED,
status_reason=accepted|folder_retired, phase=''`. It satisfies nothing and is shown on the dashboard.

### s18.9 Verify phase (daily check)
Runs only when the transfer status is SUCCESS or LOCKED_FILES (F09). COPY_ONLY runs it too (rows 10/11 are
one-way). PARTIAL, BLOCKED, FAILED skip it (`detail.verify.skipped`).
- NAS: if `copied.txt` is empty and stats transfers == 0: skipped (`nothing_copied`). Empty `copied.txt` with
  transfers > 0 = CHECK_FAILED `could_not_check` (`AAM-CHK-02`).
- Check exit 0 = pass. Exit 1 with a parsable `diff.txt` = evaluate: entries `*` or `+` whose source mtime
  >= `sync_started_at` are excused (AF-12); entries whose path is in `locked.txt` are excused; any other
  entry -> CHECK_FAILED `differences` (`AAM-CHK-01`). Any other exit or unparsable diff = CHECK_FAILED
  `could_not_check` (`AAM-CHK-02`) - not retried.
- A verify failure replaces the transfer status with CHECK_FAILED (the transfer's own status is kept in
  `detail.verify.transfer_status`).

### s18.10 Deferral (F15)
When a terminal row raises an incident and a follow-up row exists (transport retry row, after_crash/upgrade
row, or for MISSED gap/superseded the newer occurrence's first row): the incident is recorded with
`held_until = (followup.not_before if set, else followup.enqueued_at + RetryAfter) + FollowupGrace`
(i.e. "the follow-up did not start within `RetryAfter` + 2 h")
and `followup_run_id`; no mail. Release: (a) the follow-up ends good -> the incident closes per s7.3; never
mailed, so no RESOLVED; (b) the follow-up ends non-good -> mail now (its own incident may also mail; the
held incident is closed with `close_note=superseded_by_followup` when the follow-up raised the same key);
(c) `now > held_until` and the follow-up has not started -> mail now; (d) the crash-loop guard trips -> mail now.
Deferral never applies to BLOCKED, COPY_ONLY, CHECK_FAILED, critical faults or non-retryable FAILED.

### s18.11 Weekly audit
Passes = the backup pass set for that target at enqueue time. One NAS wake for all NAS passes; Finish after
the last pass. Per pass: `audit` (s13 rows 12/13). (R3, E-05 accepted) The audit is TWO-WAY (no `--one-way`) only when the newest backup row of (target, fy) is good, has `mode=SYNC` and `detail.deletes_held = false` (the last run really applied deletes, so a destination-only file is a real difference); in every other case (no row, COPY_ONLY, deletes held, or a FAILED/ABANDONED/BLOCKED newest row) it passes `--one-way`. Verdict (pure `verify.DecideAudit`): exit 0 -> VERIFIED; exit 1 with parsable
diff and every difference's source mtime > `started_at` of the newest good run of (target, fy) ->
PENDING_BACKUP; transport fault or unparsable output -> AUDIT_INCOMPLETE (`AAM-AUD-02`); else AUDIT_FAILED
(`AAM-AUD-01`). Then the retired-FY watch: for each (target, fy) with state `retired`, the newest mtime under
`source.path\<fy>` > `fy_retired_at` -> WARNING `AAM-FY-02` (once).

### s18.12 Locked-files escalation (pure, `notify/locked.go`)
Input: the backup rows of (target, fy) with a terminal status other than MISSED/RETIRED, newest first, with
their `locked_paths`. A path P (compared case-insensitively) escalates when **(a)** P is in `locked_paths` of each
of the newest `LockedEscalationRuns` (7) rows, or **(b)** "never copied at all": P is in `locked_paths` of every
row with `started_at >= baseline_since:<target>` and there are at least 2 such rows. Raises ACTION `AAM-LCK-01`,
key `locked:<t>:<fy>:AAM-LCK-01:<first 12 hex of sha1(lower(P))>`, text "P has not been backed up for N days:
close the program that keeps it open before the backup time, or ask us about VSS". Closes when P is absent
from `locked_paths` of a later good row (`file_copied`). Paths beyond `LockedPathsCap` are evaluated from `locked.txt`.

### s18.13 Healthcheck (OD5)
If `notifications.healthcheck_url` is set: GET `<url>/start` when a backup occurrence's first row starts;
at the occurrence end GET `<url>` if the occurrence is good (s18.1: the newest row per (occurrence, fy) is good; R3, E-04/G-21 accepted), else `<url>/fail`. Timeout `HealthcheckTimeout`,
failures logged only.

### s18.14 NAS Finish (per occurrence, after its last pass row is terminal)
Only if `nas.shutdown_after_backup` and `nas_woken_by_us` is set and not older than `NasWokenMaxAge`, and the occurrence is good (s18.1: the newest row per (occurrence, fy) is good, so a blip healed by its retry still allows the shutdown; RETIRED excluded; R3) (F14). Run `shutdown /m \\<host> /s /t 60 /f /c "AAM Backup finished"`,
then poll 445 until closed or `ShutdownVerifyTimeout`. Verified: clear `nas_woken_by_us`, reset
`nas_shutdown_fail_nights=0`, close class `shutdown`. Not verified: increment the counter; when it reaches
`ShutdownFailNightsBeforeMail`, raise WARNING `AAM-NAS-06` once. A pending transport retry row of the
occurrence postpones Finish to after the retry.
