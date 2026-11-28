# 16 internal/report - weekly and monthly reports (model, HTML, CSV, PDF)

## s1 Purpose and scope

Builds the weekly report (previous Mon-Sun) and the monthly report (previous calendar month) from the DB as a
pure `Model`, renders it as an HTML mail body, a CSV attachment and (from M7) a PDF attachment, and hands the
mail to `notify.SendReport`. The same renderers serve dashboard downloads (`/reports/{kind}/{period}.{html|csv|pdf}`).
An empty period still produces a report (line `AAM-RPT-01`, badge AT RISK).

Implements: architecture s6.1 report jobs, s7.5 (reports audience, CSV, PDF from M7); F29 (open decisions listed),
F38 ("mail OK" line); UX doc s2.4 (badge, key numbers, timeline). Prefix RPT-001..

Display names (Cloud Backup, Office NAS Backup, Daily Check, Weekly Safety Audit, FY wording) come only from the naming contract in `03_DATA_AND_FORMATS.md` s7.0; RPT golden tests assert them.

## s2 Files

| File | Responsibility |
|---|---|
| `period.go` | `Weekly`, `Monthly`, `ParsePeriod`, `Period.ID/Label` (pure) |
| `model.go` | `Input`, `Build(...) Model`, badge rules (pure) |
| `html.go` | `RenderHTML(Model) (string, error)` with `templates/weekly.html.tmpl`, `monthly.html.tmpl` |
| `csv.go` | `RenderCSV(Model) ([]byte, error)` |
| `pdf.go` | `RenderPDF(Model) ([]byte, error)` (maroto/v2; M7) |
| `templates/weekly.html.tmpl`, `templates/monthly.html.tmpl` | mail bodies |
| `*_test.go`, `testdata/golden_*.html`, `testdata/golden_*.csv` | RPT-* |
| `run.go` (PROPOSED-ADD) | job driver `Run` and download `Render` (I/O: store reads, notify send) |

Note: 01 s4 lists no file for the I/O driver. This spec places it in `internal/report/run.go`
(Catalogue gap CG-RPT-1); Opus adds the line to 01 s4 before the chunk is built.

## s3 Public API

```go
type Kind string                       // "weekly" | "monthly"
type Period struct { Kind Kind; Start, End time.Time }     // half-open [Start, End), IST
func Periods(kind Kind, now time.Time, retentionDays int) []Period   // completed periods whose Start >= now - retentionDays, newest first (web /reports, 17 s6.11)
func Weekly(scheduledFor time.Time) Period     // R3 I: Tue 00:00 IST of the previous week .. Tue 00:00 IST after the report Monday (the report Monday's 01:00 night IS inside)
func Monthly(scheduledFor time.Time) Period    // 1st of previous month 00:00 .. 1st of this month 00:00
func ParsePeriod(kind Kind, id string) (Period, error)   // weekly "YYYY-MM-DD" (the REPORT Monday), monthly "YYYY-MM"
func (p Period) ID() string            // weekly: the report Monday's date "2026-11-23" (R3 I: was Start date); monthly "2026-11"
func (p Period) Label() string         // weekly: "2026-11-17..2026-11-23" (Start date .. End-1 day); monthly: "Nov 2026"

type Input struct {                    // filled by run.go from store; Build is pure over it
    Kind Kind; Period Period; FirmName string; GeneratedAt time.Time; AppVersion string
    Targets []TargetInput              // enabled targets in job-table order: cloud, then nas
    OpenIncidents []store.Incident     // at GeneratedAt
    Notifications []store.Notification // created_at in period
}
type TargetInput struct {
    Target string; FirstUpload bool
    BackupRows []store.Run             // job backup, scheduled_for in period, all statuses
    AuditRows  []store.Run             // job weekly_audit, scheduled_for in period
    LastAudit  *store.Run              // newest terminal weekly_audit row of the target (any time)
    NewestGoodPerFY []store.Run        // LastGoodForFY for each FY seen in BackupRows plus the current FY
    LastGood   *store.Run              // LastGoodForTarget
}
type Badge string                      // "PROTECTED" | "ATTENTION NEEDED" | "AT RISK"
type Model struct {
    Kind Kind; Period Period; FirmName string; GeneratedAt time.Time; AppVersion string
    Badge Badge; BadgeReasons []string
    NoBackups bool                                     // AAM-RPT-01
    Targets []TargetSummary
    OpenDecisions []OpenItem                           // F29
    Exceptions []Exception
    Mail MailLine
    Timeline []TimelineDay
}
type TargetSummary struct {
    Target, Label string                               // label "online backup (Google Cloud)" / "office NAS backup"
    NightsGood, NightsTotal int
    LastGoodAt *time.Time
    Data []FYData                                      // per FY: files, bytes at the last good run (see s6.3)
    LastAudit *AuditLine                               // nil = "No audit yet"
    FirstUpload bool
}
type FYData struct { FY string; Files int64; Bytes *int64 }
type AuditLine struct { StatusLabel string; At time.Time; Status string }
type OpenItem struct { Title, Target, FY, Code string; Since time.Time; Class string }
type Exception struct { Date string; Target, FY, StatusLabel, Code, Title string; RunID int64 }
type MailLine struct { Sent, Failed int; Text string }
type TimelineDay struct { Date string; Cells map[string]string }   // target -> status label of that night
func Build(in Input) Model
func RenderHTML(m Model) (string, error)
func RenderCSV(m Model, rows []store.Run) ([]byte, error)
func RenderPDF(m Model) ([]byte, error)              // M7
func Subject(m Model) string
func Run(ctx context.Context, d Deps, kind Kind, scheduledFor time.Time) (status, faultCode string)   // run.go (PROPOSED file)
func Render(ctx context.Context, d Deps, kind Kind, id string, format string) ([]byte, string /*content type*/, error) // web downloads
```

