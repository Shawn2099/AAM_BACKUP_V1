# Review: anti-over-engineering razor on `GO_ARCHITECTURE_V3.md`

Reviewer role: adversarial. Date: 2026-11-27. Inputs: `GO_ARCHITECTURE_V3.md` (the draft), `DESIGN_DECISIONS.md` (owner baseline), `REF_LIB_HEALTH.md`, `REF_V1_FEATURE_INVENTORY.md`, `MARKET_COMPETITION_AND_RISKS.md`.

The yardstick: one accounting firm, one server, one NAS, one bucket, non-technical staff, and a person only when nothing else can be done safely. A piece stays only if a user would notice it is gone, or if removing it opens a concrete data-loss or ops hole.

Overall verdict: the draft is good. The big choices are right (one process, stdlib web, no scheduler library, rclone for both legs, date-derived FY). The fat sits in four places:
1. Internal ceremony: frozen internal interfaces, `Caps`, a `Store` interface, a `Renderer` interface, a config migration chain with no version 2, ULIDs, 16 frozen CLI verbs.
2. Duplicate mechanisms: seed as its own job kind, two G4/G5 code paths, two bad-config mailers, a session table where an HMAC cookie would do, a stall detector that watches the wrong signal.
3. Knobs nobody will turn: about 15 of the about 40 config keys.
4. Alert noise: repeated ACTION mails for COPY_ONLY (a safe state), and G3 counting folder renames as deletions on GCS.

The draft also has five holes where it is too thin and could lose data silently (§3). Two matter most. LOCKED_FILES counted as good forever means the Tally company file may never be backed up. And the G1 "allow cleanup" click can wipe a whole FY from the backup.

LOC figures below are rough estimates of production code plus its direct tests. They are not measurements.

---

## 1. Verdict table

KEEP = as drafted. SIMPLIFY = keep the user need, with less mechanism. DEFER = not before the named trigger. CUT = remove. **OWNER** = this conflicts with the baseline, so the owner decides.

### 1.1 Decisions D1-D14 and dependencies

| Item | Verdict | Reason |
|---|---|---|
| D1 one service + SYSTEM watchdog task | KEEP | This is the smallest topology that still alerts when the service is dead. |
| D2 no scheduler library, `Due` + 1-min tick | KEEP | One mechanism covers catch-up, clock jumps and missed runs. It is about 100 LOC and pure. |
| D3 plain-English schedule grammar | KEEP | About 40 lines, and users never see cron. |
| D4 rclone.exe for both legs | KEEP | One parser and one classifier. v1 already moved the LAN leg to rclone. |
| D5 modernc SQLite, hand-written queries, `user_version` | KEEP | About 25 queries do not justify codegen. |
| D5 "expand-then-contract across two releases" | SIMPLIFY | Keep "additive only within a major version" as a one-line convention. Drop the two-release contract procedure until a column actually needs dropping. |
| D6 stdlib dashboard, no JS, meta-refresh | KEEP | About 3 viewers. No toolchain. |
| D7 own `sessions` table | SIMPLIFY | Use a stateless HMAC cookie instead: `role|issued|admin_at|pw_fingerprint|mac` keyed by `session_key`. A password change still kills every session, because the fingerprint changes. There is no table, no purge and no lookup. |
| D8 slog daily JSONL + `retention.Purge` | KEEP | Stdlib only, and the same purge serves logs and run_logs. |
| D9 TOML, strict decode, atomic save | KEEP | |
| D9 `config.toml.bak.N` rotation | SIMPLIFY | Keep one `.bak` plus the `config_changes` row. N backups add nothing over the diff history. |
| D10 go-mail, 15-line retry loop | KEEP, Gmail SMTP only (owner decision) | Fixed to STARTTLS on 587 with an app password. The `smtp_security` auto branch goes. |
| D10 maroto PDF behind a `Renderer` interface | SIMPLIFY | Keep the PDF at M7 (baseline). Drop the interface: a `renderPDF(model)` function is the seam. Its transitive `gofpdf` fork is UNVERIFIED, so pin it and vendor it. |
| D11 x/sys/windows (svc, mgr, eventlog, DPAPI, Job Object, LSA) | KEEP | Native, upstream, and no wrapper is needed. |
| D12 gofrs/flock on `backup.lock` | KEEP | Tiny, ACTIVE, and released by the OS on a crash. It is needed only because `aam run` can run in the foreground while the service is stopped. |
| D13 Inno Setup + Go `internal/setup` | KEEP | Setup logic stays testable and in one language. |
| D14 Argon2id via x/crypto | KEEP | |
| D14 `x/time/rate` per-IP limiter | CUT | One global "1 failed login per second" mutex plus the cost of Argon2 is enough on a LAN. This removes a dependency and a per-IP map that needs cleanup. |
| Dependency count (7) | SIMPLIFY → 6 | Drop x/time. |

### 1.2 Topology, processes, workers

| Item | Verdict | Reason |
|---|---|---|
| heavy worker (one, holds lock) | KEEP | One transfer at a time is a data-safety invariant. |
| light worker (reports, maintenance) | KEEP | A 10-hour audit must not delay the Monday report. |
| HTTPS :8443, firewall LocalSubnet | KEEP | Avoids the IIS, SSRS and RD Web conflicts on 443. |
| rclone inside a Job Object (KILL_ON_JOB_CLOSE) | KEEP | No orphaned rclone after a crash. This is the v1 C4/tool_runner lesson. |
| `run\heartbeat` file written by tick | KEEP | The watchdog needs a liveness signal that does not touch the DB. |

### 1.3 Human-required events (§3)

| Item | Verdict | Reason |
|---|---|---|
| First-time setup wizard + `doctor` | KEEP | Credentials cannot be guessed. |
| G1 block, notify | KEEP | An unmounted drive must never mirror into a wipe. |
| **G1 "Yes, I emptied it: allow cleanup"** | **CUT** (under-engineered as drafted) | One admin click would delete the entire backup of that FY. For a firm under 8-year statutory retention, that is never the right answer. Replace it with **"Retire this folder: keep the backup, stop syncing it"**, which skips the pass and deletes nothing. See §3 risk 2. |
| G3 COPY_ONLY + one click "clean up on next run" | KEEP | Baseline. Ignoring it is safe. |
| G3 ACTION mail repeating every `repeat_hours` | SIMPLIFY | COPY_ONLY is a safe state, so a 12-hour ACTION repeat trains staff to ignore ACTION mails. Send one ACTION, then list it in the weekly report. Repeat only weekly. |
| G4 "This is the new destination" + G5 "Mark as backup target" | SIMPLIFY | Merge them into one action: **"Use this as the backup target"** (§1.6). |
| Self-heal-impossible failure mail + "Run now" | KEEP | |
| `aam restore` CLI | KEEP | GCS restore parity. NAS restores are Explorer copy-paste from the mirror or `_versions`. |
| "One email reply" approvals rejected | KEEP | Correct. A forwarded mail must never approve. |

