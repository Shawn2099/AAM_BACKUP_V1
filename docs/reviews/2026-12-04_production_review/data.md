# Production review: data layer (store, notify, report, mail, runlog, applog, config, secrets, clockcheck)

Snapshot: `aam_review_snapshot` @ 80e56ae (fix-batch-203, 2.0.3 candidate). Paths relative to `v2/`.
`go test` of all nine packages passes on the snapshot (store, notify, report, mail, config, runlog, applog, secrets, clockcheck).

Schema note: migrations 001-005 are byte-identical between the snapshot, tags v2.0.1 and v2.0.2, and commit 775a81a (the 2.0.0 trial install of 2026-12-04; there is no 2.0.0 tag, tag `v2` is the old layout): `git diff` of `internal/store/migrations` is empty for all three. An upgrade from 2.0.0/2.0.1/2.0.2 applies no migration and needs no data change. A DB at user_version 1..4 would be migrated forward one transaction per file after a VACUUM INTO pre-copy. No defect found in the migration path.

Delta since 2.0.1 in my area (`git diff v2.0.1 HEAD`): config `Env.IsDir` + `path_not_folder` warning, notify `SendTest` returning `[]TestMail`. Both reviewed; no defect.

---

## Findings (VERIFIED / LIKELY)

### DATA-01 MEDIUM - Weekly report never covers Monday night's backups
- `internal/report/run.go:129-135` `weeklyPeriodFor` + `internal/report/period.go:43-51` `Weekly`
  ```go
  sinceMonday := (int(t.Weekday()) + 6) % 7
  return Weekly(time.Date(y, m, d-sinceMonday, 0, 0, 0, 0, loc))
  ...
  start := time.Date(y, m, d-sinceTuesday, 0, 0, 0, 0, loc)
  end := time.Date(y, m, d-sinceTuesday+daysPerWeek, 0, 0, 0, 0, loc)
  ```
- The weekly report runs `weekly mon 08:00` (`core/sched/jobs.go:11`). Its period is Tue 00:00 .. next Tue 00:00, i.e. it includes Monday 08:00-24:00, which has not happened yet when the report is built. Backups are due `daily 23:00` (P193 defaults, `config/defaults.go:15,47`), so the Monday 23:00 night row does not exist at Monday 08:00, and the next report's period starts Tuesday 00:00, so it excludes it. Every Monday-night backup (both destinations) is in no weekly report: its exceptions, "N of M nights not good", timeline cell, and badge rules 4/8 (check result in the period) never see it. (The "last check" line is not affected: `lastChecks` reads the newest rows regardless of period.) This holds for any backup time after Monday 08:00, which includes the P193 default 23:00. The period comment ("the Monday 01:00 night belongs to the Monday report") is from the old 01:00 schedule.
- Breaks REP-1/P41 (weekly report shows backed up or not per destination) and P164 (open faults listed in the weekly report is the only follow-up for non-critical faults): a non-critical Monday failure that heals Tuesday is never reported. No decision in DECISIONS.md/ARCHITECTURE.md sets the weekly period; only the code comment does.
- Confidence: VERIFIED (traced period math against the scheduled times).
- Fix: make the weekly period the seven nights before the report Monday: [Monday-7 00:00, Monday 00:00) (keep ParsePeriod/ID/Label consistent), or end the period at the report's scheduled time.

### DATA-02 MEDIUM - A weekly/monthly report that fails to send is never retried and raises no incident
- `internal/report/run.go:107-121` returns `("FAILED", MAIL-01/MAIL-02)`; `internal/core/runner/maintrow.go:118-130` finishes the row FAILED with no retry:
  ```go
  term.Status = string(status.Failed) ... _ = r.finishTerminal(ctx, row, term, false)
  ```
  `core/sched/tick.go:302-305` never queues the same `scheduled_for` again (`HasRowsFor` -> exists), and `internal/notify/notify.go:424-427`:
  ```go
  f, found := faults.Lookup(code)
  if !found || f.Class == "mail" {
      return nil
  }
  ```
  and `faults/catalog.go:588` gives MAIL-02 `Retry: "-"`, class `mail`.
- Scenario: Gmail/ISP hiccup at Monday 08:00 for ~6 minutes (3 attempts, 30 s + 2 min backoff, `mail/mail.go:11-17`). The report row ends FAILED, the banner and Event Log 2100 are set, and that week's report is gone for good: no retry later that day, no incident, nothing in Flush. The mails themselves tell the client "If you do not get Monday's weekly report, call us", so a transient SMTP failure produces a support call and a lost report.
- Breaks "duplicate mails are acceptable; missed mails are not" (P155: "a duplicate mail is preferred over no mail"). No decision exempts reports; ARCHITECTURE says reports come from the service only (P96), so the watchdog fallback does not cover them either.
- Confidence: VERIFIED.
- Fix: write a retry row for a report FAILED with MAIL-02 (temp) within the light-job window (e.g. every 30-60 min until midnight), or have Flush resend the stored report payload.