Called by: runner light worker (`Run` for jobs `weekly_report`, `monthly_report`), web `h_reports.go` (`ParsePeriod`, `Render`).
Required from other modules (R3 F, real names): store (02: `RowsInPeriod(job, target, from, to)` once per (job, target) - `RunsBetween` (ADDED-R3) is for callers that want all jobs at once,
`LastGoodForFY`, `LastGoodForTarget`, `NewestTerminal(job, target, fy)` (fy "" allowed), `OpenIncidents`, `NotificationsBetween`,
`HasGoodSince` + settings `baseline_since`), status (03: `Label`, `Category`, `IsGood`), faults (04: `Lookup(code).Title`),
notify (14: `SendReport` returning `notify.ReportResult`, `DashboardURL`), config (01), `buildinfo.IST()` (28), maroto/v2 (M7 only, `pdf.go`).

## s4 Data owned
Nothing stored. Reports are rebuilt on demand from the DB (a past period always renders the same rows; open
decisions and "last audit" reflect the moment of rendering). The report job's own `runs` row is written by the runner.

## s5 States and transitions
None.

## s6 Algorithms

### s6.1 Period math (pure)
- All in IST (`buildinfo.IST()`). `Weekly(t)` (R3 I: the old window [prev Mon 00:00, this Mon 00:00) excluded the 01:00 Monday night, i.e. the most recent night, which then first appeared a week late): d = IST date of t; `mon` = d minus ((weekday(d)+6) mod 7) days (the report Monday of the week containing t); Start = (mon - 6 days) 00:00 (Tuesday), End = (mon + 1 day) 00:00 (the next Tuesday). A night belongs to the IST DATE of its `scheduled_for`; so weeks are Tue..Mon, consecutive, no gap, no overlap, and the Monday 01:00 backup is reported by the Monday 08:00 report. A catch-up on Tuesday uses its `scheduled_for` (Monday 08:00) and therefore the same period. Rows created after the report ran (a manual run on Monday afternoon) are in the period when re-rendered later but not in the already-mailed copy; the footer says "generated at <time>". `Monthly` stays the calendar month (the 1st's 01:00 night lands in the next month's report; the weekly report covers it).
- `Monthly(t)`: Start = first day of (month of t) - 1 month, End = first day of month of t, both 00:00.
- `ParsePeriod`: weekly id must parse as a date that is a Monday (the report Monday, `Period.ID()`); monthly `YYYY-MM` with month 01..12; periods whose End is after now are allowed (web shows "period not finished").