### 1.4 Package layout and interfaces (§4, §5)

| Item | Verdict | Reason |
|---|---|---|
| Pure packages (status, plan, sched.Due, guard.Decide, verify, faults, report model) | KEEP | This is where the bugs are, and it is OS-independent table testing. |
| `clock` package + `Clock` interface | SIMPLIFY | Pure functions take `now time.Time` as a parameter. Only the tick loop calls `time.Now()`, and the testseams build overrides it. Fold the FY math into `plan`. |
| `retention` package (one function) | SIMPLIFY | One function in the maintenance code. A package for 20 lines is ceremony. |
| **"Frozen interfaces" rule for internal Go interfaces (§5 freeze rule)** | **CUT** | `internal/` interfaces in a single binary are not a compatibility surface. Refactoring them costs nothing for users. Freeze only what lives on disk or crosses a process boundary: DB schema, config keys, marker format, run-folder layout, Event Log IDs, the HTTP paths the livebox uses, and the CLI verbs the installer, task and livebox call. |
| `Target` interface (2 real implementations) | KEEP | gcs and smb are both real today. |
| `Target.Caps()` | CUT | A speculative seam: with two kinds, code can switch on `Kind()`. Add it when a third kind exists. |
| `Target.FreeBytes` returning -1 for GCS | KEEP | Needed for LA9 on the NAS. |
| `Store` interface | SIMPLIFY | A concrete `*store.DB`. The tests use real SQLite in a temp dir (§15), so the interface has no second implementation. |
| `Tool` interface | KEEP (optional) | fakerclone swaps the binary path, so the interface is not strictly needed. Keep it only if it costs one line. |
| `Notifier` + `Mailer` interfaces | SIMPLIFY (owner decision 2026-11-27) | Mail is Gmail SMTP only, through go-mail, and Graph/XOAUTH2 is deferred. That leaves Mailer with no second production implementation. Use a concrete `smtpMailer`; tests use the real SMTP sink. Keep a single `send(ctx, Mail) error` function as the only place mail leaves the process, which is the seam if Graph is ever needed. |

### 1.5 Jobs, scheduler, run lifecycle (§6)

| Item | Verdict | Reason |
|---|---|---|
| Jobs: backup cloud/nas, weekly_audit, reports, maintenance | KEEP | v1 defaults. |
| **`seed` as a separate job kind** | **SIMPLIFY** | Keep the user feature ("Start first upload now"), but drop the separate machinery. A seed is a normal `backup` on a target that has **no good run yet**. While that holds: (a) `max_hours` is not applied, (b) the target's `bwlimit` timetable applies, (c) the overdue check says "first upload in progress" instead of alerting, and (d) the first good run sends the "baseline ready" INFO mail. Setup writes the marker on an empty target. rclone already skips files that are there, so resume is free. This drops the job kind, the `seed` trigger, the "Resume seed" button, the drain refusal, `seed.bwlimit` and the seed overdue special case. |
| `maintenance` daily: retention, FY activation, daily DB `VACUUM INTO` backup | KEEP | |
| `maintenance`: "version purge kick-off" | CUT (from maintenance) | The `_versions` purge needs the NAS awake. It already runs in NAS `post`. Listing it twice invites two implementations. |
| `maintenance`: "VACUUM if freelist large" | CUT | The DB holds thousands of rows, not millions. Retention keeps it small. |
| Phase machine prepare→guards→plan→transfer→verify→post | KEEP | The phase written before it acts is the crash-truth mechanism. |
| `prepare`: `rclone lsjson --max-depth 1` probe | CUT | `rclone size` in `guards` already proves auth and reachability, and its failure gets the same transport classification. That is one full rclone call fewer per pass. |
| `prepare`: rclone version = pinned | KEEP | Log parsing is only proven for one version. |
| `prepare`: sweep `*.aam-partial` on the NAS | CUT | It walks the whole NAS tree every night. Partial leftovers are extras on the destination, so the next `sync` removes them (they go into `_versions` and are purged after 90 days). At most `transfers` files are involved, which is far below the G3 floor of 20. Keep the custom `--partial-suffix` only if it is free. |
| `plan`: `sync --dry-run` for G3 + NAS free space | KEEP | Both G3 and LA9 need it. |
| Decision consumed in the transaction that starts `transfer`, restored to OPEN on transport failure | SIMPLIFY | Mark the decision USED only when a SYNC run that used it **ends good**. Every run is already capped by `--max-delete expected` and the TTL, so a crash or retry cannot exceed what the admin approved. This removes the cross-phase transaction and the restore-to-open path, which is the trickiest test in the guard area. |
| Automatic transport retry once after 30 min | KEEP | Covers a NAS reboot or a router blip that rclone's own `--retries 3` (30 s apart) cannot ride out. |
| `trigger` enum with 6 values | SIMPLIFY | Use `scheduled|manual|retry`. "catchup" is derived (`started_at - scheduled_for > 5 min`), "retry_after_crash" is `retry` with a reason, and "seed" goes away (above). |
| MISSED row (one per gap) | KEEP | Owner rule: the DB shows the truth. |
| Crash-loop guard (second ABANDONED → stop + alert) | KEEP | Cheap, and it prevents a nightly crash loop. |
| Duration ceiling `--max-duration` + hard deadline | KEEP | |
| Abandoned sweep by `boot_id`/`pid` | SIMPLIFY | At startup the service takes `backup.lock`. If it gets it, every RUNNING or QUEUED row is dead by definition. Keep `boot_id` as a diagnostic column, not as logic. |
| Startup: on invalid config the **service** mails via `last_good_alerts.json` | CUT (from the service) | SCM recovery restarts the service at 1, 5 and 15 min, and each start would mail with a cooldown held in memory. Let the service write Event Log 1900 and exit. The **watchdog** is the only fallback mailer, and its cooldown is persisted. That is one sender instead of two. |
| Stop: rclone gets about 20 s, then Job Object close | KEEP | |

### 1.6 Classification, guards, passes, flags (§6.5, §7)