### DATA-03 MEDIUM - A finished run whose OnRunEnd failed or never ran is never alerted (only ABANDONED rows are reconciled)
- `internal/core/runner/terminal.go:171-177`
  ```go
  var notifyErr error
  if r.d.Notify != nil {
      notifyErr = r.d.Notify.OnRunEnd(ctx, updated, info)
  }
  ```
  runs after the terminal tx committed; the error is only kept for the flow trace (`pipeline.go:861-863`). `internal/notify/notify.go:214-217, 244-246, 254-256` return early on any read error (`HasEventLogMarker`, `OpenIncidents`, `IncidentsByFollowup`), and `raiseWithFollowup` returns the `DB.Write` error (SQLITE_BUSY after the 10 s busy_timeout while another process holds the write lock, or a cancelled ctx). The only recovery is `core/runner/sweep.go:136-151`, which re-raises ABANDONED rows only. `recordPass` (`pipeline.go:687-691`) switches to `WithoutCancel` only when ctx is already cancelled at the write, so a stop that lands during OnRunEnd still cancels its DB calls.
- Scenario: a FAILED/BLOCKED/CHECK_FAILED backup row is committed; the service is stopped or killed (restart, power cut, panic exit 8; P219 says the client server restarts often) before `raiseForRun` writes the incident, or the incident write fails. On restart nothing looks at terminal non-ABANDONED rows without an incident notification (`store.RunAlerted` exists but is used only for ABANDONED). The incident is never created, so the fault is never mailed. (Whether the watchdog's morning check covers some of these cases was not traced; it is outside my area.)
- Breaks "notify is the single path to mail; finished rows become incidents ... missed mails are not acceptable".
- Confidence: LIKELY (the cross-package window is traced; the crash timing is real but narrow, the BUSY path is wider).
- No covering decision found (P155 asks for a duplicate rather than no mail).
- Fix: at startup (and periodically), call OnRunEnd for recent terminal rows with a fault that have no EVENTLOG marker or no `RunAlerted` notification, as the sweep already does for ABANDONED rows.

### DATA-04 LOW - "Data protected" file count in the report counts every modified file again, and sums retries
- `internal/report/model.go:621-629`
  ```go
  files := derefInt64(r.DestFiles) + derefInt64(r.FilesTransferred) - derefInt64(r.FilesDeleted)
  ```
  with `core/runner/pipeline_pass.go:668-681`: `DestFiles` is the count before the transfer (`gr.DestFiles`, also stored as `dest_files_before`, line 560), and `FilesTransferred` is the sum of `Stats.Transfers` over the pass's attempts (`ft += ev.Stats.Transfers`).
- rclone counts an updated (modified) file as a transfer, and it already existed in `DestFiles`. A night where 400 existing Tally/Excel files changed reports 400 more files protected than exist.
- Confidence: LIKELY.
- Fix: report a measured post-transfer count (dest size step), or `DestFiles + new files - deletes`; do not add `Transfers`.

### DATA-05 LOW - Report mail line counts each failed retry as a separate failed mail
- `internal/report/model.go:530-535`
  ```go
  case mailSent:
      ml.Sent++
  case mailFailedTemp, mailFailedPerm, mailNoRecipients:
      ml.Failed++
  ```
  counts every `notifications` row; `notify.Flush` (`notify.go:1174-1190`) writes one FAILED row per attempt every `MailResendAfter` (30 min) for an unsent incident.
- Scenario: SMTP down for one day with one open incident: the report says "Mail problems: 48 of 49 mails could not be sent".
- Confidence: VERIFIED.
- Fix: count distinct (incident_key, kind) for failures that were never followed by a SENT row, or label it "attempts".

### DATA-06 LOW - Incident send claim can be taken over by a process whose clock reading is a few seconds older
- `internal/store/incident_claim.go:28-35` (same in `ClaimClosedIncidentSend` 55-62)
  ```go
  token := buildinfo.TS(now.Add(ttl))
  ... AND (sending_until IS NULL OR sending_until = '' OR sending_until <= ? OR sending_until > ?)`,
      token, key, wantSends, buildinfo.TS(now), token)
  ```
- The "claim dated after my token is a backward-clock leftover" branch also matches a live claim taken by the other process a second or more later. Process B computes `now`, waits on the writer lock (busy_timeout up to 10 s) while process A claims and starts sending; B's token is earlier than A's `sending_until`, so B's UPDATE succeeds (sends is unchanged until A finishes) and both mail the incident.
- Only duplicate mails result (accepted by the rules), so LOW; noted because the code claims the opposite (A3).
- Confidence: VERIFIED (by reading the predicate).
- Fix: compare against `now.Add(ttl + schedule.FutureTolerance)` for the "future-dated leftover" test.

---

## SUSPECT (not counted)

- S-0 `internal/report/run.go:100-104`: a `RenderPDF` error fails the whole report (FAILED SYS-13, nothing sent) although HTML and CSV are ready. `pdfSafe` maps every non-Latin-1 rune, so no concrete trigger was found; with DATA-02 any such error would lose the report. Fix: send without the PDF on a PDF error.
- S-1 `internal/notify/notify.go:964` `closeIncident`: an incident whose first mail never went out (SMTP down) and then heals is closed with no mail at all (no alert, no RESOLVED). By design per C1/P164 perhaps, but it means a night's failure during a mail outage is only visible on the dashboard and (if not Monday night, DATA-01) the weekly report.
- S-2 `internal/store/backup.go:58-60,191-205`: `ListBackups` sorts by the date in the file name; `autoRestore` restores the newest name. A backup written under a clock that was ahead (name dated in the future) would be preferred over fresher real backups and survives `PruneBackups`. `core/maint` may already gate this (R2-11); not traced.
- S-3 `internal/store/runs.go:1117-1135` `newestTerminalQ` has no LIMIT: it scans and parses every row of (job, target, fy). With 90-day retention this is small; noted for the dashboard/report call frequency only.
- S-4 `internal/applog/applog.go:82` 200 MB/day cap x 90 days retention = up to ~18 GB of app logs; per-run `run_logs` (rclone jsonl, stdout/stderr) have no size cap at all (`runlog/purge.go` is age-only). Disk growth on C: of a client server depends on rclone log level (not in my area).
- S-5 `internal/config/validate.go:284-297` `validSourcePath` accepts segments with trailing dots/spaces and reserved names (`D:\Data.`, `D:\CON`), which Windows maps to other paths. Low practical risk (path is chosen at install).
- S-6 `internal/notify/lastgood.go:43-60`: when secrets are readable but `Protect` is nil, `smtp_password_dpapi` is written empty, overwriting a good value; the watchdog's fallback mail then cannot authenticate. Depends on app wiring always passing Protect (not traced).

## Checked and found correct (no finding)

- Store: writer pool single connection, `_txlock=immediate`, WAL + synchronous(FULL), busy_timeout 10 s, readers `query_only` + `mode=ro`; every state transition is a guarded UPDATE (`WHERE status IN (...)`, `requireOneRow`); Finish validates status/reason pairs; AbandonRunningBy closes RUNNING rows; snapshot ledger states and CHECK constraints; incident claim expires (15 min > 5.5 min worst send); retention keeps newest good row per (target, fy), newest scheduled row per (job, target) and rows referenced by open incidents; PurgeSkippedPaths by night; timestamps all written via `buildinfo.TS` (IST, fixed +05:30, so text order = time order); tzdata embedded.
- DB backup/restore: VACUUM INTO tmp, quick_check, fsync, rename; corrupt detection only on real SQLITE_CORRUPT/NOTADB; stale WAL moved aside before restore; min_reader_version guard.
- Mail: Message-ID fixed across retries, TLS mandatory, TLS1.2+, password redacted from error text, port 465 refused, 5xx permanent / 4xx temporary; Flush retries unsent first mails every 30 min and RESOLVED for 7 days, one failed attempt per round; auth banner blocks only the rest of a round.
- Secrets: DPAPI via injected cipher, atomic tmp+rename, ACL hook, plaintext zeroed; no secret logged (applog redacts by key; healthcheck URL stripped from errors; commands.jsonl argv redacted, env names only).
- Config: strict decode, secret keys refused, FY ranges 10-01..03-31 / 04-02..06-30, schedule grammar, sender = username, round-trip check before replace, change recorded before rename.
- Clockcheck: Date-header skew, cert-date error treated as far-off clock, offline fallback.

## Files read fully

store: db.go, migrate.go, backup.go, clockahead.go, clockstate.go, configchanges.go, decisions.go, incidents.go, incident_claim.go, notifications.go, retention.go, runs.go, settings.go, skipped.go, snapshots.go, watchdog_reads.go, yearfolders.go, migrations/001..005 (5 SQL)
notify: notify.go, banner.go, compose.go, destoff.go, healthcheck.go, lastgood.go, report_mail.go, runfacts.go, runfacts_io.go, runvars.go, yearfolder.go
report: period.go, run.go, gaps.go, model.go, csv.go, html.go, pdf.go
mail: mail.go, retry.go, send.go
runlog: commands.go, purge.go, rundir.go
applog: applog.go
config: config.go, defaults.go, load.go, validate.go, save.go, diff.go, bwlimit.go, destmode.go
secrets: secrets.go
clockcheck: check.go
Not opened: notify/templates and report/templates (not opened; html/template escaping relied on). Cross-checked callers: core/runner/terminal.go, sweep.go, maintrow.go, pipeline.go (S10), pipeline_pass.go (S7f), core/maint/housekeeping.go, fyactions.go, core/sched/jobs.go, core/sched/tick.go (requeue rule), core/faults (catalog MAIL rows, Retryable).

COVERAGE: 57 files read fully, 0 skimmed