### s6.2 Nights (pure)
For each target, group `BackupRows` with `trigger` in {scheduled, retry} by `scheduled_for` (one group = one scheduled occurrence; manual and first-upload-continuation occurrences are not "nights"):
1. A group whose only row is MISSED/gap counts `detail.missed_count` nights (default 1), none good.
2. Otherwise one night. For each `fy` in the group, the pass outcome = the row with the highest id of that fy. The night is good iff every pass outcome is `IsGood` or RETIRED, and at least one is `IsGood`.
3. `NightsTotal` = sum of nights; `NightsGood` = good nights.

### s6.3 Data protected (pure)
For each FY of `NewestGoodPerFY`: `Files` = `dest_files + files_transferred - files_deleted` of that row (NULL counts 0, floor 0), labelled in the template "about N files at the last good backup". `Bytes`: PROPOSED-ADD `detail_json.dest_size.bytes` written by the runner from the `size` step (03 s13 row 4 returns bytes, but 03 s3.2/s3.6 store only the count); until Opus adds it, `Bytes` is nil and the template shows files only (Catalogue gap CG-RPT-2).

### s6.4 Exceptions, open decisions, mail line, timeline (pure)
- Exceptions: every row of BackupRows and AuditRows (all triggers) with `status.Category` in {attention, action}, ordered by scheduled_for then id; Date = IST date of scheduled_for; Title = `faults.Lookup(fault_code).Title` ("" if none); StatusLabel = `status.Label`. MISSED gap rows show "(N occurrences)".
- OpenDecisions: open incidents with class in {blocked, copy_only, locked, final, retired_changed}, ordered by opened_at; Title from faults; Since = opened_at.
- Mail: Sent = notifications with outcome SENT; Failed = FAILED_TEMP + FAILED_PERM + NO_RECIPIENTS (R3 I, decided once: NO_RECIPIENTS IS counted as Failed because a mail that had nobody to go to was not delivered; HELD and SUPPRESSED are not counted and are not mails at all). Text: Failed == 0 -> "Alert mail is working: you are reading this report."; else "Mail problems: <Failed> of <Sent+Failed> mails could not be sent in this period. Open the dashboard."
- Timeline: one entry per IST date in [Start, End); per target the label of the night whose scheduled_for falls on that date (the last group of the date if several), "-" if none.

### s6.5 Badge (pure; first match)
AT RISK when any:
1. `NoBackups`: no BackupRows for any enabled target (fault `AAM-RPT-01`, line "No backups recorded in this period").
2. An enabled target, not FirstUpload, with NightsTotal > 0 and NightsGood == 0.
3. An open incident of kind ACTION with class in {run_failed, blocked, crash_loop, stale, clock, final, audit}.
4. The newest AuditRows row of any target is AUDIT_FAILED.
ATTENTION NEEDED when any (and not AT RISK):
5. A target with NightsGood < NightsTotal.
6. An open incident of class copy_only, locked, retired_changed or shutdown, or any open WARNING incident.
7. `len(Exceptions) > 0`.
8. The newest AuditRows row of any target is AUDIT_INCOMPLETE.
9. `Mail.Failed > 0`.
10. A target in FirstUpload state.
Else PROTECTED. `BadgeReasons` lists the plain-English reason of every matching rule (all of them, not only the first).

### s6.6 Subject (03 s7.1)
Weekly: `[AAM REPORT] <firm_name> - Weekly backup report <Label>`; monthly `... - Monthly backup report <Label>`.
When Badge != PROTECTED, `ATTENTION: ` is inserted before "Weekly"/"Monthly" (03 says "before Weekly"; applied
to monthly too - Errata candidate EC-RPT-1).