| Item | Verdict | Reason |
|---|---|---|
| Classifier table, golden-tested | KEEP | This is the core truth function. |
| Row "exit 9 → NO_CHANGES" | CUT | rclone returns exit 9 only with `--error-on-no-transfer`, which §7.3 does not pass. The row is dead code that someone will "fix" later. |
| **Row "exit 7 → BLOCKED (G3 backstop)"** | **FIX** (under-engineered) | Exit 7 also means fatal errors such as a suspended account or a quota problem. BLOCKED requires the max-delete message in the log; any other exit 7 is FAILED (auth or quota fault). |
| LOCKED_FILES only for Win32 32/33 | KEEP, see §3 risk 1 | |
| SUSPECT folded into FAILED/`unproven` | KEEP | |
| Stall detector "no stats line for 30 min" | SIMPLIFY | rclone prints a stats line every minute even when nothing moves, so the rule only catches a frozen process. Use "bytes + checks + transfers unchanged across 30 consecutive stats lines" as a constant. It is the same amount of code and catches the real stall. |
| FY passes: current / next / previous + DB predicate | KEEP | Baseline. |
| Previous-FY pass when the source folder is gone or empty after the cut-off | **ADD** (under-engineered) | As drafted, G1 BLOCKS every night and the retirement predicate (a good pass after the cut-off) can never be met, so it blocks forever. Rule: previous FY + today > `old_year_until` + source missing or empty → retire automatically (pass SKIPPED, backup untouched, one INFO). Before the cut-off it stays BLOCKED. |
| Marker at the target root, for both kinds | KEEP | |
| G1 | KEEP | |
| **G4 and G5 as two guards with a per-(target,FY) baseline from the last good row** | **SIMPLIFY** | Merge them into one **target guard**. Setup writes the marker with a UUID, and the UUID is stored as `expected_marker_id` in the DB `settings` table, keyed by target. Rule: loopback/local host → BLOCK NAS-07. Marker missing + empty destination → BLOCK NAS-09. Marker missing + populated destination → BLOCK NAS-10. Marker id ≠ expected → BLOCK NAS-08. The single admin action "Use this as the backup target" writes or reads the marker and stores the id. This drops per-FY baselines (the marker is per root anyway), the `target_id` dependence on retained run rows, and one decision kind. The fault codes are unchanged. |
| G3 formula | KEEP | v1 parity. |
| **G3 counting renames as deletions (GCS has no `--track-renames`)** | **ADD** (noise risk) | An accountant renames `Client X` to `Client X (closed)` with 2,000 files. GCS sees 2,000 deletes, so COPY_ONLY plus an ACTION mail follow. This will be the most common human interruption. Make G3 rename-aware: a planned delete that pairs with a planned upload of the same size and modtime (any path) is not counted. It is a pure function of about 40 LOC. Ransomware-encrypted files change size and mtime, so they still count. |
| Decisions table, 3 kinds | SIMPLIFY → 2 kinds | `allow_deletes` and `adopt_target`. The G1 override is cut (above). |
| Transfer flags fixed in code | KEEP | |
| `--track-renames` on NAS sync | KEEP | v1 behaviour (AF-2/3), and it keeps NAS G3 numbers low on renames. |
| GCS: native versioning + lifecycle | KEEP, see §3 risk 3 | |
| Daily check cloud (size-only) / NAS (delta MD5) | KEEP | Baseline. |
| AF-12 | KEEP | It prevents false VERIFY_FAILED on files edited during the run. |
| Weekly audit, 4 verdicts, `--one-way` after COPY_ONLY | KEEP | Baseline. |

### 1.7 Notifications and watchdog (§7.5, §7.6)

| Item | Verdict | Reason |
|---|---|---|
| Single path, incidents table, cooldown, escalation | KEEP | This is the dedup core. |
| 6 event kinds (CRITICAL/ACTION/WARNING/RESOLVED/REPORT/INFO) | SIMPLIFY → 5 | Merge CRITICAL into ACTION. Both mean "a person must act", and staff cannot tell the difference. Rank: WARNING < ACTION. |
| RESOLVED threaded with `In-Reply-To` | KEEP | Removes "is it still broken?" questions. One column. |
| Two recipient lists with fallback | KEEP | v1. |
| 4-part fault template + dashboard link | KEEP | |
| **Run-log zip attachments + 552/554 resend ladder** | **CUT** | A non-technical partner cannot read `.jsonl`. The dashboard has the run folder, and `aam support-bundle` is for the owner. Alert mails carry no attachments. Reports attach only CSV/PDF, which are small. This drops `attach_max_kb`, the ladder and its SMTP-sink tests. |
| SMTP retry 3× on 4xx/network, 5xx permanent | KEEP | |
| Event Log for ACTION | KEEP | RMM visibility when mail is broken (C1). |
| Event Log 2000 "run good" every night | KEEP | Cheap, and lets RMM confirm runs. |
| `last_good_alerts.json` | KEEP | The only way to alert when config or DB are broken. |
| `healthcheck_url` provision | KEEP, and turn it ON (Q7) | The only defence against "server off, nobody notices". Ten lines. |
| Watchdog 1: SCM STOPPED → start (max 3/h); STOP_PENDING > 10 min → kill | KEEP | |
| Watchdog 2: heartbeat stale, two branches (lock held / not held, `max_hours + 1 h`) | SIMPLIFY | The tick goroutine never waits on the heavy worker, so a stale heartbeat means the whole process is wedged, whatever the lock state. One rule: stale > 30 min → kill, then WARNING. The in-process deadline already handles long runs. |
| Watchdog 3: overdue | KEEP | |
| Watchdog 4: readiness (free space, DPAPI decrypt as SYSTEM) every 10 min | CUT | `prepare` checks both before every run and fails with a fault code. Running them every 10 minutes adds a second alert source for the same fault. `doctor` covers them on demand. |
| Watchdog 5: fallback mail via `last_good_alerts.json` | KEEP | |

### 1.8 Config keys (§8)

