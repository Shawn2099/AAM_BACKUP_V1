# Logging audit, AAM Backup 2.1.1 (2026-12-14)

Branch `2.1.1-fixes`, working tree as of 2026-12-14 (another agent was editing `web/` and `core/faults` text at the same time; web line numbers may shift by a few lines, so each web finding also names the function). Read only; no code changed. Scope: `applog`, `runlog`, `flowtrace`, `rclone` command records, `store` (runs, incidents, notifications, config_changes, audit_events), `notify`, `mail`, `web`, `watchdog`, `winsys` Event Log, `support`, `cli`, `setup`.

Owner's rule: "all the logs being taken are also correct. Make sure all logs are there such that we can debug later. Everything shall be truthful or correct to the point."

## Verdict

**Not yet enough to debug from the logs alone; mostly truthful; no secret leaks found.**

- Most of the facts **are recorded, and recorded truthfully**, but they are spread over five places: the app log, the flow trace (`trace\`), the run folders, the database tables and the Windows Event Log. The backup pipeline's own record is good. The flow trace has a start and an end for every step, with the guard verdicts, the redacted argv, the exit code, the rclone stats and the status and reason. `runs.detail_json` holds deletions, locked paths and the snapshot facts. `notifications` holds every mail attempt, HELD and SUPPRESSED. `config_changes` holds old→new. `audit_events` holds who did what.
- **What breaks "debug from the logs alone":**
  1. The support bundle leaves out the flow trace, `notifications`, `config_changes`, `audit_events`, closed incidents, `skipped_paths` and the Event Log (F1).
  2. The app log has no line for a pass result, and the lines a run does write carry no run id (F2).
  3. Errors in the run-end, incident and mail chain are swallowed (F3, F4, F5).
  4. A stop, restart or crash leaves no cause (F6, F7).
  5. Some 5xx answers and run-folder failures are not logged (F8, F9).
- **Safety is good.**
  - rclone argv is redacted with the target's secret values, and only environment-variable names are recorded.
  - `applog` redacts sensitive keys.
  - Login lines log the user name and address, never the password.
  - `secret_set` logs only the secret's name.
  - The bundle scrubs every secret value in raw, JSON-escaped and URL-escaped forms, plus PEM blocks.
  - One stored-value issue is noted in F21: `config_changes` keeps the healthcheck URL and proxy unredacted.
- **Noise is low.** TLS handshake errors are throttled to once per hour per IP. The clock pause, the ignored weekly_audit key and a stale maintenance flag each log once. The only real repeat-flood is a per-minute ERROR when the heartbeat or maintenance flag cannot be read or written (F25).

**Counts:** 11 Must, 19 Should, 7 Nit (37 findings).

## 1. Inventory

| Sink | Owner / writer | Path | Format | Rotation, retention | Size cap | Time | Survives crash / restart | In support bundle |
|---|---|---|---|---|---|---|---|---|
| App log (service **and** every CLI verb, same file) | `applog.Open` (`app/lifecycle.go:113`, `cli/main.go:264`) | `<Root>\logs\aam-YYYY-MM-DD.jsonl` | JSON slog; `time`, `level`, `msg`, mostly `event`. INFO and up only: `Debug` calls are dropped | New file at IST midnight; purged after 90 days (`core/maint/housekeeping.go:92`, `runlog.PurgeOlderThan`) | 200 MiB per day **per process** (`applog.go:84`); past it, one marker line, then drops are counted | IST, `+05:30`, ms | Each line is one `Write`, no fsync: survives a process crash, a power cut may lose the tail. If the open fails at start, the service runs the whole session on `Discard` with no trace (F7) | Yes: 7 IST days, last 2 MiB of each file |
| Watchdog log | `cli/cmd_watchdog.go:44` | `<Root>\logs\watchdog-YYYY-MM-DD.jsonl` | same | same | same | same | same | Yes, same rule |
| Run folder | `runlog.Create`, `runner.rowLogger` (`finish.go:339`), `rclone` | `<Root>\run_logs\<IST day>\<HHMM>_<job>_<target>_<FY>_<id>\` | `run.jsonl` (tee of the run logger, INFO+); `commands.jsonl` (`runlog/commands.go`: step, redacted argv, env **names**, exit, spawn_error, killed, limit_s, duration_ms); `<step>.rclone.jsonl` (rclone `--use-json-log --log-level INFO`, stats at NOTICE); `.stdout`/`.stderr`; `locked.txt`, `copied.txt`, `diff.txt`, `exclude.txt`, `marker.json` | Purged after 90 days | none | `commands.jsonl` is IST to the second; rclone uses its own local-time stamps | Written as it goes | Only the 10 newest folders (`bundle.go:39`); client-name files are dropped with `--no-file-names` |
| Flow trace | `flowtrace` (`app/app.go:267`), `core/runner/trace.go` | `<Root>\trace\YYYY-MM-DD.jsonl` | One record per step edge: ts, seq, boot (`<boot>/pid<n>/<start>`), step S1–S10, run, occ, target, fy, outcome, reason, data | Purged after 90 days | none | IST, ms | fsync per line | **No (F1)** |
| Runs table | `store` | `aam.db` `runs` | status, status_reason, fault_code, detail_json, boot_id, pid, run_dir, rclone_version, phase, timestamps | 90 days | – | IST RFC 3339 | WAL | `runs_recent.json`, newest 200 rows |
| Incidents | `store` via `notify` | `incidents` | key, class, kind, fault, target, FY, opened/closed, close_note, sends, held_until | 90 days | – | | | **Open incidents only (F1)** |
| Mail attempts | `notify.recordMailResult`, `InsertNotification` | `notifications` | kind, audience, subject, outcome (SENT / FAILED_* / NO_RECIPIENTS / HELD / SUPPRESSED / EVENTLOG WRITTEN), error, smtp_code, message_id, run_id | 90 days | – | | | **No (F1)** |
| Settings history | `config.Save` → `store.RecordConfigChange` | `config_changes` | at, actor, diff_json (key, old, new) | 90 days | – | | | **No (F1)**; `config.toml` and `config.toml.bak` are included, redacted |
| Who did what | `web/audit.go`, `store/users.go` | `audit_events` | actor, role, action, target, detail, remote, outcome | 400 days | – | | | **No (F1)** |
| Windows Event Log | `winsys.EventLogAdapter`, `notify.writeEventLog` | Application log, source AAM: ids 100, 101, 102, 103, 190–192, 210, … | text | Windows policy | Windows | local time | yes | **No (F1)** |
| Heartbeat, watchdog state | `sched.WriteHeartbeat`, `watchdog.SaveState` | `<Root>\run\heartbeat`, `run\watchdog_state.json` | JSON | overwritten | – | | yes | **No (F1)** |
| Process stderr (Go fatal error, unrecovered panic) | Go runtime | nowhere: a service has no console | – | – | – | – | **lost (F7)** | – |
| Install and upgrade step results | `setup` | stdout, and `--report <file>` if given | text | – | – | – | – | **No (F17)** |

**Time zone.** Every sink written by AAM uses IST with an explicit offset (`+05:30`), so the sinks agree and every stamp says its zone. Small exceptions, none harmful:

- `warnUnledgered` writes UTC (`lifecycle.go:381`).
- `recheck_at` (`pipeline.go:484`) is in the zone of the clock it was given.
- `commands.jsonl` is to the second; the app log and the trace are to the millisecond.

The app log and the trace use the program clock, which in a lab includes the lab offset. Event Log and rclone stamps come from Windows.

## 2. Findings

Severity:

- **Must**: information needed to debug a real failure is missing, a line is untrue, a secret leaks, or an error is swallowed.
- **Should**: the logs would clearly improve.
- **Nit**: small.

Every fix below only adds or changes a log call or a bundle entry, and puts it at an L3/L4 caller (no I/O in L0 packages).

### Must

**F1. The support bundle leaves out most of the debug evidence.** `support/bundle.go` `writeContent` (≈196–243) collects:

- the app and watchdog logs;
- the 10 newest run folders;
- `runs_recent.json`;
- **open** incidents only;
- the config, settings, doctor output and versions.

It does **not** collect:

- the flow trace (`TraceDir`), which is the main step-by-step record with guard verdicts, exit codes and reasons;
- `notifications`, the only record of each mail attempt and its SMTP error;
- `config_changes` (old→new);
- `audit_events` (who);
- closed incidents;
- `skipped_paths`;
- the heartbeat and `watchdog_state.json`;
- the AAM Event Log entries.

Fix (support is L4 and already opens the DB through `store`):

- Add `trace/YYYY-MM-DD.jsonl` for the same 7 IST days as the logs, tail-capped like the logs. With `NoFileNames` the trace stays: it holds counts, not names.
- Add `notifications_recent.json` (newest 500, `ListNotifications`).
- Add `incidents_recent.json` (opened or closed in 30 days).
- Add `config_changes.json` (newest 200; values of `notifications.healthcheck_url` and `network.proxy` reduced as `redactConfig` does, see F21).
- Add `audit_recent.json` (newest 500).
- Add `skipped_paths.json`, left out with `NoFileNames`.
- Add `run/heartbeat` and `run/watchdog_state.json`.
- Add `eventlog.txt`: the last 200 Application entries of source AAM, read through a new `winsys` reader, since `winsys` owns Windows APIs.
- Add any `logs/crash-*.txt` (F7).

Each missing entry gets a manifest note, as the existing ones do.

**F2. The app log has no line per pass result, and the run's own lines carry no run context.**

- `applog.EvRunStart` and `EvRunEnd` are used only on error paths. `EvPhase` and `EvGuard` are never used.
- The outcome of a pass exists only in trace S7f and in the runs row.
- `pipeline.go:210–212` sets `b.log = lg` with no attributes. So these lines cannot be tied to a run, job, target or night:
  - "large deletion" (`pipeline_pass.go:569`);
  - "partial file cleanup failed" and "removed partial files" (`:952`, `:954`);
  - "test write file not deleted" (`:242`);
  - "source volume serial changed" (`:160`);
  - "source volume not found" (`pipeline.go:605`);
  - "backup paused by the clock" (`:484`);
  - the `nas_wake`, `nas_connect` and `nas_shutdown` lines logged through the prepare logger.

Fix:

- (a) At `pipeline.go:212`, write `b.log = lg.With(applog.KeyJob, first.Job, applog.KeyTarget, first.Target, "scheduled_for", buildinfo.TS(first.ScheduledFor), "occ", b.tr.occ)`, using the first live row.
- (b) In `recordPass` (`pipeline.go:706`), after the terminal write, log one line: `b.log.Info("pass end", applog.KeyEvent, applog.EvRunEnd, applog.KeyRunID, p.row.ID, applog.KeyFY, p.row.FY, "status", term.Status, "reason", term.StatusReason, "fault", deref(term.FaultCode), "retry", retry, "duration_s", …, "write_error", errString(err))`. Also log the totals the detail already holds: transfers, bytes, deletes, errors, `locked_count`, `deletions.files`, `deletions.over_limit`, `stats_known`. Use WARN when the status is not SUCCESS or SKIPPED_FILES.
- (c) At the end of S6 (`pipeline_pass.go:310` and `:335`), log `b.log.Info("guards", applog.KeyEvent, applog.EvGuard, applog.KeyRunID, row.ID, applog.KeyFY, row.FY, "proceed", gr.Proceed, "verdicts", gr.Verdicts, "dest_files", gr.DestFiles)`.

**F3. Mail results are logged too thinly, at the wrong level, and their DB write errors are swallowed.**

- `notify/notify.go` `recordMailResult` (≈986–1024):
  - `InsertNotification` is `_, _ =`. If the write fails, the attempt is gone from every record.
  - The line `"mail send"` is INFO even for FAILED_PERM and FAILED_TEMP.
  - It has no kind, audience, incident key or code, run id, recipient count or error text.
- The NO_RECIPIENTS path (≈925–936) and `recordSecretsFailure` (≈968) write only a DB row; no log line.
- After a SENT mail, the incident update (first_mailed_at, root message id, sends++) is `_ = n.d.DB.Write(...)` (≈948–965). If it fails, the same mail is sent again and nothing says why.

Fix:

- In `recordMailResult`, log the insert error: `n.d.Log.Error("mail record not written", applog.KeyEvent, applog.EvMail, "kind", kind, "subject", subject, "err", err.Error())`.
- Change the line to: `lvl := INFO if SENT else WARN; n.d.Log.Log(ctx, lvl, "mail send", applog.KeyEvent, applog.EvMail, "kind", kind, "audience", audience, "incident", deref(key), applog.KeyRunID, deref(runID), "outcome", res.Outcome, "smtp_code", res.SMTPCode, "attempts", res.Attempts, "auth_rejected", res.AuthRejected, "recipients", len(m.To), "err", res.Err)`. Pass `len(m.To)` in. `res.Err` is already sanitized by `mail` (tests in `sanitize_r39_test.go`).
- Add `Warn("mail not sent", …, "outcome", "NO_RECIPIENTS" | "FAILED_PERM", "why", errText)` on the two DB-only paths.
- Log the post-SENT update error at ERROR with the key.

**F4. Errors in the run-end → incident → mail chain are swallowed.** Each one below can leave a failure with no alert and no line saying so:

- `core/runner/sweep.go:149`: `_ = r.d.Notify.OnRunEnd` for abandoned rows after a restart.
- `core/runner/occurrence.go:339`, `:345`: `_ = OnRunEnd` for the gap (MISSED) row and superseded rows.
- `core/runner/runner.go:275`: `_ = r.d.Notify.Flush(ctx)`.
- `notify/notify.go:466`: `_ = n.closeIncident`.
- `:491`, `:515`: `_ = n.sendIncident` (claim failures and secret-read failures are not recorded anywhere).
- `:1111`: `AuditEnd`.
- `:1437`: the RESOLVED resend.
- `CloseFor` (≈1093): `if err := n.closeIncident(...); err == nil`, so the error is dropped.
- `notify/banner.go:44`: `setBanner` `_ = n.d.DB.Write`.

Fix: at each site, `if err != nil { log.Warn("<site> failed", applog.KeyEvent, applog.EvIncident, applog.KeyRunID, id, "key", key, "err", err.Error()) }`. Use `errors.Is(err, ErrNotSent)` to log at INFO where a not-sent mail is already recorded in `notifications`. Nothing else changes.

**F5. Scheduler lookup errors are never logged, and "first_sight floor" can be untrue.**

- `core/sched/tick.go` `evalRow` returns the errors of `HasRowsFor` and `NewestScheduledFor` (≈303–311). `Tick` appends them to `rep.Errors` (≈200–203). `safeTick` (≈107) throws the report away, so a database fault that stops every night from being queued or recorded MISSED writes nothing.
- `tick.go:279–286` logs "first_sight floor" after `_ = s.d.Store.Write(... SetTime ...)`, even when that write failed.

Fix:

- In `Tick`'s candidate loop: `if err != nil { s.d.Log.Error("schedule row not evaluated", applog.KeyEvent, applog.EvTick, applog.KeyJob, row.Job, applog.KeyTarget, row.Target, "err", err.Error()) }`. Rate-limit it per (job, target, error text) as `logIgnoredAuditKey` does, so it does not repeat every minute.
- Log the first-sight write error, and only log "first_sight floor" when the write succeeded (also add `"floor", buildinfo.TS(now)`).

**F6. A stop, restart or crash leaves no cause in the app log.**

- `app/lifecycle.go:361` logs `"service stopped", "code", exitCode` only. The `select` at :308–336 knows whether it was CmdStop, CmdPreshutdown (Windows restart), CmdShutdown, `restartCh` (dashboard Restart) or `panicCh`, but does not say.
- `lifecycle.go:357` "stop budget elapsed" does not say that runs were still active.
- `core/runner/sweep.go:155–157` logs counts only, and only when something was newly abandoned or crash-looped. It leaves out:
  - the row ids;
  - the reason chosen by `reasonFor` (reboot, crash or upgrade);
  - the retry row ids;
  - `BudgetGone`.
- Crash loops are logged at INFO.

Fix:

- Set `stopReason` ("service_stop", "preshutdown", "shutdown", "restart_requested", "panic") in each branch, and log `"service stopped", "reason", stopReason, "code", exitCode, "budget_s", …, "clean", <done before timer>`.
- Write the same reason into Event Log 101: "service stopped (preshutdown)".
- In Sweep, per item: `r.d.Log.Warn("run abandoned at startup", applog.KeyEvent, applog.EvStartupStep, applog.KeyRunID, id, applog.KeyJob, …, applog.KeyTarget, …, applog.KeyFY, …, "scheduled_for", …, "reason", <reason>, "retry_row", rid, "crash_loop", bool, "budget_gone", bool)`. Make the summary line WARN when `len(CrashLoops) > 0`, and log it whenever any list is non-empty.

**F7. A Go crash and a failed log open leave nothing behind.**

- A Go fatal error, or a panic in a goroutine not started by `guardGo`, prints to stderr, and a service's stderr is lost. Examples of a fatal error: concurrent map write, out of memory, stack overflow, deadlock.
- If `applog.Open` fails (`lifecycle.go:113–117`), the service silently runs the whole session on `applog.Discard()`, with no Event Log entry.
- If `os.Chdir` fails (`lifecycle.go:107–111`), the service stops with exit 1 and no record at all.

Fix:

- In `applog`, the owner of the log files, add `OpenCrashFile(logsDir)`, which opens `logs\crash-<IST stamp>.txt`. In `RunService` step 1, call `debug.SetCrashOutput(f, debug.CrashOptions{})` with it. This is Go 1.23+; `go.mod` is 1.26.
- On `lerr != nil`, call `el.Error(193, "app log not opened: "+lerr.Error())`.
- On a Chdir failure, call `el.Error(194, "cannot use program folder: "+err.Error())`. The event ids are new; choose free ids.
- Bundle the crash files (F1). Purge them with the logs: extend `runlog.reLogFile`, or prune them like support zips.

**F8. The reason a run folder or command record could not be written is dropped.**

- `runlog.Create` failures end the row FAILED with AAM-SYS-13 or SYS-05, but the error text (path, ACL or disk) is not logged anywhere. Sites:
  - `core/runner/pipeline.go:314–320` (trace why = "run_folder", no error);
  - `runner.go:453–461` (light jobs);
  - `maintrow.go:23` and `:84`;
  - `finish.go:237`, where the error is returned to the audit.
- `rclone/exec.go:497–515` puts a `commands.jsonl` write failure into `Result.CommandLogErr`, which **no caller reads**, so a missing command record is silent.

Fix:

- At each site: `r.d.Log.Error("run folder not created", applog.KeyEvent, applog.EvRunStart, applog.KeyRunID, row.ID, applog.KeyJob, row.Job, applog.KeyTarget, row.Target, "dir", r.d.Paths.RunLogsDir(), "err", err.Error())`. In the backup pipeline, also put `"err"` into the trace data of the `run_folder` end.
- In `runSync` (`pipeline_pass.go:63`), and in `rclone.Tool.Run` callers generally, add `if res.CommandLogErr != nil { log.Warn("command record not written", "step", step, "err", …) }`. The minimal fix is a single Warn inside `Tool.finishCommandLog` through a logger field on `Tool`.

**F9. Many 500 answers from the dashboard are not logged.** There are 73 `programErrorMessage()` sites; about 40 have a log line beside them. Silent ones include:

- `web/h_account.go` `renderAccountTheme` (renderPage error, ≈35);
- `h_close.go` `statusPageFor` error (≈47);
- `h_confirm.go` `OpenIncidents` error and renderPage error (≈108, ≈124);
- `h_login.go` store errors (≈97, ≈115);
- `h_check.go` renderPage (≈140);
- `h_folder.go` renderPage (≈134);
- `h_health.go` (≈57, 100, 114);
- the `d.Store == nil` and `cfg == nil` guards in several handlers.

Fix, in one place: in `server.go` `recoverPanics`, let `trackingWriter` record the status code. After `next.ServeHTTP`, add `if tw.status >= 500 { s.log.Warn("http 5xx", "method", r.Method, "path", r.URL.Path, "status", tw.status, "user", <claims name if any>) }`. Use the path only, never the query. No handler changes.

**F10. A secret change from the command line writes no log line and no audit row.** `cli/cmd_set_secret.go` changes the SMTP password, the NAS password, the GCS key, or rotates the session key, which logs every user out. The web route does both (`h_secrets.go:85` and audit `secret.set`); the CLI does neither. In the "mail broken" scenario, a wrong SMTP password typed at the server is then invisible.

Fix: after a successful save, log `env.Log.Info("secret_set", applog.KeyEvent, "secret_set", "name", name, "actor", "cli:"+<windows user>)` (no value). Also write `db.AppendAudit(store.Actor{Kind: store.ActorCLI, …}.Event("secret.set", name, nil))` when the database opens, as `cmd_set_password` does for the admin password.

**F11. The mail banner is set silently.** `notify/banner.go:39–70` `setBanner` sets the dashboard's mail-failure banner (MAIL-01 or MAIL-02) with no log line, and swallows its write error (also listed in F4). Only "banner cleared" (`:89`) is logged, so the log shows a banner ending that it never showed starting.

Fix: when the code changes, `n.d.Log.Warn("mail banner set", applog.KeyEvent, applog.EvMail, "code", code, "was", cur.Code)`. Log the write error.

### Should

**F12. "service started" is too thin** (`lifecycle.go:282`).

- Add: `"commit", buildinfo.Commit`, `"built", buildinfo.BuildDate`, `"boot_id", a.BootID`, `"pid", a.PID`, `"root", opts.Paths.Root`, `"config_sha256", <of the file read>`, `"config_mtime"`, `"source", cfg.Source.Path`, `"nas", cfg.NAS != nil`, `"dashboard", dashOK`, `"rclone", opts.Paths.RcloneExe()`.
- Also add the previous heartbeat (`"last_heartbeat_at", "last_pid", "last_boot_id"`, read before step 6 overwrites it). With these, the down time and the cause (reboot or crash) can be read from one line.
- The config hash also shows hand edits of `config.toml`, which are otherwise invisible because `config_changes` records only dashboard saves.
- Compute the hash in `config` (it owns the file) and return it with the load result.

**F13. The service and the CLI write to the same daily file, and their lines cannot be told apart.**

- `aam run`, `aam restore`, `aam decide`, `aam doctor` and the service all append to `aam-YYYY-MM-DD.jsonl` (`cli/main.go:264`).
- No line says which process wrote it.
- No line says that a verb started or ended.

Fix:

- In `openVerbLog`: `log = log.With("pid", os.Getpid(), "proc", "cli:"+verb)`, then `log.Info("cli verb start", "verb", verb, "args", <flag names only>)`, and at exit `log.Info("cli verb end", "verb", verb, "exit", code)`.
- In the service: `log = log.With("pid", os.Getpid(), "proc", "service")`.
- The watchdog: `"proc", "watchdog"`.

**F14. Incident lifecycle is in the DB only.** `notify.Raise` (≈720–860) opens, escalates (WARNING→ACTION), releases a hold or suppresses an incident with no log line. Only "dashboard only" and "held" are logged, and those two lack the key and run id. `closeIncident` (≈1117) logs nothing.

Fix: one line per transition. `n.d.Log.Info("incident", applog.KeyEvent, applog.EvIncident, "action", "opened"|"escalated"|"held"|"held_released"|"updated"|"suppressed"|"closed", "key", key, applog.KeyCode, ev.Code, applog.KeyTarget, keyTarget, applog.KeyFY, keyFY, applog.KeyRunID, deref(ev.RunID), "kind", …, "critical", …, "held_until", …, "note", note)`. Log after the transaction commits, not inside it.

**F15. The MISSED line does not say which nights or why** (`tick.go:324`).

- Add `"first_missed", buildinfo.TS(firstMissed)`, `"from", buildinfo.TS(from)`, `"due", buildinfo.TS(due)`, `"floor", buildinfo.TS(floor)`.
- The enqueue line (`:252`) should add `"run_ids", res.RowIDs` and `"trigger", "scheduled"`.
- The supersede path (`core/runner/occurrence.go:287–300`) logs nothing, although `applog.EvSuperseded` exists. Add `Info("superseded", applog.KeyEvent, applog.EvSuperseded, "old_rows", ids, "new_row", firstNewID)`.

**F16. The watchdog's kill line has no reason, and "kill skipped" can be untrue** (`watchdog/watchdog.go:365–376`).

- When `QueryService` fails, the log says "the service changed since it was read", which is untrue, and the error is not logged.
- "service process killed" has only the pid.

Fix:

- Split the skip: `if err != nil { p.warn("kill skipped: service state unreadable", "pid", pid, "err", err.Error()) }`, then the existing text for a pid or state change, adding `"now_pid", info.Pid, "now_state", info.State`.
- Kill line: `p.info("service process killed", "pid", pid, "alert", plan.KillAlert, "heartbeat_at", in.HeartbeatAt, "service_state", in.Service)`. Pass `in` and `plan`.
- After `Decide`, also log one INFO line with the inputs when the plan acts (`Start || Kill`).

**F17. Install, upgrade, rollback and uninstall leave no app-log record.** `setup` returns `StepResult`s that go to stdout or `--report` only (`cli/cmd_install.go:58–61`). `cmd_rollback.go` and `cmd_uninstall.go` log nothing.

Fix: in the CLI verbs (L4), for each step result, `env.Log.Info("setup step", "verb", verb, "step", s.Name, "state", s.State, "detail", s.Detail)`. Add one line with the from and to versions on upgrade and rollback.

**F18. Report mail failures leave out the SMTP error, and success is not logged** (`report/run.go:140–152`).

- Add `"err", res.Err, "attempts", res.Attempts` to both error lines.
- On SENT, add `log.Info("report_run", "kind", kind, "period", p.ID(), "outcome", "SENT", "recipients", res.Recipients)`.

**F19. `runtime_disk_low` is labelled wrongly and is untrue when the read failed** (`core/runner/runner.go:160–166`).

- When `DiskFree` returns an error, the line says the disk is low, with `free_bytes` 0.
- The event is `run_start` for a check that also runs from the prepare step.

Fix: `if err != nil { Warn("runtime disk free unreadable", "event", "disk", "path", r.d.Paths.Root, "err", …) } else { Warn("runtime disk low", "event", "disk", "free_bytes", …, "min_bytes", …) }`.

**F20. Locked-path evidence can vanish silently** (`pipeline_pass.go` ≈593–596). When `recordLockedEvidence` fails, `locked_count` and `locked_paths` are deleted from the detail with no log line. That evidence drives AAM-LCK-01 and the locked-files scenario.

Fix: `b.log.Warn("locked list not recorded", applog.KeyRunID, row.ID, "count", len(locked), "err", lerr.Error())`.

**F21. `config_changes` stores the healthcheck URL and the proxy in full.**

- `config/diff.go:93` and `:101`, recorded through `web/h_settings.go:51`: the healthcheck ping URL (its path is the secret token) and `network.proxy`, which may hold `user:pass@`.
- The same values are in `config.toml` in plain text, so this adds no new exposure on the server.
- But the support bundle's `redactConfig` hides them in `config.toml`, so adding `config_changes` to the bundle (F1) must reduce them the same way.

Fix: in `h_settings.go` where `store.Change` is built (≈51), reduce these two keys: scheme and host plus `<redacted>`, and strip userinfo. `secretKeyWords` in the bundle should also include `proxy` for the settings dump.

**F22. Swallowed detail writes in the backup pass.** If the database is busy, the row loses the detail and nothing says so (the trace still has it):

- `pipeline_pass.go:283` (phase guards);
- `:321` (guard verdicts into the detail);
- `:447`, `:448` (sync start, mode);
- `:619` (phase verify);
- `:893` (snapshot-lost detail);
- `pipeline.go:339`, `:652` (rclone version);
- `finish.go:309`;
- `yearfolder.go:71`;
- `post.go:19`;
- `measure.go:204`.

Fix: replace `_ =` with `if err := …; err != nil { b.log.Warn("run detail not written", applog.KeyRunID, row.ID, "what", "<field>", "err", err.Error()) }`.

**F23. A Restart request is not in the app log.** `web/h_restart.go` `restartHandler` (≈78) writes the audit row only. The service then stops with `RestartExitCode`, and the app log has no line saying who asked.

Fix: `log.Info("restart requested", "actor", actorString(r))` beside the audit call. In `App.RequestRestart` (`app/app.go:366`), log `Info("restart requested", applog.KeyEvent, applog.EvServiceStop)`. F6 covers the stop reason.

**F24. Startup waits and suppressed ticks are silent.**

- `lifecycle.go:218–243`: the service waits for `backup.lock`, held by another process such as a foreground `aam run`, with no line.
- `tick.go:139–142`: a fresh `maintenance.flag` skips every tick silently.
- `tick.go:166–181`: the end of a clock pause is not logged (only its start).

Fix:

- Log once at the first wait: `Info("waiting for backup.lock", "step", 6)`.
- Log once per flag `CreatedAt`: `Info("ticks paused by maintenance flag", "purpose", info.Purpose, "created_at", …)`.
- When `clockPaused` goes true→false: `Info("clock pause ended: queueing resumes", applog.KeyEvent, applog.EvTick)`.

**F25. Per-minute ERROR floods** (noise). These repeat every minute for as long as the cause lasts, about 1,440 a day:

- `tick.go:131` "heartbeat write failed";
- `:136` "maintenance.flag read failed";
- `:158` "release due holds failed";
- `:438` "destination mode unreadable";
- `:368` "clock-ahead rows unreadable";
- `web/gate.go:86` "revoked_sessions_unreadable", which repeats per request.

Fix: log the first failure, then at most once an hour with `"repeats", n`, and log "… works again" when it recovers, as `flowtrace` already does for its write errors.

**F26. NAS connect lines lack the share and the error text** (`nas/connect.go:51`, `:56`, `:84`, `:88`).

- The SYS-14 path drops `err`, the secret-store error, which holds no password.
- No line names the share.

Fix: add `"share", s.shareRoot` to every `nas_connect` line, and `"err", err.Error()` on the SYS-14 path. The NAS wake lines (`nas/wake.go`) should add `"mac_set", s.opts.MAC != ""` on "down".

**F27. Run folders in the bundle are counted, not dated.** `SupportBundleRunFolders = 10` (`bundle.go:39`). A night has up to 3 FY passes × 2 destinations, plus reports and maintenance, so 10 folders is often less than 2 nights. The locked-files scenario needs 3.

Fix: take every run folder of the newest 3 IST days (minimum 10), still under the 25 MiB cap, newest first.

**F28. Sweep and doctor results are thin at CLI level.** `doctor.go:263` logs each check at Debug, which the INFO handler drops. Only the summary line (`:235`) is written; `doctor.txt` in the bundle covers it for bundles.

Fix: make the per-check line INFO for `State != pass`, with `"message", c.Message`.

**F29. Two applog marker lines carry the wrong event** (`applog/applog.go:140`, `:150`). "N log records were dropped" and "log file size cap reached" carry `"event":"startup_step"`. Neither is a startup step, and a filter on `startup_step` returns them by mistake.

Fix: `"event":"log_dropped"` and `"event":"log_cap"`. Add `"pid"` to both, because each process keeps its own count.

**F30. `logFinish` writes the `event` key twice** (`core/runner/finish.go:133`). `KeyEvent, EvRunEnd, …, "event", event` produces two `event` keys in one JSON object, and most readers keep only the last.

Fix: rename the second key to `"step"`.

### Nit

**F31. `Debug` calls produce nothing.** The handler enables INFO and up only (`applog.go:191`). `web/server.go:250`, together with its comment "at DEBUG otherwise", and `doctor.go:263` (F28) imply output that never exists. Either drop the calls or say "not logged" in the comment.

**F32. Many lines have no `event` key, and several event constants are unused.**

- Lines without an `event` key: `nas_wake`, `nas_connect`, `nas_shutdown`, `fy_action`, `retention`, `maintenance`, `snapshot*`, `doctor`, `report_run`, and every `web/` line.
- Constants defined but unused: `EvNASWake`, `EvNASConnect`, `EvNASShutdown`, `EvRetention`, `EvGuard`, `EvPhase`, `EvSuperseded`, `KeyPhase`.

Using them makes `event=` filters complete.

**F33. "startup step 1"** (`lifecycle.go:130`) means nothing to a reader. Use "service starting", with the version and pid (F12).

**F34. "stop budget elapsed"** (`lifecycle.go:357`) should say what was still running (`"running_rows", <ids from store.Running>`) and the budget used.

**F35. Per-process size cap.** Each process counts its own 200 MiB, so two processes can push one day's file to 400 MiB. This is acceptable; note it in the `applog` comment.

**F36. "invalid schedule"** (`tick.go:265`) would log every minute. Config validation should make it unreachable; rate-limit it with F25 if it is kept.

**F37. Theme changes** are cookie-only and per browser. No log is needed, and none exists; noted so it is not reported again.

Already known and not repeated here: the flow trace has no S0 (scheduler) or W1–W4 (watchdog) steps (`docs/PROGRESS.md:326`).

## 3. Truth check summary

Lines whose text does not match the code:

- F5: "first_sight floor" logged after a failed write.
- F16: "kill skipped: the service changed" when the query failed.
- F19: "runtime_disk_low" when the free space could not be read.
- F29: wrong event on the drop and cap markers.
- F30: duplicate `event` key.
- F31: comments that promise DEBUG output.
- F3: INFO level for failed mail.

No line was found that says "success" on a partial result. Partial and skipped outcomes are carried by status SKIPPED_FILES and its reason in both the trace and the row.

## 4. Scenario walk-throughs

**What exists now** means today's records. **After fixes** names the findings that close each gap.

### 4.1 NAS off at night

| Evidence | Exists now | Missing / weak | After fixes |
|---|---|---|---|
| Wake attempt | app log `nas_wake down` / `timeout` (host, elapsed_s), `flag_set` | no run id; no `event` key | F2(a), F32 |
| Connect fault | `nas_connect result=fault code=… win32=…` | no share; SYS-14 path drops the error text | F26 |
| Pass result | trace S5 `fail destination` with data; runs row FAILED, fault AAM-NAS-01/07, reason | no app-log pass line; trace not in bundle | F2(b), F1 |
| Alert | `incidents` row; `notifications` SENT or FAILED; "mail send outcome=SENT" | incident open not in app log; notifications not in bundle; mail line lacks code and subject | F14, F1, F3 |
| Shutdown afterwards | `commands.jsonl` (shutdown argv, redacted), `nas_shutdown` line, `detail.shutdown` | – | – |

### 4.2 Locked files for 3 nights

| Evidence | Exists now | Missing / weak | After fixes |
|---|---|---|---|
| Which files | `locked.txt` in each run folder; `runs.detail.locked_paths`; `skipped_paths` table | bundle has 10 folders (≈1–2 nights); `skipped_paths` not bundled; the list can vanish silently | F27, F1, F20 |
| Each night's result | trace S7 and S7f `skip` SKIPPED_FILES; `runs_recent.json` | no app-log pass line with `locked_count` | F2(b) |
| rclone evidence | `transfer.rclone.jsonl` "being used by another process" lines; rerun `exclude.txt`; `commands.jsonl` | a `commands.jsonl` write failure is silent | F8 |
| Alert AAM-LCK-01 (first night mailed, later nights SUPPRESSED, reminder) | `incidents` row; `notifications` SENT, then SUPPRESSED "already reported at …; next reminder …" | none of it in the app log or the bundle | F14, F1 |

### 4.3 Mail broken (wrong SMTP password or server down)

| Evidence | Exists now | Missing / weak | After fixes |
|---|---|---|---|
| Each attempt | `notifications` row with outcome, smtp_code and error; Event Log 210 "MAIL-0x: subject – error"; app log "mail send outcome=FAILED_PERM smtp_code=535" at INFO | wrong level; no error text, kind or code in the app log; the notifications insert can fail silently; neither table nor Event Log in the bundle | F3, F1 |
| Banner | dashboard banner | banner set is not logged (only cleared) | F11 |
| Cause: who changed the password and when | web: `secret_set` line plus audit `secret.set` | CLI `set-secret` leaves nothing; audit not bundled | F10, F1 |
| No recipients, or secrets unreadable | `notifications` NO_RECIPIENTS / FAILED_PERM row | no app-log line | F3 |
| Report mails | `report_run outcome=… smtp_code=…` | no SMTP error text; success not logged | F18 |

### 4.4 Service restarted mid-backup

| Evidence | Exists now | Missing / weak | After fixes |
|---|---|---|---|
| Stop, clean (service stop, Windows restart, dashboard Restart) | "service stopped code=0" or code=RestartExitCode; Event Log 101; rows ABANDONED with reason `stop`; trace S7 `stop` | cause (stop, preshutdown, shutdown or restart) not logged; restart requester only in audit | F6, F23 |
| Stop, hard (kill, power cut, crash) | no stop line; the next start's sweep marks `reboot` or `crash`; Windows System log 7031/7034 | sweep logs counts only; no crash stack; System log not collected | F6, F7, F1 |
| Watchdog kill | watchdog log "service process killed pid=…"; Event Log | no reason or heartbeat age | F16 |
| Restart and retry | "service started version=…"; retry row `after_crash`; trace of the new boot | no previous heartbeat, boot id or commit; retry row id not logged | F12, F6 |
| Interrupted NAS write | next run: "removed partial files left by an interrupted run files=N" | no run id | F2(a) |

### 4.5 Guard: large deletion

| Evidence | Exists now | Missing / weak | After fixes |
|---|---|---|---|
| Counts | `runs.detail.deletions` (files, limit, dest_files_before, over_limit, folders top 10, stats_known, renames_excluded); trace S7a stats; rclone log "Moved into backup dir" / "Deleted" lines | – | – |
| App log | WARN "large deletion files=… limit=… target fy" | no run id or scheduled_for | F2(a) |
| Guard inputs | trace S6 `verdicts`, `dest_files`; detail `verdicts` | no app-log guard line; the verdict detail write can fail silently | F2(c), F22 |
| Critical mail AAM-DEL-01, retried until sent | `incidents` and `notifications` | see 4.3 | F14, F3, F1 |

### 4.6 Settings changed by a user

| Evidence | Exists now | Missing / weak | After fixes |
|---|---|---|---|
| What and who (dashboard) | app log `config_saved keys=… actor=…`; audit `settings.save` (keys); `config_changes` (old→new, actor); bundle `config.toml` and `.bak` | `config_changes` and audit not in the bundle; healthcheck URL and proxy stored in full | F1, F21 |
| Hand edit of `config.toml` | nothing until a restart, then nothing either | no config hash or mtime at start | F12 |
| Effects | "destination scheduled again" / "not scheduled"; `schedule_changed_at` | – | – |
| Restart needed | audit `restart`; "service stopped code=…" | no app-log restart requester | F23, F6 |
| Ignored fields | `config_field_ignored key actor` | – | – |

## 5. Must list (short)

1. F1: the bundle lacks the trace, notifications, config_changes, audit_events, closed incidents, skipped_paths, Event Log, heartbeat and watchdog state.
2. F2: no app-log pass-end or guard line; run lines have no run_id, job, target or scheduled_for (`b.log` at `pipeline.go:212`).
3. F3: mail result line at INFO on failure, without kind, code or error; notifications insert and post-SENT incident update swallowed; NO_RECIPIENTS and secrets failure not logged.
4. F4: swallowed `OnRunEnd`, `Flush`, `closeIncident`, `sendIncident`, `CloseFor` and `setBanner` errors.
5. F5: scheduler `evalRow` store errors dropped; "first_sight floor" logged after a failed write.
6. F6: stop cause not logged; sweep has no row ids or reasons.
7. F7: no crash output file (`debug.SetCrashOutput`); a failed log open or chdir goes unrecorded.
8. F8: run-folder creation error text dropped; `rclone` `CommandLogErr` never read.
9. F9: about 30 dashboard 500 paths with no log; fix once in `trackingWriter`.
10. F10: CLI `set-secret` (including session-key rotation) has no log line and no audit row.
11. F11: mail banner set without a log line.