### s6.7 HTML (html.go)
html/template, inline CSS only, no images, no scripts, no external links except the dashboard link. Sections in order:
header (firm, period label, badge with colour green/amber/red, BadgeReasons list); RPT-01 line if NoBackups; per-target
table (label, nights good/total, last good backup IST, data protected per FY, last audit); open decisions ("These need
your decision on the dashboard"); exceptions table; timeline table; mail line; footer (generated at, server name
from `DashboardURL` host, app version, dashboard link `<DashboardURL>/status`, sentence "If you do not get Monday's
weekly report, call us."). Weekly and monthly templates differ only in title and timeline length.

### s6.8 CSV (csv.go)
`encoding/csv`, `UseCRLF = true`, UTF-8 with BOM (`EF BB BF`, for Excel). One line per row of BackupRows and
AuditRows of all targets, ordered by scheduled_for, id. Exact header:
`run_id,date,scheduled_for,job,target,fy,trigger,status,status_label,status_reason,fault_code,started_at,ended_at,duration_s,files_transferred,bytes_transferred,files_deleted,planned_deletes,errors,mode`
NULL -> empty field; timestamps RFC 3339 IST; date = IST date of scheduled_for; duration_s = ended_at - started_at
in whole seconds (empty if either missing). Any field starting with `=`, `+`, `-`, `@`, tab or CR is prefixed with `'`
(CSV injection). File name `aam-<kind>-<Period.ID>.csv`. An empty period gives the header line only.

### s6.9 PDF (pdf.go, M7)
maroto/v2, A4 portrait, maroto's built-in default font (no font files: none are listed in 01 s4; text outside
cp1252 is replaced - open question). Page 1: firm, period, badge, the three key numbers (nights good/total per target,
data protected, last audit verdict), open decisions, mail line. Page 2: timeline table and exceptions (continues on
more pages if long). Footer on every page: firm, server, app version, "last audit <date>". File name
`aam-<kind>-<Period.ID>.pdf`.

### s6.10 Run (run.go, I/O)
1. `p := Weekly/Monthly(scheduledFor)`; cfg; job disabled in config -> not called (sched does not enqueue).
2. Load Input from store for every enabled target (cloud; nas if `cfg.NAS != nil`); FirstUpload = baseline_since set and `!HasGoodSince`.
3. `m := Build(in)`; html; csv; pdf (M7+). Any build/render error -> return FAILED, `AAM-SYS-13` (log ERROR).
4. `res, err := notify.SendReport(...)` (R3 I: returns `notify.ReportResult{Outcome, SMTPCode, AuthRejected, Err, MessageID}`, 14 s3, so the code mapping needs no second source). `Outcome == SENT` -> SUCCESS; `res.AuthRejected` (535/534) -> FAILED `AAM-MAIL-01`; any other non-SENT outcome (incl. NO_RECIPIENTS, secrets error, quota) or `err != nil` -> FAILED `AAM-MAIL-02`.
5. Mail is sent off the tick: the report job runs on the runner light worker (15 s3 blocking-time note).

## s7 External commands and system calls
None (DB reads via store; mail via notify).

## s8 Config keys and constants used
`firm_name`, `jobs.weekly_report`, `jobs.monthly_report` (sched gates), `dashboard.public_url` (via notify.DashboardURL),
`[nas]` presence. Constants: `WeeklyReportSchedule`, `MonthlyReportSchedule` (sched owns; the period derives from scheduled_for).

## s9 Logging and events
`run_end` is logged by the runner. report logs `mail` only through notify. Fault codes: `AAM-RPT-01` (report line),
`AAM-MAIL-01/02`, `AAM-SYS-13` (run row).

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| Crash during report | row ABANDONED by sweep; no retry for reports (budget n/a); next week's report covers its own period only |
| Clock jump | period from scheduled_for, not now |
| Disk full / DB busy | read error -> FAILED AAM-SYS-13 |
| Mail broken | FAILED AAM-MAIL-0x; dashboard download still works |
| Config invalid / secrets / SMB / rclone | n/a (secrets: notify returns FAILED_PERM -> FAILED AAM-MAIL-02) |