| Key group | Verdict | Reason |
|---|---|---|
| `schema_version`, `firm_name` | KEEP | |
| `source.mode`, `source.path` | KEEP | |
| `fy.overlap_activate_on`, `fy.old_year_until` | KEEP | |
| `[[target]]` list + user-chosen `id` | SIMPLIFY | Use `[cloud]` and `[nas]` tables. Validation already allows only 1 gcs + ≤1 smb, so the list and the "never reuse an id" footgun buy nothing today. Internal ids are the fixed strings `cloud`/`nas`. A second NAS later is a config v2 migration, written when it is needed. |
| `bucket`, `prefix`, nas `path` | KEEP | |
| nas `username` with `""` = service identity | SIMPLIFY | Make it required and always a dedicated NAS user (Q6). One code path. |
| per-target `schedule`, `max_hours` | KEEP | |
| `transfers`, `checkers` | CUT → constants (4/8 cloud, 4/4 NAS) | Nobody at a CA firm will tune these. Support can change a constant in a release. |
| `bwlimit` per target | KEEP, as an rclone **timetable** string | Office internet is still busy at 18:00. It also replaces `seed.bwlimit`. |
| `[seed] bwlimit` | CUT | Merged into the target `bwlimit` timetable. |
| `versions_retention_days` | KEEP | The owner may want 180 days on a big NAS. |
| `min_free_gb` | CUT → constant 5 | |
| `wol.enabled`, `mac`, `broadcast` | KEEP | |
| `wol.wake_timeout_s`, `stability_wait_s` | CUT → constants 900 / 90 | They are generous already. rclone's low-level retries absorb a slow SMB start. |
| `shutdown.after_backup` | KEEP | |
| `shutdown.only_if_woken` | CUT → always true | Never power off a NAS that someone else turned on. No one wants the other behaviour. |
| `shutdown.delay_s` | CUT → constant | |
| `guards.max_delete_files`, `max_delete_percent`, `min_delete_floor_files` | KEEP | v1 parity, and the owner tunes them. |
| `guards.allow_deletes_ttl_hours` | CUT → constant 48 h | 48 rather than 24 lets one missed night pass without a re-click. |
| `jobs.weekly_audit` schedule, `audit_max_hours` | KEEP | |
| `jobs.weekly_report`, `monthly_report`, `maintenance` schedules | CUT → constants | Nobody moves the Monday 08:00 mail. The on/off booleans stay. |
| `jobs.retry_after_minutes`, `stall_minutes` | CUT → constants 30 / 30 | |
| `notifications.smtp_*`, `sender`, `alerts`, `reports`, `weekly_report`, `monthly_report`, `healthcheck_url` | KEEP | |
| `notifications.repeat_hours` | CUT → constant 12 | Add it back on the first complaint. |
| `notifications.attach_max_kb` | CUT | No attachments on alerts. |
| `dashboard.listen`, `public_url` | KEEP | |
| `dashboard.session_hours`, `admin_session_minutes` | CUT → constants 12 h / 30 min | |
| `maintenance.retention_days` | CUT → constant 90 | It has a minimum anyway. Never purge the newest good row per (target, FY), see §1.9. |
| `maintenance.overdue_grace_hours` | CUT → constant 2 | |
| Net result | about 40 → about 25 keys | Each removed key also removes its bound, its settings-page field, its help text and its edge tests. |

### 1.9 Persistence, versioning, upgrade (§10)

| Item | Verdict | Reason |
|---|---|---|
| `runs` table | KEEP | |
| `runs.id` ULID-like custom generator | CUT → `INTEGER PRIMARY KEY` | `started_at` already sorts rows by time. The run folder uses the zero-padded integer. |
| `runs.target_id` | CUT | Covered by the merged target guard (marker id in `settings`). |
| `decisions` | KEEP (2 kinds) | |
| `incidents`, `notifications` | KEEP | |
| `sessions` table | CUT | HMAC cookie (D7). |
| `settings`, `config_changes` | KEEP | |
| Retention purge of `runs` older than 90 days | SIMPLIFY | Never purge the newest good row per (target, FY). The previous-FY predicate and data-age display depend on it. |
| Pre-migration `VACUUM INTO` + refuse a newer `user_version` | KEEP | Cheap rollback safety. The draft's wording "N+1 refuses greater than N+1" should simply say "refuse any `user_version` newer than this binary". |
| Daily `VACUUM INTO` backup, 7 kept | KEEP | |
| **DB corrupt → service refuses to start, operator restores by hand** | **SIMPLIFY** (under-engineered) | Once G4 no longer depends on run history, the DB is not safety-critical. On a failed `quick_check`, set the bad file aside, restore the newest daily backup automatically, send a WARNING and continue. Only if no backup opens: fail closed + ACTION. That is a human only when absolutely required. |
| `config.Migrate` chain + `deprecated` list | DEFER | No schema_version 2 exists. Refuse any version other than 1 and write the first migration when v2 ships. |
| Unknown key "did you mean" hint | CUT | Gold plating. The error names the key and its line. |
| `aam drain --timeout 6h` | CUT | §6.4 already says a kill is a power cut: the row ends ABANDONED and re-runs once. The installer checks `aam status --busy` and asks "a backup is running: wait or stop it?". That is a 10-line prompt instead of a drain protocol. |
| `.prev` swap + `aam rollback` | KEEP | About 20 lines, and it saves an RDP session. |
| Auto-rollback when `doctor --quick` fails after an upgrade | CUT | `doctor` fails for environmental reasons (NAS asleep, SMTP blip), which would roll back a good binary. Show the result and let the operator run `aam rollback`. |
| rclone updated only by our installer | KEEP | |

### 1.10 Observability and security (§11, §12)

| Item | Verdict | Reason |
|---|---|---|
| App log fields, run folder, `commands.jsonl` | KEEP | |
| Zip run files over 1 MB after the run | DEFER | Retention bounds disk use. Zip only inside `support-bundle`. |
| Event Log ID set | KEEP | |
| Dashboard hero, 30-night strip, decisions, progress, mail failures | KEEP | Every item answers "am I protected?" |
| `/health` | KEEP | |
| `aam support-bundle` | KEEP | |
| Dedicated service account `.\AamBackupSvc` + `LsaAddAccountRights` + ACL Modify + PasswordNeverExpires + "existing account" wizard path | **OWNER: SIMPLIFY candidate** | Running as **LocalSystem** removes account creation, the password lifecycle, rights grants and the read-access spike. SYSTEM holds SeBackupPrivilege, has the default ACL on most volumes and decrypts machine DPAPI. The NAS still uses explicit creds through WNet. Estimated saving is about 300 LOC plus one field-failure class (rights or password broken at 01:00). The cost is that a dashboard RCE becomes SYSTEM (Go net/http is memory-safe, and it is LAN-only). The baseline lists the service account as a must-have, so this is the owner's call. If it is kept, the M3 spike is mandatory, because the icacls fallback would rewrite ACLs on client data. |
| ACL lock-down of ProgramData | KEEP | |
| DPAPI machine scope, key only in env | KEEP | |
| Local CA + server cert + `ca.cer` export | **CUT** (owner decision 2026-11-27) | Use one self-signed leaf instead (SAN = server name + IPs), 10-year validity, generated by the service on first start. Users click Advanced > Continue once. No CA, no import, no GPO. Nobody trusts the cert, so its lifetime and chain do not matter. |
| Cert renewal as a `maintenance` job | CUT | A 10-year leaf needs no renewal. At start, regenerate it only if it is missing, unreadable or past expiry. Do **not** regenerate on an IP or SAN change: a new cert would make every browser warn again, and an SAN mismatch is just the same warning. |
| Two passwords, Argon2id, Secure/HttpOnly/Lax, admin freshness 30 min | KEEP | Baseline. |
| `CrossOriginProtection` + SameSite | KEEP | |
| Per-IP rate limit + lockout email after 20 failures/h | SIMPLIFY | One global failed-login delay. The lockout email is DEFERRED: it is noise on a LAN with three users. |
| `-tags testseams` | KEEP | The release binary cannot be steered by env vars. |
| Authenticode + timestamp + WDSI + opt-in Defender exclusions | KEEP | `OFNRclone` quarantine is a real field risk (MARKET §3.1). |
| govulncheck, licences file | KEEP | |

