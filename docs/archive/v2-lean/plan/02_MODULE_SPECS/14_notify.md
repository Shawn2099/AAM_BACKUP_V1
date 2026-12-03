# 14 internal/notify - incidents, deferral, repeats, RESOLVED, mail composition, Event Log, healthcheck, last_good_alerts.json

## s1 Purpose and scope

`notify` is the single alert path. Every module that must tell a person something calls it; it decides whether a
mail goes out now, later (deferral, repeat) or never, composes the mail, sends it only through `mail.Send`,
records every outcome in `notifications`, keeps the `incidents` table (03 s3.4, s7), writes the run-end Event
Log entries (03 s12), pings `healthcheck_url` (03 s18.13), writes `last_good_alerts.json` (03 s10.7) and the
mail-failure banner (`mail_banner`, 03 s3.7).

Implements: architecture s7.5; H9, H10, H14, H16 (shutdown mail after 3 nights), H17, H18, H19 mails; F06
(closing), F15 (deferral), F28 input (open-incident query), F29 (decision cadence), F38 (healthcheck, report "mail
OK"), F42 (shutdown noise); OD5; E-07, E-08.

Prefix: NTF-001..; INT-NTF-001...

## s2 Files

| File | Responsibility |
|---|---|
| `notify.go` | `Notifier`, `New`, `Event`, `OnRunEnd`, `Raise`, `Close*`, `OneOff`, `SendReport`, `Flush`, `SendTest` |
| `incidents.go` | open / re-raise / escalate / close lifecycle over store (s6.2-s6.5) |
| `deferral.go` | `Deferrable`, `HeldUntil` (pure) + release logic (store) |
| `repeats.go` | `NextRepeatAt` (pure) |
| `locked.go` | `LockedEscalations` (pure, 03 s18.12) |
| `compose.go` | `Compose*`, subjects, recipients, `DashboardURL` |
| `templates/action.tmpl, warning.tmpl, resolved.tmpl, info.tmpl, report.tmpl` | html/template bodies |
| `eventlog.go` | Event Log message + ID mapping |
| `healthcheck.go` | `Ping` |
| `lastgood.go` | `WriteLastGood`, `ReadLastGood` |
| `banner.go` | mail banner set/clear |
| `*_test.go` | NTF-* |

## s3 Public API

```go
type Deps struct {
    DB      *store.DB
    Config  func() *config.Config                 // current effective config (hot: read per send)
    Secrets func() (secrets.Secrets, error)        // read fresh per send (CLI set-secret takes effect at once)
    Send    func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result // = mail.Send; tests inject smtpsink-backed real Send
    EventLog EventLogWriter                         // winsys event log (fake in tests)
    HTTP    *http.Client                            // healthcheck; Timeout = HealthcheckTimeout
    Protect func([]byte) ([]byte, error)            // winsys.Protect (last_good_alerts.json)
    Paths   paths.Paths
    Now     func() time.Time
    Log     *slog.Logger
    Env     URLEnv                                  // Hostname, LookupHost, LocalIPv4 (DashboardURL)
}
type EventLogWriter interface { Info(id int, msg string) error; Warning(id int, msg string) error; Error(id int, msg string) error } // int ids, as winsys.EventLog(id int, typ, msg) (21_winsys.md); ids 1..1000
func New(d Deps) *Notifier

type RunEndInfo struct {
    Followup        *store.Run  // the follow-up row written in the same tx as this terminal row (transport retry, after_crash/upgrade, or for MISSED gap/superseded the newer occurrence's first row); nil if none
    CrashLoop       bool        // sweep: this ABANDONED row tripped CrashLoopAbandons (raise AAM-RUN-05)
    FirstUploadDone bool        // this good run is the first good run of the target in first-upload state (raise INFO AAM-RUN-07)
    RetiredFY       string      // previous-FY name this good run retired ("" if none): closes class final with RESOLVED if mailed
    Verdicts        []Verdict   // from detail_json.verdicts (guard, verdict) - for blocked closing
}
type Verdict struct { Guard, Verdict string }

func (n *Notifier) OnRunEnd(ctx context.Context, run store.Run, info RunEndInfo) error
func (n *Notifier) Raise(ctx context.Context, ev Event) error
func (n *Notifier) CloseKey(ctx context.Context, key, note string) error
func (n *Notifier) CloseFor(ctx context.Context, target, fy string, classes []string, note string) ([]string, error)
// AuditEnd (R3 F, ADDED-R3; called by core/audit, spec 13 s6.4 step 3): occurrence-level close of class `audit`.
// allOK = every row of the audit occurrence ended VERIFIED or PENDING_BACKUP. lastRunID = last row of the occurrence (RESOLVED mail run reference).
// allOK -> close every open `audit` incident of `target` (note `audit_ok`; RESOLVED if first_mailed_at set). !allOK -> closes nothing (the
// per-row AUD-01 / AUD-02 raises already happened in OnRunEnd). Precedence when both codes are open after one occurrence: AUDIT_FAILED
// (AAM-AUD-01) > AUDIT_INCOMPLETE (AAM-AUD-02) > close; neither is closed by the other. Idempotent. Never called on stop/abandon.
func (n *Notifier) AuditEnd(ctx context.Context, target string, allOK bool, lastRunID int64) error
func (n *Notifier) OneOff(ctx context.Context, kind, code string, vars map[string]string, runID *int64) error
func (n *Notifier) SendReport(ctx context.Context, r ReportMail) (ReportResult, error) // R3 I: carries the SMTP detail report needs for AAM-MAIL-01 vs 02 (called by report 16 only; the runner's `Notifier` interface does not carry it)
type ReportResult struct { Outcome string; SMTPCode int; AuthRejected bool; Quota bool; Err string; MessageID string } // Outcome = a notifications.outcome value; Err short, no password
func (n *Notifier) Flush(ctx context.Context) error                    // releases expired holds (ReleaseDueHolds) and sends every due mail
func (n *Notifier) ReleaseDueHolds(ctx context.Context, now time.Time) (int, error) // DB only, no network: for every open incident from `store.HeldExpired(now)` applies the s6.12 step 1 rule (follow-up RUNNING -> keep holding; QUEUED, terminal non-good or missing -> clear `held_until`) so the next Flush sends it; returns the count released. Caller: sched tick step 2 (08 s3.1)
func (n *Notifier) Ping(ctx context.Context, kind PingKind)            // PingStart | PingSuccess | PingFail
func (n *Notifier) WriteLastGood(cfg *config.Config) error
func ReadLastGood(path string, unprotect func([]byte) ([]byte, error)) (LastGood, string /*password*/, error)
func (n *Notifier) SendTest(ctx context.Context, samples bool) ([]string /*outcomes*/, error)
func DashboardURL(cfg *config.Config, env URLEnv) string
func IncidentKey(class, target, fy, code, extra string) string        // 03 s7.2; "" target/fy -> "-"
func HasRepeatCadence(class, kind string) bool                        // R3 D, s6.7 (pure)

type Event struct {               // a non-run raise
    Code   string                 // 03 s6 code; kind, critical, class come from faults.Lookup(code)
    Target, FY, Guard, Extra string
    RunID  *int64
    Vars   map[string]string      // template variables for faults.Render
}
type ReportMail struct { Subject, HTML, Text string; Attachments []mail.Attachment; RunID int64 }
```

| Function | Called by |
|---|---|
| `OnRunEnd` | runner terminal.go (every terminal row of backup, weekly_audit, report, maintenance), runner sweep (ABANDONED rows), sched tick (MISSED gap and superseded rows), audit (audit rows via runner) |
| `AuditEnd` | audit (13), once per audit occurrence after its last row (R3 F) |
| `Raise` | runner finish (AAM-NAS-06), maint (AAM-FY-01, AAM-FY-03), audit (AAM-FY-02), watchdog (AAM-SYS-03, AAM-SVC-01..04) |
| `CloseKey` / `CloseFor` | runner (shutdown_ok), maint (condition_gone, clock_ok), watchdog (service_ok), decision service (extend_final, retire_folder: `decision`) |
| `OneOff` | app (AAM-SYS-10 after auto-restore) |
| `SendReport` | report (16) |
| `Flush` | runner light worker, woken at least once per tick (spec 08 step 2) |
| `Ping` | runner (occurrence start/end of backup occurrences) |
| `WriteLastGood` | app (after every valid config load), cli/web after `set-secret smtp_password` |
| `ReadLastGood` | watchdog fallback.go |
| `SendTest` | cli `mail-test` |
| `DashboardURL` | web (links), report, compose |

Required from other modules: `store` (02: incidents incl. `Incident.Job` (R3 ER-10), notifications, settings, runs reads, `OccurrenceGood`), `mail.Send` (15),
`faults.Lookup`, `faults.Render` (04), `status.Category`, `status.IsGood`, `status.Label`, `status.ClosesIncident` (03),
`config` (01), `secrets.Store` (Get; R3 F: one secrets API; `Deps.Secrets` is a `func() (secrets.Secrets, error)` wrapper over it), `winsys` event log + Protect (21), `paths` (28), `applog` event names (25).

## s4 Data owned
- Tables `incidents` (all writes), `notifications` (all writes) - 03 s3.4, s3.5.
- Settings `mail_banner` (03 s3.7).
- File `Root\last_good_alerts.json` (03 s10.7), temp `last_good_alerts.json.tmp` (PROPOSED-ADD name).
- Reads: runs, settings (`baseline_since:<t>`), run folders (`locked.txt`), config, secrets.

## s5 States and transitions

Incident (one row per key):

| State | Condition | Transitions |
|---|---|---|
| absent | no row | raise -> NEW |
| HELD | open, `held_until` set, `first_mailed_at` NULL | follow-up good -> CLOSED (no mail); follow-up non-good / `now > held_until` and follow-up not started / crash loop -> SENDING |
| PENDING | open, not held, `first_mailed_at` NULL (first send failed or not yet attempted) | send ok -> MAILED; Flush retries after `MailResendAfter` (PROPOSED) |
| MAILED | open, `first_mailed_at` set | repeat due -> MAILED (sends+1); close -> CLOSED (+ RESOLVED if class allows) |
| CLOSED | `closed_at` set | new raise -> NEW (fresh lifecycle on the same key, 03 s3.4 reset) |

NEW is transient: it becomes HELD (deferrable with follow-up) or is sent at once (SENDING -> MAILED or PENDING).
Mail banner: `''` -> `AAM-MAIL-01` (535/534) or `AAM-MAIL-02` (other final failure) -> `''` on the next SENT; MAIL-01 is never overwritten by MAIL-02.

## s6 Algorithms

### s6.1 OnRunEnd(run, info) (I/O)
0. (R3 F, revised 2026-11-28) Idempotent per effect, not per call. The sweep re-offers old ABANDONED rows (07 s6.12), so each effect is checked on its own and a re-offer completes whatever did not finish:
   - step 1 (Event Log) is skipped when a `notifications` row with `run_id = run.ID` and `kind = 'EVENTLOG'` exists (the marker, s6.10).
   - step 5 (raise) is skipped only when the incident for its key (s6.2) already has `LastRunID == run.ID`.
   - steps 2-4 (closing, RetiredFY close, follow-up release) ALWAYS run; each does nothing when nothing is left (a released incident has no hold; a closed incident is not in OpenIncidents).
1. Event Log (s6.10) for the terminal status per 03 s4.1 column (statuses without an ID write nothing and no marker). After the attempt, insert the `EVENTLOG` marker row (step 0) whatever the write outcome (`WRITTEN` or `WRITE_ERROR`, `incident_key` NULL).
2. Closing (s6.5) over `OpenIncidents(target=run.Target)` for every terminal row (good or not; a FAILED run whose verdicts contain `G1 PASS` still closes a G1 block).
3. If `info.RetiredFY != ""`: `CloseKey(IncidentKey("final", run.Target, info.RetiredFY, "AAM-FY-01", ""), "good_run")` (RESOLVED if mailed).
4. Follow-up release: `IncidentsByFollowup(run.ID)`; for each still open after step 2 and still held (a released incident has no hold, so a re-offer does not mail again): if `status.IsGood(run.Job, status.Status(run.Status))` the incident was not closed by its own rule -> release (mail now, fail toward telling); if not good -> release (03 s18.10 b): clear hold and send now (s6.3).
5. Raise for the outcome using the table s6.1a. Skip when the code's class is `mail` or the job is not backup/weekly_audit/report/maintenance. Also skip when the incident for `IncidentKey(class, run.Target, run.FY, code, "")` already has `LastRunID == run.ID` (raised for this run before a crash). s6.2 sets `LastRunID` on every raise, so a crash between step 4 and this raise leaves it unset and the raise runs.
6. LOCKED_FILES: run s6.8 escalation for (target, fy). Any good backup row: s6.8 closing for open `locked` incidents of (target, fy).
7. `info.FirstUploadDone`: `OneOff(INFO, "AAM-RUN-07", vars, &run.ID)`.

Table s6.1a (03 s7.4; first match):

| Row status / reason | Code | Deferral candidate |
|---|---|---|
| SUCCESS, LOCKED_FILES, RETIRED, VERIFIED, PENDING_BACKUP | none | - |
| COPY_ONLY | AAM-DEL-01 | no |
| PARTIAL first_upload | none | - |
| PARTIAL time_limit | AAM-RUN-01 | no |
| PARTIAL errors | AAM-RUN-02 | no |
| BLOCKED (any reason) | `run.FaultCode` (guard from reason: g1 -> G1, target -> TARGET, backstop -> BACKSTOP) | no |
| FAILED | `run.FaultCode` | yes if `info.Followup != nil` |
| CHECK_FAILED | `run.FaultCode` (AAM-CHK-01/02) | no |
| MISSED gap / superseded | AAM-RUN-06 | yes if `info.Followup != nil` |
| MISSED budget | AAM-RUN-03 | no |
| ABANDONED and `info.CrashLoop` | AAM-RUN-05 (critical) | no; also release held incidents (s6.4 d) |
| ABANDONED | AAM-RUN-04 | yes if `info.Followup != nil` |
| AUDIT_INCOMPLETE | AAM-AUD-02 | no |
| AUDIT_FAILED | AAM-AUD-01 | no |
A required `run.FaultCode` that is NULL -> code `AAM-SYS-13`, log ERROR event `incident` "fault code missing on run <id>" (fail loud, still mail).
Kind, critical and class come from `faults.Lookup(code)` (03 s6 columns). Key = `IncidentKey(class, run.Target, run.FY, code, "")`.

### s6.2 raise(tx-scope, ev, followup) (I/O; one `store.Write` tx for the row change, the mail outside the tx)
1. `inc := GetIncident(key)`.
2. If nil or closed: build a fresh row: class, kind, critical, fault_code, target, fy, guard, `job` (R3 ER-10: the raising run's job, '' for non-run raises; set for every `run_failed` incident, mandatory when target is ''), `opened_at=now`, `last_run_id`, `sends=0`, all mail fields NULL, `closed_at`/`close_note` NULL, `detail_json` = vars. Then:
   - `Deferrable(...)` true and followup != nil: `held_until = HeldUntil(followup)`, `followup_run_id = followup.ID`; PutIncident; insert notification row outcome `HELD` (kind, audience alerts, subject composed, incident_key); log `incident` "held". Return.
   - else PutIncident, then send now (s6.3).
3. If open:
   - Update `last_run_id`, `detail_json` (newest vars), `critical = old || new`.
   - Kind upgrade: if `inc.Kind == WARNING` and new kind `ACTION`: set kind ACTION; if not held, send now (escalation sends at once; threaded to `root_message_id` when one exists).
   - If held and `followup != nil` and `followup.ID != inc.FollowupRunID`: the new raise comes from the follow-up (or a later run) - release: clear hold, send now (03 s18.10 b).
   - If held otherwise: keep holding (PutIncident).
   - If PENDING (never mailed, not held): send now.
   - If MAILED and no upgrade: no mail; insert notification row outcome `SUPPRESSED` with error "already reported at <first_mailed_at>; next reminder <NextRepeatAt or never>". PutIncident.
4. Same key raised twice by the same run (idempotency): if `inc.LastRunID == runID` and open: no mail, no notification row.

### s6.3 send(incident, kind) (I/O)
1. `cfg := Config()`. Recipients for audience `alerts` (s6.9). Empty -> notification outcome `NO_RECIPIENTS`; incident stays PENDING.
2. `sec, err := Secrets()`; error -> outcome `FAILED_PERM`, error `AAM-SYS-14`, banner `AAM-MAIL-02`; incident PENDING.
3. Compose (s6.9): first mail of the lifecycle = no In-Reply-To; repeat, escalation and RESOLVED = In-Reply-To/References `root_message_id` when set.
4. `res := Send(ctx, settings(cfg), sec.SMTPPassword, mail)`.
5. Insert notification row: kind (ACTION/WARNING/RESOLVED), audience, subject, outcome = res.Outcome, error, smtp_code, message_id, run_id, incident_key.
6. On SENT: `first_mailed_at` (if NULL) = now, `root_message_id` (if NULL) = res.MessageID, `last_sent_at` = now, `sends += 1`; banner clear (s6.11). Else banner set (s6.11); Event Log 210 (s6.10).
7. Log `mail` with outcome, code, attempts (never the password, never recipient addresses beyond count).

### s6.4 Deferral (pure part `deferral.go`; 03 s18.10)
- `Deferrable(status, reason string, f faults.Fault, followup *store.Run) bool` = followup != nil AND not critical AND status in {FAILED, MISSED (gap or superseded), ABANDONED}. BLOCKED, COPY_ONLY, CHECK_FAILED, PARTIAL, AUDIT_* and critical codes never defer. (A FAILED row has a follow-up only when the runner wrote a retry row, i.e. the fault is retryable.)
- `HeldUntil(f store.Run) time.Time` = (`f.NotBefore` if set, else `f.EnqueuedAt + RetryAfter`) + `FollowupGrace`.
- Release rules: (a) follow-up ends good -> closing rules close it; no mail, no RESOLVED (never mailed). (b) follow-up ends non-good -> mail now (s6.1 step 4 / s6.2 step 3). (c) Flush: `now > held_until` and the follow-up row is QUEUED or no longer exists -> mail now; RUNNING -> keep holding. (d) crash loop: the sweep's crash-loop ABANDONED row is the follow-up of the held RUN-04 incident, so (b) releases it in the same OnRunEnd; additionally every open held incident whose `followup_run_id` belongs to the same (occurrence, fy) is released.
- `close_note=superseded_by_followup` (03 s18.10) is not used: 03 applies it when the follow-up raised the **same** key, but with one row per key the held row simply becomes MAILED (one mail, not two). A different key releases the held incident (it mails) and raises its own. See Errata candidate EC-NTF-2.

### s6.5 Closing (pure decision + store writes)
For each open incident `inc` of the run's target:
0. (R3 ER-10) Incident set: `OpenIncidents(target = run.Target)`. When `run.Target == ""` (report, maintenance) only incidents with `inc.Target == ""` AND `inc.Job == run.Job` are candidates, so a good weekly_report run closes its own earlier `run_failed` incident and never an unrelated one.
1. FY filter: proceed only if `inc.FY == ""` or `inc.FY == run.FY` or (`inc.Class == "blocked"` and `*inc.Guard == "TARGET"`). (R3 ER-08: TARGET-guard incident keys carry fy `-`, so they are target-wide by key as well.)
2. Run-based classes (`run_failed`, `blocked`, `copy_only`, `crash_loop`, `stale`): `status.ClosesIncident(status.Incident{Class, Guard, Target, FY, Job}, status.Outcome{Job, Target, FY, Status, Mode, Verdicts}) (closes bool, note string)` (spec 03_status, closes.go; the outcome is built from the run row and its `detail.verdicts`). `stale` incidents have fy "" (target-wide). Class `audit` is NOT closed per row (R3 F: occurrence-level, 13 wins over this spec's earlier per-row rule): it is closed only by `AuditEnd` (s3), so one VERIFIED pass of an occurrence cannot close an incident that another pass of the same occurrence is about to re-raise.
3. Note: `good_run`, `guard_passed`, `sync_good`, `audit_ok` per 03 s7.3.
4. Close: `CloseIncident(key, now, note)`. RESOLVED (s6.6) if `inc.FirstMailedAt != nil` and the class's RESOLVED column is "if mailed" (or "good run only" for `final` with note `good_run`).
Owner-module closes (`CloseKey`/`CloseFor`): classes `clock` (clock_ok), `shutdown` (shutdown_ok, no RESOLVED), `service` (service_ok), `system` (condition_gone, no RESOLVED), `final`/`retired_changed` (decision: no RESOLVED, E-07), `blocked` G1 via retire_folder (decision, RESOLVED if mailed), `locked` (file_copied).

### s6.6 RESOLVED mail
Subject `[AAM RESOLVED] <firm_name> - <title of the incident's fault code>`; body = resolved.tmpl (what was wrong, when first reported, which run fixed it, link). In-Reply-To/References = `root_message_id`. Recorded as notification kind RESOLVED. A failed RESOLVED mail is not retried (the incident is closed); outcome recorded.

### s6.7 Repeats (pure `repeats.go`)
`NextRepeatAt(class, kind string, critical bool, firstMailed, lastSent time.Time, sends int) (time.Time, bool)`:

| Class | Rule |
|---|---|
| `run_failed`, `audit`, `service` | ACTION: `lastSent + FailureRepeat`; WARNING: never |
| `crash_loop`, `stale`, `clock` | `lastSent + FailureRepeat` |
| `blocked`, `copy_only`, `locked` | decision cadence `DecisionReminders`: reminder k (k = sends, 1-based count of mails already sent) due at `firstMailed + d_k` with d_1=1 d, d_2=3 d, d_3=7 d, d_k = 7 d + (k-3)*7 d for k >= 4 |
| `final`, `retired_changed`, `shutdown`, `system`, `mail` | never |
`HasRepeatCadence(class, kind string) bool` (pure, ADDED-R3, used by the watchdog overdue rule and `Overdue` suppression, 03 s18.13): true exactly when the table above gives a repeat for that (class, kind): ACTION of `run_failed`, `audit`, `service`, `crash_loop`, `stale`, `clock`, `blocked`, `copy_only`, `locked`; false for every WARNING and for `final`, `retired_changed`, `shutdown`, `system`, `mail`.
Flush sends a repeat when `now >= NextRepeatAt`. Repeat subject = the original subject; body adds the line "First reported <first_mailed_at IST>. Reminder <sends>." (from the template variable `Reminder`).

### s6.8 Locked-files escalation (pure `locked.go`, 03 s18.12)
`LockedEscalations(rows []LockedRow, baselineSince *time.Time) []LockedPath` with `LockedRow{RunID int64; StartedAt time.Time; Good bool; Paths map[string]string /*lower -> original*/}`, rows newest first (from `BackupRowsNewestFirst(target, fy, 0)`; I/O wrapper fills Paths from `detail_json.locked_paths`, and from `run_dir\locked.txt` when `locked_count > len(locked_paths)`).
1. Candidates = paths of the newest row.
2. P escalates if (a) `len(rows) >= LockedEscalationRuns` and P is in each of the newest `LockedEscalationRuns` rows; or (b) `baselineSince != nil`, the rows with `StartedAt >= baselineSince` number at least 2, and P is in every one of them.
3. N (days in the text) = number of consecutive newest rows containing P.
4. Each result raises ACTION `AAM-LCK-01`, key `IncidentKey("locked", t, fy, "AAM-LCK-01", hex(sha1(lower(P)))[:12])`, vars `path`=P, `days`=N. Open MAILED incidents are not re-mailed (repeat cadence applies).
Closing: for every good backup row of (target, fy) and every open `locked` incident of (target, fy): if `lower(detail.path)` not in the row's paths -> close `file_copied`, RESOLVED if mailed. (A deleted source file is no longer locked, so this covers "file no longer exists".)

### s6.9 Composition (`compose.go`)
- Recipients: audience `alerts` -> `cfg.Notifications.Alerts`, empty -> `Reports`; audience `reports` -> the reverse (03 s7.1). Duplicates removed case-insensitively.
- From = `cfg.Notifications.Sender` (equals smtp_username, validated; Gmail rule). Settings = host, port, username, sender.
- Subject per 03 s7.1: ACTION `[AAM ACTION] <firm_name> - <title>`, critical `[AAM CRITICAL] ...`, WARNING `[AAM WARNING] ...`, RESOLVED, INFO `[AAM INFO] ...`. `<title>` = `faults.Render(code, vars).Title`.
- Body (action.tmpl / warning.tmpl / info.tmpl): firm name, the 4 parts of `faults.Render` (What happened, Is data at risk, Steps (1-2), Link), the run reference ("Run <id>, <target label>, <fy>"), the dashboard link `DashboardURL(cfg) + "/runs/<id>"` when a run id is known else `+ "/status"`, footer "If you do not get Monday's weekly report, call us." Plain-text part = the same fields joined by blank lines.
- No attachments on any alert (ACTION, WARNING, RESOLVED, INFO). `SendReport` is the only path with attachments.
- `DashboardURL`: `cfg.Dashboard.PublicURL` without trailing `/` if set; else `https://<host>:<port>` where port = port of `dashboard.listen`, host = `Env.Hostname()` if `Env.LookupHost(host)` succeeds, else the first non-loopback IPv4 of `Env.LocalIPv4()`, else the hostname anyway.

### s6.10 Event Log (`eventlog.go`)
Run end: ID per 03 s4.1 column via `status` (200 Information, 201 Warning, 202 Error, 203 Error; R3: ids renumbered into 1..1000 by 21 s6.11, 03 s12 to follow); message `"<Label> - <job> <target> <fy> run <id> <code>"` (empty parts omitted). Mail failure (any final outcome FAILED_TEMP or FAILED_PERM): 210 Error (R3 id, 03 s12; was 2100), message `"<AAM-MAIL-01|02>: <subject> - <error>"`. Event Log write errors: log `eventlog` WARN, never fail the caller.

### s6.11 Banner (`banner.go`)
- Outcome FAILED_PERM with smtp_code 535 or 534 (534 UNVERIFIED, SPK-16): `mail_banner = {"code":"AAM-MAIL-01","since":<existing since or now>}`.
- Other FAILED_TEMP/FAILED_PERM/secrets error: if banner empty or MAIL-02 keep/set `{"code":"AAM-MAIL-02","since":...}`; never replace MAIL-01.
- SENT: set `''` if not already empty; log `mail` "banner cleared".
- No incident row is created for class `mail` (the banner is its state; 03 s7.3 row `mail` "no mail possible"). See EC-NTF-3.

### s6.12 Flush (light worker; idempotent)
1. `HeldExpired(now)` (the same rule as `ReleaseDueHolds`, which the tick calls before Flush): for each, look up the follow-up row; RUNNING -> skip; QUEUED, terminal non-good, or missing -> clear hold and send now.
2. Open MAILED incidents: `NextRepeatAt` <= now -> send repeat (sends+1).
3. Open PENDING incidents (not held, never mailed): if `LastNotificationFor(key)` is nil or older than `MailResendAfter` (PROPOSED-ADD constant 30 min) -> send now.
4. Each step stops early on ctx cancel. One SMTP failure does not stop the other incidents, but after a MAIL-01 outcome the rest of this Flush skips sending (every send would fail the same way; avoids hammering Gmail) and records nothing for them.

### s6.13 Healthcheck (`healthcheck.go`, 03 s18.13)
`url = trimSuffix(cfg.Notifications.HealthcheckURL, "/")`; "" -> no-op. PingStart -> GET `url + "/start"`, PingSuccess -> GET `url`, PingFail -> GET `url + "/fail"`. Client timeout `HealthcheckTimeout`, no retry, no redirects beyond the default; status not 2xx or error -> log `healthcheck` WARN with host only (the path is a capability URL; never logged). Never returns an error to the caller.

### s6.14 last_good_alerts.json (`lastgood.go`, 03 s10.7)
WriteLastGood(cfg): fields of 03 s10.7, `public_url` = resolved `DashboardURL(cfg)`, `smtp_port` int, lists as arrays, `written_at` = now. `smtp_password_dpapi` = base64(Protect(secrets SMTP password)); if secrets cannot be read, keep the value from the existing file (read it, keep the field), else "". Write tmp, fsync, rename. Errors logged, returned. ReadLastGood: JSON decode, base64 decode, unprotect -> password; any failure -> error (watchdog logs; cannot fall back further).

### s6.15 OneOff, SendReport, SendTest
- OneOff(kind, code, vars, runID): no incident row; composes per s6.9 (INFO audience `reports`, WARNING audience `alerts`); records a notification with `incident_key` NULL. Used for AAM-SYS-10 (WARNING) and AAM-RUN-07 (INFO).
- SendReport: audience `reports`, kind REPORT, attachments as given, subject as given (report builds it per 03 s7.1); returns the outcome string; banner rules apply.
- SendTest(samples=false): one INFO mail per audience (`alerts` list, then `reports` list); the second is skipped when its address set equals the first. Subject `[AAM INFO] <firm_name> - Test mail` (PROPOSED-ADD title). samples=true: additionally one mail per template (ACTION, WARNING, RESOLVED, INFO) with fixed sample vars for code `AAM-CLD-01`, recorded as INFO with `incident_key` NULL.

## s7 External commands and system calls
No commands. HTTP GET (healthcheck) through `Deps.HTTP`; Event Log through winsys; file write (last_good_alerts.json); DPAPI Protect.

| Call | Error handling |
|---|---|
| mail.Send | outcome recorded; banner; 210 |
| HTTP GET | logged only |
| Event Log | logged only |
| Protect / file write | WriteLastGood returns error; app logs ERROR; previous file stays |

## s8 Config keys and constants used
Keys: `firm_name` (subjects/body), `notifications.smtp_host`, `smtp_port`, `smtp_username`, `sender`, `alerts`, `reports`, `healthcheck_url`, `dashboard.listen` (port), `dashboard.public_url`.
Constants: `RetryAfter`, `FollowupGrace` (deferral); `FailureRepeat`, `DecisionReminders` (repeats); `LockedEscalationRuns`, `LockedPathsCap` (locked); `HealthcheckTimeout`; PROPOSED-ADD `MailResendAfter` = 30 min.

## s9 Logging and events
Events: `incident` (opened, held, released, escalated, closed - with `code`, `target`, `fy`, `run_id`), `mail` (outcome, attempts, smtp_code), `healthcheck`, `eventlog`. Event Log IDs 200-203, 210 (R3: renumbered, 21 s6.11). Notifications rows for every outcome incl. HELD and SUPPRESSED.

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| Crash after incident row written, before mail | PENDING; Flush sends within `MailResendAfter` after restart |
| Crash after mail sent, before row update | mail may be sent twice (accepted: at-least-once) |
| Clock jump forward | holds/repeats may fire early (at most one extra mail per incident) |
| Clock jump back | repeats delayed until time passes again; no crash |
| Runtime disk full | DB write fails -> OnRunEnd returns error; runner logs; next Flush retries |
| SMB flap / rclone hang | n/a (handled through run outcomes) |
| DB locked/busy | error returned; caller logs; Flush retries next tick |
| Config invalid | service not running; watchdog fallback (spec 18) |
| Secrets unreadable | FAILED_PERM `AAM-SYS-14`, banner MAIL-02, incident PENDING |
| Gmail 535 | FAILED_PERM, banner MAIL-01, Event Log 210; Flush stops sending for this round |

## s11 Security notes
- Password from secrets only, passed to `mail.Send`; never logged, never in notifications.error.
- Recipient addresses are not logged (count only); the healthcheck path is not logged.
- `last_good_alerts.json` holds the password only as a machine DPAPI blob.

## s12 Must NOT be in this module
rclone, guard or FY logic (runner/fy decide RetiredFY, CrashLoop, FirstUploadDone); SMTP protocol (mail); report content (report); watchdog fallback sending (watchdog uses ReadLastGood + mail.Send itself); deciding statuses.

### Compared with v1 (`core/notify.py`, `core/alert_class.py`)
Kept: one alert path that never breaks a backup; every outcome recorded; recipients fallback between lists; 5xx permanent vs 4xx retried (in mail); RESOLVED threaded with In-Reply-To/References; one FY never closes another FY's incident; escalation sends at once.
Dropped: per-class on/off switches (`send_on_failure`, `alerts.send_*`; ACTION was never switchable) - every class is on; `repeat_cooldown_hours` and `stale_repeat_hours` keys (constants `FailureRepeat` and per-class cadence); `duplicate_window_seconds` (the open incident row deduplicates); `incident_quiet_days` (explicit close rules); attachment ladder and support-log attachments on alerts (none now); `SENT_PARTIAL` and audience `both` (mail-test sends per list); `DISABLED` outcome; in-process fallback notice (the watchdog fallback replaces it); `X-AAM-*` headers.
Added: deferral (F15), decision cadence (F29), incident table with explicit lifecycle, Event Log, healthcheck, banner.

## s13 Tests
Component tests use a temp store, `testsupport/smtpsink` behind the real `mail.Send`, a fake Event Log, `httptest.Server` for healthcheck, fakeclock.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| NTF-001 | component | FAILED without follow-up mails at once | FAILED AAM-CLD-03 | 1 mail `[AAM ACTION] Firm - Google Cloud refused the login`; incident MAILED; notification SENT | M1 |
| NTF-002 | unit | IncidentKey | classes of 03 s7.2 examples | exact strings, "-" for empty | M1 |
| NTF-003 | unit | subjects | each kind, critical | exact 03 s7.1 forms | M1 |
| NTF-004 | unit | recipients fallback | alerts empty, reports empty, duplicates | 03 s7.1 | M1 |
| NTF-005 | component | NO_RECIPIENTS | both empty (bypassing validation) | outcome NO_RECIPIENTS; PENDING | M1 |
| NTF-006 | unit | DashboardURL | public_url set/trailing slash; empty + resolvable name; unresolvable -> IP; no IP | as s6.9 | M1 |
| NTF-007 | component | body contains 4 parts + link `/runs/<id>` + firm name; no attachments | | | M1 |
| NTF-008 | component | blip healed: FAILED with retry row, retry SUCCESS | | 0 mails; HELD row then incident closed good_run; no RESOLVED | M2 |
| NTF-009 | component | retry fails again (same key) | | exactly 1 mail after the retry ends | M2 |
| NTF-010 | component | retry fails with a different key | CLD-01 then CLD-03 | held CLD-01 mailed + CLD-03 mailed | M2 |
| NTF-011 | component | follow-up never starts | Flush at held_until - 1 s / + 1 s | none / 1 mail | M2 |
| NTF-012 | component | follow-up RUNNING past held_until | | held until it ends | M2 |
| NTF-013 | component | crash -> after_crash retry good | ABANDONED + retry | 0 mails | M2 |
| NTF-014 | component | crash loop | second ABANDONED with CrashLoop | RUN-05 critical mail + held RUN-04 released (2 mails) | M2 |
| NTF-015 | unit | Deferrable table | each status x followup x critical | per s6.4 | M2 |
| NTF-016 | unit | HeldUntil | not_before set / nil | values incl. FollowupGrace | M2 |
| NTF-017 | component | MISSED gap with newer occurrence that ends good | | 0 mails | M2 |
| NTF-018 | component | re-raise of MAILED incident | nightly FAILED | SUPPRESSED row, no mail | M2 |
| NTF-019 | component | same run raises twice | | one row, no SUPPRESSED | M2 |
| NTF-020 | component | escalation WARNING -> ACTION same key (forced via test fault entry) | | mail at once, In-Reply-To root | M2 |
| NTF-021 | unit | NextRepeatAt | each class/kind; decision cadence k=1..6 | 1d,3d,7d,14d,21d,28d; FailureRepeat; never | M2 |
| NTF-022 | component | Flush sends repeat at boundary | now = due - 1 s / due | none / one, threaded | M2 |
| NTF-023 | component | closing by good run, FY filter | incidents for FY26-27 and FY25-26, run FY26-27 good | only FY26-27 closed; RESOLVED for mailed one only | M2 |
| NTF-024 | component | TARGET-guard incident closes across FY | blocked TARGET FY25-26, run FY26-27 with TARGET PASS | closed guard_passed | M2 |
| NTF-025 | component | COPY_ONLY closes only on SYNC good | COPY_ONLY run good; SYNC run good | open; closed sync_good | M2 |
| NTF-026 | component | FAILED run with G1 PASS closes G1 block | | closed | M2 |
| NTF-027 | component | never-mailed closed -> no RESOLVED | | | M2 |
| NTF-028 | component | RESOLVED threading | | In-Reply-To and References = root_message_id | M2 |
| NTF-029 | component | reopen after close resets lifecycle | | sends 0, first_mailed_at NULL, new mail | M2 |
| NTF-030 | component | final closed by decision | extend_final | no RESOLVED (E-07) | M4 |
| NTF-031 | component | final closed by good run (RetiredFY) | mailed | RESOLVED | M4 |
| NTF-032 | component | Gmail 535 | sink replies 535 | FAILED_PERM; banner MAIL-01; Event Log 210; PENDING | M1 |
| NTF-033 | component | next SENT clears banner | | banner '' | M1 |
| NTF-034 | component | MAIL-02 does not replace MAIL-01 | | | M1 |
| NTF-035 | component | Flush stops after 535 | 3 PENDING | one attempt | M2 |
| NTF-036 | component | PENDING resend after MailResendAfter | | boundary | M2 |
| NTF-037 | component | secrets unreadable | | FAILED_PERM AAM-SYS-14, banner MAIL-02 | M1 |
| NTF-038 | component | Event Log per status | every s4.1 status | IDs and types | M2 |
| NTF-039 | component | healthcheck | start, success, fail, url with trailing '/', url "", server 500, timeout | paths; logged only | M1 |
| NTF-040 | component | last_good_alerts.json | write; read back password; secrets unreadable keeps old blob | | M1 |
| NTF-041 | unit | LockedEscalations (a) | 7 rows with P; 6 rows; P missing in row 4 | escalate; no; no | M6 |
| NTF-042 | unit | LockedEscalations (b) | baseline_since, 2 rows since with P; 1 row | escalate; no | M6 |
| NTF-043 | unit | case-insensitive compare and key hash | `A.xlsx` vs `a.xlsx` | one key = sha1("a.xlsx")[:12] | M6 |
| NTF-044 | component | locked from locked.txt beyond cap | locked_count > cap | path found | M6 |
| NTF-045 | component | locked closes on file_copied | | | M6 |
| NTF-046 | component | INFO RUN-07 on FirstUploadDone to reports audience | | | M3 |
| NTF-047 | component | OneOff SYS-10 | | WARNING, incident_key NULL | M1 |
| NTF-048 | component | SendReport with CSV attachment | | attachment present, audience reports | M6 |
| NTF-049 | component | SendTest lists equal | alerts == reports | 1 mail | M1 |
| NTF-050 | component | missing fault code on FAILED row | | AAM-SYS-13 mail + ERROR log | M2 |
| NTF-051 | component | PARTIAL first_upload | | nothing | M3 |
| NTF-052 | component | class mail skipped | report run FAILED AAM-MAIL-02 | no raise | M6 |
| NTF-053 | component | AuditEnd (R3 F) | occurrence rows VERIFIED, PENDING_BACKUP: open AUD-01 incident; then VERIFIED, AUDIT_FAILED | first: AuditEnd(allOK=true) closes `audit_ok` (+RESOLVED if mailed); second: allOK=false closes nothing | M6 |
| NTF-054 | component | audit incident not closed per row (R3 F) | row 1 VERIFIED then row 2 AUDIT_FAILED of one occurrence with open AUD-01 | incident stays open after row 1's OnRunEnd | M6 |
| NTF-055 | component | empty-target job match (R3 ER-10) | open `run_failed` incident job=weekly_report target ''; good maintenance run, then good weekly_report run | stays open; closed `good_run` | M6 |
| NTF-056 | component | per-effect idempotence: crash after release mail, before AAM-RUN-05 raise | ABANDONED CrashLoop run; held RUN-04 incident released by this run's follow-up (mail sent); fault injected after step 4, before step 5; then the same run re-offered to OnRunEnd | second call: no second Event Log write (marker exists), no second release mail, AAM-RUN-05 raised once (incident LastRunID = run.ID) | M2 |
| INT-NTF-001 | integration | real Event Log source write | VM | entries visible with IDs | M2 |

## s14 Mutation-check targets
- `Deferrable` exclusions (critical, BLOCKED, COPY_ONLY, CHECK_FAILED) - NTF-015.
- `now > held_until` (strict) and RUNNING skip - NTF-011/012.
- FY filter `inc.FY == run.FY || inc.FY == "" || TARGET` - NTF-023/024.
- `first_mailed_at != nil` before RESOLVED - NTF-027.
- decision cadence offsets and `k >= 4` - NTF-021.
- LockedEscalationRuns `>=` and "at least 2 rows since baseline" - NTF-041/042.
- banner MAIL-01 precedence - NTF-034.

## s15 UNVERIFIED items and open questions
- Gmail 534 vs 535 for a revoked/wrong app password (SPK-16).
- PROPOSED-ADD: constant `MailResendAfter` (30 min), title "Test mail" for mail-test, temp file `last_good_alerts.json.tmp`.
- EC-NTF-1 (R3 ER-08, RESOLVED): TARGET-guard incident keys use fy `-` (target-wide), one mail across 2-3 FY passes.
- EC-NTF-2: `superseded_by_followup` close note cannot occur with one row per key.
- EC-NTF-3: class `mail` implemented as banner only.
- (R3 ER-10, RESOLVED) Report-run failure with target "" creates a `run_failed` incident with `job='weekly_report'`; the next good run of that job closes it (s6.5 step 0).