## s11 Security notes
html/template escaping of every value; no file paths of client data in the report except locked paths in OpenDecisions titles (they are the firm's own); CSV injection prefix.

## s12 Must NOT be in this module
SQL (store), mail transport and recipients (notify/mail), status classification (status), scheduling (sched).

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| RPT-001 | unit | Weekly from Monday 08:00 (R3 I) | 2026-11-23 08:00 | [2026-11-17 00:00, 2026-11-24 00:00); ID `2026-11-23`; label `2026-11-17..2026-11-23` | M6 |
| RPT-002 | unit | Weekly boundaries (R3 I) | scheduledFor Sun 2026-11-22 23:59; Mon 11-23 00:00; Tue 11-24 00:00 | Sunday: ID 2026-11-16, [11-10, 11-17); Monday 00:00 and Tuesday 00:00 (catch-up): both ID 2026-11-23, [11-17, 11-24) | M6 |
| RPT-002a | unit | Monday 01:00 night in the report (R3 I) | backup row scheduled_for 2026-11-23 01:00; Weekly(2026-11-23 08:00) | row is in `RowsInPeriod`; the same row is NOT in the next week's period; consecutive periods share no row and leave no gap | M6 |
| RPT-003 | unit | Monthly incl. January and March | 2027-01-01 08:30; 2026-03-01 | Dec 2026; Feb 2026 (28 days) | M6 |
| RPT-004 | unit | ParsePeriod | `2026-11-23` ok (Monday), `2026-11-17` err (not Monday), `2026-13` err | | M6 |
| RPT-005 | unit | half-open membership | row scheduled_for == End | excluded | M6 |
| RPT-006 | unit | nights: retry row good after FAILED | | 1 night good | M6 |
| RPT-007 | unit | nights: two FY passes, one FAILED | | not good | M6 |
| RPT-008 | unit | nights: MISSED gap missed_count 3 | | total +3, good 0 | M6 |
| RPT-009 | unit | manual runs not nights | | excluded from totals, bad ones in exceptions | M6 |
| RPT-010 | unit | badge each rule 1-10 isolated | | AT RISK x4, ATTENTION x6 | M6 |
| RPT-011 | unit | badge PROTECTED | all good, no incidents, mail ok | PROTECTED | M6 |
| RPT-012 | unit | empty period | no rows | NoBackups, AT RISK, line AAM-RPT-01 | M6 |
| RPT-013 | unit | open decisions listed (F29) | copy_only + blocked open | 2 items | M6 |
| RPT-014 | unit | mail line | 0 failed; 2 of 10 failed; 1 NO_RECIPIENTS + 9 SENT; HELD/SUPPRESSED rows | texts; NO_RECIPIENTS counts as Failed (R3 I); HELD/SUPPRESSED ignored | M6 |
| RPT-015 | unit | subject | PROTECTED / not, weekly / monthly | exact strings | M6 |
| RPT-016 | unit | data protected arithmetic | dest 100, +5, -3; NULLs | 102; 0 floor | M6 |
| RPT-017 | golden | weekly HTML | fixed Input | equals testdata/golden_weekly.html | M6 |
| RPT-018 | golden | monthly HTML + empty period HTML | | goldens | M6 |
| RPT-019 | golden | CSV | rows incl. NULLs, `=cmd` value | golden incl. BOM, CRLF, `'` prefix | M6 |
| RPT-020 | unit | CSV empty period | | header only | M6 |
| RPT-021 | unit | HTML escaping | firm `<b>&` | escaped | M6 |
| RPT-022 | component | Run sends via notify with CSV | temp store + sink | SUCCESS; attachment name | M6 |
| RPT-023 | component | Run mail 535 | | FAILED AAM-MAIL-01 (from `ReportResult.AuthRejected`) | M6 |
| RPT-025 | component | Run mail other failures (R3 I) | 451 x3; NO_RECIPIENTS; quota 550 5.4.5 | FAILED AAM-MAIL-02 each | M6 |
| RPT-024 | unit | PDF | Model | starts `%PDF-`; page objects >= 2 | M7 |

## s14 Mutation-check targets
Half-open `< End` (RPT-005); weekday offset `(weekday+6) mod 7` (RPT-002); night good requires all passes (RPT-007); badge order AT RISK before ATTENTION (RPT-010); missed_count expansion (RPT-008).

## s15 UNVERIFIED items and open questions
- CG-RPT-1: driver file `internal/report/run.go` not in 01 s4 (PROPOSED-ADD).
- CG-RPT-2: `detail_json.dest_size` for bytes protected (PROPOSED-ADD).
- maroto default font coverage of non-Latin firm names (SPK-22 adjacent; open).
- EC-RPT-1 ATTENTION prefix on monthly subjects.