### 1.11 Status taxonomy (§13.1)

| Status | Verdict | Reason |
|---|---|---|
| QUEUED, RUNNING, SUCCESS, PARTIAL, FAILED, BLOCKED, COPY_ONLY, LOCKED_FILES, MISSED, ABANDONED | KEEP | Each maps to a different user meaning. |
| NO_CHANGES | CUT as a status | Show it from `files_transferred = deleted = 0` on SUCCESS. It is one label branch, not an enum value that every reader must handle. |
| SKIPPED (target disabled) | CUT | A disabled target writes no row. Keep SKIPPED only for the automatic previous-FY retirement (§1.6). If it stays for that, rename it RETIRED. |
| VERIFY_FAILED (backup) vs VERIFICATION_FAILED (audit) | SIMPLIFY | Rename them to `CHECK_FAILED` (daily check) and `AUDIT_FAILED` (weekly audit). Two near-identical names will be confused in code, mail and SQL. |
| VERIFIED, PENDING_BACKUP, AUDIT_INCOMPLETE | KEEP | Baseline verdicts. |

### 1.12 Frozen list, deferred list (§13)

| Item | Verdict | Reason |
|---|---|---|
| Freeze: tables/columns, config key names, marker format, run-folder layout, status enum, Event Log IDs | KEEP | These are on disk or cross a process boundary. |
| Freeze: "the interfaces in §5", "the event names" | CUT | They are internal (§1.4). |
| Freeze: 16 CLI verbs | SIMPLIFY | Freeze only `install`, `uninstall`, `watchdog`, `run`, `doctor`, `status` (used by the installer, task and livebox). The rest are free to change. |
| Deferred table | KEEP | It is a list of triggers and builds nothing now. Check that no code is written for any row before its trigger (for example `[[target]]` and `Caps`). |

### 1.13 Tests and milestones (§15, §16)

| Item | Verdict | Reason |
|---|---|---|
| Table tests for pure packages, 3-year calendar, `Due` property test, golden rclone logs, real rclone local→local | KEEP | High value and fast. |
| Fuzz `config.Load` | DEFER | The config is admin-written and strictly decoded. Low yield. |
| Fuzz JSON log parser | KEEP (cheap) | rclone output is the one untrusted-shape input. |
| Windows VM integration suite | KEEP, scoped to `winapi` + `setup` | |
| `httptest` route × role | KEEP | |
| Opus matrix + mutation checks per milestone | KEEP | Owner-binding process. |
| M0-M7 order | KEEP, with moves | `healthcheck_url` moves to M1 (10 lines, closes the server-down hole). A GCS noncurrent-version restore proof moves to M2 (§3 risk 3). Seed becomes "first upload behaviour" inside M3. |

---

## 2. Top 10 highest-value cuts

| # | Cut | What disappears | Estimated saving |
|---|---|---|---|
| 1 | Seed folded into "backup on a target with no good run yet" | job kind, trigger, resume button, drain refusal, `seed.bwlimit`, the overdue special case, and its scenario tests | ~250-350 LOC |
| 2 | G4+G5 merged into one marker guard, id stored at adoption | per-(target,FY) baselines, `runs.target_id`, one decision kind, two Decide branches, and the DB as a safety dependency | ~150-200 LOC, and auto DB restore becomes possible |
| 3 | About 15 config keys become constants, plus no Migrate chain, no "did you mean", one `.bak` | bounds, settings fields, help text, edge tests, the migration framework | ~200-300 LOC |
| 4 | Service account → LocalSystem (**OWNER**) | account creation, password, LSA rights, ACL grants, the "existing account" branch, the backup-semantics spike | ~300 LOC plus one field-failure class |
| 5 | Decision consumed on good completion instead of transactionally at transfer start, with restore-on-failure | cross-phase transaction, restore path, the hardest guard tests | ~60 LOC plus 6-10 tricky tests |
| 6 | Drain protocol + auto-rollback on doctor | `drain` verb, enqueue stop, timeout logic, failure-restore path in the installer | ~150 LOC |
| 7 | Alert attachments + 552/554 ladder + log zipping | ladder, `attach_max_kb`, zip step, SMTP-sink ladder tests | ~120-150 LOC |
| 8 | Internal interface freeze + `Caps` + `Store`/`Renderer`/`Clock`/`Mailer` interfaces + 3 tiny packages + local CA, cert export and renewal (owner: one self-signed cert) | ceremony, mocks, a review burden on every refactor, the CA code | ~200 LOC plus ongoing friction |
| 9 | `sessions` table → HMAC cookie; per-IP limiter + lockout mail + `x/time` → global delay | one table, purge, lookup, one dependency | ~100 LOC, one dependency |
| 10 | Duplicate alert sources: watchdog readiness checks, the service-side bad-config mailer, the 12-hour COPY_ONLY ACTION repeats | two mail senders for the same faults, and most of the expected noise | ~100 LOC, and fewer emails nobody acts on |

Smaller cuts, about 150 LOC combined: the `.aam-partial` sweep (and its nightly full NAS walk), the `lsjson` probe, the exit-9 row, ULIDs, VACUUM-if-freelist, the NO_CHANGES and SKIPPED statuses, the `trigger` enum (6 values → 3), the boot_id sweep logic, and the cert-renewal job.

Total: about **1,500-1,900 LOC** of production plus test code, and about 15 config keys, 1 table, 1 dependency, 1 job kind and 1 decision kind.

---

## 3. Top 5 under-engineered risks

1. **LOCKED_FILES counted as good forever: silent loss of the most important file.** Tally, Busy SQL or a `.pst` open every night means that file is **never** backed up. The status stays amber-but-good, data age stays green, and the one locked-file mail is deduplicated away. This hits exactly the files an accounting firm cannot lose. Fix: track consecutive-nights-locked per path (the paths are already in `detail_json`). When any path has been locked on 7 consecutive runs, or has no good copy at all, raise ACTION `locked:<target>:<hash(path)>` with the text "X has not been backed up for N days: close Tally before 18:00 or ask us about VSS". It closes automatically when the file copies. About 50 LOC, pure.
2. **The G1 "allow cleanup" click can delete an entire FY's backup, and a moved previous-FY folder blocks forever.** `expected = dest count` lets one admin click mirror an empty source into the backup. On GCS, lifecycle keeps about 2 versions, and on the NAS `_versions` is purged after 90 days. The 8-year statutory retention is gone after one click and 90 days. Also, a previous-FY folder moved off the server after the cut-off gives a nightly BLOCK that can never clear. Fix: no deletion override for G1. Offer "Retire this folder (keep the backup)". Previous FY after the cut-off with a missing source retires automatically (§1.6).
3. **GCS ransomware recovery is unproven.** The only GCS protection is noncurrent versions, and the draft marks rclone's ability to list or restore them as UNVERIFIED. The key in the draft has rights that can delete versions. Fix before M2 ends: (a) prove a noncurrent-version restore on a test prefix, through rclone if it can or else through the Cloud Console, and write it into the runbook; (b) grant the key `roles/storage.objectAdmin` on the bucket only, never `storage.admin` (it then cannot change versioning, lifecycle or soft-delete settings); (c) `doctor` reports whether bucket soft-delete is enabled. GCS buckets get a 7-day soft-delete default, but whether that applies to this bucket is UNVERIFIED and must be checked. This keeps the accepted ransomware risk as it was accepted, but tests the escape hatch.
4. **A clock that is wrong in the forward direction silently stops backing up the real FY.** The draft checks only "clock behind DB". If NTP or the BIOS sets the date a year ahead, the current FY becomes FY27-28 (an empty folder), so G1 sees "no file + empty destination" and returns a good NO_CHANGES. The previous-FY predicate then retires the real working year. The cloud leg may fail auth, but the NAS leg stays green. Fix: restore v1 CL7 in its cheapest form. Before any FY decision, compare `now` with the HTTP `Date` header of `https://storage.googleapis.com`. More than 10 minutes off in **either** direction → FAILED `AAM-CLK-03`, no FY activation or retirement. If Google is unreachable, fall back to the clock-behind-DB check plus "now must be < max(started_at) + 8 days" for FY activation and retirement only. About 30 LOC.
5. **The classifier and stall detector watch the wrong signals.** (a) Every exit 7 is treated as the G3 backstop (BLOCKED, never retried, decision requested), but exit 7 is also an auth or quota fatal. The user would be asked to approve deletions for an expired account. (b) The stall rule fires only on a frozen process, because rclone prints a stats line every minute even at zero progress. (c) The exit-9 row cannot happen. Fix all three in §6.5 (§1.6 rows). Also G3 must be rename-aware (§1.6), or GCS folder renames become the main source of human interruptions and alert fatigue, and real G3 events then get ignored.

Also worth one line each:
- DB loss should not need a person: auto-restore the newest daily backup (§1.9).
- Retention must never purge the newest good row per (target, FY) (§1.9).
- If the service account stays, the icacls fallback must not rewrite ACLs across client data without the owner's explicit go.

---

## 4. Edit instructions for `GO_ARCHITECTURE_V3.md`

Apply them in order. "Replace" means replace the quoted cell or paragraph completely.

1. **§1 D7**: replace the Decision cell with: "**Sessions:** a stateless HMAC-SHA256 cookie `role|issued_at|admin_at|pw_fingerprint|mac`, keyed by `session_key` from `secrets.dpapi`. A password change changes the fingerprint and ends every session. No sessions table." Keep the scs rejection text.
2. **§1 D9**: replace "keeps `config.toml.bak.N`" with "keeps one `config.toml.bak`". Replace "About 40 keys" with "About 25 keys".
3. **§1 D10**: delete "behind a `Renderer` interface". Add: "Pin and vendor maroto's transitive `gofpdf` fork."
4. **§1 D14**: replace the Login rate limit sentence with: "**Login throttle:** a global mutex that sleeps 1 s after each failed login (Argon2 cost does the rest). No per-IP limiter." **§1 dependency line**: remove `x/time` and change "Seven in total" to "Six in total".
5. **§3**: G1 row: replace the "What they do" cell with "Fix the drive; the next run clears the alert. If the folder was retired on purpose: **one click 'Retire this folder (keep the backup)'**. A G1 block never leads to deletions." Merge the G4 and G5 rows into one row, "Target not recognised (marker missing or different)", with one action, **"Use this as the backup target"**. G3 row: append "One ACTION mail; after that it is listed in the weekly report and repeated at most weekly."
6. **§4**: delete the `clock/` and `retention/` lines. Add to `plan/`: "FY math; pure functions take `now`". Add to the rule paragraph: "Internal packages and interfaces are not frozen."
7. **§5**: delete `Caps()` from `Target`. Delete the `Clock` interface. Change `type Store interface` to "`store.DB` (concrete type)". Remove `ConsumeDecision ... inside BeginTransfer tx` and add `MarkDecisionUsed(ctx, id, runID)`, called when a SYNC run that used the decision ends good. **Replace the freeze rule** with: "Internal Go interfaces may change freely. Compatibility is promised only for the on-disk and cross-process formats listed in §13."
8. **§6.1**: delete the `seed` row. In `maintenance`, delete "version purge kick-off" and "VACUUM if freelist large". Add a paragraph, **"First upload"**: "A target with no good run yet is in first-upload state. `max_hours` is not applied, the target's `bwlimit` timetable applies, the overdue check shows 'first upload in progress' instead of alerting, and the first good run sends 'baseline ready' (INFO). 'Start first upload now' is a manual `backup` run. Setup writes the marker on an empty target."
9. **§6.2 table**: `prepare`: delete the `rclone lsjson --max-depth 1` and "sweep `*.aam-partial`" clauses. `transfer`: replace "In one transaction: consume the decision..." with "Set phase=transfer, then run `rclone sync` (with `--max-delete expected` if a decision applies) or `rclone copy`." `post`: add "mark the used decision USED if the run is good". Retry paragraph: unchanged.
10. **§6.3**: in the `trigger` text, use `scheduled|manual|retry`. Delete the "Seed in progress" bullet and replace it with "First upload: see §6.1". Crash bullet: `trigger=retry`, reason `after_crash`.
11. **§6.4**: replace "send a mail through `last_good_alerts.json`" with "(the watchdog is the only fallback mailer)". Replace the abandoned-sweep sentence with "Take `backup.lock`; if it is acquired, every RUNNING or QUEUED row is marked ABANDONED (one email per sweep)." Replace "DB `quick_check` fails → refuse to start" with the auto-restore rule from item 19.
12. **§6.5**: delete the exit-9 row. Exit-7 row: change it to "exit 7 **and** the log contains the max-delete stop → BLOCKED (G3 backstop); any other exit 7 → FAILED (fatal: auth or quota)". NO_CHANGES: change to "SUCCESS (the label shows 'No changes' when transferred = deleted = 0)". Stall paragraph: replace "If no stats line arrives for `stall_minutes`" with "If bytes, checks and transfers are unchanged across 30 consecutive stats lines (constant)".
13. **§7.1** previous FY: append "If today > `old_year_until` and the previous-FY source folder is missing or has no real file, the pass is retired automatically: status RETIRED, nothing deleted, one INFO mail. Before the cut-off, G1 applies as normal."
14. **§7.2**: replace the G4 and G5 rows with one **target guard** row. Measured: marker presence, marker id, destination file count, host vs local IPs. Rules: local/loopback → NAS-07; missing + empty → NAS-09; missing + populated → NAS-10; id ≠ `settings.expected_marker_id[target]` → NAS-08; cannot measure → FAILED. G3 row: add "Planned deletes that pair with a planned upload of the same size and modtime are renames and are not counted (pure function `CountRealDeletes`)." Decisions paragraph: two kinds, `allow_deletes` and `adopt_target`. Delete the G1 "allow cleanup" sentence. Change the TTL to the constant 48 h.
15. **§7.3**: delete the `--partial-suffix .aam-partial` sentence and the sweep. Add: "rclone's partial leftovers are extras and the next sync removes them."
16. **§7.5**: event kinds become ACTION | WARNING | RESOLVED | REPORT | INFO. Replace the Attachments bullet with "Alert mails carry no attachments; reports attach CSV (and PDF from M7)." Add a **Locked-files escalation** bullet: "A path locked on 7 consecutive runs, or one that has never been copied, raises ACTION `locked:<target>:<path hash>`, which closes when the file copies." Add: "COPY_ONLY repeats at most weekly."
17. **§7.6**: rule 2 becomes "Heartbeat older than 30 min → kill the process, then WARNING (whatever the lock state; the tick never waits on jobs)." Delete rule 4 (readiness).
18. **§8**: rewrite the example with `[cloud]` and `[nas]` tables (no `[[target]]`, no `id`). Delete `transfers`, `checkers`, `min_free_gb`, `wake_timeout_s`, `stability_wait_s`, `only_if_woken`, `delay_s`, `allow_deletes_ttl_hours`, `weekly_report`/`monthly_report`/`maintenance` schedules under `[jobs]`, `retry_after_minutes`, `stall_minutes`, `[seed]`, `repeat_hours`, `attach_max_kb`, `session_hours`, `admin_session_minutes` and the whole `[maintenance]` table. Make `bwlimit` a timetable string on both targets. Make `nas.username` required. Add a "Code constants" list beneath with every removed key and its value.
19. **§9.1**: row "aam.db corrupt": replace with "set the bad file aside, open the newest `aam.db.bak-*` that passes `quick_check`, send WARNING and continue; if none opens: refuse to start + ACTION". Row "Clock behind": change it to "Clock off in either direction (> 10 min vs the `Date` header of storage.googleapis.com; offline fallback: clock behind DB, or now > max(started_at) + 8 days for FY activation and retirement)". Row "Seed interrupted": delete it ("first upload" re-runs nightly by itself).
20. **§9.2**: append "...after the first notice, **unless the same path stays locked for 7 runs; then ACTION (§7.5)**."
21. **§10.1**: `runs.id INTEGER PRIMARY KEY`. Delete `target_id`. Delete the `sessions` table. `decisions.kind`: 2 values. Add to the migration policy: "Retention never deletes the newest good row per (target, fy)." Replace the N+1 sentence with "A binary refuses any `user_version` newer than it knows."
22. **§10.2**: replace it with "`schema_version` must equal 1; anything else is refused. The first migration function is written when version 2 ships." Delete "did you mean".
23. **§10.3**: replace the installer-upgrade bullet with "Installer: `aam status --busy`; if a backup is running, ask 'wait or stop it' (a stop is a power cut: the run re-runs once). Stop the service, rename to `*.prev`, copy, `aam install --upgrade`, start, show `aam doctor --quick` (no automatic rollback)."
24. **§11**: delete "Files over 1 MB are zipped after the run".
25. **§12**: Auth bullet: replace the rate-limit and lockout clause with the global delay. **TLS bullet: replace it completely** with "On first start the service generates one self-signed ECDSA P-256 certificate (SAN = computer name, FQDN and the current IPv4 addresses; valid 10 years) in `tls\`. It is regenerated only if missing, unreadable or expired. There is no CA, no `ca.cer` export, no import and no renewal job. Users accept the browser warning once (Advanced > Continue). LAN only: firewall `remoteip=localsubnet`." Also delete the TLS step from `aam install` in §1 D13, §4 `setup/` ("cert") and the §15 Windows test "TLS cert generation" (it becomes a plain unit test). Service-account bullet: add "**OWNER decision:** LocalSystem instead of `.\AamBackupSvc` (see REVIEW_RAZOR §1.10)." Add to Secrets: "The GCS key gets `roles/storage.objectAdmin` on this bucket only; `doctor` reports versioning and soft-delete state."
26. **§13**: "Frozen" list: delete "the interfaces in §5" and "the event names", and add "Event Log IDs". Trim the CLI verbs to `install, uninstall, watchdog, run, doctor, status`. Status table (§13.1): delete NO_CHANGES and SKIPPED, add RETIRED (backup, idle, no). Rename VERIFY_FAILED to CHECK_FAILED and VERIFICATION_FAILED to AUDIT_FAILED.
27. **§15**: `config` tests: delete "migrate chain" and "fuzz Load". `store` tests: add "auto-restore from backup" and "retention keeps the newest good row". `guard` tests: add rename pairing and the target-guard rows. `rclone` tests: add "exit 7 without the max-delete message → FAILED" and "stats unchanged 30 lines → stall".
28. **§16**: M1 adds `healthcheck_url`. M2 adds "GCS noncurrent-version restore proven on a test prefix + runbook; key role check". M3 replaces "`.aam-partial` sweep" with "first-upload state" and drops the seed entry from M6. M6 drops `seed`. M7 drops "upgrade/drain/rollback" in favour of "upgrade + rollback".
28a. **Mail (owner decision)**: §1 D10: change it to "Email: Gmail SMTP (`smtp.gmail.com:587`, STARTTLS, Google app password stored in `secrets.dpapi`) via go-mail. No M365 Graph and no XOAUTH2." §5: delete the comment "XOAUTH2/Graph = new impl" and make Mailer concrete. §8 `[notifications]`: delete `smtp_security` (fixed to STARTTLS), and set `smtp_host`/`smtp_port` defaults to `smtp.gmail.com`/587 (keep both as keys so a relay can be swapped in). §13 deferred table: the M365 row's trigger becomes "a client cannot use Gmail SMTP". MARKET §5.1 no longer applies.
29. **§18**: replace each question with the recommended default from §5 below, marked "default unless the owner objects".

---

## 5. The 8 open owner questions: recommended defaults

| # | Question | Recommended default | Why |
|---|---|---|---|
| 1 | PDF at M7, HTML + CSV at M6? | **Yes.** The weekly mail is HTML body + CSV. The PDF arrives at M7, monthly first. | Partners read the mail body. The PDF matters for the "executive report" sales point, not for data safety. |
| 2 | Browser warning until `ca.cer` is imported? | **Decided by the owner (2026-11-27):** a self-signed 10-year cert generated by the service on first start, Advanced > Continue once. No CA, no import, no GPO, no Caddy. LAN only. | It is the simplest option for the user. See the flags below the table. |
| 3 | LOCKED_FILES counted as good? | **Yes, but only with the 7-night escalation** (§3 risk 1). | Red every night would be noise. Good forever would mean silent loss of the Tally file. The escalation gives both. |
| 4 | Default `old_year_until`? | **`10-31`.** | Indian firms keep changing the previous FY's books until audit and ITR deadlines (Sept 30 / Oct 31). An extra pass over mostly unchanged data costs minutes. A missed late edit costs a client's audit file. Safety beats cost. |
| 5 | Watchdog kill while the lock is held? | **Allow it automatically**, simplified to "heartbeat stale > 30 min → kill + WARNING". | The in-process deadline handles long runs. A stale heartbeat means the process is wedged, a kill equals a power cut, which the design already recovers from, and the occurrence re-runs once. |
| 6 | NAS credentials? | **A dedicated NAS-only local user, required.** No "service identity" option. | Limits ransomware lateral movement (MARKET §3.2), avoids error 1219 identity clashes, and removes a code path. |
| 7 | `healthcheck_url` on for the first client? | **Yes. Turn it on** (healthchecks.io free tier, owner as recipient), built in M1. | It is the only defence against "server off or dead, nobody notices". No in-box watchdog can cover that, and it is about 10 lines. |
| 8 | M365 after Dec 2026: relay or Graph? | **Decided by the owner (2026-11-27):** Gmail SMTP (`smtp.gmail.com:587`, app password in DPAPI) via go-mail. Graph and XOAUTH2 are deferred. | The M365 deadline no longer touches the product. See the flags below the table. |

### 5.1 Where the draft complicates the two owner decisions

**Certificate (self-signed, click through once):**
- §12 TLS bullet: the local CA (10 years) + server cert (2 years) + `tls\ca.cer` export for staff PCs + "manual import or GPO" + `maintenance` renewal 30 days before expiry. **All of it goes**, replaced by edit 25.
- §12 TLS bullet: a 2-year leaf with a renewal job would make every browser warn again every 2 years, which breaks "click once". Use a 10-year leaf with no renewal.
- §1 D13 / §4 `setup/` (cert step) / §15 Windows test "TLS cert generation": the cert moves out of the installer and into service first start. It is a pure `crypto/x509` unit test.
- §18 Q2: answered and removed.
- My earlier "regenerate on SAN mismatch" suggestion is withdrawn. Regenerating forces a new warning on every PC, and with an untrusted cert a mismatch changes nothing.
- Expected user behaviour, flagged rather than designed around: browsers may ask again after a browser update, a cleared profile or a new PC, and the "Not secure" label stays in the address bar. Whether Chrome/Edge keep the "proceed" exception permanently or only for a period is UNVERIFIED. If they forget it, the user sees the same one click again, which is acceptable under the owner's rule. Do **not** send an HSTS header: with a self-signed cert, HSTS would remove the "Continue" option for good. The draft does not mention HSTS, so the constraint should be written into §12.
- `Secure` cookies and `http.CrossOriginProtection` work over an untrusted HTTPS connection, so the auth design is unchanged.

**Mail (Gmail SMTP only):**
- §1 D10 and §7.5 Transport ("STARTTLS/TLS auto") plus the `smtp_security` key: fix it to STARTTLS on 587, and drop the key and the auto-detection branch.
- §5 `Mailer` comment ("XOAUTH2/Graph = new impl") and §13 deferred "M365 OAuth2 / Graph" row: remove the seam claim and keep only the deferral row with the new trigger. No interface is needed (§1.4).
- MARKET §5.1 (M365 SMTP AUTH deprecation): no longer a product risk. Remove §18 Q8.
- Gmail facts the setup and doctor must handle. These come from general knowledge and were not fetched, so treat them as UNVERIFIED:
  - An app password needs 2-Step Verification on the sending Google account.
  - Gmail rewrites `From` to the authenticated account unless the address is a verified "Send mail as" alias, so the `sender` key must equal `smtp_username` (validate it) or be such an alias.
  - Gmail has a daily sending limit for consumer accounts (about 500 per day). This product sends a handful of mails a day, so the limit is not an issue.
  - Google can revoke app passwords when the account password changes. The result is a 535 auth failure, classified permanent: it goes to the Event Log and the dashboard banner, and the watchdog cannot mail either. That is one more reason for Q7 (`healthcheck_url`) as the out-of-band signal.
- Use a dedicated Gmail account for sending (for example `aam.alerts.<firm>@gmail.com`), not a partner's personal mailbox. Its app password then never changes when people change their own passwords. Recommend this in the setup wizard text.
